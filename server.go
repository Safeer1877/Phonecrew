package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
)

//go:embed web/index.html
var page []byte

const defaultPagePort = 8700

// Server is the page in the browser and everything behind it. It also serves
// AI apps through MCP, so both see the same phones and the same work.
type Server struct {
	file    string // the fleet file
	key     string // whoever knows it may control the phones
	port    int
	base    context.Context
	quit    context.CancelFunc
	scripts Scripts
	log     *activity
	screens *screenshots
	live    *Live

	mu      sync.Mutex
	c       *Config // nil until the setup is complete
	fleet   *Fleet
	relay   *Relay
	problem string // why there is no usable setup, or no relay
	job     *task
	last    *task      // the job before
	speed   []SpeedRow // of the latest speed test
	states  map[string]string
}

// task is one piece of work, such as starting phones or running scripts.
type task struct {
	Name   string `json:"name"`
	cancel context.CancelFunc
	done   chan struct{}
	err    error
	began  int // where its part of the log begins
}

func NewServer(ctx context.Context, file string, port int) (*Server, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(abs)
	key, err := loadKey(filepath.Join(dir, ".phonecrew", "key"))
	if err != nil {
		return nil, err
	}
	base, quit := context.WithCancel(ctx)
	s := &Server{file: abs, key: key, port: port, base: base, quit: quit,
		scripts: Scripts{filepath.Join(dir, scriptsDir)}, log: &activity{}, states: map[string]string{}}
	s.screens = newScreenshots(s)
	s.live = newLive(s)
	return s, nil
}

// loadKey reads the key that protects the page, or makes one the first time.
func loadKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err == nil && len(data) >= 32 {
		return strings.TrimSpace(string(data)), nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	key := hex.EncodeToString(raw)
	return key, writeFile(path, []byte(key), 0o600)
}

// reload reads the fleet file again, for example after it was edited by hand.
func (s *Server) reload() {
	c, err := LoadConfig(s.file)
	if err != nil {
		if _, missing := os.Stat(s.file); errors.Is(missing, os.ErrNotExist) {
			err = nil // a new user, not a problem
		}
	}
	s.use(c, err)
}

// use switches to another setup and opens its relay.
func (s *Server) use(c *Config, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.relay != nil {
		s.relay.Close()
	}
	s.c, s.fleet, s.relay, s.problem = c, nil, nil, ""
	s.states = map[string]string{}
	if err != nil {
		s.problem = err.Error()
	}
	if c == nil {
		return
	}
	s.fleet = NewFleet(c, s.log)
	if s.relay, err = StartRelay(c, c.phones); err != nil {
		s.problem = err.Error()
		s.relay = nil
	}
	s.fleet.relay = s.relay
}

func (s *Server) config() *Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.c
}

func (s *Server) url() string { return fmt.Sprintf("http://localhost:%d", s.port) }

// Serve runs until the page's Quit button, Ctrl-C, or an error.
func (s *Server) Serve(ln net.Listener) error {
	go s.watch()
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-s.base.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if srv.Shutdown(ctx) != nil {
			srv.Close()
		}
	}()
	err := srv.Serve(ln)
	s.quit()
	s.mu.Lock()
	job := s.job
	s.mu.Unlock()
	if job != nil {
		<-job.done // let it finish cleaning up
	}
	s.close()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) close() {
	s.live.hub.Close()
	s.use(nil, nil) // closes the relay
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.servePage)
	mux.HandleFunc("GET /api/hello", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]string{"app": "phonecrew", "version": version}, nil)
	})
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, _ *http.Request) { reply(w, s.state(), nil) })
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, _ *http.Request) {
		v, err := s.settings()
		reply(w, v, err)
	})
	mux.HandleFunc("GET /api/screen/{phone}", s.serveScreen)
	mux.HandleFunc("GET /api/scripts/{name}", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.readScript(r.PathValue("name"))
		reply(w, v, err)
	})
	mux.HandleFunc("DELETE /api/scripts/{name}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, nil, s.deleteScript(r.PathValue("name")))
	})
	mux.HandleFunc("GET /api/welcome", func(w http.ResponseWriter, r *http.Request) { reply(w, readiness(r.Context()), nil) })
	mux.HandleFunc("GET /api/built", func(w http.ResponseWriter, _ *http.Request) { reply(w, builtApps(), nil) })
	post(mux, "/api/settings", func(_ context.Context, in Settings) (any, error) { return nil, s.save(in) })
	post(mux, "/api/scripts", func(_ context.Context, in scriptInput) (any, error) { return nil, s.saveScript(in) })
	post(mux, "/api/do", func(_ context.Context, in request) (any, error) {
		_, err := s.start(in)
		return nil, err
	})
	post(mux, "/api/cancel", func(context.Context, struct{}) (any, error) { s.cancel(); return nil, nil })
	post(mux, "/api/live", func(_ context.Context, in struct{ On bool }) (any, error) { s.screens.setLive(in.On); return nil, nil })
	post(mux, "/api/choose", func(ctx context.Context, in struct{ Platform string }) (any, error) {
		return chooseApp(ctx, in.Platform)
	})
	post(mux, "/api/inspect", func(ctx context.Context, in struct{ Platform, Path string }) (any, error) {
		return inspectApp(ctx, in.Platform, in.Path)
	})
	post(mux, "/api/look", func(ctx context.Context, in struct{ Phone string }) (any, error) {
		texts, err := s.screenTexts(ctx, in.Phone)
		return map[string]any{"texts": texts}, err
	})
	post(mux, "/api/quit", func(context.Context, struct{}) (any, error) {
		time.AfterFunc(300*time.Millisecond, s.quit) // after this answer is sent
		return nil, nil
	})
	post(mux, "/api/follow", func(_ context.Context, in struct {
		Phone  string
		Phones []string
	}) (any, error) {
		s.live.follow(in.Phone, in.Phones)
		return nil, nil
	})
	post(mux, "/api/type-login", func(ctx context.Context, in struct{ Phone, Field string }) (any, error) {
		return nil, s.live.typeLogin(ctx, in.Phone, in.Field)
	})
	mux.Handle("/live/", http.StripPrefix("/live", http.HandlerFunc(s.live.serve)))
	mux.Handle("/mcp", s.mcp())
	return s.guard(mux)
}

// guard lets in only the person who opened the page, and apps they gave the
// key to. Other websites and other programs' pages are turned away.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "localhost" && host != "127.0.0.1" {
			http.Error(w, "phonecrew only answers to this computer", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			http.Error(w, "phonecrew doesn't take requests from other websites", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data: blob:; media-src blob:; style-src 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; frame-src 'self'; frame-ancestors 'self'")
		if r.URL.Path == "/" && s.isKey(r.URL.Query().Get("key")) {
			http.SetCookie(w, &http.Cookie{Name: "phonecrew", Value: s.key, Path: "/", HttpOnly: true,
				SameSite: http.SameSiteStrictMode, MaxAge: 365 * 24 * 3600})
			http.Redirect(w, r, "/", http.StatusSeeOther) // drop the key from the address bar
			return
		}
		cookie, _ := r.Cookie("phonecrew")
		bearer, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if (cookie == nil || !s.isKey(cookie.Value)) && !s.isKey(bearer) {
			http.Error(w, "Open Phonecrew again. It opens this page with the right key.", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) isKey(k string) bool {
	return subtle.ConstantTimeCompare([]byte(k), []byte(s.key)) == 1
}

func (s *Server) servePage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(page)
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		v = map[string]string{"error": err.Error()}
	}
	if v == nil {
		v = struct{}{}
	}
	json.NewEncoder(w).Encode(v)
}

func post[T any](mux *http.ServeMux, path string, do func(context.Context, T) (any, error)) {
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var in T
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil {
			http.Error(w, "unreadable request: "+err.Error(), http.StatusBadRequest)
			return
		}
		v, err := do(r.Context(), in)
		reply(w, v, err)
	})
}

// phoneState is what the page and AI apps see of a phone. No password.
type phoneState struct {
	Name     string `json:"name"`
	Group    string `json:"group"`
	Role     string `json:"role"`
	Platform string `json:"platform"`
	Google   bool   `json:"google_services"`
	Login    string `json:"login"`
	IP       string `json:"ip"`
	Address  string `json:"backend_url"`
	State    string `json:"state"`   // on, off or checking
	Note     string `json:"note"`    // the last thing that happened
	Picture  int    `json:"picture"` // goes up with every new picture of its screen, 0 without any
}

type stateReply struct {
	Ready    bool         `json:"ready"` // there is a setup
	App      bool         `json:"app"`   // it has an app to test
	Problem  string       `json:"problem"`
	Phones   []phoneState `json:"phones"`
	Scripts  []string     `json:"scripts"`
	Routines []string     `json:"routines"`
	Working  string       `json:"working"` // the job in progress, or ""
	Log      []string     `json:"log"`
	Free     int          `json:"free"`
	Speed    []SpeedRow   `json:"speed"`
	Connect  connectInfo  `json:"connect"`
}

// connectInfo is what the page shows for connecting AI apps.
type connectInfo struct {
	Program string `json:"program"`
	File    string `json:"file"`
}

func (s *Server) state() stateReply {
	scripts, err := s.scripts.List()
	s.mu.Lock()
	defer s.mu.Unlock()
	program, _ := program()
	out := stateReply{Ready: s.c != nil, Problem: s.problem, Phones: []phoneState{}, Scripts: scripts, Routines: []string{},
		Log: s.log.tail(200), Speed: s.speed, Connect: connectInfo{program, s.file}}
	if err != nil && out.Problem == "" {
		out.Problem = err.Error()
	}
	if s.job != nil {
		out.Working = s.job.Name
	}
	if m, err := readMemory(s.base); err == nil {
		out.Free = m.FreePercent
	}
	if s.c == nil {
		return out
	}
	out.Routines = append(out.Routines, sortedKeys(s.c.Scenarios)...)
	for _, p := range s.c.phones {
		out.App = out.App || p.App.ID != ""
		state := s.states[p.Name]
		setDefault(&state, "checking")
		out.Phones = append(out.Phones, phoneState{Name: p.Name, Group: p.Group, Role: p.Role, Platform: p.Platform,
			Google: p.Engine == "emulator", Login: p.Account.Username, IP: p.IP.String(), Address: p.BackendURL(),
			State: state, Note: s.log.last(p.Name), Picture: s.screens.count(p.Name)})
	}
	return out
}

func (s *Server) settings() (Settings, error) {
	data, err := os.ReadFile(s.file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Settings{}, err
	}
	raw, err := parseRaw(data)
	if err != nil {
		return Settings{}, fmt.Errorf("the fleet file has a mistake: %w", err)
	}
	return settingsOf(raw), nil
}

var errNoSetup = errors.New("finish the setup first")

var errBusy = errors.New("wait until the current work is done, or stop it first")

func (s *Server) save(in Settings) error {
	if s.busy() {
		return errBusy
	}
	c, err := saveSettings(s.file, in)
	if err != nil {
		return err
	}
	s.use(c, nil)
	return nil
}

func (s *Server) busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.job != nil
}

// request asks for work on some phones. Only is empty for all of them.
type request struct {
	Action  string   `json:"action"` // start, stop, erase, run, steps, launch, install, open or speed
	Only    []string `json:"only"`
	Routine string   `json:"routine"`
	Script  string   `json:"script"`
	Link    string   `json:"link"`
	Steps   []Step   `json:"steps"`
}

// start begins the work and returns at once. One job runs at a time.
func (s *Server) start(in request) (*task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.c == nil {
		return nil, errNoSetup
	}
	if s.job != nil {
		return nil, errBusy
	}
	phones, err := s.c.Select(strings.Join(in.Only, ","))
	if err != nil {
		return nil, err
	}
	name, work, err := s.plan(in, phones)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(s.base)
	t := &task{Name: name, cancel: cancel, done: make(chan struct{}), began: s.log.count()}
	s.job = t
	s.log.add("— " + name)
	go func() {
		t.err = work(ctx)
		cancel()
		switch {
		case errors.Is(t.err, context.Canceled):
			s.log.add("Stopped")
		case t.err != nil:
			s.log.add("Problem: " + t.err.Error())
		default:
			s.log.add("Done")
		}
		s.refresh()
		s.mu.Lock()
		s.job, s.last = nil, t
		s.mu.Unlock()
		close(t.done)
	}()
	return t, nil
}

func (s *Server) plan(in request, phones []*Phone) (string, func(context.Context) error, error) {
	f, c := s.fleet, s.c
	who := "all phones"
	if len(in.Only) > 0 {
		who = strings.Join(in.Only, ", ")
	}
	switch in.Action {
	case "start":
		return "Starting " + who, func(ctx context.Context) error { return f.Open(ctx, phones) }, nil
	case "stop", "erase":
		if len(in.Only) == 0 {
			extra, err := c.leftovers(s.base)
			if err != nil {
				return "", nil, err
			}
			phones = append(phones[:len(phones):len(phones)], extra...)
		}
		verb := map[string]string{"stop": "Switching off ", "erase": "Deleting "}[in.Action]
		return verb + who, func(ctx context.Context) error {
			s.live.forget(phones)
			if err := f.Down(ctx, phones, in.Action == "erase"); err != nil || in.Action == "stop" || len(in.Only) > 0 {
				return err
			}
			return f.EraseMasters(ctx)
		}, nil
	case "run":
		if in.Routine != "" {
			return "Running " + in.Routine, func(ctx context.Context) error { return s.play(ctx, phones, in.Routine, "") }, nil
		}
		flow := ""
		name := "Running the scripts of " + who
		if in.Script != "" {
			path, err := s.scripts.path(in.Script)
			if err != nil {
				return "", nil, err
			}
			flow, name = path, "Running "+in.Script+" on "+who
		}
		return name, func(ctx context.Context) error { return s.play(ctx, phones, "", flow) }, nil
	case "steps":
		text, err := StepsToScript(in.Steps)
		if err != nil {
			return "", nil, err
		}
		file := filepath.Join(c.dir, ".phonecrew", "try.yaml")
		return "Trying steps on " + who, func(ctx context.Context) error {
			if err := writeFile(file, []byte(text), 0o600); err != nil {
				return err
			}
			return s.play(ctx, phones, "", file)
		}, nil
	case "speed":
		return "Speed test", func(ctx context.Context) error { return s.SpeedTest(ctx, phones) }, nil
	case "launch", "install", "open":
		words := []string{in.Action}
		if in.Action == "open" {
			words = append(words, in.Link)
		}
		return map[string]string{"launch": "Opening the app on ", "install": "Installing the app on ", "open": "Opening a link on "}[in.Action] + who,
			func(ctx context.Context) error { return do(ctx, f, phones, words) }, nil
	}
	return "", nil, fmt.Errorf("unknown action %q", in.Action)
}

// play runs scripts, after making sure nothing else is reading the screens.
func (s *Server) play(ctx context.Context, phones []*Phone, routine, flow string) error {
	done, err := s.live.scripting(ctx, phones)
	if err != nil {
		return err
	}
	defer done()
	return s.fleet.Run(ctx, phones, routine, flow)
}

func (s *Server) cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil {
		s.job.cancel()
	}
}

// watch keeps the on/off state of the phones fresh while somebody looks.
func (s *Server) watch() {
	for {
		s.refresh()
		select {
		case <-s.base.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func (s *Server) refresh() {
	c := s.config()
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(s.base, 30*time.Second)
	defer cancel()
	states := c.states(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.c == c && ctx.Err() == nil {
		s.states = states
	}
}

type scriptInput struct {
	Name  string `json:"name"`
	Was   string `json:"was"` // the name before this edit, when renamed
	Text  string `json:"text"`
	Steps []Step `json:"steps"` // from the builder; wins over Text
}

func (s *Server) readScript(name string) (any, error) {
	text, err := s.scripts.Read(name)
	if err != nil {
		return nil, err
	}
	steps, simple := ScriptToSteps(text)
	return map[string]any{"text": text, "steps": steps, "simple": simple}, nil
}

func (s *Server) saveScript(in scriptInput) error {
	if len(in.Steps) > 0 {
		var err error
		if in.Text, err = StepsToScript(in.Steps); err != nil {
			return err
		}
	}
	if in.Was != in.Name {
		if _, err := s.scripts.Read(in.Name); err == nil {
			return fmt.Errorf("there is already a script called %s", in.Name)
		}
	}
	return s.scripts.Save(in.Name, in.Text)
}

func (s *Server) deleteScript(name string) error {
	if c := s.config(); c != nil {
		path, err := s.scripts.path(name)
		if err != nil {
			return err
		}
		for _, g := range c.Groups {
			if c.path(g.Flow) == path {
				return fmt.Errorf("%s still uses this script", g.Name)
			}
		}
		for routine, steps := range c.Scenarios {
			for _, step := range steps {
				for _, flow := range step {
					if c.path(flow) == path {
						return fmt.Errorf("the routine %s still uses this script", routine)
					}
				}
			}
		}
	}
	return s.scripts.Delete(name)
}

// screenTexts lists the words on a phone's screen, for picking what to tap.
func (s *Server) screenTexts(ctx context.Context, phone string) ([]string, error) {
	elements, err := s.live.read(ctx, phone)
	if err != nil {
		return nil, err
	}
	texts, seen := []string{}, map[string]bool{"": true}
	for _, e := range elements {
		for _, t := range []string{strings.TrimSpace(e.Label), strings.TrimSpace(e.Value)} {
			if !seen[t] && !e.Secure {
				seen[t] = true
				texts = append(texts, t)
			}
		}
	}
	return texts, nil
}

// activity collects what the phones report, for the page and for AI apps.
type activity struct {
	mu    sync.Mutex
	lines []string
	total int // lines ever written
	notes map[string]string
	rest  []byte
	echo  io.Writer // also write lines here
}

func (a *activity) Write(data []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rest = append(a.rest, data...)
	for {
		i := bytes.IndexByte(a.rest, '\n')
		if i < 0 {
			return len(data), nil
		}
		a.addLocked(string(a.rest[:i]))
		a.rest = a.rest[i+1:]
	}
}

func (a *activity) add(line string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.addLocked(line)
}

func (a *activity) addLocked(line string) {
	if phone, note, ok := strings.Cut(line, " "); ok && nameRE.MatchString(phone) {
		if a.notes == nil {
			a.notes = map[string]string{}
		}
		a.notes[phone] = strings.TrimSpace(note)
	}
	a.lines = append(a.lines, time.Now().Format("15:04:05")+"  "+line)
	a.total++
	if a.echo != nil {
		fmt.Fprintln(a.echo, line)
	}
	if len(a.lines) > 1000 {
		a.lines = append([]string(nil), a.lines[500:]...)
	}
}

func (a *activity) last(phone string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.notes[phone]
}

func (a *activity) tail(n int) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string{}, a.lines[max(0, len(a.lines)-n):]...)
}

func (a *activity) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.total
}

// since returns what was written after count gave this number.
func (a *activity) since(count int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := min(a.total-count, len(a.lines))
	return strings.Join(a.lines[len(a.lines)-n:], "\n")
}

// screenshots keeps the latest small picture of every phone that is on. It
// works only while a page asks for it, because pictures cost processor time.
type screenshots struct {
	s      *Server
	mu     sync.Mutex
	files  map[string][]byte
	taken  map[string]int
	wanted time.Time
	active bool
}

func newScreenshots(s *Server) *screenshots {
	return &screenshots{s: s, files: map[string][]byte{}, taken: map[string]int{}}
}

func (p *screenshots) count(phone string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.taken[phone]
}

// setLive is called again and again by an open page. Pictures stop shortly
// after the last call, so a closed page costs nothing.
func (p *screenshots) setLive(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !on {
		p.wanted = time.Time{}
		return
	}
	p.wanted = time.Now().Add(15 * time.Second)
	if !p.active {
		p.active = true
		go p.loop()
	}
}

func (p *screenshots) loop() {
	for {
		began := time.Now()
		p.round()
		// Never spend more than about a quarter of the time on pictures.
		pause := max(4*time.Second, 3*time.Since(began))
		select {
		case <-p.s.base.Done():
			return
		case <-time.After(pause):
		}
		p.mu.Lock()
		if time.Now().After(p.wanted) {
			p.active = false
			p.mu.Unlock()
			return
		}
		p.mu.Unlock()
	}
}

func (p *screenshots) round() {
	p.s.mu.Lock()
	c := p.s.c
	var on []*Phone
	if c != nil {
		for _, ph := range c.phones {
			if p.s.states[ph.Name] == "on" {
				on = append(on, ph)
			}
		}
	}
	p.s.mu.Unlock()
	if len(on) == 0 {
		return
	}
	quiet := &Fleet{c: c, out: io.Discard} // a missed picture is not worth a message
	quiet.each(p.s.base, on, 2, func(ph *Phone) error {
		data, err := takeScreen(p.s.base, c, ph)
		if err != nil {
			return err
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		p.files[ph.Name] = data
		p.taken[ph.Name]++
		return nil
	})
}

func takeScreen(ctx context.Context, c *Config, p *Phone) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "phonecrew-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "screen.png")
	if err := c.device(p).Screenshot(ctx, p, file); err != nil {
		return nil, err
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return thumbnail(f)
}

// thumbWidth is wide enough to read a phone's screen in the grid and by an AI.
const thumbWidth = 400

// thumbnail makes a small picture of a screen, about 30 kB instead of 2 MB.
func thumbnail(r io.Reader) ([]byte, error) {
	full, _, err := image.Decode(r)
	if err != nil {
		return nil, err
	}
	b := full.Bounds()
	width := min(thumbWidth, b.Dx())
	small := image.NewRGBA(image.Rect(0, 0, width, b.Dy()*width/b.Dx()))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), full, b, draw.Src, nil)
	var out bytes.Buffer
	err = jpeg.Encode(&out, small, &jpeg.Options{Quality: 75})
	return out.Bytes(), err
}

func (s *Server) serveScreen(w http.ResponseWriter, r *http.Request) {
	s.screens.mu.Lock()
	data := s.screens.files[r.PathValue("phone")]
	s.screens.mu.Unlock()
	if data == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(data)
}
