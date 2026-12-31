package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

	"github.com/mingo023/zoes-device/device"
)

// helpers are the computers that run phones for this one. Whichever side made
// the connection, this computer asks and they answer, see lend.go.
type helpers struct {
	s    *Server
	path string

	mu     sync.Mutex
	labels map[string]string // what each computer is called here, also those of before
	all    []*helper
}

// helper is one of them.
type helper struct {
	id    string
	label string
	all   *helpers
	reach func(ctx context.Context) (net.Conn, error) // nil when it comes by itself, see spare
	wire  *http.Transport
	end   context.CancelFunc
	ctx   context.Context
	poke  chan struct{}
	boots chan struct{}

	pulsing sync.Mutex // so no news comes twice
	sending sync.Mutex
	sums    map[string]string // of apps, by build

	mu      sync.Mutex
	waiting chan net.Conn // connections that the other computer made
	open    map[net.Conn]bool
	here    bool
	missed  int // pulses without an answer
	added   time.Time
	seen    time.Time
	delay   time.Duration
	last    *pulse
	told    time.Time
	since   int
	ports   map[int]time.Time // of websites on this computer that phones there open
	parked  bool
}

const leadPortTTL = 30 * time.Minute

func newHelpers(s *Server, dir string) (*helpers, error) {
	hs := &helpers{s: s, path: filepath.Join(dir, "helpers.json"), labels: map[string]string{}}
	return hs, readJSON(hs.path, &hs.labels)
}

// member is a computer that runs phones for this one, as the door or the bonds
// know it.
type member struct {
	id, name string
	reach    func(ctx context.Context) (net.Conn, error)
}

// are takes in which computers run phones for this one now.
func (hs *helpers) are(members []member) {
	hs.mu.Lock()
	defer hs.mu.Unlock()
	var next []*helper
	for _, m := range members {
		i := slices.IndexFunc(hs.all, func(h *helper) bool { return h.id == m.id && (h.reach == nil) == (m.reach == nil) })
		if i >= 0 {
			next = append(next, hs.all[i])
			continue
		}
		next = append(next, hs.add(m))
	}
	for _, h := range hs.all {
		if !slices.Contains(next, h) {
			h.end()
		}
	}
	hs.all = next
}

// add begins to stay in touch with a computer. Call it with the lock held.
func (hs *helpers) add(m member) *helper {
	label := hs.labels[m.id]
	if label == "" { // two of the same name need to be told apart, and a setup goes by these names
		label = m.name
		for n := 2; label == thisComputer || label == computerName() || slices.Contains(slices.Collect(maps.Values(hs.labels)), label); n++ {
			label = fmt.Sprintf("%s %d", m.name, n)
		}
		hs.labels[m.id] = label
		if err := writeJSON(hs.path, hs.labels); err != nil {
			hs.s.log.add(err.Error())
		}
	}
	h := &helper{id: m.id, label: label, all: hs, reach: m.reach, poke: make(chan struct{}, 1), sums: map[string]string{}, added: time.Now(), waiting: make(chan net.Conn, 16), open: map[net.Conn]bool{}, ports: map[int]time.Time{}}
	h.ctx, h.end = context.WithCancel(hs.s.base)
	h.wire = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return h.dial(ctx) }, MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute, DisableCompression: true}
	go h.keepUp()
	time.AfterFunc(awayAfter, hs.s.news.happened) // by now it is here, or the page says that it can't be reached
	return h
}

func (hs *helpers) list() []*helper {
	if hs == nil {
		return nil
	}
	hs.mu.Lock()
	defer hs.mu.Unlock()
	return slices.Clone(hs.all)
}

func (hs *helpers) none() bool { return len(hs.list()) == 0 }

func (hs *helpers) of(id string) *helper {
	for _, h := range hs.list() {
		if h.id == id {
			return h
		}
	}
	return nil
}

// called finds a computer by the name that the setup uses.
func (hs *helpers) called(label string) string {
	for _, h := range hs.list() {
		if strings.EqualFold(h.label, label) {
			return h.id
		}
	}
	return ""
}

func (hs *helpers) nameOf(id string) string {
	if id == here {
		return computerName()
	}
	if hs != nil {
		hs.mu.Lock()
		defer hs.mu.Unlock()
		if label := hs.labels[id]; label != "" {
			return label
		}
	}
	return "another computer"
}

// spare takes in a connection that a computer made for this one to use.
func (hs *helpers) spare(id string, conn net.Conn) {
	h := hs.of(id)
	if h == nil {
		conn.Close()
		return
	}
	select {
	case h.waiting <- conn:
	default:
		conn.Close()
	}
}

// device reaches phones of a kind on another computer.
func (hs *helpers) device(f *Fleet, id, engine string) Device {
	h := hs.of(id)
	if h == nil {
		return noDevice{}
	}
	far := &farDevice{h, f, engine}
	if engine == "web" {
		return newFarWeb(far)
	}
	return far
}

func (hs *helpers) boots(id string, n int) chan struct{} {
	h := hs.of(id)
	if h == nil {
		return slots(n)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if cap(h.boots) != max(1, n) {
		h.boots = slots(n)
	}
	return h.boots
}

// lookAt asks the computers that are there which phones they have. Those that
// can't be reached are left out.
func (hs *helpers) lookAt(ctx context.Context, f *Fleet) map[string]looked {
	out := map[string]looked{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, h := range hs.list() {
		if !h.usable() {
			continue
		}
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			setup := lendable(f.c)
			var l looked
			err := h.post(ctx, "/lend/look", map[string]any{"setup": &setup}, &l)
			if err != nil {
				if !errors.Is(err, errAway) && ctx.Err() == nil {
					h.trouble(err)
				}
				return
			}
			mu.Lock()
			out[h.id] = l
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}

func (hs *helpers) eraseMasters(ctx context.Context, f *Fleet) error {
	var err error
	setup := lendable(f.c)
	for _, h := range hs.list() {
		if h.usable() {
			err = errors.Join(err, h.post(ctx, "/lend/erase-masters", map[string]any{"setup": &setup}, nil))
		}
	}
	return err
}

// rooms says what the computers that are there can still take.
func (hs *helpers) rooms(reserve int) []room {
	var out []room
	for _, h := range hs.list() {
		h.mu.Lock()
		if g := h.last; h.here && g.Link == lendVersion && !g.Paused && g.Ready != nil {
			out = append(out, room{at: h.id, name: h.label, memoryMB: g.MemoryMB * (g.Free - reserve) / 100, cores: g.Cores, runs: canRun(*g.Ready)})
		}
		h.mu.Unlock()
	}
	return out
}

// tellAll lets them know at once that something about the setup changed.
func (hs *helpers) tellAll() {
	for _, h := range hs.list() {
		h.mu.Lock()
		clear(h.ports)
		h.mu.Unlock()
		select {
		case h.poke <- struct{}{}:
		default:
		}
	}
}

/* ---------- Staying in touch ---------- */

func (h *helper) client() *http.Client { return &http.Client{Transport: h.wire} }

// away is the error while it can't be reached.
func (h *helper) away() error {
	return &farError{h.label + " can't be reached now", errAway}
}

func (h *helper) usable() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.here && h.last != nil && h.last.Link == lendVersion
}

// dial gives a connection to it, whoever made it.
func (h *helper) dial(ctx context.Context) (net.Conn, error) {
	var conn net.Conn
	if h.reach != nil {
		var err error
		if conn, err = h.reach(ctx); err != nil {
			return nil, err
		}
	} else {
		late := time.NewTimer(dialLimit)
		defer late.Stop()
		select {
		case conn = <-h.waiting:
		case <-late.C:
			return nil, h.away()
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-h.ctx.Done():
			return nil, h.away()
		}
	}
	c := &farConn{Conn: conn, h: h}
	h.mu.Lock()
	h.open[c] = true
	h.mu.Unlock()
	return c, nil
}

// farConn is a connection that ends when the computer is gone, so that nothing
// waits for an answer that can't come.
type farConn struct {
	net.Conn
	h *helper
}

func (c *farConn) Close() error {
	c.h.mu.Lock()
	delete(c.h.open, c)
	c.h.mu.Unlock()
	return c.Conn.Close()
}

// hangUp ends every connection.
func (h *helper) hangUp() {
	h.mu.Lock()
	open := slices.Collect(maps.Keys(h.open))
	clear(h.ports)
	h.mu.Unlock()
	for _, c := range open {
		c.Close()
	}
	for {
		select {
		case c := <-h.waiting:
			c.Close()
		default:
			return
		}
	}
}

func (h *helper) keepUp() {
	defer h.hangUp()
	every := time.NewTicker(askEvery)
	defer every.Stop()
	for h.ctx.Err() == nil {
		h.pulse()
		select {
		case <-h.ctx.Done():
		case <-every.C:
		case <-h.poke:
		}
	}
}

// awayAfterMissed pulses it counts as gone. One can get lost.
const awayAfterMissed = 2

func (h *helper) pulse() {
	h.pulsing.Lock()
	defer h.pulsing.Unlock()
	in := pulseAsk{Link: lendVersion}
	s := h.all.s
	s.mu.Lock()
	f := s.fleet
	s.mu.Unlock()
	ownPort := h.serverPort()
	h.mu.Lock()
	in.Since = h.since
	h.prunePortsLocked(time.Now())
	in.Ports = slices.Sorted(maps.Keys(h.ports))
	h.mu.Unlock()
	if f != nil {
		setup := lendable(f.c)
		in.Setup = &setup
		for _, p := range f.c.phones {
			if f.home(p) == h.id {
				in.Phones = append(in.Phones, onTheWire(p))
				for _, port := range localPorts(p) {
					if port != ownPort {
						in.Ports = append(in.Ports, port)
					}
				}
			}
		}
	}
	data, _ := json.Marshal(in)
	ctx, cancel := context.WithTimeout(h.ctx, askLimit)
	defer cancel()
	began := time.Now()
	r, _ := http.NewRequestWithContext(ctx, "POST", "http://far/lend/pulse", bytes.NewReader(data))
	var out pulse
	resp, err := h.wire.RoundTrip(r)
	if err == nil {
		if resp.StatusCode == http.StatusOK {
			err = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out)
		} else if err = readFailure(resp); h.ctx.Err() == nil {
			h.trouble(err) // it is there, and doesn't like what it hears
		}
		resp.Body.Close()
	}
	if h.ctx.Err() != nil {
		return
	}
	if err != nil {
		h.miss()
		return
	}
	out.Name, out.System = cleanName(out.Name), cleanName(out.System)
	h.mu.Lock()
	was, before := h.here, h.last
	h.here, h.missed, h.seen, h.delay, h.last, h.since = true, 0, time.Now(), time.Since(began), &out, out.Last
	news := !was || differs(before, &out) || time.Since(h.told) > 30*time.Second && *gaugeOf(before) != out.gauge
	if news {
		h.told = time.Now()
	}
	park := !h.parked && in.Link == out.Link
	h.parked = h.parked || park
	h.mu.Unlock()
	for _, line := range out.News {
		s.log.add(h.label + ": " + line)
	}
	if park {
		go h.park()
	}
	if !was {
		s.log.add(h.label + " is here")
		s.lookSoon()
	}
	if news {
		s.news.happened()
	}
}

// gauge is the latest measurement of the computer.
func (h *helper) gauge() gauge {
	h.mu.Lock()
	defer h.mu.Unlock()
	return *gaugeOf(h.last)
}

func gaugeOf(p *pulse) *gauge {
	if p == nil {
		return &gauge{}
	}
	return &p.gauge
}

// differs tells whether something changed that the page should show at once.
func differs(a, b *pulse) bool {
	if a == nil {
		return true
	}
	return !same([]any{a.Link, a.Paused, a.Getting, a.Ready, a.Version, a.Name}, []any{b.Link, b.Paused, b.Getting, b.Ready, b.Version, b.Name})
}

func (h *helper) miss() {
	h.mu.Lock()
	h.missed++
	gone := h.here && h.missed >= awayAfterMissed
	if gone {
		h.here = false
	}
	lost := !h.here
	h.mu.Unlock()
	if lost {
		h.hangUp()
	}
	h.wire.CloseIdleConnections()
	if gone {
		h.all.s.log.add(h.label + " can't be reached any more. Its phones go on without this computer, and come back here when it does")
		h.all.s.lookSoon()
		h.all.s.news.happened()
	}
}

// trouble writes down what went wrong there, once.
func (h *helper) trouble(err error) { h.all.s.log.once(h.label + ": " + err.Error()) }

/* ---------- Asking ---------- */

// ask sends a request, and gives the answer if it went well.
func (h *helper) ask(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	if !h.usable() {
		return nil, h.away()
	}
	r, err := http.NewRequestWithContext(ctx, method, "http://far"+path, body)
	if err != nil {
		return nil, err
	}
	resp, err := h.wire.RoundTrip(r)
	if err != nil {
		return nil, h.said(ctx, nil, err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, readFailure(resp)
	}
	return resp, nil
}

// said makes sense of a failed request.
func (h *helper) said(ctx context.Context, resp *http.Response, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case resp != nil && resp.StatusCode == http.StatusUnprocessableEntity:
		return readFailure(resp)
	}
	return h.away()
}

func readFailure(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var f failure
	if json.Unmarshal(data, &f) != nil || f.Error == "" {
		return errors.New(strings.TrimSpace(string(data)))
	}
	return f.err()
}

func (h *helper) get(ctx context.Context, path string, out any) error {
	resp, err := h.ask(ctx, "GET", path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}

func (h *helper) post(ctx context.Context, path string, in, out any) error {
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	resp, err := h.ask(ctx, "POST", path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if data, err = io.ReadAll(resp.Body); err != nil {
		return h.said(ctx, nil, err)
	}
	if raw, ok := out.(*[]byte); ok {
		*raw = data
		return nil
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

/* ---------- The way of phones there to this computer ---------- */

// parkedWays wait at the other computer until a phone calls.
const (
	parkedWays         = 8
	parkMaxHeaderBytes = 32
)

var parkIdleLimit = 5 * time.Minute

// park keeps ways ready on which phones there reach their relay and websites on
// this computer.
func (h *helper) park() {
	room := slots(parkedWays)
	for {
		select {
		case room <- struct{}{}:
		case <-h.ctx.Done():
			return
		}
		go func() {
			free := sync.OnceFunc(func() { <-room })
			defer free()
			if !h.usable() {
				pause(h.ctx, askEvery/2)
				return
			}
			ctx, cancel := context.WithTimeout(h.ctx, askLimit)
			conn, err := h.dial(ctx)
			if err == nil {
				conn, err = takeOver(ctx, conn, "/lend/calls")
			}
			cancel()
			if err != nil {
				pause(h.ctx, askEvery/2)
				return
			}
			defer conn.Close()
			line, err := readParkHeader(conn, parkMaxHeaderBytes, parkIdleLimit, dialLimit)
			free() // this way is taken now
			if err != nil {
				return
			}
			port, _ := strconv.Atoi(strings.TrimSpace(line))
			if !h.mayCall(port) {
				io.WriteString(conn, "no\n")
				return
			}
			to, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), dialLimit)
			if err != nil {
				io.WriteString(conn, "no\n")
				return
			}
			if _, err := io.WriteString(conn, line); err != nil {
				to.Close()
				return
			}
			joinConns(conn, to)
		}()
	}
}

// readParkHeader reads one byte at a time so nothing past the first newline is
// buffered, while bounding both idle wait, partial-line duration, and length.
func readParkHeader(conn net.Conn, maxBytes int, idleTimeout, lineTimeout time.Duration) (string, error) {
	if err := conn.SetReadDeadline(time.Now().Add(idleTimeout)); err != nil {
		return "", err
	}
	buf := make([]byte, 0, maxBytes)
	var one [1]byte
	for {
		n, err := conn.Read(one[:])
		if n > 0 {
			buf = append(buf, one[0])
			if one[0] == '\n' {
				if err := conn.SetReadDeadline(time.Time{}); err != nil {
					return "", err
				}
				return string(buf), nil
			}
			if len(buf) >= maxBytes {
				return "", errors.New("header line too long")
			}
			if len(buf) == 1 {
				if err := conn.SetReadDeadline(time.Now().Add(lineTimeout)); err != nil {
					return "", err
				}
			}
		}
		if err != nil {
			return "", err
		}
	}
}

func (h *helper) serverPort() int {
	if h.all != nil && h.all.s != nil {
		return h.all.s.port
	}
	return 0
}

func (h *helper) prunePortsLocked(now time.Time) {
	ownPort := h.serverPort()
	for port, at := range h.ports {
		if port == ownPort || now.Sub(at) > leadPortTTL {
			delete(h.ports, port)
		}
	}
}

// mayCall says which ports of this computer phones there may reach: their
// relay's, and those of websites that the setup or a person sent them to.
func (h *helper) mayCall(port int) bool {
	ownPort := h.serverPort()
	if port <= 0 || port == ownPort {
		return false
	}
	h.mu.Lock()
	h.prunePortsLocked(time.Now())
	_, ok := h.ports[port]
	h.mu.Unlock()
	if ok {
		return true
	}
	s := h.all.s
	s.mu.Lock()
	f := s.fleet
	s.mu.Unlock()
	return f != nil && slices.ContainsFunc(f.c.phones, func(p *Phone) bool {
		return f.home(p) == h.id && (p.Port == port || slices.Contains(localPorts(p), port))
	})
}

// localPorts are the ports of this computer that a phone's website and proxy are on.
func localPorts(p *Phone) (out []int) {
	links := []string{p.App.Web}
	if p.Engine == "web" {
		links = append(links, p.App.ID)
	}
	for _, link := range links {
		if port := localPort(link); port != 0 {
			out = append(out, port)
		}
	}
	if p.Proxy != nil {
		if host := strings.ToLower(p.Proxy.Hostname()); host == "localhost" || host == "127.0.0.1" {
			port := portOf(p.Proxy)
			if port == 0 {
				port, _ = strconv.Atoi(p.Proxy.Port())
			}
			if port != 0 {
				out = append(out, port)
			}
		}
	}
	return out
}

// localPort is the port of an http/https link that leads to this computer, or 0.
func localPort(link string) int {
	u, err := url.Parse(link)
	if err != nil {
		return 0
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return 0
	}
	host := strings.ToLower(u.Hostname())
	if host != "localhost" && host != "127.0.0.1" {
		return 0
	}
	return portOf(u)
}

// leads makes sure that a link to a website on this computer works there too.
func (h *helper) leads(ctx context.Context, p *Phone, link string) {
	port := localPort(link)
	if port == 0 || port == h.serverPort() || port == p.Port || slices.Contains(localPorts(p), port) {
		return
	}
	now := time.Now()
	h.mu.Lock()
	h.prunePortsLocked(now)
	_, known := h.ports[port]
	h.ports[port] = now
	h.mu.Unlock()
	if !known {
		h.pulse()
	}
}

/* ---------- Its phones ---------- */

// farDevice drives phones on another computer.
type farDevice struct {
	h      *helper
	f      *Fleet
	engine string
}

func (d *farDevice) call(ctx context.Context, p *Phone, in callAsk, out any) error {
	setup := lendable(d.f.c)
	in.Setup, in.Phone = &setup, onTheWire(p)
	return d.h.post(ctx, "/lend/call", in, out)
}

// speakOf makes a phone known there.
func (h *helper) speakOf(ctx context.Context, p *Phone) error {
	s := h.all.s
	s.mu.Lock()
	f := s.fleet
	s.mu.Unlock()
	if f == nil {
		return errNoSetup
	}
	d := &farDevice{h, f, p.Engine}
	state, err := d.State(ctx, p)
	if err == nil && state == Off {
		return errNotRunning
	}
	return err
}

func (d *farDevice) State(ctx context.Context, p *Phone) (state State, err error) {
	return state, d.call(ctx, p, callAsk{Do: "state"}, &state)
}

func (d *farDevice) Use(ctx context.Context, p *Phone) (func(), error) {
	if d.engine != "emulator" { // only those sleep
		return func() {}, nil
	}
	setup := lendable(d.f.c)
	data, err := json.Marshal(callAsk{Setup: &setup, Phone: onTheWire(p)})
	if err != nil {
		return nil, err
	}
	using, done := context.WithCancel(context.Background())
	asking := context.AfterFunc(ctx, done)
	resp, err := d.h.ask(using, "POST", "/lend/use", bytes.NewReader(data))
	if err != nil {
		done()
		return nil, err
	}
	release := sync.OnceFunc(func() { done(); resp.Body.Close() })
	if !asking() {
		release()
		return nil, ctx.Err()
	}
	return release, nil
}

// Up waits for a while when the computer gets lost in the middle, because a
// laptop that changes its Wi-Fi is soon back.
func (d *farDevice) Up(ctx context.Context, p *Phone) error {
	for began := time.Now(); ; {
		err := d.call(ctx, p, callAsk{Do: "up", Anyway: d.f.anyway}, nil)
		if !errors.Is(err, errAway) || time.Since(began) > comesBack {
			return err
		}
		for !d.h.usable() && time.Since(began) < comesBack {
			if err := pause(ctx, askEvery/2); err != nil {
				return err
			}
		}
		if err := pause(ctx, askEvery/2); err != nil {
			return err
		}
	}
}

var comesBack = 45 * time.Second

// ID is only for tools on the phone's own computer.
func (d *farDevice) ID(context.Context, *Phone) (string, error) {
	return "", fmt.Errorf("this phone runs on %s", d.h.label)
}

func (d *farDevice) Connect(ctx context.Context, p *Phone) error {
	return d.call(ctx, p, callAsk{Do: "connect"}, nil)
}

func (d *farDevice) Install(ctx context.Context, p *Phone) error {
	id, err := d.h.sendApp(ctx, p, func(text string) { d.f.say(p, "%s", text) })
	if err != nil {
		return err
	}
	return d.call(ctx, p, callAsk{Do: "install", App: id}, nil)
}

func (d *farDevice) Launch(ctx context.Context, p *Phone) error {
	return d.call(ctx, p, callAsk{Do: "launch"}, nil)
}

func (d *farDevice) Stop(ctx context.Context, p *Phone) error {
	return d.call(ctx, p, callAsk{Do: "stop"}, nil)
}

func (d *farDevice) OpenURL(ctx context.Context, p *Phone, link string) error {
	d.h.leads(ctx, p, link)
	return d.call(ctx, p, callAsk{Do: "open", Link: link}, nil)
}

func (d *farDevice) Screenshot(ctx context.Context, p *Phone, file string) error {
	var png []byte
	if err := d.call(ctx, p, callAsk{Do: "shot"}, &png); err != nil {
		return err
	}
	return os.WriteFile(file, png, 0o644)
}

func (d *farDevice) Capture(ctx context.Context, p *Phone) (picture []byte, err error) {
	return picture, d.call(ctx, p, callAsk{Do: "capture"}, &picture)
}

func (d *farDevice) Down(ctx context.Context, p *Phone, erase bool) error {
	return d.call(ctx, p, callAsk{Do: "down", Erase: erase}, nil)
}

// Names are asked for all at once, see lookAt.
func (d *farDevice) Names(context.Context) ([]string, error) { return nil, nil }

func (d *farDevice) Rename(ctx context.Context, from, to *Phone) error {
	is := onTheWire(to)
	return d.call(ctx, from, callAsk{Do: "rename", To: &is}, nil)
}

func (d *farDevice) Healthy(ctx context.Context, p *Phone) error {
	return d.call(ctx, p, callAsk{Do: "healthy"}, nil)
}

func (d *farDevice) Locate(ctx context.Context, p *Phone, at Place) error {
	return d.call(ctx, p, callAsk{Do: "locate", At: &at}, nil)
}

// openScreen is how the live pages reach an iPhone or Android phone there.
func (d *farDevice) openScreen(ctx context.Context, p *Phone) (device.Session, error) {
	return d.h.openScreen(ctx, p)
}

// farWeb is a browser phone on another computer. Everything but starting and
// closing goes straight to its browser, as with those of this computer.
type farWeb struct {
	webHand
	far *farDevice
}

func newFarWeb(far *farDevice) *farWeb {
	d := &farWeb{far: far}
	d.webHand = webHand{far.f.c, d.name, d.tab}
	return d
}

func (d *farWeb) name(p *Phone) string { return "far/" + d.far.h.id + "/" + p.Name }

func (d *farWeb) tab(ctx context.Context, p *Phone) (*tab, error) {
	h := d.far.h
	if !h.usable() {
		return nil, h.away()
	}
	key := d.name(p)
	if p.Proxy != nil && p.Proxy.User != nil {
		tabs.Lock()
		tabs.logins[key] = p.Proxy.User
		tabs.Unlock()
	}
	return keptTab(ctx, key, d.start(p), func(ctx context.Context, login *url.Userinfo) (*tab, error) {
		t, err := openTab(ctx, "ws://far/lend/devtools/"+url.PathEscape(p.Name), d.start(p), login, h.client())
		if err != nil && h.usable() && ctx.Err() == nil {
			return nil, errNotRunning
		}
		return t, err
	})
}

func (d *farWeb) State(ctx context.Context, p *Phone) (State, error) { return d.far.State(ctx, p) }

func (d *farWeb) Up(ctx context.Context, p *Phone) error {
	if err := d.far.Up(ctx, p); err != nil {
		return err
	}
	_, err := d.tab(ctx, p)
	return err
}

func (d *farWeb) OpenURL(ctx context.Context, p *Phone, link string) error {
	d.far.h.leads(ctx, p, link)
	return d.webHand.OpenURL(ctx, p, link)
}

func (d *farWeb) Launch(ctx context.Context, p *Phone) error { return d.OpenURL(ctx, p, d.start(p)) }

func (d *farWeb) Down(ctx context.Context, p *Phone, erase bool) error {
	closeTab(d.name(p))
	return d.far.Down(ctx, p, erase)
}

func (d *farWeb) Names(context.Context) ([]string, error) { return nil, nil }

func (d *farWeb) Rename(ctx context.Context, from, to *Phone) error {
	closeTab(d.name(from))
	return d.far.Rename(ctx, from, to)
}

// noDevice stands for the phones of a computer that is no longer joined.
type noDevice struct{}

func (noDevice) State(context.Context, *Phone) (State, error)     { return "", errNoComputer }
func (noDevice) Use(context.Context, *Phone) (func(), error)      { return nil, errNoComputer }
func (noDevice) Up(context.Context, *Phone) error                 { return errNoComputer }
func (noDevice) ID(context.Context, *Phone) (string, error)       { return "", errNoComputer }
func (noDevice) Connect(context.Context, *Phone) error            { return errNoComputer }
func (noDevice) Install(context.Context, *Phone) error            { return errNoComputer }
func (noDevice) Launch(context.Context, *Phone) error             { return errNoComputer }
func (noDevice) Stop(context.Context, *Phone) error               { return errNoComputer }
func (noDevice) OpenURL(context.Context, *Phone, string) error    { return errNoComputer }
func (noDevice) Screenshot(context.Context, *Phone, string) error { return errNoComputer }
func (noDevice) Capture(context.Context, *Phone) ([]byte, error)  { return nil, errNoComputer }

// Down has nothing to erase: what was on it stayed on the other computer.
func (noDevice) Down(_ context.Context, _ *Phone, erase bool) error {
	if erase {
		return nil
	}
	return errNoComputer
}
func (noDevice) Names(context.Context) ([]string, error) { return nil, nil }
