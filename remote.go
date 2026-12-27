package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// remote is the other end of a door: with it, this computer controls the phones
// of another one. The page stays at this computer's own address, and everything
// it asks for is passed on. So the browser shows the other computer's page,
// always in the version that fits it, and live pictures work as if they were
// made here.
type remote struct {
	s    *Server
	me   identity
	path string // of the file that remembers the other computer

	mu    sync.Mutex
	far   *Far
	state string
	busy  string // the computer that controls the phones instead
	note  string // what happened to the last connection
	delay time.Duration
	at    string        // the address that works
	line  *farLine      // while it is reachable
	tried chan struct{} // closed once it is known whether it can be reached
	stop  context.CancelFunc
}

// Far is the computer whose phones this one controls.
type Far struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	System    string   `json:"system"`
	Version   string   `json:"version"`
	Addresses []string `json:"addresses"`
	In        bool     `json:"in"` // the person there said yes
}

// What the page can say about the other computer.
const (
	farNone    = ""
	farWaiting = "waiting" // for the yes
	farOn      = "on"
	farBusy    = "busy" // controlled from a third computer
	farAway    = "away"
)

// farLine carries everything to the other computer. It ends as a whole when the
// computer can't be reached, so that nothing on the page hangs.
type farLine struct {
	ctx   context.Context
	end   context.CancelFunc
	proxy *httputil.ReverseProxy
}

var (
	askEvery  = 2 * time.Second
	askLimit  = 5 * time.Second // then it counts as away
	dialLimit = 3 * time.Second
)

func newRemote(s *Server, me identity, dir string) (*remote, error) {
	m := &remote{s: s, me: me, path: filepath.Join(dir, "controls.json"), tried: make(chan struct{})}
	return m, readJSON(m.path, &m.far)
}

// begin looks for the computer that this one controlled last time.
func (m *remote) begin() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.far != nil {
		m.follow()
	}
}

// follow stays in touch with the other computer. Call it with the lock held.
func (m *remote) follow() {
	ctx, stop := context.WithCancel(m.s.base)
	m.stop, m.tried, m.at, m.busy = stop, make(chan struct{}), "", ""
	m.state = farWaiting
	if m.far.In {
		m.state = farAway
	}
	go m.keepUp(ctx, m.far.ID, m.tried)
}

// controls tells whether this computer controls another one, or is about to.
func (m *remote) controls() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.far != nil
}

// transport talks to a computer with this fingerprint only.
func (m *remote) transport(id string, address func() string) *http.Transport {
	return &http.Transport{
		DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialFar(ctx, m.me.pinned(id), address())
		},
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     time.Minute,
	}
}

var errStranger = errors.New("another computer answers at that address")

// join uses the code that the other computer shows. After it, the person there
// has to say yes.
func (m *remote) join(ctx context.Context, text string) error {
	far, err := knockAt(ctx, m.me, text, forControl)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.drop("")
	m.far = far
	m.follow()
	return writeJSON(m.path, m.far)
}

// drop forgets the other computer. Call it with the lock held.
func (m *remote) drop(note string) {
	if m.stop != nil {
		m.stop()
	}
	m.hangUp()
	m.far, m.stop, m.state, m.busy, m.note = nil, nil, farNone, "", note
	os.Remove(m.path)
}

// leave ends it from this side, and tells the other one.
func (m *remote) leave(ctx context.Context) error {
	m.tell(ctx, "/link/leave") // if it can't be reached, its owner can remove this computer there
	m.mu.Lock()
	defer m.mu.Unlock()
	m.drop("")
	return nil
}

// take asks for the phones that a third computer controls now.
func (m *remote) take(ctx context.Context) error {
	if err := m.tell(ctx, "/link/take"); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state == farBusy {
		m.state, m.busy = farOn, ""
	}
	return nil
}

func (m *remote) tell(ctx context.Context, what string) error {
	m.mu.Lock()
	far, at := m.far, m.at
	m.mu.Unlock()
	if far == nil || at == "" {
		return errors.New("the other computer can't be reached now")
	}
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	t := m.transport(far.ID, func() string { return at })
	defer t.CloseIdleConnections()
	r, _ := http.NewRequestWithContext(ctx, "POST", "https://far"+what, nil)
	resp, err := t.RoundTrip(r)
	if err != nil {
		return errors.New("the other computer did not answer")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("the other computer said no")
	}
	return nil
}

// hangUp ends everything that is on its way. Call it with the lock held.
func (m *remote) hangUp() {
	if m.line != nil {
		m.line.end()
		m.line = nil
	}
}

var errMayNot = errors.New("not allowed")

// keepUp asks the other computer every few seconds whether it is there. That
// measures the delay too, and tells when it can be reached no longer, which the
// network itself may not notice for minutes.
func (m *remote) keepUp(ctx context.Context, id string, tried chan struct{}) {
	var at string
	t := m.transport(id, func() string { return at })
	defer t.CloseIdleConnections()
	ask := func(address string) (w welcomeBack, waiting bool, took time.Duration, err error) {
		at = address
		return sayHello(ctx, t)
	}
	known := sync.OnceFunc(func() { close(tried) })
	defer known()
	for first := true; ctx.Err() == nil; first = false {
		var w welcomeBack
		var waiting bool
		var took time.Duration
		err := error(errStranger)
		for _, address := range m.places() {
			if w, waiting, took, err = ask(address); err == nil || errors.Is(err, errMayNot) {
				break
			}
			t.CloseIdleConnections()
		}
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errMayNot) {
			m.mu.Lock()
			defer m.mu.Unlock()
			if ctx.Err() != nil { // the person left at the same moment
				return
			}
			note := m.far.Name + " no longer lets this computer in. To go on, make a new code there."
			if !m.far.In {
				note = m.far.Name + " did not let this computer in."
			}
			m.drop(note)
			return
		}
		m.heard(ctx, id, at, w, waiting, took, err)
		known()
		every := askEvery
		if first && err == nil && !waiting {
			every = 100 * time.Millisecond // the first answer took longer than the others will
		}
		pause(ctx, every)
	}
}

// places are the addresses to try, the one that works first.
func (m *remote) places() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.far == nil {
		return nil
	}
	all := slices.Clone(m.far.Addresses)
	if m.at != "" {
		all = append([]string{m.at}, slices.DeleteFunc(all, func(a string) bool { return a == m.at })...)
	}
	return all
}

// heard takes in the answer of the other computer, or that there was none.
func (m *remote) heard(ctx context.Context, id, at string, w welcomeBack, waiting bool, took time.Duration, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil || m.far == nil || m.far.ID != id { // meanwhile it was dropped
		return
	}
	if err != nil {
		if m.state != farWaiting {
			m.state = farAway
		}
		m.at = ""
		m.hangUp()
		return
	}
	if m.at != at {
		m.at = at
		m.hangUp()
	}
	if waiting {
		m.state = farWaiting
		return
	}
	m.delay, m.busy, m.note = took, cleanBusy(w.Busy), ""
	m.state = farOn
	if m.busy != "" {
		m.state = farBusy
	}
	if m.line == nil {
		m.line = m.newLine(id, at)
	}
	now := Far{ID: id, Name: cleanName(w.Name), System: cleanName(w.System), Version: w.Version, Addresses: knownPlaces(at, w.Addresses), In: true}
	if now.Name != m.far.Name || now.Version != m.far.Version || !m.far.In || !slices.Equal(now.Addresses, m.far.Addresses) {
		*m.far = now
		if err := writeJSON(m.path, m.far); err != nil {
			m.s.log.add("The other computer could not be remembered: " + err.Error())
		}
	}
}

func cleanBusy(name string) string {
	if name == "" {
		return ""
	}
	return cleanName(name)
}

func (m *remote) newLine(id, at string) *farLine {
	ctx, end := context.WithCancel(m.s.base)
	t := m.transport(id, func() string { return at })
	context.AfterFunc(ctx, t.CloseIdleConnections)
	return &farLine{ctx, end, &httputil.ReverseProxy{
		Transport:     t,
		FlushInterval: -1,
		ErrorLog:      log.New(io.Discard, "", 0),
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host = "https", "far"
			r.Out.Host = r.In.Host // which the far side compares with the page's address
			r.Out.Header.Del("Cookie")
			r.Out.Header.Del("Authorization") // this computer's own key is nobody else's business
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { m.cantReach(w) },
	}}
}

func (m *remote) cantReach(w http.ResponseWriter) {
	m.mu.Lock()
	name := "The other computer"
	if m.far != nil {
		name = m.far.Name
	}
	m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadGateway)
	json.NewEncoder(w).Encode(map[string]string{"error": name + " can't be reached now"})
}

// joinPage is where a person joins another computer, or reads why it doesn't work now.
const joinPage = "/here/join.html"

// or passes everything on to the other computer, if there is one. Otherwise the
// phones are this computer's own.
func (m *remote) or(own http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		far, tried := m.far != nil, m.tried
		m.mu.Unlock()
		if far { // right after a start it may still be looking
			select {
			case <-tried:
			case <-r.Context().Done():
				return
			}
		}
		m.mu.Lock()
		far, line, state := m.far != nil, m.line, m.state
		m.mu.Unlock()
		switch {
		case !far:
			own.ServeHTTP(w, r)
		case r.URL.Path == "/" && state != farOn:
			http.Redirect(w, r, joinPage, http.StatusSeeOther)
		case line == nil:
			m.cantReach(w)
		default:
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			defer context.AfterFunc(line.ctx, cancel)()
			line.proxy.ServeHTTP(w, r.WithContext(ctx))
		}
	})
}

/* ---------- What the page shows ---------- */

// hereReply is what this computer knows about itself, whichever phones the page
// shows.
type hereReply struct {
	Name    string      `json:"name"`
	System  string      `json:"system"`
	Version string      `json:"version"`
	Connect connectInfo `json:"connect"`
	Far     *farReply   `json:"far"`
	Note    string      `json:"note"`
	Lent    *lentState  `json:"lent"`    // what this computer does for another one
	Joining []bondState `json:"joining"` // computers that this one asked
}

type farReply struct {
	Name    string `json:"name"`
	System  string `json:"system"`
	Version string `json:"version"`
	Address string `json:"address"`
	State   string `json:"state"`
	Busy    string `json:"busy"`
	Delay   int    `json:"delay"` // ms, there and back
}

func (m *remote) here() hereReply {
	program, _ := program()
	m.mu.Lock()
	defer m.mu.Unlock()
	out := hereReply{Name: computerName(), System: systemName, Version: version, Connect: connectInfo{program, m.s.file}, Note: m.note, Lent: m.s.lent.state(), Joining: m.s.bonds.state()}
	if m.far != nil {
		host, _, _ := net.SplitHostPort(cmp.Or(m.at, m.far.Addresses[0]))
		out.Far = &farReply{Name: m.far.Name, System: m.far.System, Version: m.far.Version, Address: strings.Trim(host, "[]"),
			State: m.state, Busy: m.busy, Delay: int(m.delay.Round(time.Millisecond) / time.Millisecond)}
	}
	return out
}
