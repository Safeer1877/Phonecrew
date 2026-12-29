package main

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// web is the page: plain files that the browser runs as they are.
//
//go:embed web
var web embed.FS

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
	screens *screens
	live    *Live
	runs    *runs
	times   *schedules
	network *network
	getter  *getter   // fetches tools that this computer lacks
	door    *door     // lets other computers control these phones
	remote  *remote   // controls those of another computer
	bonds   *bonds    // the computers that this one calls to join them
	others  *helpers  // the computers that run phones for this one
	lent    *workshop // runs phones for another computer
	homes   *homes    // which computer each phone lives on
	joining sync.Mutex
	news    *news
	look    chan struct{} // asks watch for a fresh look at the phones

	refreshing sync.Mutex // so an older answer never replaces a newer one
	resizing   sync.Mutex

	mu             sync.Mutex
	c              *Config // nil until the setup is complete
	fleet          *Fleet
	relay          *Relay
	changing       bool      // another setup is being put in place
	problem        string    // why there is no usable setup, or no relay
	brokenAt       time.Time // the setup that was last tried in vain
	noRelay        bool      // another program has its ports, maybe an older version that is still closing
	trouble        string    // why the phones' states can't be read
	jobs           []*job    // going on now
	last           *job      // the one that ended last
	past           []pastJob // ended, newest first
	lastID         int
	speed          []SpeedRow // of the latest speed test
	speedNote      string
	states         map[string]State
	free           int       // percent of memory
	removed        int       // phones that exist but are no longer in the setup
	fresh          time.Time // when states was read
	watched        time.Time // when a page last asked for the state
	sessions       map[string]time.Time
	shutdownLimit  time.Duration
	stopWokenLimit time.Duration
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
		scripts: Scripts{filepath.Join(dir, scriptsDir)}, news: newNews(), look: make(chan struct{}, 1), states: map[string]State{}, sessions: map[string]time.Time{}}
	s.log = &activity{changed: s.news.happened, notes: map[string]string{}}
	s.screens = newScreens(s)
	s.live = newLive(s)
	s.runs = &runs{dir: filepath.Join(dir, ".phonecrew", "runs"), changed: s.news.happened, open: map[string]*recorder{}}
	if ended := s.runs.list(); len(ended) > 0 {
		s.runs.last = &ended[0]
	}
	s.times = newSchedules(filepath.Join(dir, ".phonecrew", "schedules.json"))
	s.network = &network{state: map[string]string{}}
	s.getter = &getter{base: base, changed: s.news.happened, done: func() { s.lent.gage.again() }}
	me, err := loadIdentity(filepath.Join(dir, ".phonecrew", "computer.key"))
	if err != nil {
		return nil, err
	}
	if s.door, err = newDoor(s, me, filepath.Join(dir, ".phonecrew")); err != nil {
		return nil, err
	}
	if s.remote, err = newRemote(s, me, filepath.Join(dir, ".phonecrew")); err != nil {
		return nil, err
	}
	if s.bonds, err = newBonds(s, me, filepath.Join(dir, ".phonecrew")); err != nil {
		return nil, err
	}
	if s.others, err = newHelpers(s, filepath.Join(dir, ".phonecrew")); err != nil {
		return nil, err
	}
	if s.lent, err = newWorkshop(s, filepath.Join(dir, ".phonecrew")); err != nil {
		return nil, err
	}
	s.homes = loadHomes(dir)
	return s, nil
}

// helped does something with a computer that runs phones for this one.
func (s *Server) helped(id string, do func(*helper) error) error {
	h := s.others.of(id)
	if h == nil {
		return errors.New("that computer is no longer joined")
	}
	return do(h)
}

// joined takes in which computers belong together, after a start or a change.
func (s *Server) joined() {
	s.joining.Lock()
	defer s.joining.Unlock()
	var members []member
	var ids []string
	add := func(m member) {
		if !slices.Contains(ids, m.id) {
			ids, members = append(ids, m.id), append(members, m)
		}
	}
	for _, b := range s.bonds.with(forUsing) {
		add(member{b.ID, b.Name, func(ctx context.Context) (net.Conn, error) { return s.bonds.dial(ctx, b.ID) }})
	}
	for _, g := range s.door.guestsFor(forLending) {
		add(member{g.ID, g.Name, nil})
	}
	s.others.are(members)
	if err := s.homes.only(ids); err != nil {
		s.log.add(err.Error())
	}
	host := member{}
	for _, g := range s.door.guestsFor(forUsing) {
		host = member{id: g.ID, name: g.Name}
	}
	for _, b := range s.bonds.with(forLending) {
		host = member{id: b.ID, name: b.Name}
	}
	s.lent.serve(host.id, host.name)
	s.lookSoon()
	s.news.happened()
}

// soon does something that may need a lock which the caller holds.
func (s *Server) soon(do func()) { go do() }

// meet gets in touch with the other computers.
func (s *Server) meet() {
	s.joined()
	s.bonds.begin()
	go s.lent.watch(s.base)
}

// comesLimit is how long a command in the terminal waits for the other computers.
var comesLimit = 12 * time.Second

// reach does the same for a command in the terminal, and waits until the computers
// that run phones for this one are there.
func (s *Server) reach(ctx context.Context) {
	if len(s.bonds.with(forUsing))+len(s.door.guestsFor(forLending)) == 0 {
		return
	}
	s.door.begin()
	s.joined()
	s.bonds.begin()
	var missing []string
	for until := time.Now().Add(comesLimit); ; {
		missing = nil
		for _, h := range s.others.list() {
			if !h.usable() {
				missing = append(missing, h.label)
			}
		}
		if len(missing) == 0 || time.Now().After(until) || pause(ctx, 100*time.Millisecond) != nil {
			break
		}
	}
	for _, name := range missing {
		s.log.add(name + " can't be reached. Is it on and awake, with Phonecrew open?")
	}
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
	if err := onlyMine(filepath.Dir(path)); err != nil { // logins and what phones remember will be in it too
		return "", err
	}
	key := hex.EncodeToString(raw)
	return key, writeFile(path, []byte(key), 0o600)
}

// repaired reads a setup again that could not be read, once somebody changed it.
func (s *Server) repaired() {
	info, err := os.Stat(s.file)
	s.mu.Lock()
	again := err == nil && s.c == nil && s.problem != "" && !info.ModTime().Equal(s.brokenAt)
	if again {
		s.brokenAt = info.ModTime()
	}
	s.mu.Unlock()
	if again {
		s.reload()
	}
}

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
func (s *Server) use(c *Config, problem error) {
	s.mu.Lock()
	s.changing = true
	old := s.relay
	s.mu.Unlock()
	var fleet *Fleet
	var relay *Relay
	if c == nil && old != nil {
		old.Close()
	}
	if c != nil {
		relay, problem = openRelay(c, c.phones, s.network, old)
		fleet = NewFleet(c, s.log.report(0))
		fleet.relay, fleet.homes, fleet.others, fleet.serverPort = relay, s.homes, s.others, s.port
	}
	s.mu.Lock()
	s.states, s.fresh = stillTrue(s.states, s.c, c), time.Time{}
	s.c, s.fleet, s.relay, s.problem, s.trouble, s.changing = c, fleet, relay, "", "", false
	if problem != nil {
		s.problem = problem.Error()
	}
	if s.noRelay = errors.Is(problem, errPortTaken); s.noRelay {
		time.AfterFunc(2*time.Second, s.retryRelay)
	}
	s.mu.Unlock()
	s.news.happened()
	s.lookSoon()
	s.others.tellAll()
}

// stillTrue leaves out the states of phones that are others in the new setup, though
// they may have the same names.
func stillTrue(states map[string]State, was, now *Config) map[string]State {
	out := map[string]State{}
	if was == nil || now == nil {
		return out
	}
	for _, p := range now.phones {
		before := was.phone(p.Name)
		if state, known := states[p.Name]; known && before != nil && before.Engine == p.Engine && before.Computer == p.Computer {
			out[p.Name] = state
		}
	}
	return out
}

// retryRelay opens the relay once its ports are free. Without it, phones can't
// reach the backend.
func (s *Server) retryRelay() {
	s.mu.Lock()
	if !s.noRelay || s.base.Err() != nil {
		s.mu.Unlock()
		return
	}
	if s.changing || len(s.jobs) > 0 {
		time.AfterFunc(2*time.Second, s.retryRelay)
		s.mu.Unlock()
		return
	}
	s.changing = true
	c := s.c
	s.mu.Unlock()
	s.use(c, nil)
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
	go s.clock()
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	s.door.begin()
	s.remote.begin()
	s.meet()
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
	jobs := slices.Clone(s.jobs)
	s.mu.Unlock()
	timer := time.NewTimer(cmp.Or(s.shutdownLimit, 10*time.Second))
	defer timer.Stop()
waitJobs:
	for _, j := range jobs {
		select {
		case <-j.done: // let it finish cleaning up
		case <-timer.C:
			break waitJobs
		}
	}
	s.close()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) close() {
	s.door.close()
	s.live.close()
	s.use(nil, nil) // closes the relay
}

// handler is what the browser on this computer gets. The phones may be those of
// another computer, the rest is always about this one.
func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	files, _ := fs.Sub(web, "web")
	s.door.mayUse = s.phones(files)
	mux.Handle("/", s.remote.or(s.door.mayUse))
	mux.HandleFunc("GET /api/hello", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]string{"app": "phonecrew", "version": version}, nil)
	})
	mux.Handle("GET /here/", http.StripPrefix("/here", http.FileServerFS(files)))
	mux.HandleFunc("GET /api/here", func(w http.ResponseWriter, _ *http.Request) { reply(w, s.remote.here(), nil) })
	post(mux, "/api/here/join", func(ctx context.Context, in struct{ Code string }) (any, error) {
		return nil, s.remote.join(ctx, in.Code)
	})
	post(mux, "/api/here/leave", func(ctx context.Context, _ struct{}) (any, error) { return nil, s.remote.leave(ctx) })
	post(mux, "/api/here/take", func(ctx context.Context, _ struct{}) (any, error) { return nil, s.remote.take(ctx) })
	post(mux, "/api/door", func(_ context.Context, in struct{ On bool }) (any, error) { return nil, s.door.set(in.On) })
	post(mux, "/api/door/code", func(_ context.Context, in struct {
		Stop    bool
		Address string // that others reach this computer by, if it doesn't know it itself
	}) (any, error) {
		if in.Stop {
			s.door.dropCode()
			return nil, nil
		}
		if in.Address != "" {
			if err := s.door.alsoAt(in.Address); err != nil {
				return nil, err
			}
		}
		return nil, s.door.newCode()
	})
	post(mux, "/api/door/answer", func(_ context.Context, in struct {
		ID  string
		Yes bool
	}) (any, error) {
		return nil, s.door.answer(in.ID, in.Yes)
	})
	post(mux, "/api/door/remove", func(_ context.Context, in struct{ ID string }) (any, error) { return nil, s.door.remove(in.ID) })
	post(mux, "/api/computers/join", func(ctx context.Context, in struct{ Code, For string }) (any, error) {
		return nil, s.bonds.join(ctx, in.Code, in.For)
	})
	post(mux, "/api/computers/remove", func(ctx context.Context, in struct{ ID string }) (any, error) {
		return nil, errors.Join(s.bonds.leave(ctx, in.ID), s.door.remove(in.ID))
	})
	post(mux, "/api/lent/pause", func(_ context.Context, in struct{ On bool }) (any, error) { return nil, s.lent.pause(in.On) })
	post(mux, "/api/lent/off", func(ctx context.Context, _ struct{}) (any, error) { return nil, s.lent.off(ctx, false) })
	post(mux, "/api/lent/clear", func(ctx context.Context, _ struct{}) (any, error) { return nil, s.lent.clear(ctx) })
	post(mux, "/api/choose", func(ctx context.Context, in struct{ Platform string }) (any, error) {
		if s.remote.controls() {
			return nil, errors.New("this window would show the files of this computer: type where the app is on the other one")
		}
		return chooseApp(ctx, in.Platform)
	})
	post(mux, "/api/here/virtual", func(context.Context, struct{}) (any, error) { return nil, switchOnVirtual() }) // Windows asks the person at this computer
	post(mux, "/api/quit", func(context.Context, struct{}) (any, error) {
		time.AfterFunc(300*time.Millisecond, s.quit) // after this answer is sent
		return nil, nil
	})
	return s.guard(mux)
}

// phones is everything a page needs to use the phones. Computers that the
// person let in get this too, so nothing that belongs to the person at this
// computer alone may be in here.
func (s *Server) phones(files fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServerFS(files))
	mux.HandleFunc("GET /api/state", s.serveState)
	mux.HandleFunc("GET /api/settings", func(w http.ResponseWriter, _ *http.Request) {
		v, err := s.settings()
		reply(w, v, err)
	})
	mux.HandleFunc("GET /api/screen/{phone}", s.screens.serve)
	mux.HandleFunc("GET /api/shot/{phone}", s.shot)
	mux.HandleFunc("GET /api/floor", s.live.floor)
	mux.HandleFunc("GET /api/scripts/{name}", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.readScript(r.PathValue("name"))
		reply(w, v, err)
	})
	mux.HandleFunc("DELETE /api/scripts/{name}", func(w http.ResponseWriter, r *http.Request) {
		defer s.news.happened()
		reply(w, nil, s.deleteScript(r.PathValue("name")))
	})
	mux.HandleFunc("GET /api/welcome", func(w http.ResponseWriter, r *http.Request) { reply(w, readiness(r.Context()), nil) })
	mux.HandleFunc("GET /api/get", func(w http.ResponseWriter, _ *http.Request) { reply(w, s.getter.state(), nil) })
	mux.HandleFunc("GET /api/get/{kind}", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.getter.offer(r.Context(), r.PathValue("kind"))
		reply(w, v, err)
	})
	post(mux, "/api/get", func(_ context.Context, in struct {
		Kind   string
		Accept []string
	}) (any, error) {
		return nil, s.getter.begin(in.Kind, in.Accept)
	})
	post(mux, "/api/get/stop", func(context.Context, struct{}) (any, error) { s.getter.cancel(); return nil, nil })
	mux.HandleFunc("GET /api/computers/{id}/get/{kind}", func(w http.ResponseWriter, r *http.Request) {
		var offer Offer
		err := s.helped(r.PathValue("id"), func(h *helper) error {
			return h.get(r.Context(), "/lend/get/"+url.PathEscape(r.PathValue("kind")), &offer)
		})
		reply(w, &offer, err)
	})
	post(mux, "/api/computers/get", func(ctx context.Context, in struct {
		ID, Kind string
		Accept   []string
		Stop     bool
	}) (any, error) {
		return nil, s.helped(in.ID, func(h *helper) error {
			defer h.pulse()
			if in.Stop {
				return h.post(ctx, "/lend/get/stop", struct{}{}, nil)
			}
			return h.post(ctx, "/lend/get", getAsk{in.Kind, in.Accept}, nil)
		})
	})
	post(mux, "/api/computers/pause", func(ctx context.Context, in struct {
		ID string
		On bool
	}) (any, error) {
		return nil, s.helped(in.ID, func(h *helper) error {
			defer h.pulse()
			return h.post(ctx, "/lend/pause", map[string]bool{"on": in.On}, nil)
		})
	})
	mux.HandleFunc("GET /api/log", func(w http.ResponseWriter, r *http.Request) {
		job, _ := strconv.Atoi(r.URL.Query().Get("job")) // 0 for everything
		reply(w, map[string]any{"lines": s.log.list(job)}, nil)
	})
	mux.HandleFunc("GET /api/app-file", func(w http.ResponseWriter, r *http.Request) {
		reply(w, nil, sendable(r.URL.Query().Get("platform"), r.URL.Query().Get("name")))
	})
	mux.HandleFunc("POST /api/app-file", s.serveSentApp)
	mux.HandleFunc("GET /api/built", func(w http.ResponseWriter, _ *http.Request) { reply(w, builtApps(), nil) })
	post(mux, "/api/settings", func(_ context.Context, in Settings) (any, error) { return nil, s.save(in) })
	mux.HandleFunc("GET /api/earlier", func(w http.ResponseWriter, _ *http.Request) {
		v, err := earlierSetups(s.file)
		reply(w, v, err)
	})
	post(mux, "/api/restore", func(_ context.Context, in struct{ ID string }) (any, error) { return nil, s.restore(in.ID) })
	mux.HandleFunc("GET /api/runs", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"runs": s.runs.list()}, nil)
	})
	mux.HandleFunc("GET /api/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.runs.get(r.PathValue("id"))
		reply(w, v, err)
	})
	mux.HandleFunc("DELETE /api/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		defer s.news.happened()
		reply(w, nil, s.runs.delete(r.PathValue("id")))
	})
	mux.HandleFunc("GET /api/runs/{id}/{file}", s.runs.serve)
	post(mux, "/api/resize", func(_ context.Context, in struct{ Counts map[string]int }) (any, error) {
		return nil, s.resize(in.Counts)
	})
	post(mux, "/api/scripts", func(_ context.Context, in scriptInput) (any, error) {
		defer s.news.happened()
		return nil, s.saveScript(in)
	})
	post(mux, "/api/do", func(_ context.Context, in request) (any, error) {
		j, err := s.start(in)
		if err != nil {
			return nil, err
		}
		return map[string]int{"job": j.ID}, nil
	})
	post(mux, "/api/by-itself", func(_ context.Context, in struct{ On bool }) (any, error) {
		defer s.news.happened()
		return nil, s.setAutostart(in.On)
	})
	post(mux, "/api/cancel", func(_ context.Context, in struct{ ID int }) (any, error) { s.cancel(in.ID); return nil, nil })
	post(mux, "/api/live", func(_ context.Context, in struct{ On bool }) (any, error) { s.screens.setLive(in.On); return nil, nil })
	post(mux, "/api/inspect", func(ctx context.Context, in struct{ Platform, Path string }) (any, error) {
		return inspectApp(ctx, in.Platform, in.Path)
	})
	post(mux, "/api/look", func(ctx context.Context, in struct{ Phone string }) (any, error) {
		texts, err := s.screenTexts(ctx, in.Phone)
		return map[string]any{"texts": texts}, err
	})
	post(mux, "/api/tap-again", func(_ context.Context, in struct{ Leader, Phone string }) (any, error) {
		return nil, s.live.tapAgain(in.Leader, in.Phone)
	})
	post(mux, "/api/catch-up", func(_ context.Context, in struct{ Leader, Phone string }) (any, error) {
		return nil, s.live.catchUp(in.Leader, in.Phone)
	})
	post(mux, "/api/record", func(_ context.Context, in struct{ Phone string }) (any, error) { return nil, s.live.record(in.Phone) })
	post(mux, "/api/recorded", func(_ context.Context, in struct{ Phone string }) (any, error) {
		steps, err := s.live.recorded(in.Phone)
		return map[string]any{"steps": steps}, err
	})
	post(mux, "/api/network", func(_ context.Context, in struct {
		Only  []string
		State string
	}) (any, error) {
		return nil, s.setNetwork(in.Only, in.State)
	})
	post(mux, "/api/times", func(_ context.Context, in Schedule) (any, error) {
		defer s.news.happened()
		return nil, s.saveTime(in)
	})
	mux.HandleFunc("DELETE /api/times/{id}", func(w http.ResponseWriter, r *http.Request) {
		defer s.news.happened()
		reply(w, nil, s.times.delete(r.PathValue("id")))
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
	mux.HandleFunc("GET /api/film/{phone}", s.live.film)
	mux.Handle("/live/", http.StripPrefix("/live", http.HandlerFunc(s.live.serve)))
	mux.Handle("/mcp", s.mcp())
	return mux
}

const (
	sessionTTL  = 12 * time.Hour
	maxSessions = 128
)

func (s *Server) newSession() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(raw[:])
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions == nil {
		s.sessions = map[string]time.Time{}
	}
	for k, exp := range s.sessions {
		if !now.Before(exp) {
			delete(s.sessions, k)
		}
	}
	for len(s.sessions) >= maxSessions {
		var oldestKey string
		var oldestExp time.Time
		for k, exp := range s.sessions {
			if oldestKey == "" || exp.Before(oldestExp) {
				oldestKey, oldestExp = k, exp
			}
		}
		if oldestKey == "" {
			break
		}
		delete(s.sessions, oldestKey)
	}
	s.sessions[tok] = now.Add(sessionTTL)
	return tok, nil
}

func (s *Server) validSession(tok string) bool {
	if tok == "" {
		return false
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.sessions[tok]
	if !ok {
		return false
	}
	if !now.Before(exp) {
		delete(s.sessions, tok)
		return false
	}
	return true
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
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
			if !(site == "none" && (r.Method == http.MethodGet || r.Method == http.MethodHead)) {
				http.Error(w, "phonecrew doesn't take requests from other websites", http.StatusForbidden)
				return
			}
		}
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data: blob:; media-src blob:; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; connect-src 'self'; frame-src 'self'; frame-ancestors 'self'")
		if r.URL.Path == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead) && s.isKey(r.URL.Query().Get("key")) {
			tok, err := s.newSession()
			if err != nil {
				http.Error(w, "could not start a session", http.StatusInternalServerError)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "phonecrew", Value: tok, Path: "/", HttpOnly: true,
				SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL / time.Second)})
			http.Redirect(w, r, "/", http.StatusSeeOther) // drop the key from the address bar
			return
		}
		cookie, _ := r.Cookie("phonecrew")
		bearer, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if (cookie == nil || !s.validSession(cookie.Value)) && !s.isKey(bearer) {
			http.Error(w, "Open Phonecrew again. It opens this page with the right key.", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) isKey(k string) bool {
	return subtle.ConstantTimeCompare([]byte(k), []byte(s.key)) == 1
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
	State    State  `json:"state"`   // empty until it is known
	Note     string `json:"note"`    // the last thing that happened
	Picture  int    `json:"picture"` // goes up with every new picture of its screen, 0 without any
	Network  string `json:"network"` // normal, slow or offline: its way to the backend
	Place    string `json:"place"`   // where it believes to be, empty when nobody said
	Recorded bool   `json:"recorded"`
	Computer string `json:"computer"` // the name of the one that it lives on, empty for this one or none yet
}

type jobState struct {
	ID     int       `json:"id"`
	Name   string    `json:"name"`
	News   string    `json:"news"`
	Phones []string  `json:"phones"`
	Began  time.Time `json:"began"`
	Run    string    `json:"run,omitempty"` // its result
}

// pastJob is a piece of work that has ended.
type pastJob struct {
	jobState
	Ended  time.Time `json:"ended"`
	Result string    `json:"result"` // done, stopped or failed
}

type stateReply struct {
	Version   int64           `json:"version"` // give it back to wait for the next change
	Ready     bool            `json:"ready"`   // there is a setup
	App       bool            `json:"app"`     // it has an app to test
	Problem   string          `json:"problem"`
	Phones    []phoneState    `json:"phones"`
	Scripts   []string        `json:"scripts"`
	Routines  []string        `json:"routines"`
	Checks    []Check         `json:"checks"` // ready-made ones
	Times     []Schedule      `json:"times"`
	ByItself  bool            `json:"by_itself"` // it opens when the person signs in to the computer
	Latest    *RunLine        `json:"latest"`    // the newest result
	Jobs      []jobState      `json:"jobs"`      // going on now
	Past      []pastJob       `json:"past"`      // newest first
	Crews     []CrewState     `json:"crews"`
	Free      int             `json:"free"`
	Removed   int             `json:"removed"` // phones that exist but are no longer in the setup
	Speed     []SpeedRow      `json:"speed"`
	Result    SpeedResult     `json:"speed_result"`
	Getting   getting         `json:"getting"`           // what is being fetched for this computer
	Computers []computerState `json:"computers"`         // this one first
	Door      *doorState      `json:"door,omitempty"`    // only for the page on this computer
	Lent      *lentState      `json:"lent,omitempty"`    // what this computer does for another one, only for its own page
	Joining   []bondState     `json:"joining,omitempty"` // computers that this one asked, only for its own page
}

// connectInfo is what the page shows for connecting AI apps.
type connectInfo struct {
	Program string `json:"program"`
	File    string `json:"file"`
}

// maxWait is how long a page waits for a change before it asks again.
const maxWait = 25 * time.Second

// serveState answers at once, or, when the page names the version it has, as
// soon as there is something new. Changes that come in a rush go out together.
func (s *Server) serveState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.watched = time.Now()
	old := time.Since(s.fresh) > refreshEvery
	s.mu.Unlock()
	if old {
		s.lookSoon()
	}
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if version, next := s.news.now(); version == since {
		select {
		case <-next:
			pause(r.Context(), 250*time.Millisecond)
		case <-time.After(maxWait):
		case <-r.Context().Done():
			return
		case <-s.base.Done():
		}
	}
	out := s.state()
	if !fromAfar(r.Context()) {
		out.Door, out.Lent, out.Joining = s.door.state(), s.lent.state(), s.bonds.state()
	}
	reply(w, out, nil)
}

func (s *Server) state() stateReply {
	version, _ := s.news.now() // before reading, so no change is missed
	scripts, err := s.scripts.List()
	notes, pictures, crews := s.log.last(), s.screens.counts(), s.live.state()
	taped, places, computers := s.live.tapes(), map[string]Place{}, s.computers()
	if c := s.config(); c != nil {
		places = loadLocations(c.dir)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := stateReply{Computers: computers, Getting: s.getter.state(), Checks: checks, Times: s.times.all(), ByItself: autostart(), Latest: s.runs.newest(), Version: version, Ready: s.c != nil, Problem: cmp.Or(s.problem, s.trouble), Phones: []phoneState{}, Scripts: scripts,
		Routines: []string{}, Jobs: []jobState{}, Past: append([]pastJob{}, s.past...), Crews: crews, Free: s.free, Removed: s.removed, Speed: slices.Clone(s.speed),
		Result: SpeedResult{speedHeadline(s.speed), s.speedNote}}
	if err != nil && out.Problem == "" {
		out.Problem = err.Error()
	}
	for _, j := range s.jobs {
		out.Jobs = append(out.Jobs, s.describeJob(j))
	}
	if s.c == nil {
		return out
	}
	out.Routines = append(out.Routines, sortedKeys(s.c.Scenarios)...)
	for _, p := range s.c.phones {
		out.App = out.App || !p.App.none() || p.Engine == "web"
		place := ""
		if at, ok := places[p.Name]; ok {
			place = at.String()
		}
		home := ""
		if at := s.fleet.home(p); at != here {
			home = s.others.nameOf(at)
		}
		out.Phones = append(out.Phones, phoneState{Computer: home, Name: p.Name, Group: p.Group, Role: p.Role, Platform: p.Platform,
			Google: p.Engine == "emulator", Login: p.Account.Username, IP: p.IP.String(), Address: p.BackendURL(),
			State: s.states[p.Name], Note: notes[p.Name], Picture: pictures[p.Name],
			Network: s.network.of(p.Name), Place: place, Recorded: taped[p.Name]})
	}
	return out
}

// shot answers with a picture of a phone in full size.
func (s *Server) shot(w http.ResponseWriter, r *http.Request) {
	picture, err := s.fullPicture(r.Context(), r.PathValue("phone"))
	if err != nil {
		reply(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(picture)
}

func (s *Server) fullPicture(ctx context.Context, phone string) ([]byte, error) {
	f, on := s.phonesIn(On, Asleep)
	i := slices.IndexFunc(on, func(p *Phone) bool { return p.Name == phone })
	if i < 0 {
		return nil, errNotRunning
	}
	dir, err := os.MkdirTemp("", "phonecrew")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "shot.png")
	if err := f.with(ctx, on[i], func(d Device) error { return d.Screenshot(ctx, on[i], file) }); err != nil {
		return nil, err
	}
	return os.ReadFile(file)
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

var errChanging = errors.New("the setup is being changed, try again in a moment")

func (s *Server) save(in Settings) error {
	return s.change(func() (*Config, error) { return s.saved(in) })
}

// saved writes new settings, and gives the setup that they make.
func (s *Server) saved(in Settings) (*Config, error) {
	c, err := saveSettings(s.file, in)
	if err == nil {
		s.keepRenamed(in, c)
	}
	return c, err
}

// restore goes back to an earlier setup.
func (s *Server) restore(id string) error {
	return s.change(func() (*Config, error) { return restoreSetup(s.file, id) })
}

// change puts another setup in place, unless phones are busy.
func (s *Server) change(with func() (*Config, error)) error {
	s.mu.Lock()
	err := errChanging
	if !s.changing {
		err = nil
	}
	for _, j := range s.jobs {
		err = fmt.Errorf("%q is still going on: %w", j.Name, errBusy)
	}
	s.changing = s.changing || err == nil
	s.mu.Unlock()
	if err != nil {
		return err
	}
	c, err := with()
	if err != nil {
		s.mu.Lock()
		s.changing = false
		s.mu.Unlock()
		return err
	}
	s.use(c, nil)
	s.offRemoved()
	return nil
}

// resize changes how many phones some groups have. Changes that come at the same
// moment wait for each other, and each begins with what the one before it saved.
func (s *Server) resize(counts map[string]int) error {
	s.resizing.Lock()
	defer s.resizing.Unlock()
	return s.change(func() (*Config, error) {
		in, err := s.settings()
		if err != nil {
			return nil, err
		}
		for group, count := range counts {
			i := slices.IndexFunc(in.Groups, func(g GroupSetting) bool { return g.Name == group })
			if i < 0 {
				return nil, fmt.Errorf("there is no group called %s", group)
			}
			in.Groups[i].Count = count
		}
		return s.saved(in)
	})
}

// offRemoved begins to switch off phones that a new setup left out. Trouble
// reading them shows on the page anyway, with the states of the phones.
func (s *Server) offRemoved() {
	s.mu.Lock()
	f := s.fleet
	s.mu.Unlock()
	if f == nil {
		return
	}
	phones, _ := f.leftovers(s.base)
	if !slices.ContainsFunc(phones, func(p *Phone) bool {
		state, err := f.device(p).State(s.base, p)
		return err != nil || state != Off
	}) {
		return
	}
	j := &job{Name: "Switching off phones that are no longer in the setup", phones: phones,
		work: func(ctx context.Context, f *Fleet) error { return s.stopRemoved(ctx, f, false) }}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fleet != f || s.changing {
		return
	}
	for _, other := range s.jobs {
		if other.clash(j) != nil {
			return
		}
	}
	s.begin(j)
}

// keepRenamed lets phones live on when their group gets another name. The old
// setup is still in use when it is called.
func (s *Server) keepRenamed(in Settings, c *Config) {
	s.mu.Lock()
	f := s.fleet
	s.mu.Unlock()
	if f == nil {
		return
	}
	names := map[string]string{}
	for _, g := range in.Groups {
		names[g.Was] = g.Name
	}
	var gone []*Phone
	for _, p := range f.c.phones {
		if c.phone(p.Name) == nil {
			gone = append(gone, p)
		}
	}
	s.live.forget(gone)
	for _, p := range gone {
		if to := c.phone(fmt.Sprintf("%s-%d", names[p.Group], p.Index)); to != nil {
			if err := f.Rename(s.base, p, to); err != nil {
				s.log.add(fmt.Sprintf("%s could not become %s, so a new phone takes its place: %v", p.Name, to.Name, err))
			}
		}
	}
}

// refreshEvery is how often the states of the phones are read while a page is
// open. Everything Phonecrew does itself shows at once.
const refreshEvery = 10 * time.Second

func (s *Server) lookSoon() {
	select {
	case s.look <- struct{}{}:
	default: // already asked for
	}
}

// watch keeps the states of the phones fresh while a page is open, and lets
// phones sleep that nobody uses.
func (s *Server) watch() {
	var trouble string
	for {
		s.mu.Lock()
		open := time.Since(s.watched) < 2*maxWait
		s.mu.Unlock()
		if open {
			s.refresh()
		}
		if err := s.letSleep(); err != nil && err.Error() != trouble && s.base.Err() == nil {
			trouble = err.Error() // say it once, not every time
			s.log.add("A waiting phone could not be put to sleep: " + trouble)
		}
		select {
		case <-s.base.Done():
			return
		case <-s.look:
		case <-time.After(refreshEvery):
		}
	}
}

func (s *Server) letSleep() error {
	f, _ := s.phonesIn()
	if f == nil || *f.c.Android.SleepAfterMinutes == 0 {
		return nil
	}
	any, err := f.Sleep(s.base, f.c.phones, time.Duration(*f.c.Android.SleepAfterMinutes)*time.Minute)
	if any {
		s.refresh()
	}
	return err
}

func (s *Server) stateOf(phone string) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.states[phone]
}

// phonesIn returns the phones in one of these states, and their fleet.
func (s *Server) phonesIn(states ...State) (*Fleet, []*Phone) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Phone
	if s.c != nil {
		for _, p := range s.c.phones {
			if slices.Contains(states, s.states[p.Name]) {
				out = append(out, p)
			}
		}
	}
	return s.fleet, out
}

// refresh reads the states of the phones. A phone keeps the state it had when
// its tool gives no answer.
func (s *Server) refresh() {
	s.refreshing.Lock()
	defer s.refreshing.Unlock()
	s.mu.Lock()
	f := s.fleet
	s.mu.Unlock()
	var removed []*Phone
	states, trouble := map[string]State{}, error(nil)
	if f != nil {
		ctx, cancel := context.WithTimeout(s.base, 30*time.Second)
		defer cancel()
		if states, trouble = f.States(ctx); trouble == nil {
			removed, trouble = f.leftovers(ctx)
		}
	}
	m, _ := readMemory(s.base)
	if lost := s.closedAlone(f, states); len(lost) > 0 {
		s.live.forget(lost) // before they count as off, since only then the library knows them
		for _, p := range lost {
			s.log.add(p.Name + " closed by itself. Press Start to have it back")
		}
	}
	s.mu.Lock()
	if s.fleet != f || s.base.Err() != nil {
		s.mu.Unlock()
		return
	}
	for phone, state := range s.states {
		if _, known := states[phone]; !known {
			states[phone] = state
		}
	}
	problem := ""
	if trouble != nil {
		problem = trouble.Error()
	}
	changed := !maps.Equal(states, s.states) || problem != s.trouble || m.FreePercent != s.free || len(removed) != s.removed
	s.states, s.trouble, s.free, s.removed, s.fresh = states, problem, m.FreePercent, len(removed), time.Now()
	s.mu.Unlock()
	if changed {
		s.news.happened()
	}
}

// closedAlone finds the phones that were on and are off now, though nobody is
// switching them off. A phone whose computer is away may still be on.
func (s *Server) closedAlone(f *Fleet, states map[string]State) (lost []*Phone) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f == nil || s.fleet != f || s.base.Err() != nil {
		return nil
	}
	for _, p := range f.c.phones {
		now, known := states[p.Name]
		was := s.states[p.Name]
		if known && now == Off && (was == On || was == Asleep || was == Away) &&
			!slices.ContainsFunc(s.jobs, func(j *job) bool { return slices.Contains(j.phones, p) }) {
			lost = append(lost, p)
		}
	}
	return lost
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
