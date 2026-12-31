package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/mingo023/zoes-device/device"
)

func TestJoinCode(t *testing.T) {
	c := joinCode{netip.MustParseAddrPort("192.168.1.20:8703"), [5]byte{1, 2, 250, 4, 5}}
	text := c.String()
	for _, typed := range []string{text, strings.ToLower(text), strings.ReplaceAll(text, "-", " "), strings.ReplaceAll(strings.ReplaceAll(text, "0", "O"), "1", "l")} {
		if got, err := parseCode(typed); err != nil || got != c {
			t.Errorf("%q became %v, %v", typed, got, err)
		}
	}
	slips := 0
	for i := range text {
		if text[i] == '-' {
			continue
		}
		wrong := []byte(text)
		if wrong[i] = 'X'; text[i] == 'X' {
			wrong[i] = 'Y'
		}
		if _, err := parseCode(string(wrong)); err == nil {
			slips++
		}
	}
	if slips > 2 {
		t.Errorf("%d of 16 slips were not noticed", slips)
	}
	for _, bad := range []string{"", "hello", text + "0", text[:15], "----"} {
		if _, err := parseCode(bad); err == nil {
			t.Errorf("%q passes for a code", bad)
		}
	}
}

// newLaptop is a computer without phones.
func newLaptop(t *testing.T) *desk {
	t.Helper()
	real := libraries
	libraries = func(string) []device.Backend { return nil }
	defer func() { libraries = real }()
	d := &desk{rig: &rig{t: t}}
	var err error
	d.s, err = NewServer(context.Background(), filepath.Join(t.TempDir(), "fleet.yaml"), 8700)
	d.must(err)
	d.s.reload()
	d.web = httptest.NewServer(d.s.handler())
	t.Cleanup(func() {
		d.s.quit()
		d.s.close()
		d.web.Close()
	})
	return d
}

// Tests don't wait long for other computers.
func init() { askEvery, askLimit = 50*time.Millisecond, 500*time.Millisecond }

func (d *desk) door() doorState {
	d.t.Helper()
	_, out := d.call("GET", "/api/state", nil, nil)
	var st stateReply
	if err := json.Unmarshal([]byte(out), &st); err != nil || st.Door == nil {
		d.t.Fatalf("no door in %.200s", out)
	}
	return *st.Door
}

func (d *desk) here() hereReply {
	d.t.Helper()
	_, out := d.call("GET", "/api/here", nil, nil)
	var h hereReply
	d.must(json.Unmarshal([]byte(out), &h))
	return h
}

func (d *desk) farState() string {
	if far := d.here().Far; far != nil {
		return far.State
	}
	return farNone
}

func (d *desk) until(what string, ok func() bool) {
	d.t.Helper()
	for began := time.Now(); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Since(began) > 10*time.Second {
			d.t.Fatalf("not in 10 seconds: %s; here is %+v, far %+v", what, d.here(), d.here().Far)
		}
	}
}

// version is that of the state that the page shows.
func (d *desk) version() int64 {
	_, out := d.call("GET", "/api/state", nil, nil)
	var st stateReply
	json.Unmarshal([]byte(out), &st)
	return st.Version
}

// code opens the door and makes a code for this same computer.
func (d *desk) code() string {
	d.t.Helper()
	d.ask("/api/door", map[string]bool{"on": true})
	d.ask("/api/door/code", map[string]bool{})
	return d.codeAt(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(d.s.door.port)))
}

func (d *desk) codeAt(at netip.AddrPort) string {
	d.s.door.mu.Lock()
	defer d.s.door.mu.Unlock()
	return joinCode{at, d.s.door.invite.secret}.String()
}

// letIn joins a laptop to this computer.
func (d *desk) letIn(laptop *desk) {
	d.t.Helper()
	laptop.ask("/api/here/join", map[string]string{"code": d.code()})
	d.ask("/api/door/answer", map[string]any{"id": laptop.s.door.me.id, "yes": true})
	laptop.until("let in", func() bool { return laptop.farState() == farOn })
}

func TestControlFromAnotherComputer(t *testing.T) {
	main, laptop := newDesk(t, crewOfThree), newLaptop(t)
	var headers sync.Map
	real := main.s.door.mayUse
	main.s.door.mayUse = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for name := range r.Header {
			headers.Store(name, true)
		}
		real.ServeHTTP(w, r)
	})
	code := main.code()

	// Nobody gets anywhere before the person said yes.
	if c, out := laptop.call("POST", "/api/here/join", map[string]string{"code": "AAAA-BBBB-CCCC-DDDD"}, nil); c == 200 {
		t.Errorf("a made-up code works: %s", out)
	}
	laptop.ask("/api/here/join", map[string]string{"code": code})
	if st := main.door(); len(st.Knocks) != 1 || st.Knocks[0].Name != computerName() || len(st.Codes) != 0 || len(st.Guests) != 0 {
		t.Fatalf("after the code: %+v", st)
	}
	if s := laptop.farState(); s != farWaiting {
		t.Errorf("the laptop is %q", s)
	}
	if c, out := laptop.call("GET", "/api/state", nil, nil); c != http.StatusBadGateway {
		t.Errorf("before the yes: %d %.80s", c, out)
	}
	raw := laptop.s.remote.transport(main.s.door.me.id, func() string { return "127.0.0.1:" + strings.Split(laptop.s.remote.far.Addresses[0], ":")[1] })
	defer raw.CloseIdleConnections()
	straight := func(method, path string) int {
		r, _ := http.NewRequest(method, "https://far"+path, strings.NewReader("{}"))
		resp, err := raw.RoundTrip(r)
		main.must(err)
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	for _, path := range []string{"/", "/api/state", "/api/settings", "/link/take", "/api/screen/guards-1"} {
		if c := straight("GET", path); c != 403 && c != 405 {
			t.Errorf("a waiting computer gets %d for %s", c, path)
		}
	}

	// After it, the laptop has the phones, and nothing that is only for the owner.
	main.ask("/api/door/answer", map[string]any{"id": laptop.s.door.me.id, "yes": true})
	laptop.until("let in", func() bool { return laptop.farState() == farOn })
	_, out := laptop.call("GET", "/api/state", nil, nil)
	var st stateReply
	main.must(json.Unmarshal([]byte(out), &st))
	if len(st.Phones) != 3 || st.Phones[0].Name != "guards-1" || st.Door != nil {
		t.Errorf("the laptop sees %d phones, door %+v", len(st.Phones), st.Door)
	}
	if c, page := laptop.call("GET", "/", nil, nil); c != 200 || !strings.Contains(page, "main.js") {
		t.Errorf("the page from the laptop: %d", c)
	}
	for _, path := range []string{"/api/door", "/api/door/code", "/api/door/remove", "/api/quit", "/api/choose", "/api/here/join"} {
		if c := straight("POST", path); c != 404 && c != 405 {
			t.Errorf("another computer gets %d for %s", c, path)
		}
	}
	laptop.ask("/api/do", request{Action: "start", Only: []string{"guards-1"}})
	main.until("the phone starts", func() bool { f, on := main.s.phonesIn(On); return f != nil && len(on) == 1 })
	for _, name := range []string{"Authorization", "Cookie"} {
		if _, there := headers.Load(name); there {
			t.Errorf("the laptop passes on its %s", name)
		}
	}
	if g := main.door().Guests; len(g) != 1 || !g[0].Here || !g[0].Using {
		t.Errorf("the owner sees %+v", g)
	}
	if c, _ := laptop.call("GET", "/api/state", nil, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }); c != http.StatusForbidden {
		t.Errorf("another website reaches the phones through the laptop: %d", c)
	}

	// Removing cuts off even what is going on now.
	waits := make(chan int, 1)
	go func() {
		c, _ := laptop.call("GET", "/api/state?since="+jsonText(laptop.version()), nil, nil)
		waits <- c
	}()
	time.Sleep(200 * time.Millisecond)
	main.ask("/api/door/remove", map[string]string{"id": laptop.s.door.me.id})
	if c := <-waits; c == 200 {
		t.Error("a removed computer got one more answer")
	}
	laptop.until("removed", func() bool { return laptop.farState() == farNone })
	if note := laptop.here().Note; !strings.Contains(note, "no longer lets this computer in") {
		t.Errorf("the laptop says %q", note)
	}
	if _, out := laptop.call("GET", "/api/state", nil, nil); strings.Contains(out, "guards-1") {
		t.Error("a removed computer still sees the phones")
	}
}

func TestCodesWearOut(t *testing.T) {
	main, laptop := newDesk(t, crewOfThree), newLaptop(t)
	code := main.code()
	parsed, _ := parseCode(code)
	parsed.secret[0]++
	for range wrongCodes {
		if c, _ := laptop.call("POST", "/api/here/join", map[string]string{"code": parsed.String()}, nil); c == 200 {
			t.Fatal("a wrong code works")
		}
	}
	if c, out := laptop.call("POST", "/api/here/join", map[string]string{"code": code}, nil); c == 200 {
		t.Errorf("somebody can guess codes for ever: %s", out)
	}
	code = main.code()
	laptop.ask("/api/here/join", map[string]string{"code": code})
	if c, _ := newLaptop(t).call("POST", "/api/here/join", map[string]string{"code": code}, nil); c == 200 {
		t.Error("a code works twice")
	}
	main.ask("/api/door/answer", map[string]any{"id": laptop.s.door.me.id, "yes": false})
	laptop.until("refused", func() bool { return strings.Contains(laptop.here().Note, "did not let") })
	main.code()
	main.s.door.mu.Lock()
	main.s.door.invite.until = time.Now().Add(-time.Second)
	main.s.door.mu.Unlock()
	late := main.codeAt(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(main.s.door.port)))
	if c, _ := laptop.call("POST", "/api/here/join", map[string]string{"code": late}, nil); c == 200 {
		t.Error("a code works after its time")
	}
}

// cable passes connections on until it is pulled out. Then nothing comes
// through, and nobody is told, as with a real one.
type cable struct {
	ln     net.Listener
	to     string
	mu     sync.Mutex
	pulled bool
}

func newCable(t *testing.T, to string) *cable {
	var ln net.Listener
	var err error
	for port := doorPort + doorPorts - 1; port > doorPort; port-- { // a code can name only these
		if ln, err = net.Listen("tcp", fmt.Sprint("127.0.0.1:", port)); err == nil {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	c := &cable{ln: ln, to: to}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			a, err := ln.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", c.to)
			if err != nil {
				a.Close()
				continue
			}
			go c.pass(a, b)
			go c.pass(b, a)
		}
	}()
	return c
}

func (c *cable) pull(out bool) {
	c.mu.Lock()
	c.pulled = out
	c.mu.Unlock()
}

func (c *cable) pass(from, to net.Conn) {
	defer to.Close()
	defer from.Close()
	buf := make([]byte, 32<<10)
	for {
		n, err := from.Read(buf)
		for {
			c.mu.Lock()
			out := c.pulled
			c.mu.Unlock()
			if !out {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if n > 0 {
			if _, err := to.Write(buf[:n]); err != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func TestTheOtherComputerGoesAway(t *testing.T) {
	really, name := roadsHere, hostName
	t.Cleanup(func() { roadsHere, hostName = really, name })
	roadsHere = func() []road { // the laptop shall know no way but the cable
		return []road{{"Same network", netip.AddrFrom4([4]byte{255, 255, 255, 255})}}
	}
	// Nor by name: where the computer's own name resolves, it would lead
	// around the cable.
	hostName = func() (string, error) { return "", errors.New("no name") }
	main, laptop := newDesk(t, crewOfThree), newLaptop(t)
	main.ask("/api/door", map[string]bool{"on": true})
	main.s.door.mu.Lock()
	port := main.s.door.port
	main.s.door.mu.Unlock()
	wire := newCable(t, fmt.Sprint("127.0.0.1:", port))
	main.ask("/api/door/code", map[string]bool{})
	laptop.ask("/api/here/join", map[string]string{"code": main.codeAt(netip.MustParseAddrPort(wire.ln.Addr().String()))})
	main.ask("/api/door/answer", map[string]any{"id": laptop.s.door.me.id, "yes": true})
	laptop.until("through the cable", func() bool { return laptop.farState() == farOn })

	var since int64
	laptop.until("nothing is new", func() bool {
		if main.s.lent.gage.ready() == nil {
			laptop.version()
			return false
		}
		before := laptop.version()
		time.Sleep(200 * time.Millisecond)
		since = laptop.version()
		return since == before
	})
	type answer struct {
		code int
		took time.Duration
	}
	waits := make(chan answer, 1)
	began := time.Now()
	go func() {
		c, _ := laptop.call("GET", "/api/state?since="+jsonText(since), nil, nil)
		waits <- answer{c, time.Since(began)}
	}()
	time.Sleep(100 * time.Millisecond)
	wire.pull(true)
	select {
	case a := <-waits:
		if a.code != http.StatusBadGateway {
			t.Errorf("a page that waited for news gets %d after %v", a.code, a.took)
		}
	case <-time.After(5 * time.Second):
		t.Error("the page hangs when the cable is out")
	}
	laptop.until("away", func() bool { return laptop.farState() == farAway })
	if c, _ := laptop.call("GET", "/", nil, nil); c != http.StatusSeeOther {
		t.Errorf("the page of an away computer: %d", c)
	}
	if v := pageVersion(context.Background(), laptop.web.URL, laptop.s.key); v != version { // else opening Phonecrew again would fail
		t.Errorf("this computer's own Phonecrew seems gone too: %q", v)
	}
	wire.pull(false)
	laptop.until("back", func() bool { return laptop.farState() == farOn })
	if c, _ := laptop.call("GET", "/api/state", nil, nil); c != 200 {
		t.Errorf("after it came back: %d", c)
	}

	// Somebody else at the same address gets nothing.
	stranger, _ := loadIdentity(filepath.Join(t.TempDir(), "key"))
	asked := make(chan string, 10)
	fake := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { asked <- r.URL.Path }))
	fake.TLS = stranger.tls(func(string) error { return nil })
	fake.StartTLS()
	defer fake.Close()
	wire.pull(true)
	laptop.until("away again", func() bool { return laptop.farState() == farAway })
	main.ask("/api/door", map[string]bool{"on": false}) // or it would be found at its other doors
	laptop.s.remote.mu.Lock()
	laptop.s.remote.far.Addresses = []string{fake.Listener.Addr().String()}
	laptop.s.remote.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	if s := laptop.farState(); s != farAway {
		t.Errorf("a stranger counts as %q", s)
	}
	laptop.call("GET", "/api/state", nil, nil)
	select {
	case path := <-asked:
		t.Errorf("a stranger was asked for %s", path)
	default:
	}
}

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestOneComputerAtATime(t *testing.T) {
	main, first, second := newDesk(t, crewOfThree), newLaptop(t), newLaptop(t)
	main.letIn(first)
	first.call("GET", "/api/state", nil, nil)
	second.ask("/api/here/join", map[string]string{"code": main.code()})
	main.ask("/api/door/answer", map[string]any{"id": second.s.door.me.id, "yes": true})
	second.until("told that it is busy", func() bool { return second.farState() == farBusy })
	if c, _ := second.call("GET", "/api/state", nil, nil); c != http.StatusConflict {
		t.Errorf("two computers control the phones: %d", c)
	}
	second.ask("/api/here/take", map[string]any{})
	if c, _ := second.call("GET", "/api/state", nil, nil); c != 200 {
		t.Errorf("after taking over: %d", c)
	}
	if c, _ := first.call("GET", "/api/state", nil, nil); c != http.StatusConflict {
		t.Errorf("the first one still controls them: %d", c)
	}
	first.until("the first one is told", func() bool { return first.farState() == farBusy })
	second.ask("/api/here/leave", map[string]any{})
	if g := main.door().Guests; len(g) != 1 || g[0].ID != first.s.door.me.id {
		t.Errorf("after the second one left: %+v", g)
	}
	first.until("free again", func() bool { return first.farState() == farOn })
}

// Both sides find each other again after a restart, and a closed door stays closed.
func TestComputersRememberEachOther(t *testing.T) {
	main, laptop := newDesk(t, crewOfThree), newLaptop(t)
	main.letIn(laptop)
	main.s.door.close()
	laptop.until("away", func() bool { return laptop.farState() == farAway })
	if !main.door().On {
		t.Error("quitting forgets that the door was open")
	}
	main.s.door.begin()
	laptop.until("back", func() bool { return laptop.farState() == farOn })

	again, err := NewServer(context.Background(), laptop.s.file, 8700)
	main.must(err)
	defer again.close()
	defer again.quit()
	if again.door.me.id != laptop.s.door.me.id || !again.remote.controls() {
		t.Error("a laptop that restarts has to be joined again")
	}
	main.ask("/api/door", map[string]bool{"on": false})
	laptop.until("shut out", func() bool { return laptop.farState() == farAway })
	if at := laptop.here().Far.Address; at == "" {
		t.Error("no address to show")
	}
}

// Live pictures and touches go through the door too.
func TestLivePhoneFromAnotherComputer(t *testing.T) {
	main, laptop := newWebDesk(t), newLaptop(t)
	main.must(main.finish(request{Action: "start", Only: []string{"guards-1"}}))
	main.letIn(laptop)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	page := http.Header{"Authorization": {"Bearer " + laptop.s.key}, "Origin": {laptop.web.URL}}
	ws, _, err := websocket.Dial(ctx, strings.Replace(laptop.web.URL, "http", "ws", 1)+"/api/film/guards-1", &websocket.DialOptions{HTTPHeader: page})
	main.must(err)
	defer ws.CloseNow()
	ws.SetReadLimit(8 << 20)
	kind, picture, err := ws.Read(ctx)
	main.must(err)
	if kind != websocket.MessageBinary || !bytes.HasPrefix(picture, []byte("\xff\xd8")) {
		t.Fatalf("no picture but %.20q", picture)
	}
	main.ask("/api/door/remove", map[string]string{"id": laptop.s.door.me.id})
	began := time.Now()
	for err == nil {
		_, _, err = ws.Read(ctx)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("a removed computer kept its live picture for %v", took)
	}
}

func TestLinkTakeRequiresControlPermission(t *testing.T) {
	main, controller, lender, user, second := newDesk(t, crewOfThree), newLaptop(t), newHelper(t), newLaptop(t), newLaptop(t)
	main.letIn(controller)
	if c, _ := controller.call("GET", "/api/state", nil, nil); c != http.StatusOK {
		t.Fatalf("controller initial state: %d", c)
	}

	main.lends(lender, false)
	user.ask("/api/computers/join", map[string]string{"code": main.code(), "for": forUsing})
	main.ask("/api/door/answer", map[string]any{"id": user.s.door.me.id, "yes": true})
	second.ask("/api/here/join", map[string]string{"code": main.code()})
	main.ask("/api/door/answer", map[string]any{"id": second.s.door.me.id, "yes": true})
	second.until("told that it is busy", func() bool { return second.farState() == farBusy })

	main.s.door.mu.Lock()
	at := fmt.Sprintf("127.0.0.1:%d", main.s.door.port)
	main.s.door.mu.Unlock()

	callTake := func(peer *desk) int {
		t.Helper()
		tr := &http.Transport{DisableKeepAlives: true, DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialFar(ctx, peer.s.door.me.pinned(main.s.door.me.id), at)
		}}
		defer tr.CloseIdleConnections()
		req, err := http.NewRequest("POST", "https://far/link/take", nil)
		main.must(err)
		resp, err := tr.RoundTrip(req)
		main.must(err)
		resp.Body.Close()
		return resp.StatusCode
	}

	for name, peer := range map[string]*desk{"lender": lender, "user": user} {
		if code := callTake(peer); code != http.StatusForbidden {
			t.Errorf("%s POST /link/take = %d, want 403", name, code)
		}
		main.s.door.mu.Lock()
		using := main.s.door.using
		main.s.door.mu.Unlock()
		if using != controller.s.door.me.id {
			t.Errorf("%s changed active controller to %q, want %q", name, using, controller.s.door.me.id)
		}
	}

	if code := callTake(second); code != http.StatusOK {
		t.Errorf("second controller POST /link/take = %d, want 200", code)
	}
	main.s.door.mu.Lock()
	using := main.s.door.using
	main.s.door.mu.Unlock()
	if using != second.s.door.me.id {
		t.Errorf("after valid controller take, using = %q, want %q", using, second.s.door.me.id)
	}
}
