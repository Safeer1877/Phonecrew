package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/mingo023/zoes-device/device"
)

// needBrowser finds a browser for tests that use a real one.
func needBrowser(t *testing.T) {
	t.Helper()
	found := findBrowser()
	if found == "" {
		if all, _ := filepath.Glob("/opt/pw-browsers/chromium-*/chrome-linux*/chrome"); len(all) > 0 {
			found = all[0]
		}
	}
	if found == "" {
		t.Skip("no browser here")
	}
	if runtime.GOOS == "windows" {
		t.Setenv("PHONECREW_BROWSER", found)
		return
	}
	wrapper := filepath.Join(t.TempDir(), "browser") // for servers, where tests run as root
	if err := os.WriteFile(wrapper, fmt.Appendf(nil, "#!/bin/sh\nexec '%s' --no-sandbox \"$@\"\n", found), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PHONECREW_BROWSER", wrapper)
}

// staffSite is a website with a sign-in, as testers have them. Whoever signs in
// stays signed in with a cookie that ends with the browser.
func staffSite(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	page := func(w http.ResponseWriter, body string) {
		fmt.Fprintf(w, `<!doctype html><meta name=viewport content="width=device-width"><title>Staff</title><style>body{font:18px sans-serif;margin:24px}input,button{display:block;width:90%%;padding:12px;margin:12px 0;font-size:18px}</style>%s`, body)
	}
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		who, err := r.Cookie("who")
		if err != nil {
			page(w, `<h1>Welcome</h1><form method=post action=/in><input name=user placeholder=Email><input name=pass type=password placeholder=Password><button>Sign in</button></form>`)
			return
		}
		page(w, `<h1>Hello `+who.Value+`</h1><p>From `+r.Header.Get("X-Phone-IP")+`</p><a href=/shifts>My shifts</a><button onclick="navigator.geolocation.getCurrentPosition(p=>{where.textContent='At '+p.coords.latitude+' '+p.coords.longitude})">Clock in</button><p id=where></p><form method=post action=/out><button>Sign out</button></form>`)
	})
	mux.HandleFunc("GET /shifts", func(w http.ResponseWriter, _ *http.Request) {
		var rows strings.Builder
		for i := range 40 {
			fmt.Fprintf(&rows, "<p>Shift number %d</p>", i+1)
		}
		page(w, "<h1>Shifts</h1>"+rows.String()+"<button onclick=\"alert('Taken');this.textContent='Shift is yours'\">Take this shift</button><a href=/ target=_blank>Home</a>")
	})
	mux.HandleFunc("POST /in", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("pass") != "secret-"+r.FormValue("user") {
			w.WriteHeader(http.StatusForbidden)
			page(w, `<h1>Welcome</h1><p>Wrong password</p><form method=post action=/in><input name=user placeholder=Email><input name=pass type=password placeholder=Password><button>Sign in</button></form>`)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "who", Value: r.FormValue("user"), Path: "/"})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	mux.HandleFunc("POST /out", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "who", Path: "/", MaxAge: -1})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

const webGroups = `groups: [{name: guards, platform: web, count: 2, accounts: [{username: ann, password: secret-ann}, {username: bob, password: secret-bob}]}]`

func newWebRig(t *testing.T) *rig {
	needBrowser(t)
	site := staffSite(t)
	r := newRig(t, webGroups)
	text, err := os.ReadFile(filepath.Join(r.c.dir, "fleet.yaml"))
	r.must(err)
	r.must(os.WriteFile(filepath.Join(r.c.dir, "fleet.yaml"), []byte(strings.Replace(string(text), "backend: "+r.c.Backend, "backend: "+site.URL, 1)), 0o600))
	r.again(func(*Config) {})
	relay, err := StartRelay(r.c, r.c.phones)
	r.must(err)
	r.relay = relay
	t.Cleanup(func() {
		r.Down(context.Background(), r.c.phones, true)
		relay.Close()
	})
	return r
}

func TestBrowserPhones(t *testing.T) {
	r := newWebRig(t)
	ctx := context.Background()
	r.must(r.Up(ctx, r.c.phones, true))
	d := r.device(r.c.phones[0]).(*webDevice)
	hand := func(p *Phone) *webSession {
		t.Helper()
		tab, err := d.tab(ctx, p)
		r.must(err)
		return &webSession{tab, p.Name}
	}
	press := func(s *webSession, name string) {
		t.Helper()
		things, err := s.UI(ctx)
		r.must(err)
		e := findElement(things, name)
		if e == nil {
			t.Fatalf("%q is not on the screen: %+v", name, things)
		}
		at := device.Touch{X: e.Frame.X + e.Frame.W/2, Y: e.Frame.Y + e.Frame.H/2}
		r.must(stroke(ctx, s, at, at, 50*time.Millisecond))
		r.must(pause(ctx, 100*time.Millisecond))
		r.must(s.loaded(ctx))
	}
	shows := func(s *webSession, want string) bool {
		t.Helper()
		things, err := s.UI(ctx)
		r.must(err)
		return findElement(things, want) != nil
	}
	for _, p := range r.c.phones {
		s := hand(p)
		press(s, "Email")
		r.must(s.Type(ctx, p.Account.Username))
		press(s, "Password")
		r.must(s.Type(ctx, p.Account.Password))
		press(s, "Sign in")
		if !shows(s, "Hello "+p.Account.Username) || !shows(s, "From "+p.IP.String()) {
			things, _ := s.UI(ctx)
			t.Fatalf("%s is not signed in under its own address: %+v", p.Name, things)
		}
	}

	first := r.c.phones[0]
	r.must(r.Locate(ctx, r.c.phones[:1], Place{51.5, -0.12}))
	press(hand(first), "Clock in")
	if !shows(hand(first), "At 51.5 -0.12") {
		t.Error("the page does not see the phone's place")
	}

	// Switching off, a crash and a new version keep the sign-in and the place.
	r.must(r.Down(ctx, r.c.phones, false))
	if got := r.states(); got != "off off" {
		t.Errorf("states %q", got)
	}
	r.again(func(*Config) {})
	r.must(r.Up(ctx, r.c.phones, true))
	if s := hand(first); !shows(s, "Hello ann") {
		t.Error("the sign-in is gone after switching off")
	} else if press(s, "Clock in"); !shows(s, "At 51.5 -0.12") {
		t.Error("the place is gone after switching off")
	}

	// Pictures move, dialogs don't block, and a new window leads there and back.
	s := hand(first)
	pictures, _, stop, err := s.watch(ctx, 0)
	r.must(err)
	press(s, "My shifts")
	select {
	case jpeg := <-pictures:
		if img, err := decodeScreen(jpeg); err != nil || img.Bounds().Dx() < 300 {
			t.Errorf("a picture of %d bytes: %v", len(jpeg), err)
		}
	case <-time.After(5 * time.Second):
		t.Error("no moving pictures")
	}
	stop()
	r.must(s.run(ctx, "scrollTo(0, 1e6)", nil))
	r.must(pause(ctx, 200*time.Millisecond))
	press(s, "Take this shift")
	if !shows(s, "Shift is yours") {
		t.Error("a question of the page blocks the phone")
	}
	press(s, "Home")
	r.must(pause(ctx, 500*time.Millisecond))
	if !shows(s, "Hello ann") {
		t.Error("a new window does not come on the screen")
	}
	r.must(s.Press(ctx, device.Back))
	r.must(pause(ctx, 500*time.Millisecond))
	if !shows(s, "Shift is yours") {
		t.Error("back does not close the new window")
	}

	// Another name keeps what is on the phone.
	r.must(r.Rename(ctx, first, &Phone{Name: "night-1", Engine: "web", IP: first.IP, Port: first.Port, App: first.App}))
	if _, err := os.Stat(d.dir("phonecrew.demo.night-1")); err != nil {
		t.Error(err)
	}
	r.must(r.Rename(ctx, &Phone{Name: "night-1", Engine: "web"}, first))
	if !shows(hand(first), "Hello ann") {
		t.Error("the sign-in is gone after another name")
	}
	r.must(r.Down(ctx, r.c.phones, true))
	if left, _ := os.ReadDir(d.home()); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// Pictures are taken all the time, also while a page loads. Taps have to land
// where they were meant to all the same.
func TestTapsLandWhilePicturesAreTaken(t *testing.T) {
	r := newWebRig(t)
	ctx := context.Background()
	p := r.c.phones[0]
	r.must(r.Up(ctx, r.c.phones[:1], true))
	d := r.device(p).(*webDevice)
	page, err := d.tab(ctx, p)
	r.must(err)
	for i := range 8 {
		var pictures sync.WaitGroup
		for k := range 3 {
			pictures.Go(func() {
				time.Sleep(time.Duration(k*25) * time.Millisecond)
				if _, err := page.picture(ctx, "jpeg"); err != nil {
					t.Error("no picture: ", err)
				}
			})
		}
		r.must(page.open(ctx, "about:blank"))
		r.must(page.open(ctx, d.start(p)))
		pictures.Wait()
		r.must(page.run(ctx, `window.at = -1; addEventListener("touchstart", e => { at = e.changedTouches[0].clientX }, true)`, nil))
		for _, phase := range []device.Phase{device.Down, device.Up} {
			r.must(page.touch(ctx, device.Touch{Phase: phase, X: .5, Y: .3}))
		}
		var at float64
		r.must(page.run(ctx, "at", &at))
		if abs(at-webWidth/2) > 1.5 {
			t.Fatalf("try %d: a tap at %d landed at %.0f", i+1, webWidth/2, at)
		}
	}
}

// Phones are not sent to a computer whose browsers would refuse to start.
func TestWhereNoBrowserStarts(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux has these rules")
	}
	needBrowser(t)
	if why, _ := noBrowserHere(findBrowser()); why != "" {
		t.Errorf("the browser that somebody chose is refused: %s", why)
	}
	t.Setenv("PHONECREW_BROWSER", "")
	really := appArmorRule
	defer func() { appArmorRule = really }()
	appArmorRule = filepath.Join(t.TempDir(), "rule")
	if err := os.WriteFile(appArmorRule, []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		for _, program := range []string{"", "/usr/bin/google-chrome"} {
			if why, _ := noBrowserHere(program); !strings.Contains(why, "ordinary user") {
				t.Errorf("as root with %q: %q", program, why)
			}
		}
		return
	}
	for program, want := range map[string]bool{"": true, ownBrowser(): true, "/usr/bin/google-chrome": false} {
		if why, link := noBrowserHere(program); (why != "") != want || (link != "") != want {
			t.Errorf("with %q: %q %s", program, why, link)
		}
	}
}

func TestWebSocketWritesUseBoundedTimeout(t *testing.T) {
	dialStalledWS := func(t *testing.T) (*websocket.Conn, func()) {
		t.Helper()
		clientConn, serverConn := net.Pipe()
		srv := &http.Server{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ws, err := websocket.Accept(w, r, nil)
				if err != nil {
					return
				}
				defer ws.CloseNow()
				// Never read from ws so client writes over the unbuffered pipe stall.
				<-r.Context().Done()
			}),
		}
		once := make(chan net.Conn, 1)
		once <- serverConn
		done := make(chan struct{})
		ln := &ownListener{conns: once, done: done}
		go srv.Serve(ln)

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		ws, _, err := websocket.Dial(ctx, "ws://stalled/", &websocket.DialOptions{
			HTTPClient: &http.Client{
				Transport: &http.Transport{
					DialContext: func(context.Context, string, string) (net.Conn, error) {
						return clientConn, nil
					},
				},
			},
		})
		if err != nil {
			close(done)
			srv.Close()
			clientConn.Close()
			serverConn.Close()
			t.Fatal(err)
		}
		var closeOnce sync.Once
		cleanup := func() {
			closeOnce.Do(func() {
				close(done)
				ws.CloseNow()
				clientConn.Close()
				serverConn.Close()
				srv.Close()
			})
		}
		return ws, cleanup
	}

	t.Run("tab.send cancelled ctx", func(t *testing.T) {
		ws, cleanup := dialStalledWS(t)
		defer cleanup()
		tab := &tab{ws: ws, ended: make(chan struct{}), waiting: map[int]chan answer{}}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		done := make(chan error, 1)
		go func() {
			done <- tab.send(ctx, "", "Browser.getVersion", nil, nil)
		}()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("tab.send err = %v, want context.Canceled", err)
			}
		case <-time.After(300 * time.Millisecond):
			cleanup()
			<-done
			t.Fatal("tab.send blocked on stalled peer despite cancelled context")
		}
	})

	t.Run("farSession.tell cancelled ctx", func(t *testing.T) {
		ws, cleanup := dialStalledWS(t)
		defer cleanup()
		s := &farSession{h: &helper{label: "Peer"}, ws: ws, gone: make(chan struct{}), waiting: map[int]chan liveSaid{}}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		done := make(chan error, 1)
		go func() {
			done <- s.tell(ctx, liveAsk{Do: "tap"})
		}()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("farSession.tell err = %v, want context.Canceled", err)
			}
		case <-time.After(300 * time.Millisecond):
			cleanup()
			<-done
			t.Fatal("farSession.tell blocked on stalled peer despite cancelled context")
		}
	})

	t.Run("tab.send stalled live ctx", func(t *testing.T) {
		ws, cleanup := dialStalledWS(t)
		defer cleanup()
		tab := &tab{ws: ws, ended: make(chan struct{}), waiting: map[int]chan answer{}, writeTimeout: 150 * time.Millisecond}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		began := time.Now()
		err := tab.send(ctx, "", "Browser.getVersion", nil, nil)
		if !errors.Is(err, errNotRunning) {
			t.Fatalf("tab.send err = %v, want errNotRunning", err)
		}
		if elapsed := time.Since(began); elapsed > time.Second {
			t.Fatalf("tab.send took %s, expected bounded write timeout", elapsed)
		}
	})

	t.Run("farSession.tell stalled live ctx", func(t *testing.T) {
		ws, cleanup := dialStalledWS(t)
		defer cleanup()
		s := &farSession{h: &helper{label: "Peer"}, ws: ws, gone: make(chan struct{}), waiting: map[int]chan liveSaid{}, writeTimeout: 150 * time.Millisecond}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		began := time.Now()
		err := s.tell(ctx, liveAsk{Do: "tap"})
		if !errors.Is(err, errAway) {
			t.Fatalf("farSession.tell err = %v, want errAway", err)
		}
		if elapsed := time.Since(began); elapsed > time.Second {
			t.Fatalf("farSession.tell took %s, expected bounded write timeout", elapsed)
		}
	})
}

func TestWebDeviceUpCleansUpOnCancel(t *testing.T) {
	bin := t.TempDir()
	fakeBrowser := filepath.Join(bin, "fake-browser")
	if err := os.WriteFile(fakeBrowser, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PHONECREW_BROWSER", fakeBrowser)

	d := newWeb(&Config{dir: t.TempDir(), Fleet: "test"})
	p := &Phone{Name: "w1", Platform: "web", Engine: "web"}
	name := d.c.deviceName(p)
	pidFile := filepath.Join(d.dir(name), "phonecrew.pid")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- d.Up(ctx, p)
	}()

	var pid int
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(pidFile); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			if pid > 1 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pid <= 1 {
		cancel()
		<-done
		t.Fatal("phonecrew.pid was not created")
	}
	t.Cleanup(func() {
		endNow(pid)
		os.Remove(pidFile)
	})

	cancel()
	err := <-done
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("webDevice.Up err = %v, want context.Canceled", err)
	}
	if _, statErr := os.Stat(pidFile); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("phonecrew.pid still exists after cancel: %v", statErr)
	}
	if line := commandLine(pid); line != "" {
		t.Fatalf("browser process %d still running after cancel: %q", pid, line)
	}
}

func TestTypeLoginRefusesNonPasswordFieldWeb(t *testing.T) {
	needBrowser(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, `<!doctype html><input id="u" type="text"><input id="p" type="password">`)
	}))
	defer site.Close()

	cfg := "\ngroups:\n  - {name: guards, platform: web, count: 1, app: crew, accounts: [{username: g1, password: secretpw}]}\n"
	d := newDesk(t, cfg)
	file := filepath.Join(d.c.dir, "fleet.yaml")
	raw, err := os.ReadFile(file)
	d.must(err)
	d.must(os.WriteFile(file, []byte(strings.Replace(string(raw), "backend: "+d.c.Backend, "backend: "+site.URL, 1)), 0o600))
	d.s.reload()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	d.must(d.finish(request{Action: "start", Only: []string{"guards-1"}}))
	wd := d.s.fleet.devices["web"].(*webDevice)
	tab, err := wd.tab(ctx, d.s.config().phones[0])
	d.must(err)

	d.must(tab.run(ctx, "document.getElementById('u').focus()", nil))
	if err := d.s.live.typeLogin(ctx, "guards-1", "password"); err == nil {
		t.Error("typeLogin typed password into non-password text field")
	}
	var userVal string
	d.must(tab.run(ctx, "document.getElementById('u').value", &userVal))
	if userVal != "" {
		t.Errorf("text field received %q, want empty", userVal)
	}

	d.must(tab.run(ctx, "document.getElementById('p').focus()", nil))
	if err := d.s.live.typeLogin(ctx, "guards-1", "password"); err != nil {
		t.Fatalf("typeLogin refused valid password field: %v", err)
	}
	var passVal string
	d.must(tab.run(ctx, "document.getElementById('p').value", &passVal))
	if passVal != "secretpw" {
		t.Errorf("password field received %q, want %q", passVal, "secretpw")
	}
}

func TestWebDeviceUpDeniesClipboardAndDownloads(t *testing.T) {
	needBrowser(t)
	tmpHome := t.TempDir()
	t.Setenv("HOME", tmpHome)
	downloads := filepath.Join(tmpHome, "Downloads")
	if err := os.MkdirAll(downloads, 0o700); err != nil {
		t.Fatal(err)
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/file" {
			w.Header().Set("Content-Disposition", `attachment; filename="probe-deny.txt"`)
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = fmt.Fprint(w, "probe-content")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, `<!doctype html><a id="dl" href="/file" download="probe-deny.txt">Download</a>`)
	}))
	defer site.Close()

	cfg := "\ngroups:\n  - {name: guards, platform: web, count: 1, app: crew}\n"
	d := newDesk(t, cfg)
	file := filepath.Join(d.c.dir, "fleet.yaml")
	raw, err := os.ReadFile(file)
	d.must(err)
	d.must(os.WriteFile(file, []byte(strings.Replace(string(raw), "backend: "+d.c.Backend, "backend: "+site.URL, 1)), 0o600))
	d.s.reload()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	d.must(d.finish(request{Action: "start", Only: []string{"guards-1"}}))
	wd := d.s.fleet.devices["web"].(*webDevice)
	p := d.s.config().phones[0]
	tab, err := wd.tab(ctx, p)
	d.must(err)

	var clipState string
	tab.mu.Lock()
	session := tab.session
	tab.mu.Unlock()
	d.must(tab.evaluate(ctx, session, fields{
		"expression":    `(async () => { try { return (await navigator.permissions.query({name: 'clipboard-read'})).state; } catch (e) { return 'error:' + e; } })()`,
		"returnByValue": true,
		"awaitPromise":  true,
	}, &clipState))
	if clipState == "granted" {
		t.Errorf("clipboard-read permission is granted on browser phone, want not granted")
	}

	d.must(tab.run(ctx, `document.getElementById('dl').click()`, nil))
	time.Sleep(400 * time.Millisecond)
	for _, root := range []string{downloads, tmpHome, wd.dir(wd.c.deviceName(p))} {
		_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr == nil && !entry.IsDir() && strings.Contains(entry.Name(), "probe-deny.txt") {
				t.Errorf("download was written to %s", path)
			}
			return nil
		})
	}
}
