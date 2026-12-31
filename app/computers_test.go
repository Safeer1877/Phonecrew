package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/mingo023/zoes-device/device"
)

// newHelper is a computer without a setup that can run phones. In these tests
// it is the same computer once more, with a folder of its own.
func newHelper(t *testing.T, able ...string) *desk {
	t.Helper()
	oneMachine.Store(true)
	t.Cleanup(func() { oneMachine.Store(false) })
	d := &desk{rig: &rig{t: t}}
	var err error
	d.s, err = NewServer(context.Background(), filepath.Join(t.TempDir(), "fleet.yaml"), 8700)
	d.must(err)
	w := Welcome{IPhone: Ready{Do: "Get Xcode."}, Android: Ready{Do: "Get Android."}, Web: Ready{Do: "Get a browser."}}
	for _, kind := range able {
		switch kind {
		case "ios":
			w.IPhone = Ready{OK: true}
		case "android":
			w.Android = Ready{OK: true}
		case "web":
			w.Web = Ready{OK: true}
		}
	}
	d.s.lent.gage.can, d.s.lent.gage.canAt = &w, time.Now().Add(time.Hour)
	d.s.reload()
	d.web = httptest.NewServer(d.s.handler())
	t.Cleanup(func() {
		d.s.lent.off(context.Background(), true)
		d.s.quit()
		d.s.close()
		d.web.Close()
	})
	return d
}

// lends makes helper run phones for main. The code is main's, or with called
// the helper's.
func (d *desk) lends(helper *desk, called bool) computerState {
	d.t.Helper()
	if called {
		d.ask("/api/computers/join", map[string]string{"code": helper.code(), "for": forUsing})
		helper.ask("/api/door/answer", map[string]any{"id": d.s.door.me.id, "yes": true})
	} else {
		helper.ask("/api/computers/join", map[string]string{"code": d.code(), "for": forLending})
		d.ask("/api/door/answer", map[string]any{"id": helper.s.door.me.id, "yes": true})
	}
	d.until("the computer is there", func() bool { all := d.computers(); return len(all) == 2 && all[1].State == computerOn })
	return d.computers()[1]
}

func (d *desk) look() stateReply {
	d.t.Helper()
	_, out := d.call("GET", "/api/state", nil, nil)
	var st stateReply
	d.must(json.Unmarshal([]byte(out), &st))
	return st
}

func (d *desk) computers() []computerState { d.t.Helper(); return d.look().Computers }

const farCrew = `groups:
  - {name: guards, platform: ios, count: 2, app: crew, computer: "%s", flow: clock-in.yaml, accounts: [{username: g1, password: a}, {username: g2, password: b}]}
  - {name: bosses, platform: android, count: 1, app: crew, computer: "%s", flow: approve.yaml, accounts: [{username: b1, password: c}]}
`

// Phones from before the first computer joined are counted where they are.
func TestCountAfterJoining(t *testing.T) {
	main := newDesk(t, crewOfThree)
	main.must(main.finish(request{Action: "start"}))
	main.must(main.finish(request{Action: "stop", Only: []string{main.s.fleet.c.phones[0].Name}}))
	main.lends(newHelper(t, "ios", "android"), false)
	main.s.refresh()
	count := func(why string) {
		t.Helper()
		if all := main.computers(); all[0].On != 2 || all[0].Phones != 3 || all[1].On != 0 || all[1].Phones != 0 {
			t.Errorf("%s, 2 of 3 phones are on here, and the control room says %d of %d here and %d of %d there", why, all[0].On, all[0].Phones, all[1].On, all[1].Phones)
		}
	}
	count("at first")
	h := main.s.fleet.homes
	main.must(h.forget(main.s.fleet.c.phones[1].Name)) // as if an older version had started it
	count("with one that nobody wrote down")
}

// A phone that ran before the first computer joined is switched off here when
// its group moves there, so it doesn't go on unseen.
func TestMoveToTheFirstComputer(t *testing.T) {
	main := newDesk(t, crewOfThree)
	main.must(main.finish(request{Action: "start"}))
	c := main.lends(newHelper(t, "ios", "android"), false)
	main.setup(strings.ReplaceAll(farCrew, "%s", c.Name))
	main.must(main.finish(request{Action: "start"}))
	all, err := filepath.Glob(filepath.Join(main.state, "ios", "*"))
	main.must(err)
	for _, one := range all {
		if data, _ := os.ReadFile(one); strings.HasPrefix(string(data), "Booted ") && !strings.Contains(one, "phonecrew.lent.") {
			t.Errorf("%s is still on here", filepath.Base(one))
		}
	}
	main.s.refresh()
	if all := main.computers(); all[0].On != 0 || all[0].Phones != 0 || all[1].On != 3 || all[1].Phones != 3 {
		t.Errorf("the control room says %d of %d here and %d of %d there", all[0].On, all[0].Phones, all[1].On, all[1].Phones)
	}
}

// A computer that was just allowed gets a moment to answer before the page says
// that it can't be reached.
func TestNewComputerConnects(t *testing.T) {
	main := newDesk(t, crewOfThree)
	main.s.others.are([]member{{id: "far", name: "Laptop", reach: func(context.Context) (net.Conn, error) { return nil, errAway }}})
	if c := main.computers()[1]; c.State != computerComing || len(c.Problems) > 0 {
		t.Errorf("at first it is %q with the problems %q", c.State, c.Problems)
	}
	h := main.s.others.of("far")
	h.mu.Lock()
	h.added = time.Now().Add(-awayAfter)
	h.mu.Unlock()
	if c := main.computers()[1]; c.State != computerAway || len(c.Problems) != 1 {
		t.Errorf("later it is %q with the problems %q", c.State, c.Problems)
	}
}

// Everything that people do with phones works on those of another computer,
// whichever of the two made the connection.
func TestPhonesOnAnotherComputer(t *testing.T) {
	for _, called := range []bool{false, true} {
		t.Run(map[bool]string{false: "it came by itself", true: "this one called"}[called], func(t *testing.T) {
			main := newDesk(t, crewOfThree)
			t.Cleanup(func() {
				if t.Failed() {
					t.Log(strings.Join(main.s.log.list(0), "\n"))
				}
			})
			helper := newHelper(t, "ios", "android")
			c := main.lends(helper, called)
			main.setup(strings.ReplaceAll(farCrew, "%s", c.Name))

			main.must(main.finish(request{Action: "run", Start: true}))
			var names []string
			for _, v := range main.visits {
				names = append(names, v.user+" "+v.ip)
			}
			slices.Sort(names)
			if got := strings.Join(names, ", "); got != "b1 10.77.2.1, g1 10.77.1.1, g2 10.77.1.2" {
				t.Errorf("the backend saw %s", got)
			}
			for _, p := range main.s.fleet.c.phones {
				if at := main.s.fleet.home(p); at != c.ID {
					t.Errorf("%s lives on %q", p.Name, at)
				}
			}
			if on, _ := filepath.Glob(filepath.Join(main.state, "ios", "*phonecrew.lent.guards-*")); len(on) != 2 {
				t.Errorf("iPhones there: %v", on)
			}
			main.s.refresh()
			st := main.look()
			for _, p := range st.Phones {
				if p.State != On || p.Computer != c.Name {
					t.Errorf("%s is %s on %q", p.Name, p.State, p.Computer)
				}
			}
			if far := st.Computers[1]; far.On != 3 || far.Phones != 3 || st.Computers[0].Phones != 0 {
				t.Errorf("the control room shows %+v", st.Computers)
			}
			helper.until("it knows of them", func() bool { l := helper.look().Lent; return l != nil && l.On == 3 && l.Phones == 3 && l.Here })

			// A live screen, with fingers.
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			guard := main.s.fleet.c.phones[0]
			sess, err := main.s.fleet.device(guard).(*farDevice).openScreen(ctx, guard)
			main.must(err)
			main.must(sess.Touch(ctx, device.Touch{Phase: device.Down, X: .5, Y: .25}))
			main.must(sess.Type(ctx, "hello"))
			main.until("the touch arrives", func() bool {
				return slices.ContainsFunc(main.inputs.all(), func(l string) bool { return strings.HasSuffix(l, "type hello") })
			})
			things, err := sess.UI(ctx)
			main.must(err)
			if len(things) != 2 || things[0].Label != "Clock in" || things[0].Frame.X != .4 {
				t.Errorf("on the screen: %+v", things)
			}
			film, err := sess.OpenStream(ctx, device.StreamOptions{})
			main.must(err)
			select {
			case f := <-film.Frames():
				if len(f.Data) != 20 {
					t.Errorf("a frame of %d bytes", len(f.Data))
				}
			case <-ctx.Done():
				t.Error("no picture")
			}
			film.Close()
			sess.Close()

			// Errors keep their words and what is known about them.
			err = main.finish(request{Action: "run", file: filepath.Join(main.c.dir, "fail.yaml"), Only: []string{"guards-1"}})
			if err == nil || !strings.Contains(err.Error(), "guards-1") {
				t.Errorf("a script that fails there: %v", err)
			}
			main.must(main.finish(request{Action: "stop"}))
			if err := main.s.fleet.device(guard).Launch(ctx, guard); !errors.Is(err, errNotRunning) {
				t.Errorf("a phone that is off: %v", err)
			}
			main.must(main.finish(request{Action: "erase"}))
			if left, _ := main.s.fleet.device(guard).State(ctx, guard); left != Off {
				t.Errorf("after deleting: %s", left)
			}
		})
	}
}

// Without a wish in the setup, a new phone goes where most room is, and stays
// there. When its computer is gone, only its own phones wait for it.
func TestPlacesAndAbsence(t *testing.T) {
	main := newDesk(t, crewOfThree)
	helper := newHelper(t, "ios")
	comesBack = 300 * time.Millisecond
	t.Cleanup(func() { comesBack = 45 * time.Second })

	// Phones from before stay where they are.
	main.must(main.finish(request{Action: "start", Only: []string{"guards-1"}}))
	c := main.lends(helper, false)
	main.memory = func(context.Context) (Memory, error) { return Memory{FreePercent: 21}, nil } // as good as full
	at := func() string {
		var out []string
		for _, p := range main.s.fleet.c.phones {
			home, known := main.s.homes.of(p.Name)
			out = append(out, map[bool]string{true: "there", false: "here"}[home == c.ID]+map[bool]string{false: "?", true: ""}[known])
		}
		return strings.Join(out, " ")
	}
	main.s.fleet.memory = main.memory
	gage := helper.s.lent.gage
	for busy := true; busy; time.Sleep(10 * time.Millisecond) {
		gage.mu.Lock()
		if busy = gage.busy; !busy {
			gage.last.Free, gage.at = 90, time.Now().Add(time.Hour)
		}
		gage.mu.Unlock()
	}
	main.until("it says so", func() bool { return main.computers()[1].Free == 90 })
	main.must(main.finish(request{Action: "start", Only: []string{"guards"}}))
	if got := at(); got != "here there here?" {
		t.Errorf("the phones live %s", got)
	}

	// A break is for new starts only.
	id := map[string]any{"id": c.ID, "on": true}
	main.ask("/api/computers/pause", id)
	main.until("the break shows", func() bool { return main.computers()[1].Paused && helper.look().Lent.Paused })
	main.must(main.finish(request{Action: "stop", Only: []string{"guards-2"}}))
	if err := main.finish(request{Action: "start", Only: []string{"guards-2"}}); err == nil || !strings.Contains(err.Error(), "takes a break") {
		t.Errorf("during a break: %v", err)
	}
	id["on"] = false
	main.ask("/api/computers/pause", id)
	main.must(main.finish(request{Action: "start", Only: []string{"guards-2"}}))

	// Gone, and back again.
	main.ask("/api/door", map[string]bool{"on": false})
	main.until("away", func() bool { return main.computers()[1].State == computerAway })
	if p := main.computers()[1].Problems; len(p) != 1 || !strings.Contains(p[0], "can't come in") {
		t.Errorf("the problem: %v", p)
	}
	main.s.refresh()
	for _, p := range main.look().Phones[:2] {
		if want := map[string]State{"guards-1": On, "guards-2": Away}[p.Name]; p.State != want {
			t.Errorf("%s is %s", p.Name, p.State)
		}
	}
	err := main.finish(request{Action: "launch", Only: []string{"guards"}})
	if err == nil || !strings.Contains(err.Error(), "1 of") {
		t.Errorf("while one computer is away: %v", err)
	}
	main.ask("/api/door", map[string]bool{"on": true})
	main.until("back", func() bool { return main.computers()[1].State == computerOn })
	main.s.refresh()
	if s := main.look().Phones[1]; s.State != On {
		t.Errorf("after coming back, %s is %s", s.Name, s.State)
	}
	main.must(main.finish(request{Action: "launch", Only: []string{"guards"}}))

	// A group that goes to another computer starts anew there.
	main.setup(strings.ReplaceAll(farCrew, "%s", thisComputer))
	main.s.fleet.memory = func(context.Context) (Memory, error) { return Memory{FreePercent: 80}, nil }
	main.must(main.finish(request{Action: "start", Only: []string{"guards"}}))
	if got := at(); got != "here here here?" {
		t.Errorf("after moving, the phones live %s", got)
	}
	helper.until("the old one is off", func() bool { return helper.look().Lent.On == 0 })

	// Whoever ends it, both know.
	helper.ask("/api/computers/remove", map[string]string{"id": main.s.door.me.id})
	main.until("it ended", func() bool { return len(main.computers()) == 1 })
	helper.until("it ended", func() bool { l := helper.look().Lent; return l != nil && l.Gone })
	helper.ask("/api/lent/clear", struct{}{})
	if l := helper.look().Lent; l != nil {
		t.Errorf("after deleting what was left: %+v", l)
	}
}

// Browser phones there are real ones: they sign in on the website through this
// computer, follow each other, and show themselves live.
func TestBrowserPhonesOnAnotherComputer(t *testing.T) {
	for _, called := range []bool{false, true} {
		t.Run(map[bool]string{false: "it came by itself", true: "this one called"}[called], func(t *testing.T) {
			main := newWebDesk(t)
			t.Cleanup(func() {
				if t.Failed() {
					t.Log(strings.Join(main.s.log.list(0), "\n"))
				}
			})
			helper := newHelper(t, "web")
			c := main.lends(helper, called)
			for _, p := range main.s.fleet.c.phones {
				main.must(main.s.homes.set(p.Name, c.ID))
			}
			main.must(main.finish(request{Action: "run", Script: "check:sign-in", Start: true}))
			main.must(main.finish(request{Action: "run", Script: "check:signed-in"}))
			first, second := main.s.fleet.c.phones[0], main.s.fleet.c.phones[1]
			if main.s.fleet.home(first) != c.ID {
				t.Fatal("it is not there")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			for i, p := range []*Phone{first, second} {
				tab, err := main.fleetTab(p.Name)
				main.must(err)
				var shows string
				main.must(tab.run(ctx, "document.body.innerText", &shows))
				if want := []string{"ann", "bob"}[i]; !strings.Contains(shows, want) {
					t.Errorf("%s shows %.200q", p.Name, shows)
				}
			}

			film := func() {
				ws, _, err := websocket.Dial(ctx, strings.Replace(main.web.URL, "http", "ws", 1)+"/api/film/guards-1", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + main.s.key}}})
				main.must(err)
				defer ws.CloseNow()
				ws.SetReadLimit(8 << 20)
				_, picture, err := ws.Read(ctx)
				main.must(err)
				if !bytes.HasPrefix(picture, []byte("\xff\xd8")) {
					t.Errorf("no picture but %.20q", picture)
				}
			}
			film()

			// Both are in use, and the way to them breaks. It is found again, and what
			// is done then still reaches the second one.
			main.s.live.follow("guards-1", []string{"guards-2"})
			press := func() {
				sess, release, err := main.s.live.open(ctx, "guards-1")
				main.must(err)
				defer release()
				main.must(sess.Press(ctx, device.Home))
				for {
					crews := main.s.live.state()
					if len(crews) == 1 && len(crews[0].Coming) == 0 && len(crews[0].Behind) == 0 {
						return
					}
					if err := pause(ctx, 50*time.Millisecond); err != nil {
						t.Fatalf("after a press: %+v", crews)
					}
				}
			}
			press()
			for _, p := range []*Phone{first, second} {
				tab, err := main.fleetTab(p.Name)
				main.must(err)
				tab.close()
				<-tab.ended
			}
			film()
			press()
			main.s.live.follow("guards-1", nil)

			// Its browser goes on while this computer is not there, and is found again.
			main.must(main.finish(request{Action: "stop", Only: []string{"guards-2"}}))
			main.s.refresh()
			if st := main.look(); st.Phones[0].State != On || st.Phones[1].State != Off || st.Computers[1].On != 1 {
				t.Errorf("states %s and %s, %d on there", st.Phones[0].State, st.Phones[1].State, st.Computers[1].On)
			}
			main.must(main.finish(request{Action: "start"}))
			main.must(main.finish(request{Action: "run", Script: "check:signed-in"})) // what it knew is on the other computer's disk
		})
	}
}

// setup writes the groups of a setup and opens it.
func (d *desk) setup(groups string) {
	d.t.Helper()
	file := filepath.Join(d.c.dir, "fleet.yaml")
	text, err := os.ReadFile(file)
	d.must(err)
	before, _, _ := strings.Cut(string(text), "groups:")
	d.must(os.WriteFile(file, []byte(before+groups), 0o600))
	d.s.reload()
	d.s.mu.Lock()
	defer d.s.mu.Unlock()
	if d.s.problem != "" {
		d.t.Fatal(d.s.problem)
	}
	d.s.fleet.memory = d.memory
}

func (n *notes) all() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.lines)
}

// A computer whose door is another one since a restart is found there.
func TestSearch(t *testing.T) {
	late := &net.OpError{Op: "dial", Err: os.ErrDeadlineExceeded}
	for _, c := range []struct {
		name  string
		at    string           // where it is
		wrong map[string]error // what others say, errStranger if not named
		asks  int
	}{
		{"where it was", "10.0.0.1:8702", nil, 1},
		{"at its second address", "10.0.0.2:8702", nil, 2},
		{"at another door", "10.0.0.1:8703", nil, 4},
		{"asleep", "", map[string]error{"10.0.0.1": late, "10.0.0.2": late}, 2},
		{"behind a firewall", "", map[string]error{"10.0.0.1:8701": late, "10.0.0.2": late}, 3},
		{"not there", "", nil, 16},
	} {
		asks := 0
		err := search([]string{"10.0.0.1:8702", "10.0.0.2:8702"}, func(place string) error {
			asks++
			host, _, _ := net.SplitHostPort(place)
			if place == c.at {
				return nil
			}
			return cmp.Or(c.wrong[place], c.wrong[host], errStranger)
		})
		if (err == nil) != (c.at != "") || asks != c.asks {
			t.Errorf("%s: %v after %d questions", c.name, err, asks)
		}
	}
}

func TestSpeedOverComputers(t *testing.T) {
	main, helper := newDesk(t, crewOfThree), newHelper(t, "ios", "android")
	c := main.lends(helper, false)
	main.setup(strings.ReplaceAll(farCrew, "%s", c.Name))
	main.must(main.finish(request{Action: "speed"}))
	st := main.look()
	if len(st.Speed) != 4 || st.Speed[2].Phones != 3 || !strings.Contains(st.Result.Note, "those of the busiest one") {
		t.Errorf("measured %v, %+v", st.Speed, st.Result)
	}
	for _, p := range st.Phones {
		if p.Computer != c.Name || p.State != On {
			t.Errorf("%s is %s on %q", p.Name, p.State, p.Computer)
		}
	}
	if says := main.s.describe(); !strings.Contains(says, "on the computer "+c.Name) || !strings.Contains(says, "Computer "+c.Name+": on, 3 of its 3 phones on") {
		t.Errorf("an AI is told:\n%s", says)
	}
}

// A phone that no computer has the tools for says what is missing, breaks
// nothing else, and finds its place once such a computer is there.
func TestNoComputerForIt(t *testing.T) {
	main, helper := newDesk(t, crewOfThree), newHelper(t, "android")
	c := main.lends(helper, false)
	main.setup(strings.ReplaceAll(farCrew, `computer: "%s", `, ""))
	path := os.Getenv("PATH")
	tools := t.TempDir() // all but Apple's
	for _, name := range fakeTools {
		if name != "xcrun" {
			installFakeTool(t, tools, name)
		}
	}
	filtered := []string{tools}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" || dir == fakeBinDir {
			continue
		}
		if fakeFileExists(filepath.Join(dir, "xcrun")) || fakeFileExists(filepath.Join(dir, "xcrun.exe")) {
			continue
		}
		filtered = append(filtered, dir)
	}
	t.Setenv("PATH", strings.Join(filtered, string(os.PathListSeparator)))
	if err := main.finish(request{Action: "start"}); err == nil {
		t.Error("iPhones without a Mac")
	}
	main.s.refresh()
	st := main.look()
	if st.Problem != "" || !strings.Contains(st.Phones[0].Note, "iPhones run on a Mac only") || st.Phones[0].State != Off {
		t.Errorf("problem %q, %+v", st.Problem, st.Phones[0])
	}
	if p := st.Phones[2]; p.State != On {
		t.Errorf("the Android phone: %+v", p)
	}
	main.must(main.finish(request{Action: "stop"}))

	t.Setenv("PATH", path)
	helper.s.lent.gage.mu.Lock()
	helper.s.lent.gage.can = &Welcome{IPhone: Ready{OK: true}, Android: Ready{OK: true}}
	helper.s.lent.gage.mu.Unlock()
	main.until("it can run iPhones", func() bool { r := main.computers()[1].Ready; return r != nil && r.IPhone.OK })
	main.memory = func(context.Context) (Memory, error) { return Memory{FreePercent: 21}, nil }
	main.s.fleet.memory = main.memory
	main.must(main.finish(request{Action: "start"}))
	if at := main.s.fleet.home(main.s.fleet.c.phones[0]); at != c.ID {
		t.Errorf("the iPhone lives on %q", at)
	}
}

func TestHelperParkHeaderLimits(t *testing.T) {
	runCase := func(t *testing.T, wait time.Duration, send func(net.Conn)) {
		t.Helper()
		d := newLaptop(t)
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })

		var first atomic.Bool
		closed := make(chan error, 1)
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				if !first.CompareAndSwap(false, true) {
					conn.Close()
					continue
				}
				go func() {
					defer conn.Close()
					br := bufio.NewReader(conn)
					if _, err := http.ReadRequest(br); err != nil {
						closed <- err
						return
					}
					if _, err := io.WriteString(conn, switched); err != nil {
						closed <- err
						return
					}
					send(conn)
					conn.SetReadDeadline(time.Now().Add(wait))
					_, err := conn.Read(make([]byte, 16))
					closed <- err
				}()
			}
		}()

		ctx, cancel := context.WithCancel(d.s.base)
		defer cancel()
		h := &helper{
			id:    "peer",
			label: "Peer",
			all:   d.s.others,
			reach: func(ctx context.Context) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", ln.Addr().String())
			},
			end:     cancel,
			ctx:     ctx,
			open:    map[net.Conn]bool{},
			ports:   map[int]time.Time{},
			here:    true,
			last:    &pulse{Link: lendVersion},
			waiting: make(chan net.Conn, 1),
		}
		go h.park()

		err = <-closed
		if err == nil {
			t.Fatal("expected peer to close connection")
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			t.Fatalf("helper.park kept connection open until test timeout: %v", err)
		}
	}

	t.Run("oversized header", func(t *testing.T) {
		runCase(t, time.Second, func(conn net.Conn) {
			go conn.Write(bytes.Repeat([]byte("9"), 100<<10))
		})
	})

	t.Run("stalled partial header", func(t *testing.T) {
		runCase(t, dialLimit+2*time.Second, func(conn net.Conn) {
			io.WriteString(conn, "80")
		})
	})
}

func TestWorkshopServeDrainsStaleCalls(t *testing.T) {
	parkCall := func(t *testing.T, w *workshop) net.Conn {
		t.Helper()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		srv := &http.Server{Handler: w}
		go srv.Serve(ln)
		t.Cleanup(func() { srv.Close() })

		conn, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", ln.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		conn, err = takeOver(context.Background(), conn, "/lend/calls")
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(time.Second)
		for len(w.calls) == 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		return conn
	}

	assertClosed := func(t *testing.T, w *workshop, conn net.Conn) {
		t.Helper()
		if got := len(w.calls); got != 0 {
			t.Fatalf("len(w.calls) = %d, want 0", got)
		}
		conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		_, err := conn.Read(make([]byte, 1))
		if err == nil {
			t.Fatal("expected stale call connection to be closed")
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			t.Fatalf("stale call connection remained open: %v", err)
		}
	}

	t.Run("disconnect", func(t *testing.T) {
		d := newLaptop(t)
		d.s.lent.serve("hostA", "Host A")
		peer := parkCall(t, d.s.lent)
		d.s.lent.serve("", "")
		assertClosed(t, d.s.lent, peer)
	})

	t.Run("host switch", func(t *testing.T) {
		d := newLaptop(t)
		d.s.lent.serve("hostA", "Host A")
		peer := parkCall(t, d.s.lent)
		d.s.lent.serve("hostB", "Host B")
		assertClosed(t, d.s.lent, peer)
	})
}

type wakeCountingDevice struct {
	noDevice
	holds atomic.Int32
}

func (d *wakeCountingDevice) Use(context.Context, *Phone) (func(), error) {
	d.holds.Add(1)
	return func() { d.holds.Add(-1) }, nil
}

func (d *wakeCountingDevice) ID(context.Context, *Phone) (string, error) {
	return "fake-1", nil
}

func (d *wakeCountingDevice) State(context.Context, *Phone) (State, error) {
	return On, nil
}

func (d *wakeCountingDevice) Down(context.Context, *Phone, bool) error {
	return nil
}

func TestWorkshopLiveReleasesWakeLockOnDisconnect(t *testing.T) {
	runCase := func(t *testing.T, trigger func(w *workshop, cancelBase context.CancelFunc)) {
		t.Helper()
		d := newLaptop(t)
		w := d.s.lent
		fake := &wakeCountingDevice{}
		p := &Phone{Name: "p1", Platform: "android", Engine: "emulator"}
		w.screens = []device.Backend{shelf{platform: device.Android, inputs: &notes{}}}
		w.serve("hostA", "Host A")
		w.mu.Lock()
		w.f = &Fleet{
			c:     &Config{},
			homes: &homes{},
			tell:  func(*Phone, string) {},
			devices: map[string]Device{
				"ios":      noDevice{},
				"emulator": fake,
				"redroid":  noDevice{},
				"web":      noDevice{},
			},
		}
		w.phones = map[string]lentPhone{"p1": {Phone: p, said: time.Now()}}
		w.mu.Unlock()

		baseCtx, cancelBase := context.WithCancel(context.Background())
		defer cancelBase()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		srv := &http.Server{
			Handler:     w,
			BaseContext: func(net.Listener) context.Context { return baseCtx },
		}
		go srv.Serve(ln)
		defer srv.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		ws, _, err := websocket.Dial(ctx, "ws://"+ln.Addr().String()+"/lend/live?phone=p1", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer ws.CloseNow()
		if _, _, err := ws.Read(ctx); err != nil {
			t.Fatal(err)
		}
		if got := fake.holds.Load(); got != 1 {
			t.Fatalf("holds while connected = %d, want 1", got)
		}
		w.mu.Lock()
		liveCount := len(w.lives)
		w.mu.Unlock()
		if liveCount != 1 {
			t.Fatalf("len(w.lives) while connected = %d, want 1", liveCount)
		}

		// Keep client socket silently open while disconnecting the host or cancelling BaseContext.
		trigger(w, cancelBase)

		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			w.mu.Lock()
			n := len(w.lives)
			w.mu.Unlock()
			if fake.holds.Load() == 0 && n == 0 {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		w.mu.Lock()
		n := len(w.lives)
		w.mu.Unlock()
		t.Fatalf("wake lock or session leaked after disconnect: holds=%d lives=%d", fake.holds.Load(), n)
	}

	t.Run("host disconnect", func(t *testing.T) {
		runCase(t, func(w *workshop, _ context.CancelFunc) {
			w.serve("", "")
		})
	})

	t.Run("base context cancel", func(t *testing.T) {
		runCase(t, func(_ *workshop, cancelBase context.CancelFunc) {
			cancelBase()
		})
	})
}

func setupMockDevTools(t *testing.T, w *workshop, name string, handler func(*websocket.Conn)) *Phone {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(rw, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		handler(ws)
	}))
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &Config{dir: t.TempDir()}
	wp := &Phone{Name: name, Platform: "web", Engine: "web"}
	wd := newWeb(cfg)
	dir := wd.dir(cfg.deviceName(wp))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	readyLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer readyLn.Close()
	cmd := exec.Command(os.Args[0], readyLn.Addr().String(), "--user-data-dir="+dir)
	cmd.Env = append(os.Environ(), partVar+"=child")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	readyConn, err := readyLn.Accept()
	if err != nil {
		t.Fatal(err)
	}
	readyConn.Close()
	if err := os.WriteFile(filepath.Join(dir, "phonecrew.pid"), []byte(fmt.Sprint(cmd.Process.Pid)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "DevToolsActivePort"), []byte(port+"\n/devtools/browser/test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	w.f = &Fleet{
		c:         cfg,
		homes:     &homes{},
		tell:      func(*Phone, string) {},
		boots:     make(chan struct{}, 2),
		installed: &sync.Map{},
		admit:     &admission{},
		devices: map[string]Device{
			"ios":      noDevice{},
			"emulator": &wakeCountingDevice{},
			"redroid":  noDevice{},
			"web":      wd,
		},
	}
	w.phones[wp.Name] = lentPhone{Phone: wp, said: time.Now()}
	w.mu.Unlock()
	return wp
}

func TestRevokingLendingClosesHijackedConnections(t *testing.T) {
	openAll := func(t *testing.T, w *workshop, dial func(context.Context) (net.Conn, error), rt http.RoundTripper) (queued, active net.Conn, liveWS, dtWS *websocket.Conn) {
		t.Helper()
		p1 := &Phone{Name: "p1", Platform: "android", Engine: "emulator"}
		w.screens = []device.Backend{shelf{platform: device.Android, inputs: &notes{}}}
		setupMockDevTools(t, w, "web-1", func(ws *websocket.Conn) {
			ctx := context.Background()
			for {
				typ, data, err := ws.Read(ctx)
				if err != nil {
					return
				}
				if err := ws.Write(ctx, typ, data); err != nil {
					return
				}
			}
		})
		w.mu.Lock()
		w.phones["p1"] = lentPhone{Phone: p1, said: time.Now()}
		w.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		w.drainCalls()
		rawQueued, err := dial(ctx)
		if err != nil {
			t.Fatal(err)
		}
		queued, err = takeOver(ctx, rawQueued, "/lend/calls")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { queued.Close() })

		rawActive, err := dial(ctx)
		if err != nil {
			t.Fatal(err)
		}
		active, err = takeOver(ctx, rawActive, "/lend/calls")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { active.Close() })

		// Pop one connection from w.calls via w.way so it is actively bridged, not just queued.
		deadline := time.Now().Add(time.Second)
		for len(w.calls) < 2 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		probeDone := make(chan struct{})
		var probeWG sync.WaitGroup
		type acked struct {
			idx int
		}
		ackedCh := make(chan acked, 2)
		startAck := func(idx int, c net.Conn) {
			probeWG.Add(1)
			go func() {
				defer probeWG.Done()
				br := bufio.NewReader(c)
				for {
					select {
					case <-probeDone:
						return
					default:
					}
					_ = c.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
					line, err := br.ReadString('\n')
					if err != nil {
						var ne net.Error
						if errors.As(err, &ne) && ne.Timeout() {
							continue
						}
						return
					}
					_ = c.SetReadDeadline(time.Time{})
					if _, err := io.WriteString(c, line); err == nil {
						ackedCh <- acked{idx}
					}
					return
				}
			}()
		}
		startAck(0, queued)
		startAck(1, active)
		var bridged net.Conn
		var hit acked
		probeDeadline := time.Now().Add(2 * time.Second)
		for i := 0; i < 32 && time.Now().Before(probeDeadline); i++ {
			wayCh := make(chan net.Conn, 1)
			go func() { wayCh <- w.way(9090) }()
			select {
			case hit = <-ackedCh:
				bridged = <-wayCh
			case c := <-wayCh:
				if c != nil {
					bridged = c
					select {
					case hit = <-ackedCh:
					case <-time.After(300 * time.Millisecond):
						bridged.Close()
						bridged = nil
					}
				}
			}
			if bridged != nil {
				break
			}
		}
		close(probeDone)
		_ = queued.SetReadDeadline(time.Now().Add(-time.Second))
		_ = active.SetReadDeadline(time.Now().Add(-time.Second))
		probeWG.Wait()
		_ = queued.SetReadDeadline(time.Time{})
		_ = active.SetReadDeadline(time.Time{})
		if bridged == nil {
			t.Fatal("neither call tunnel received way probe")
		}
		t.Cleanup(func() { bridged.Close() })
		if hit.idx == 0 {
			queued, active = active, queued
		}

		client := &http.Client{Transport: rt}
		liveWS, _, err = websocket.Dial(ctx, "ws://far/lend/live?phone=p1", &websocket.DialOptions{HTTPClient: client})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { liveWS.CloseNow() })
		if _, _, err := liveWS.Read(ctx); err != nil {
			t.Fatal(err)
		}

		dtWS, _, err = websocket.Dial(ctx, "ws://far/lend/devtools/web-1", &websocket.DialOptions{HTTPClient: client})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { dtWS.CloseNow() })
		if err := dtWS.Write(ctx, websocket.MessageText, []byte(`{"id":1,"method":"Browser.getVersion"}`)); err != nil {
			t.Fatal(err)
		}
		if _, _, err := dtWS.Read(ctx); err != nil {
			t.Fatal(err)
		}
		return queued, active, liveWS, dtWS
	}

	assertConnClosed := func(t *testing.T, name string, conn net.Conn) {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		_, err := conn.Read(make([]byte, 1))
		if err == nil {
			t.Errorf("%s remained open (read succeeded)", name)
			return
		}
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			t.Errorf("%s remained open after 1s: %v", name, err)
		}
	}

	assertWSClosed := func(t *testing.T, name string, ws *websocket.Conn) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, _, err := ws.Read(ctx)
		if err == nil {
			t.Errorf("%s remained open (read succeeded)", name)
			return
		}
		if errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s remained open after 1s: %v", name, err)
		}
	}

	t.Run("bonds leave", func(t *testing.T) {
		main, helper := newDesk(t, crewOfThree), newHelper(t, "ios", "android", "web")
		main.lends(helper, false)
		h := main.s.others.of(helper.s.door.me.id)
		if h == nil {
			t.Fatal("helper not registered on main")
		}
		queued, active, liveWS, dtWS := openAll(t, helper.s.lent, h.dial, h.wire)
		if err := helper.s.bonds.leave(context.Background(), main.s.door.me.id); err != nil {
			t.Fatal(err)
		}
		assertConnClosed(t, "queued /lend/calls", queued)
		assertConnClosed(t, "active /lend/calls", active)
		assertWSClosed(t, "/lend/live", liveWS)
		assertWSClosed(t, "/lend/devtools", dtWS)
	})

	t.Run("serve host switch", func(t *testing.T) {
		d := newLaptop(t)
		w := d.s.lent
		w.serve("hostA", "Host A")
		srv := httptest.NewServer(w)
		defer srv.Close()
		addr := strings.TrimPrefix(srv.URL, "http://")
		dial := func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		}
		rt := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial(ctx)
		}}
		defer rt.CloseIdleConnections()
		queued, active, liveWS, dtWS := openAll(t, w, dial, rt)
		w.serve("hostB", "Host B")
		assertConnClosed(t, "queued /lend/calls", queued)
		assertConnClosed(t, "active /lend/calls", active)
		assertWSClosed(t, "/lend/live", liveWS)
		assertWSClosed(t, "/lend/devtools", dtWS)
	})

	t.Run("offer cancel", func(t *testing.T) {
		d := newLaptop(t)
		w := d.s.lent
		w.serve("hostA", "Host A")
		peerCh := make(chan net.Conn, spares)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		stop := w.offer(ctx, func(ctx context.Context) (net.Conn, error) {
			c1, c2 := net.Pipe()
			select {
			case peerCh <- c2:
				return c1, nil
			case <-ctx.Done():
				c1.Close()
				c2.Close()
				return nil, ctx.Err()
			}
		})
		defer stop()
		dial := func(ctx context.Context) (net.Conn, error) {
			select {
			case c := <-peerCh:
				return c, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		rt := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial(ctx)
		}}
		defer rt.CloseIdleConnections()
		queued, active, liveWS, dtWS := openAll(t, w, dial, rt)
		stop()
		assertConnClosed(t, "queued /lend/calls", queued)
		assertConnClosed(t, "active /lend/calls", active)
		assertWSClosed(t, "/lend/live", liveWS)
		assertWSClosed(t, "/lend/devtools", dtWS)
	})
}

func TestHelperLeadsPortRestrictionsAndExpiry(t *testing.T) {
	d := newDesk(t, crewOfThree)
	d.s.port = 8700
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"link":1}`)
	}))
	defer srv.Close()

	ctx := context.Background()
	p := &Phone{
		Name:   "guards-1",
		Engine: "web",
		App:    Build{Web: "http://localhost:8700/api/state"},
		Proxy:  mustParseURL(t, "http://127.0.0.1:8700"),
	}
	d.s.mu.Lock()
	d.s.fleet.c.phones = append(d.s.fleet.c.phones, p)
	_ = d.s.homes.set(p.Name, "helper-1")
	d.s.mu.Unlock()

	d.s.others.mu.Lock()
	h := d.s.others.add(member{id: "helper-1", name: "Helper 1", reach: func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", strings.TrimPrefix(srv.URL, "http://"))
	}})
	d.s.others.all = append(d.s.others.all, h)
	d.s.others.mu.Unlock()
	t.Cleanup(func() { h.end() })

	// Phonecrew's own server port must never be tunneled.
	h.leads(ctx, p, "http://localhost:8700/api/state")
	h.leads(ctx, p, "http://127.0.0.1:8700/")
	if h.mayCall(8700) {
		t.Error("mayCall allowed Phonecrew's own server port 8700")
	}

	// Non-http/https schemes must be ignored.
	for _, bad := range []string{"ftp://localhost:9001/x", "file://localhost:9001/x", "ws://localhost:9001/x", "tcp://127.0.0.1:9001"} {
		h.leads(ctx, p, bad)
		if h.mayCall(9001) {
			t.Errorf("mayCall allowed non-http(s) port from %s", bad)
		}
	}

	// Valid http/https localhost ports are allowed.
	h.leads(ctx, p, "http://localhost:9123/page")
	h.leads(ctx, p, "https://127.0.0.1:9443/app")
	if !h.mayCall(9123) || !h.mayCall(9443) {
		t.Errorf("expected valid localhost http/https ports to be allowed (9123=%v, 9443=%v)", h.mayCall(9123), h.mayCall(9443))
	}

	// hangUp clears learned ports.
	h.hangUp()
	if h.mayCall(9123) || h.mayCall(9443) {
		t.Errorf("expected hangUp to clear learned ports (9123=%v, 9443=%v)", h.mayCall(9123), h.mayCall(9443))
	}

	// tellAll clears learned ports.
	h.leads(ctx, p, "http://localhost:9123/page")
	if !h.mayCall(9123) {
		t.Fatal("expected 9123 to be allowed after leads")
	}
	d.s.others.tellAll()
	if h.mayCall(9123) {
		t.Error("expected tellAll to clear learned ports")
	}

	// Entries older than leadPortTTL expire.
	h.mu.Lock()
	h.ports[9555] = time.Now().Add(-leadPortTTL - time.Minute)
	h.mu.Unlock()
	if h.mayCall(9555) {
		t.Error("expected expired port 9555 to be denied")
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestWorkshopDevToolsBlocksDangerousCDPMethods(t *testing.T) {
	d := newLaptop(t)
	w := d.s.lent
	w.serve("hostA", "Host A")

	var mu sync.Mutex
	var seen []string
	setupMockDevTools(t, w, "web-1", func(ws *websocket.Conn) {
		ctx := context.Background()
		for {
			_, data, err := ws.Read(ctx)
			if err != nil {
				return
			}
			var msg struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
			}
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			mu.Lock()
			seen = append(seen, msg.Method)
			mu.Unlock()
			reply := fmt.Sprintf(`{"id":%s,"result":{"ok":true}}`, string(msg.ID))
			if err := ws.Write(ctx, websocket.MessageText, []byte(reply)); err != nil {
				return
			}
		}
	})

	srv := httptest.NewServer(w)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(srv.URL, "http://", "ws://", 1)+"/lend/devtools/web-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()

	sendAndRead := func(id int, payload string) struct {
		ID     int `json:"id"`
		Result *struct {
			OK bool `json:"ok"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	} {
		t.Helper()
		if err := ws.Write(ctx, websocket.MessageText, []byte(payload)); err != nil {
			t.Fatalf("write %d: %v", id, err)
		}
		_, data, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("read %d: %v", id, err)
		}
		var resp struct {
			ID     int `json:"id"`
			Result *struct {
				OK bool `json:"ok"`
			} `json:"result"`
			Error *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(data, &resp); err != nil {
			t.Fatalf("decode %d (%s): %v", id, string(data), err)
		}
		return resp
	}

	for i, msg := range []string{
		`{"id":1,"method":"Browser.getVersion"}`,
		`{"id":2,"method":"Page.navigate","params":{"url":"https://example.com"}}`,
	} {
		resp := sendAndRead(i+1, msg)
		if resp.Error != nil || resp.Result == nil || !resp.Result.OK {
			t.Errorf("allowed call %s failed: %+v", msg, resp)
		}
	}

	blocked := []string{
		`{"id":10,"method":"Browser.setDownloadBehavior","params":{"behavior":"allow"}}`,
		`{"id":11,"method":"Page.setDownloadBehavior","params":{"behavior":"allow"}}`,
		`{"id":12,"method":"DOM.setFileInputFiles","params":{"files":["/etc/passwd"]}}`,
		`{"id":13,"method":"Browser.grantPermissions","params":{"permissions":["clipboardReadWrite"]}}`,
		`{"id":14,"method":"Browser.close"}`,
		`{"id":15,"method":"Target.createTarget","params":{"url":"https://example.com"}}`,
		`{"id":16,"method":"IO.read","params":{"handle":"1"}}`,
		`{"id":17,"method":"Page.navigate","params":{"url":"file:///etc/passwd"}}`,
		`{"id":18,"method":"Page.navigate","params":{"url":"chrome://settings"}}`,
		`{"id":19,"method":"Page.navigate","params":{"url":"javascript:alert(1)"}}`,
		`{"id":20,"method":"Page.navigate","params":{"url":"data:text/html,hi"}}`,
	}
	for i, msg := range blocked {
		resp := sendAndRead(10+i, msg)
		if resp.Error == nil || resp.Error.Code != -32601 {
			t.Errorf("blocked call %s = %+v, want error code -32601", msg, resp)
		}
	}

	mu.Lock()
	got := slices.Clone(seen)
	mu.Unlock()
	want := []string{"Browser.getVersion", "Page.navigate"}
	if !slices.Equal(got, want) {
		t.Errorf("backend received methods %v, want %v", got, want)
	}
}
