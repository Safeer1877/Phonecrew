package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/mingo023/zoes-device/device"
)

// A computer can run phones for another one, the main computer. The main one
// has the setup, the scripts, the results and the page. This one has the phones:
// it starts them, hands their screens over and plays scripts on them. It keeps
// them in a folder of their own, apart from any phones of its own.

// lendVersion goes up when two Phonecrews could no longer run phones for each
// other.
const lendVersion = 1

// farPhone is what the computer that runs a phone has to know about it. That
// leaves out who is signed in on it.
type farPhone struct {
	Name     string `json:"name"`
	Group    string `json:"group"`
	Role     string `json:"role"`
	Platform string `json:"platform"`
	Engine   string `json:"engine"`
	Push     bool   `json:"push"`
	Complete bool   `json:"complete"`
	Index    int    `json:"index"`
	Slot     int    `json:"slot"`
	AppID    string `json:"app_id"`
	Web      string `json:"web"`
	Port     int    `json:"port"`
	Proxy    string `json:"proxy"`
}

func onTheWire(p *Phone) farPhone {
	out := farPhone{p.Name, p.Group, p.Role, p.Platform, p.Engine, p.Push, p.Complete, p.Index, p.Slot, p.App.ID, p.App.Web, p.Port, ""}
	if p.Proxy != nil {
		out.Proxy = p.Proxy.String()
	}
	return out
}

// phone checks it. What comes from another computer ends up in file names and
// commands here.
func (d farPhone) phone() (*Phone, error) {
	p := &Phone{Name: d.Name, Group: d.Group, Role: d.Role, Platform: d.Platform, Engine: d.Engine, Push: d.Push, Complete: d.Complete, Index: d.Index, Slot: d.Slot,
		App: Build{ID: d.AppID, Web: d.Web}, Port: d.Port}
	kinds := map[string]string{"ios": "ios", "emulator": "android", "web": "web"}
	switch {
	case !phoneRE.MatchString(d.Name), kinds[d.Engine] == "", kinds[d.Engine] != d.Platform && d.Platform != "", d.Slot < 0, d.Port != 0 && (d.Port < 1024 || d.Port > 65535):
		return nil, fmt.Errorf("%q can't run here", d.Name)
	case d.AppID != "" && d.Engine != "web" && !appRE.MatchString(d.AppID):
		return nil, fmt.Errorf("%q is no app", d.AppID)
	}
	if d.Proxy != "" {
		var err error
		if p.Proxy, err = url.Parse(d.Proxy); err != nil || p.Proxy.Host == "" {
			return nil, errors.New("the proxy is not a full address")
		}
	}
	return p, nil
}

// lendSetup is the part of the main computer's setup that phones here need.
type lendSetup struct {
	Backend        string        `json:"backend"`
	IOS            IOSConfig     `json:"ios"`
	Android        AndroidConfig `json:"android"`
	MinFreePercent int           `json:"min_free_percent"`
}

func lendable(c *Config) lendSetup {
	a := c.Android
	a.Engine, a.ExtraArgs, a.AVD, a.Show = "emulator", nil, "", false // these are about the computer that they were written for
	return lendSetup{c.Backend, c.IOS, a, *c.Limits.MinFreePercent}
}

// pulseAsk comes from the main computer every few seconds.
type pulseAsk struct {
	Link   int        `json:"link"`
	Setup  *lendSetup `json:"setup"` // nil while the main computer has none
	Phones []farPhone `json:"phones"`
	Ports  []int      `json:"ports"` // of websites that run on the main computer
	Since  int        `json:"since"` // the last line of news that it has
}

type pulse struct {
	Link int `json:"link"`
	gauge
	Paused  bool     `json:"paused"`
	Getting getting  `json:"getting"`
	Ready   *Welcome `json:"ready"` // nil until it is known
	News    []string `json:"news"`
	Last    int      `json:"last"`
}

// gauge is how a computer is doing.
type gauge struct {
	Name     string `json:"name"`
	System   string `json:"system"`
	Version  string `json:"version"`
	Cores    int    `json:"cores"`
	MemoryMB int    `json:"memory_mb"`
	Free     int    `json:"free"` // percent of the memory
	CPU      int    `json:"cpu"`  // percent
	DiskMB   int    `json:"disk_mb"`
	Own      int    `json:"own"` // phones that it runs for itself
}

// callAsk is something to do with one phone.
type callAsk struct {
	Do     string     `json:"do"`
	Setup  *lendSetup `json:"setup"`
	Phone  farPhone   `json:"phone"`
	To     *farPhone  `json:"to,omitempty"`
	Link   string     `json:"link,omitempty"`
	Erase  bool       `json:"erase,omitempty"`
	Anyway bool       `json:"anyway,omitempty"`
	At     *Place     `json:"at,omitempty"`
	App    string     `json:"app,omitempty"` // see sentApp
}

// looked is which phones there are, and which of them are on.
type looked struct {
	States map[string]State    `json:"states"`
	Names  map[string][]string `json:"names"` // by engine
}

// workshop runs phones for the main computer.
type workshop struct {
	s    *Server
	dir  string // where the phones are, apart from this computer's own
	mux  *http.ServeMux
	gage *gauger

	mu         sync.Mutex
	main       string // the fingerprint of the main computer, "" without one
	name       string
	hostCtx    context.Context
	hostCancel context.CancelFunc
	saved      lentFile
	setup      string // of f, as it came
	f          *Fleet
	phones     map[string]lentPhone // by name, those that the main computer has here
	gates      map[int]*gate        // by the port that phones call
	on         int                  // phones that are on
	calls      chan net.Conn        // ways to the main computer that wait for a phone's call
	callsGen   uint64
	active     map[io.Closer]struct{} // hijacked connections tied to the current host
	seen       time.Time
	news       []string
	last       int                       // number of the last line in news
	lives      map[string]device.Session // phones whose screens the main computer has open
	screens    []device.Backend          // what opens them
	lastID     int
	keeping    sync.Mutex // while app files come in
}

type trackedConn struct {
	net.Conn
	once    sync.Once
	onClose func()
}

func (c *trackedConn) Close() error {
	c.once.Do(c.onClose)
	return c.Conn.Close()
}

type lentPhone struct {
	*Phone
	said time.Time // when the main computer last spoke of it
}

type lentFile struct {
	Main   string `json:"main"` // whose phones are here
	Name   string `json:"name"`
	Paused bool   `json:"paused"`
}

func newWorkshop(s *Server, dir string) (*workshop, error) {
	hostCtx, hostCancel := context.WithCancel(s.base)
	w := &workshop{s: s, dir: filepath.Join(dir, "lent"), hostCtx: hostCtx, hostCancel: hostCancel, phones: map[string]lentPhone{}, gates: map[int]*gate{}, calls: make(chan net.Conn, 32), active: map[io.Closer]struct{}{}, lives: map[string]device.Session{}}
	w.gage = newGauger(s)
	w.screens = libraries(filepath.Join(dir, "run"))
	mux := http.NewServeMux()
	post(mux, "/lend/pulse", func(_ context.Context, in pulseAsk) (any, error) { return w.pulse(in) })
	post(mux, "/lend/look", w.look)
	mux.HandleFunc("POST /lend/call", w.call)
	mux.HandleFunc("POST /lend/use", w.use)
	mux.HandleFunc("POST /lend/play", w.play)
	mux.HandleFunc("GET /lend/live", w.live)
	mux.HandleFunc("GET /lend/film", w.film)
	mux.HandleFunc("GET /lend/devtools/{phone}", w.devTools)
	mux.HandleFunc("GET /lend/app/{id}", w.hasApp)
	mux.HandleFunc("PUT /lend/app/{id}", w.keepApp)
	post(mux, "/lend/erase-masters", func(ctx context.Context, in struct{ Setup *lendSetup }) (any, error) {
		f, err := w.fleet(in.Setup)
		if err != nil {
			return nil, err
		}
		return nil, f.EraseMasters(ctx)
	})
	mux.HandleFunc("GET /lend/get/{kind}", func(rw http.ResponseWriter, r *http.Request) {
		v, err := s.getter.offer(r.Context(), r.PathValue("kind"))
		reply(rw, v, err)
	})
	post(mux, "/lend/get", func(_ context.Context, in getAsk) (any, error) { return nil, s.getter.begin(in.Kind, in.Accept) })
	post(mux, "/lend/get/stop", func(context.Context, struct{}) (any, error) { s.getter.cancel(); return nil, nil })
	post(mux, "/lend/pause", func(_ context.Context, in struct{ On bool }) (any, error) { return nil, w.pause(in.On) })
	mux.HandleFunc("POST /lend/calls", func(rw http.ResponseWriter, _ *http.Request) {
		w.mu.Lock()
		gen := w.callsGen
		w.mu.Unlock()
		if conn, err := handOver(rw); err == nil {
			tc := w.trackConn(conn)
			w.mu.Lock()
			if w.callsGen != gen {
				w.mu.Unlock()
				tc.Close()
				return
			}
			select {
			case w.calls <- tc:
			default:
				w.mu.Unlock()
				tc.Close()
				return
			}
			w.mu.Unlock()
		}
	})
	w.mux = mux
	return w, readJSON(filepath.Join(w.dir, "lent.json"), &w.saved)
}

type getAsk struct {
	Kind   string
	Accept []string
}

func (w *workshop) ServeHTTP(rw http.ResponseWriter, r *http.Request) { w.mux.ServeHTTP(rw, r) }

// takeCalls empties w.calls without closing connections so callers holding w.mu
// can close tracked connections after unlocking.
func (w *workshop) takeCalls() (out []net.Conn) {
	for {
		select {
		case conn := <-w.calls:
			out = append(out, conn)
		default:
			return out
		}
	}
}

// drainCalls closes every pooled tunnel connection waiting in w.calls.
func (w *workshop) drainCalls() {
	for _, conn := range w.takeCalls() {
		conn.Close()
	}
}

func (w *workshop) trackConn(conn net.Conn) net.Conn {
	var tc *trackedConn
	tc = &trackedConn{Conn: conn, onClose: func() {
		w.mu.Lock()
		delete(w.active, tc)
		w.mu.Unlock()
	}}
	w.mu.Lock()
	w.active[tc] = struct{}{}
	w.mu.Unlock()
	return tc
}

func (w *workshop) takeActiveLocked() []io.Closer {
	if len(w.active) == 0 {
		return nil
	}
	closers := slices.Collect(maps.Keys(w.active))
	clear(w.active)
	return closers
}

// host is the main computer, or "".
func (w *workshop) host() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.main
}

// serveCtx returns a context cancelled when the current main computer disconnects or changes.
func (w *workshop) serveCtx() context.Context {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.hostCtx == nil {
		return w.s.base
	}
	return w.hostCtx
}

// serve tells for whom this computer runs phones now. Those of an earlier main
// computer are switched off.
func (w *workshop) serve(id, name string) {
	w.mu.Lock()
	was := w.main
	if w.main, w.name = id, name; was == id {
		w.mu.Unlock()
		return
	}
	if w.hostCancel != nil {
		w.hostCancel()
	}
	w.hostCtx, w.hostCancel = context.WithCancel(w.s.base)
	w.callsGen++
	closers := w.takeActiveLocked()
	queued := w.takeCalls()
	other := id != "" && w.saved.Main != "" && w.saved.Main != id
	if id != "" {
		w.saved.Main, w.saved.Name = id, name
		if err := w.keep(); err != nil {
			w.s.log.add(err.Error())
		}
	}
	w.mu.Unlock()
	for _, c := range closers {
		c.Close()
	}
	for _, c := range queued {
		c.Close()
	}
	if was != "" || other {
		if err := w.off(w.s.base, false); err != nil && w.s.base.Err() == nil {
			w.s.log.add("Phones of another computer could not be switched off: " + err.Error())
		}
	}
	var extra []net.Conn
	var extraClosers []io.Closer
	w.mu.Lock()
	if w.main == "" {
		extraClosers = w.takeActiveLocked()
		extra = w.takeCalls()
	}
	for _, g := range w.gates {
		g.close()
	}
	w.f, w.setup, w.phones, w.gates = nil, "", map[string]lentPhone{}, map[int]*gate{}
	w.mu.Unlock()
	for _, c := range extraClosers {
		c.Close()
	}
	for _, c := range extra {
		c.Close()
	}
}

// keep writes down what has to survive a restart. Call it with the lock held.
func (w *workshop) keep() error {
	if err := os.MkdirAll(w.dir, 0o700); err != nil {
		return err
	}
	return writeJSON(filepath.Join(w.dir, "lent.json"), w.saved)
}

func (w *workshop) pause(on bool) error {
	defer w.s.news.happened()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.saved.Paused = on
	return w.keep()
}

// watch lets phones sleep that nobody uses, and keeps this computer awake while
// phones are on.
func (w *workshop) watch(ctx context.Context) {
	var sleep func()
	for pause(ctx, refreshEvery) == nil {
		w.mu.Lock()
		f, phones := w.f, w.list()
		if w.main != "" && time.Since(w.seen) < awayAfter {
			w.s.mu.Lock()
			w.s.watched = time.Now() // so the number of its own phones is known
			w.s.mu.Unlock()
		}
		w.mu.Unlock()
		if f == nil {
			continue
		}
		if awake := w.count(ctx); awake > 0 && sleep == nil {
			sleep = stayAwake(ctx)
		} else if awake == 0 && sleep != nil {
			sleep()
			sleep = nil
		}
		if minutes := *f.c.Android.SleepAfterMinutes; minutes > 0 {
			f.Sleep(ctx, phones, time.Duration(minutes)*time.Minute) // a phone that stays awake only costs a bit more
		}
	}
}

// list is the phones here. Call it with the lock held.
func (w *workshop) list() []*Phone {
	var out []*Phone
	for _, name := range sortedKeys(w.phones) {
		out = append(out, w.phones[name].Phone)
	}
	return out
}

// off switches off every phone that is here for another computer, and with erase
// deletes them.
func (w *workshop) off(ctx context.Context, erase bool) error {
	w.mu.Lock()
	f := w.f
	w.mu.Unlock()
	if f == nil {
		c, err := w.config(&lendSetup{})
		if err != nil {
			return err
		}
		f = NewFleet(c, func(*Phone, string) {})
	}
	phones, err := w.strays(ctx, f)
	if err != nil {
		return err
	}
	for _, p := range phones {
		if p.Engine == "web" {
			closeTab(f.devices["web"].(*webDevice).key(p))
		}
	}
	defer w.count(ctx)
	return f.Down(ctx, phones, erase)
}

// strays are all phones that exist here for the main computers of now and before.
func (w *workshop) strays(ctx context.Context, f *Fleet) ([]*Phone, error) {
	var out []*Phone
	at := here
	for _, engine := range engines {
		if engine == "redroid" {
			continue
		}
		names, err := f.names(ctx, engine)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			platform := map[string]string{"ios": "ios", "emulator": "android", "web": "web"}[engine]
			out = append(out, &Phone{Name: name, Platform: platform, Engine: engine, kept: &at})
		}
	}
	return out, nil
}

/* ---------- The phones here ---------- */

// config is a setup without phones: those come with every call.
func (w *workshop) config(in *lendSetup) (*Config, error) {
	c := &Config{Fleet: "lent", Backend: in.Backend, IOS: in.IOS, Android: in.Android, dir: w.dir}
	c.setDefaults()
	c.Limits.MinFreePercent = &in.MinFreePercent
	c.Android.ExtraArgs, c.Android.Engine = nil, "emulator"
	if in.Backend != "" {
		u, err := url.Parse(in.Backend)
		if err != nil {
			return nil, err
		}
		c.backend = u
	}
	if a := c.Android; a.MemoryMB < 256 || a.MemoryMB > 64<<10 || a.Cores < 1 || a.Cores > 64 || a.FirstPort < 5554 || a.FirstPort > lastPort || *a.SleepAfterMinutes < 0 {
		return nil, errors.New("the Android settings can't be used here")
	}
	return c, nil
}

// fleet drives the phones by the main computer's setup.
func (w *workshop) fleet(in *lendSetup) (*Fleet, error) {
	if in == nil {
		return nil, errNoSetup
	}
	setup, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f != nil && w.setup == string(setup) {
		return w.f, nil
	}
	c, err := w.config(in)
	if err != nil {
		return nil, err
	}
	w.f, w.setup = NewFleet(c, func(_ *Phone, text string) { w.tell(text) }), string(setup)
	return w.f, nil
}

// tell keeps news for the main computer.
func (w *workshop) tell(text string) {
	w.s.log.add(text)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.last++
	w.news = append(w.news, text)
	if len(w.news) > 200 {
		w.news = slices.Clone(w.news[100:])
	}
}

// known takes in what the main computer says about a phone.
func (w *workshop) known(d farPhone) (*Phone, error) {
	p, err := d.phone()
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.phones[p.Name] = lentPhone{p, time.Now()}
	w.lead(p)
	return p, nil
}

// lead opens the ways that a phone calls the main computer by. Call it with the
// lock held.
func (w *workshop) lead(p *Phone) error {
	p.doors = map[int]int{}
	if p.Port == 0 {
		return nil
	}
	g, err := w.gate(p.Port, p.Engine != "ios" || oneMachine.Load())
	if err != nil {
		return fmt.Errorf("%s can't reach your backend, because port %d of %s can't be used: %w", p.Name, p.Port, computerName(), err)
	}
	if g.at != p.Port {
		p.doors[p.Port] = g.at
	}
	return nil
}

// forgetAfter is how long something counts that the main computer speaks of no
// longer.
const forgetAfter = 15 * time.Second

func (w *workshop) pulse(in pulseAsk) (*pulse, error) {
	if in.Link == lendVersion && in.Setup != nil {
		if _, err := w.fleet(in.Setup); err != nil {
			return nil, err
		}
		phones := map[string]lentPhone{}
		w.mu.Lock()
		for _, d := range in.Phones {
			p, err := d.phone()
			if err != nil {
				w.mu.Unlock()
				return nil, err
			}
			phones[p.Name] = lentPhone{p, time.Now()}
			w.lead(p) // what is wrong with it shows when the phone starts
		}
		for _, port := range in.Ports {
			if port > 0 && port < 65536 {
				w.gate(port, false)
			}
		}
		for port, g := range w.gates {
			if time.Since(g.said) > forgetAfter {
				g.close()
				delete(w.gates, port)
			}
		}
		for name, p := range w.phones { // maybe it started while this pulse was on its way
			if _, listed := phones[name]; !listed && time.Since(p.said) < forgetAfter {
				phones[name] = p
			}
		}
		w.phones = phones
		w.mu.Unlock()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.seen = time.Now()
	out := &pulse{Link: lendVersion, gauge: w.gage.now(), Paused: w.saved.Paused, Getting: w.s.getter.state(), Ready: w.gage.ready(), Last: w.last, News: []string{}}
	if missed := w.last - in.Since; in.Since > 0 && missed > 0 {
		out.News = append(out.News, w.news[len(w.news)-min(missed, len(w.news)):]...)
	}
	return out, nil
}

func (w *workshop) look(ctx context.Context, in struct{ Setup *lendSetup }) (any, error) {
	f, err := w.fleet(in.Setup)
	if err != nil {
		return nil, err
	}
	out := looked{States: map[string]State{}, Names: map[string][]string{}}
	for _, engine := range engines {
		if engine == "redroid" {
			continue
		}
		if out.Names[engine], err = f.names(ctx, engine); err != nil {
			return nil, err
		}
	}
	w.mu.Lock()
	phones := w.list()
	w.mu.Unlock()
	for _, p := range phones {
		state, err := f.device(p).State(ctx, p)
		if err != nil {
			return nil, err
		}
		out.States[p.Name] = state
	}
	return out, nil
}

// failure is how an error travels, so that the main computer knows it again.
type failure struct {
	Error string `json:"error"`
	Kind  string `json:"kind,omitempty"`
}

// kindsOfFailure are the errors that something is done about.
var kindsOfFailure = map[string]error{"off": errNotRunning, "closed": errClosed, "unsupported": device.ErrUnsupported, "memory": errLowMemory, "stopped": errStopped, "late": errLate}

func fail(rw http.ResponseWriter, err error) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(http.StatusUnprocessableEntity)
	json.NewEncoder(rw).Encode(failureOf(err))
}

func failureOf(err error) failure {
	if err == nil {
		return failure{}
	}
	out := failure{Error: err.Error()}
	for kind, known := range kindsOfFailure {
		if errors.Is(err, known) {
			out.Kind = kind
		}
	}
	return out
}

// err is the error again.
func (f failure) err() error {
	known := kindsOfFailure[f.Kind]
	switch {
	case f.Error == "" && f.Kind == "":
		return nil
	case known == nil:
		return errors.New(f.Error)
	case known.Error() == f.Error:
		return known
	}
	return &farError{f.Error, known}
}

// farError is an error with the words of another computer.
type farError struct {
	text string
	is   error
}

func (e *farError) Error() string { return e.text }
func (e *farError) Unwrap() error { return e.is }

func (w *workshop) call(rw http.ResponseWriter, r *http.Request) {
	var in callAsk
	if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<20)).Decode(&in); err != nil {
		http.Error(rw, "unreadable request", http.StatusBadRequest)
		return
	}
	data, err := w.do(r.Context(), in)
	if err != nil {
		fail(rw, err)
		return
	}
	if raw, is := data.([]byte); is {
		rw.Header().Set("Content-Type", "application/octet-stream")
		rw.Header().Set("Content-Length", strconv.Itoa(len(raw)))
		rw.Write(raw)
		return
	}
	reply(rw, data, nil)
}

func (w *workshop) do(ctx context.Context, in callAsk) (any, error) {
	f, err := w.fleet(in.Setup)
	if err != nil {
		return nil, err
	}
	p, err := w.known(in.Phone)
	if err != nil {
		return nil, err
	}
	d := f.device(p)
	switch in.Do {
	case "state":
		return d.State(ctx, p)
	case "up":
		defer w.count(ctx)
		return nil, w.up(ctx, f, p, in.Anyway)
	case "connect":
		return nil, d.Connect(ctx, p)
	case "install":
		if p.App.Path, err = w.sentApp(in.App); err != nil {
			return nil, err
		}
		return nil, d.Install(ctx, p)
	case "launch":
		return nil, d.Launch(ctx, p)
	case "stop":
		return nil, d.Stop(ctx, p)
	case "open":
		return nil, d.OpenURL(ctx, p, in.Link)
	case "shot":
		file, err := os.CreateTemp("", "phonecrew-*.png")
		if err != nil {
			return nil, err
		}
		file.Close()
		defer os.Remove(file.Name())
		if err := d.Screenshot(ctx, p, file.Name()); err != nil {
			return nil, err
		}
		return os.ReadFile(file.Name())
	case "capture":
		data, err := d.Capture(ctx, p)
		if err != nil {
			return nil, err
		}
		return asPicture(data)
	case "down":
		defer w.count(ctx)
		if p.Engine == "web" {
			closeTab(d.(*webDevice).key(p))
		}
		return nil, d.Down(ctx, p, in.Erase)
	case "rename":
		if in.To == nil {
			return nil, errors.New("rename to what?")
		}
		to, err := w.known(*in.To)
		if err != nil {
			return nil, err
		}
		defer func() {
			w.mu.Lock()
			delete(w.phones, p.Name)
			w.mu.Unlock()
		}()
		return nil, f.Rename(ctx, p, to)
	case "healthy":
		if h, ok := d.(interface {
			Healthy(context.Context, *Phone) error
		}); ok {
			return nil, h.Healthy(ctx, p)
		}
		return nil, nil
	case "locate":
		if in.At == nil {
			return nil, errors.New("where?")
		}
		return nil, locate(ctx, d, p, *in.At)
	}
	return nil, device.ErrUnsupported
}

func (w *workshop) up(ctx context.Context, f *Fleet, p *Phone, anyway bool) error {
	d := f.device(p)
	state, err := d.State(ctx, p)
	if err != nil {
		return err
	}
	if state == Off {
		w.mu.Lock()
		paused := w.saved.Paused
		w.mu.Unlock()
		if paused {
			return fmt.Errorf("%s takes a break from running phones. Its Computers page ends that", computerName())
		}
		one := *f
		one.anyway = anyway
		if err := errors.Join(one.checkMemory(ctx), one.checkDisk()); err != nil {
			return fmt.Errorf("%s: %w", computerName(), err)
		}
	}
	w.mu.Lock()
	err = w.lead(p)
	w.mu.Unlock()
	if err != nil {
		return err
	}
	if p.Engine == "web" {
		// The main computer opens its own connection to the browser. Two of them
		// would both answer the same questions.
		defer closeTab(d.(*webDevice).key(p))
	}
	return d.Up(ctx, p)
}

// use keeps a phone awake for as long as the request is open.
func (w *workshop) use(rw http.ResponseWriter, r *http.Request) {
	var in callAsk
	if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 1<<20)).Decode(&in); err != nil {
		http.Error(rw, "unreadable request", http.StatusBadRequest)
		return
	}
	f, err := w.fleet(in.Setup)
	if err != nil {
		fail(rw, err)
		return
	}
	p, err := w.known(in.Phone)
	if err != nil {
		fail(rw, err)
		return
	}
	done, err := f.device(p).Use(r.Context(), p)
	if err != nil {
		fail(rw, err)
		return
	}
	defer done()
	rw.WriteHeader(http.StatusOK)
	http.NewResponseController(rw).Flush()
	select {
	case <-r.Context().Done():
	case <-w.s.base.Done():
	}
}

// allowedDevToolsMethods lists the exact CDP commands the main computer uses
// against a lent browser phone.
var allowedDevToolsMethods = map[string]bool{
	"Browser.getVersion":                 true,
	"Target.setDiscoverTargets":          true,
	"Target.getTargets":                  true,
	"Target.closeTarget":                 true,
	"Target.activateTarget":              true,
	"Target.attachToTarget":              true,
	"Page.enable":                        true,
	"Page.getFrameTree":                  true,
	"Page.createIsolatedWorld":           true,
	"Page.startScreencast":               true,
	"Page.stopScreencast":                true,
	"Page.screencastFrameAck":            true,
	"Page.handleJavaScriptDialog":        true,
	"Page.navigate":                      true,
	"Page.captureScreenshot":             true,
	"Emulation.setDeviceMetricsOverride": true,
	"Emulation.setTouchEmulationEnabled": true,
	"Emulation.setUserAgentOverride":     true,
	"Emulation.setScrollbarsHidden":      true,
	"Emulation.setGeolocationOverride":   true,
	"Fetch.enable":                       true,
	"Fetch.continueRequest":              true,
	"Fetch.continueWithAuth":             true,
	"Runtime.addBinding":                 true,
	"Runtime.evaluate":                   true,
	"Input.dispatchTouchEvent":           true,
	"Input.dispatchMouseEvent":           true,
	"Input.dispatchKeyEvent":             true,
	"Input.insertText":                   true,
	"DOM.enable":                         true,
	"DOM.getFrameOwner":                  true,
	"DOM.getBoxModel":                    true,
	"Storage.clearDataForOrigin":         true,
	"Storage.clearCookies":               true,
}

// devTools lets the main computer talk to the browser of a phone.
func (w *workshop) devTools(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	f, p := w.f, w.phones[r.PathValue("phone")].Phone
	w.mu.Unlock()
	if f == nil || p == nil || p.Engine != "web" {
		fail(rw, errNotRunning)
		return
	}
	d := f.devices["web"].(*webDevice)
	if _, on := d.pid(d.c.deviceName(p)); !on {
		fail(rw, errNotRunning)
		return
	}
	port, path, err := devTools(d.key(p))
	if err != nil {
		fail(rw, err)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(w.s.base, cancel)()
	defer context.AfterFunc(w.serveCtx(), cancel)()

	dialCtx, dialCancel := context.WithTimeout(ctx, dialLimit)
	backend, _, err := websocket.Dial(dialCtx, "ws://127.0.0.1:"+port+path, nil)
	dialCancel()
	if err != nil {
		fail(rw, errNotRunning)
		return
	}
	defer backend.CloseNow()
	backend.SetReadLimit(64 << 20)

	client, err := websocket.Accept(rw, r, nil)
	if err != nil {
		return
	}
	defer client.CloseNow()
	client.SetReadLimit(64 << 20)

	defer context.AfterFunc(ctx, func() {
		client.CloseNow()
		backend.CloseNow()
	})()

	var writeMu sync.Mutex
	writeClient := func(typ websocket.MessageType, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		wctx, wcancel := context.WithTimeout(ctx, defaultWSWriteLimit)
		defer wcancel()
		return client.Write(wctx, typ, data)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancel()
		for {
			typ, data, err := backend.Read(ctx)
			if err != nil {
				return
			}
			if err := writeClient(typ, data); err != nil {
				return
			}
		}
	}()

	for {
		typ, data, err := client.Read(ctx)
		if err != nil {
			break
		}
		var msg struct {
			ID        json.RawMessage `json:"id"`
			Method    string          `json:"method"`
			Params    json.RawMessage `json:"params"`
			SessionID string          `json:"sessionId,omitempty"`
		}
		allowed := typ == websocket.MessageText && json.Unmarshal(data, &msg) == nil && allowedDevToolsMethods[msg.Method]
		if allowed && msg.Method == "Page.navigate" {
			var nav struct {
				URL string `json:"url"`
			}
			allowed = json.Unmarshal(msg.Params, &nav) == nil && webLinkAllowed(nav.URL) == nil
		}
		if !allowed {
			if len(msg.ID) > 0 {
				reply, err := json.Marshal(struct {
					ID        json.RawMessage `json:"id"`
					SessionID string          `json:"sessionId,omitempty"`
					Error     struct {
						Code    int    `json:"code"`
						Message string `json:"message"`
					} `json:"error"`
				}{
					ID:        msg.ID,
					SessionID: msg.SessionID,
					Error: struct {
						Code    int    `json:"code"`
						Message string `json:"message"`
					}{Code: -32601, Message: "method not allowed"},
				})
				if err != nil || writeClient(websocket.MessageText, reply) != nil {
					break
				}
			}
			continue
		}
		wctx, wcancel := context.WithTimeout(ctx, defaultWSWriteLimit)
		err = backend.Write(wctx, typ, data)
		wcancel()
		if err != nil {
			break
		}
	}
	cancel()
	<-done
}

/* ---------- The way of phones to the main computer ---------- */

// gate is a port of this computer that leads to the same port of the main one.
// So the backend sees each phone's own address, whichever computer it runs on.
type gate struct {
	w    *workshop
	port int // that phones call
	at   int // where it really is
	ln   net.Listener
	said time.Time // when the main computer last spoke of it
}

// oneMachine is for tests, where both computers are the same one and would want
// the same ports. Real iPhones can't be led to another port.
var oneMachine atomic.Bool

// gate opens one, or returns the one that is open. If another program has the
// port, any other will do where phones can be led there. Call it with the lock held.
func (w *workshop) gate(port int, elsewhere bool) (*gate, error) {
	if g := w.gates[port]; g != nil {
		g.said = time.Now()
		return g, nil
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err == nil && oneMachine.Load() { // the main computer needs it again when its setup changes
		ln.Close()
	}
	if (err != nil || oneMachine.Load()) && elsewhere {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		if portTaken(err) {
			err = errors.New("another program there has it. Close that, or change relay.first_port in the setup")
		}
		return nil, err
	}
	g := &gate{w, port, ln.Addr().(*net.TCPAddr).Port, ln, time.Now()}
	w.gates[port] = g
	go g.serve()
	return g, nil
}

func (g *gate) close() { g.ln.Close() }

func (g *gate) serve() {
	for {
		conn, err := g.ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			way := g.w.way(g.port)
			if way == nil {
				return // the phone sees it as a backend that can't be reached
			}
			joinConns(conn, way)
		}()
	}
}

// way is a connection to a port of the main computer.
func (w *workshop) way(port int) net.Conn {
	late := time.After(dialLimit)
	for {
		select {
		case conn := <-w.calls:
			// The main computer answers with the same line once it is connected.
			// A way that has died meanwhile stays silent.
			conn.SetDeadline(time.Now().Add(dialLimit))
			line := strconv.Itoa(port) + "\n"
			_, err := io.WriteString(conn, line)
			in := bufio.NewReader(conn)
			said := ""
			if err == nil {
				said, err = in.ReadString('\n')
			}
			if err != nil {
				conn.Close()
				continue
			}
			if said != line {
				conn.Close()
				return nil
			}
			conn.SetDeadline(time.Time{})
			return &readAhead{conn, in}
		case <-late:
			return nil
		case <-w.s.base.Done():
			return nil
		}
	}
}

/* ---------- Ways that this computer opens ---------- */

// spares is how many connections wait at the main computer to be used.
const spares = 6

// offer keeps some connections ready at the main computer, for when that one
// can't connect to this one by itself. Whatever it asks for on them is answered
// here as if it had called.
func (w *workshop) offer(ctx context.Context, open func(context.Context) (net.Conn, error)) (stop func()) {
	ctx, stop = context.WithCancel(ctx)
	go w.keepOffering(ctx, open)
	return stop
}

func (w *workshop) keepOffering(ctx context.Context, open func(context.Context) (net.Conn, error)) {
	ln := &ownListener{conns: make(chan net.Conn), done: ctx.Done()}
	room := slots(spares) // one place for each connection that waits
	waiting := map[net.Conn]bool{}
	active := map[net.Conn]struct{}{}
	closed := false
	var mu sync.Mutex
	srv := &http.Server{Handler: w, ErrorLog: log.New(io.Discard, "", 0),
		BaseContext: func(net.Listener) context.Context { return ctx },
		ConnState: func(conn net.Conn, state http.ConnState) {
			mu.Lock()
			defer mu.Unlock()
			if state == http.StateNew {
				waiting[conn] = true
			} else if waiting[conn] { // it is in use now, or gone
				delete(waiting, conn)
				<-room
			}
		}}
	closeAll := func() {
		mu.Lock()
		closed = true
		conns := slices.Collect(maps.Keys(active))
		clear(active)
		mu.Unlock()
		srv.Close()
		for _, c := range conns {
			c.Close()
		}
	}
	defer context.AfterFunc(ctx, closeAll)()
	go srv.Serve(ln)
	defer closeAll()
	for {
		select {
		case room <- struct{}{}:
		case <-ctx.Done():
			return
		}
		go func() {
			conn, err := open(ctx)
			if err != nil {
				pause(ctx, askEvery)
				<-room
				return
			}
			var tc *trackedConn
			tc = &trackedConn{Conn: conn, onClose: func() {
				mu.Lock()
				delete(active, tc)
				mu.Unlock()
			}}
			mu.Lock()
			if closed {
				mu.Unlock()
				conn.Close()
				<-room
				return
			}
			active[tc] = struct{}{}
			mu.Unlock()
			select {
			case ln.conns <- tc:
			case <-ctx.Done():
				tc.Close()
			}
		}()
	}
}

// ownListener gives a web server connections that were made some other way.
type ownListener struct {
	conns chan net.Conn
	done  <-chan struct{}
}

func (l *ownListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *ownListener) Close() error   { return nil }
func (l *ownListener) Addr() net.Addr { return &net.TCPAddr{} }

/* ---------- What the page here shows ---------- */

// lentState is what this computer does for another one.
type lentState struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Here   bool   `json:"here"` // the main computer is there now
	Paused bool   `json:"paused"`
	On     int    `json:"on"`
	Phones int    `json:"phones"`
	Gone   bool   `json:"gone"` // it ended, and its phones are still on this disk
}

func (w *workshop) state() *lentState {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case w.main != "":
		return &lentState{ID: w.main, Name: w.name, Here: time.Since(w.seen) < awayAfter, Paused: w.saved.Paused, Phones: len(w.phones), On: w.on}
	case w.saved.Main != "":
		return &lentState{Name: w.saved.Name, Gone: true}
	}
	return nil
}

// count looks how many phones are on here.
func (w *workshop) count(ctx context.Context) (awake int) {
	w.mu.Lock()
	f, phones, before := w.f, w.list(), w.on
	w.mu.Unlock()
	on := 0
	if f != nil {
		for _, p := range phones {
			switch state, _ := f.device(p).State(ctx, p); state {
			case On:
				awake++
				on++
			case Asleep:
				on++
			}
		}
	}
	w.mu.Lock()
	w.on = on
	w.mu.Unlock()
	if on != before {
		w.s.news.happened()
	}
	return awake
}

// clear deletes the phones that a main computer left behind.
func (w *workshop) clear(ctx context.Context) error {
	if w.host() != "" {
		return errors.New("they are still in use: end it first")
	}
	defer w.s.news.happened()
	if err := w.off(ctx, true); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.saved = lentFile{}
	return os.RemoveAll(w.dir)
}

/* ---------- How this computer is doing ---------- */

// gauger measures this computer now and then, while somebody asks.
type gauger struct {
	s *Server

	mu      sync.Mutex
	last    gauge
	at      time.Time
	busy    bool
	can     *Welcome
	canAt   time.Time
	looking bool
}

func newGauger(s *Server) *gauger {
	return &gauger{s: s, last: gauge{Name: computerName(), System: systemName, Version: version, Cores: runtime.NumCPU(), MemoryMB: totalMemoryMB()}}
}

// now is the latest measurement. Asking for it starts the next one.
func (g *gauger) now() gauge {
	g.mu.Lock()
	defer g.mu.Unlock()
	first := g.at.IsZero()
	if !g.busy && time.Since(g.at) > askEvery {
		g.busy = true
		go g.measure()
	}
	if first { // better slow than wrong
		if m, err := readMemory(g.s.base); err == nil {
			g.last.Free = m.FreePercent
		}
		g.last.DiskMB, _ = freeDiskMB(filepath.Dir(g.s.file))
	}
	return g.last
}

func (g *gauger) measure() {
	cpu, _ := cpuPercent(g.s.base, time.Second)
	m, err := readMemory(g.s.base)
	disk, _ := freeDiskMB(filepath.Dir(g.s.file))
	_, on := g.s.phonesIn(On, Asleep)
	g.mu.Lock()
	defer g.mu.Unlock()
	if err == nil {
		g.last.Free = m.FreePercent
	}
	g.last.CPU, g.last.DiskMB, g.last.Own = cpu, disk, len(on)
	g.at, g.busy = time.Now(), false
}

// readyFor is how long it is believed which phones can run here. Asking takes
// Apple's and Google's tools a while.
const readyFor = 2 * time.Minute

func (g *gauger) ready() *Welcome {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.looking && time.Since(g.canAt) > readyFor {
		g.looking = true
		go func() {
			w := readiness(g.s.base)
			g.mu.Lock()
			news := !same(g.can, &w)
			g.can, g.canAt, g.looking = &w, time.Now(), false
			g.mu.Unlock()
			if news {
				g.s.news.happened()
			}
		}()
	}
	return g.can
}

// same compares what goes out as JSON.
func same(a, b any) bool {
	one, _ := json.Marshal(a)
	other, _ := json.Marshal(b)
	return bytes.Equal(one, other)
}

// again looks anew, after something was installed.
func (g *gauger) again() {
	g.mu.Lock()
	g.canAt = time.Time{}
	g.mu.Unlock()
}

// phoneRE matches the names of phones: a group and a number.
var phoneRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?-\d{1,3}$`)
