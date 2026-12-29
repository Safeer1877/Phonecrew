package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A run from the terminal leaves the same results as one from the page, and the
// page does it when it is open.
func TestRunInTerminal(t *testing.T) {
	d := newWebDesk(t)
	d.must(d.finish(request{Action: "start"}))
	file := filepath.Join(d.c.dir, "fleet.yaml")
	script := filepath.Join(t.TempDir(), "look.yaml")
	look, err := StepsToScript([]Step{{Do: "open"}, {Do: "see", Text: "Welcome"}})
	d.must(err)
	d.must(os.WriteFile(script, []byte(look), 0o600))
	at := strings.LastIndex(d.web.URL, ":")
	port, err := strconv.Atoi(d.web.URL[at+1:])
	d.must(err)
	ctx := context.Background()
	latest := func() *Run {
		t.Helper()
		run, err := d.s.runs.get(d.s.runs.list()[0].ID)
		d.must(err)
		return run
	}

	var out bytes.Buffer
	if err := runInTerminal(ctx, file, port, "", "", script, &out); err != nil {
		t.Fatalf("%v\n%s", err, &out)
	}
	if run := latest(); run.Result != passed || run.Name != "Steps tried out" || run.Phones[0].Steps[1].Picture == "" {
		t.Errorf("run = %+v", run)
	}
	if !strings.Contains(out.String(), "The Phonecrew page is open") || !strings.Contains(out.String(), "passed   guards-1") {
		t.Errorf("said:\n%s", &out)
	}

	// Without the page. It would hold the phones' ports.
	d.s.use(nil, nil)
	defer d.s.reload()
	out.Reset()
	if err := runInTerminal(ctx, file, 1, "guards-1", "", script, &out); err != nil {
		t.Fatalf("%v\n%s", err, &out)
	}
	if run := latest(); run.Result != passed || run.Name != "look" || len(run.Phones) != 1 || run.Phones[0].Steps[0].Picture == "" {
		t.Errorf("run = %+v", run)
	}
	look, err = StepsToScript([]Step{{Do: "see", Text: "Never there"}})
	d.must(err)
	d.must(os.WriteFile(script, []byte(look), 0o600))
	waitLong = time.Second
	if err := runInTerminal(ctx, file, 1, "guards-1", "", script, io.Discard); err == nil {
		t.Error("a failed run should be an error for the terminal")
	}
	if run := latest(); run.Result != failed {
		t.Errorf("run = %+v", run)
	}
}

func TestStartText(t *testing.T) {
	words := []string{"/Applications/Phonecrew.app/Contents/MacOS/phonecrew", "page", "-f", `/Users/a & b/"100%"/$fleet.yaml`}
	text, err := startText("darwin", words)
	if err != nil {
		t.Fatal(err)
	}
	var plist struct {
		Args []string `xml:"dict>array>string"`
	}
	if err := xml.Unmarshal([]byte(text), &plist); err != nil || !slices.Equal(plist.Args, words) {
		t.Errorf("%v, words = %q", err, plist.Args)
	}
	text, _ = startText("linux", words)
	if want := `Exec="/Applications/Phonecrew.app/Contents/MacOS/phonecrew" "page" "-f" "/Users/a & b/\\"100%%\\"/\\$fleet.yaml"` + "\n"; !strings.Contains(text, want) {
		t.Errorf("text:\n%s\nwant:\n%s", text, want)
	}
}

func TestOpensByItself(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d := newDesk(t, "groups: [{name: a, platform: ios, count: 1}]")
	for _, on := range []bool{true, false} {
		d.ask("/api/by-itself", map[string]bool{"on": on})
		if d.s.state().ByItself != on {
			t.Errorf("by itself = %v", !on)
		}
	}
}

func TestPlainPath(t *testing.T) {
	for path, want := range map[string]string{"/": "/", "/shifts/": "/shifts", "/shifts/481/edit": "/shifts/*/edit",
		"/u/3f2b8c1e-90aa-4a51-8d8e-1f0c2f7f9a11": "/u/*", "/step-2": "/step-2", "/order-2026-17": "/*"} {
		if got := plainPath(path); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
}

// A browser phone signs in to its proxy, also for sites with https.
func TestProxyWithPassword(t *testing.T) {
	needBrowser(t)
	site := staffSite(t)
	var signedIn, refused atomic.Int64
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, pass, ok := (&http.Request{Header: http.Header{"Authorization": r.Header["Proxy-Authorization"]}}).BasicAuth(); !ok || name != "ann" || pass != "p:w" {
			refused.Add(1)
			w.Header().Set("Proxy-Authenticate", `Basic realm="proxy"`)
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		signedIn.Add(1)
		to, err := net.Dial("tcp", strings.TrimPrefix(site.URL, "http://"))
		if err != nil {
			return
		}
		defer to.Close()
		r.Header.Del("Proxy-Authorization")
		r.Header.Set("X-Phone-IP", "the proxy")
		r.Header.Set("Connection", "close")
		r.Write(to)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		io.Copy(conn, to)
	}))
	defer proxy.Close()
	r := newRig(t, "groups: [{name: guards, platform: web, count: 1, proxies: ['http://ann:p%3Aw@"+strings.TrimPrefix(proxy.URL, "http://")+"']}]")
	relay, err := StartRelay(r.c, r.c.phones)
	r.must(err)
	defer relay.Close()
	r.relay = relay
	ctx := context.Background()
	p := r.c.phones[0]
	t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
	r.must(r.Up(ctx, r.c.phones, true))
	tab, err := r.device(p).(*webDevice).tab(ctx, p)
	r.must(err)
	r.must(tab.open(ctx, "http://shop.example/"))
	var shown string
	r.must(tab.run(ctx, "document.body.innerText", &shown))
	if !strings.Contains(shown, "Welcome") || signedIn.Load() == 0 || refused.Load() == 0 {
		t.Errorf("signed in %d times, refused %d times, shows %q", signedIn.Load(), refused.Load(), shown)
	}
}

// said collects what a command writes while a test reads it.
type said struct {
	mu   sync.Mutex
	text strings.Builder
}

func (s *said) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.Write(p)
}

func (s *said) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text.String()
}

// A server without a screen runs phones for another computer, from its terminal.
func TestLendInTerminal(t *testing.T) {
	oneMachine.Store(true)
	t.Cleanup(func() { oneMachine.Store(false) })
	main := newDesk(t, crewOfThree)
	file := filepath.Join(t.TempDir(), "fleet.yaml")
	free, err := net.Listen("tcp", "127.0.0.1:0")
	main.must(err)
	port := free.Addr().(*net.TCPAddr).Port
	free.Close()
	lend := func(code, typed string) (out *said, stop func() error) {
		ctx, cancel := context.WithCancel(context.Background())
		out, ended := &said{}, make(chan error, 1)
		go func() { ended <- lendInTerminal(ctx, file, port, code, "", false, strings.NewReader(typed), out) }()
		once := sync.OnceValue(func() error {
			cancel()
			return <-ended
		})
		t.Cleanup(func() { once() })
		return out, once
	}
	there := func() bool { all := main.computers(); return len(all) == 2 && all[1].State == computerOn }
	says := func(out *said, text string) func() bool {
		return func() bool { return strings.Contains(out.String(), text) }
	}

	out, stop := lend(main.code(), "")
	main.until("it knocks", func() bool { return len(main.look().Door.Knocks) == 1 })
	main.ask("/api/door/answer", map[string]any{"id": main.look().Door.Knocks[0].ID, "yes": true})
	main.until("it is there", there)
	main.until("it says so", says(out, "This computer runs phones for "+computerName()))
	main.must(stop())

	// Again, now without a code. The main computer ends it.
	main.until("it is away", func() bool { return !there() })
	out, stop = lend("", "")
	main.until("it is back", there)
	main.ask("/api/computers/remove", map[string]string{"id": main.computers()[1].ID})
	main.until("both know", func() bool { return len(main.computers()) == 1 })
	time.Sleep(3 * time.Second) // it looks every two
	if err := stop(); err == nil || !strings.Contains(err.Error(), "ended it") {
		t.Errorf("it ended with %v and said\n%s", err, out)
	}

	// With a code of its own, and a person who says yes in the terminal.
	out, stop = lend("", "yes\n")
	main.until("a code", says(out, "The code works for ten minutes"))
	code := regexp.MustCompile(`[0-9A-Z]{4}(-[0-9A-Z]{4}){3}`).FindString(out.String())
	main.ask("/api/computers/join", map[string]string{"code": code, "for": forUsing})
	main.until("it is there with its own code", there)
	if !strings.Contains(out.String(), "wants to run its phones on this computer") {
		t.Errorf("it asked:\n%s", out)
	}

	// The terminal of the main computer has the page do the work.
	at, err := strconv.Atoi(main.web.URL[strings.LastIndex(main.web.URL, ":")+1:])
	main.must(err)
	on := func(command string, words ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := phonesInTerminal(context.Background(), filepath.Join(main.c.dir, "fleet.yaml"), at, command, "guards", words, false, &out); err != nil {
			t.Errorf("%s %v: %v\n%s", command, words, err, &out)
		}
		return out.String()
	}
	on("up")
	shots := t.TempDir()
	on("do", "shot", shots)
	if pictures, _ := os.ReadDir(shots); len(pictures) != 2 {
		t.Errorf("%d pictures", len(pictures))
	}
	on("do", "stop")
	if out := on("status"); strings.Count(out, "on, "+computerName()) != 2 {
		t.Errorf("status:\n%s", out)
	}
	on("down")
	main.must(stop())
}

// A phone can open a page of the backend while no page of Phonecrew passes it on.
func TestTerminalWithoutPage(t *testing.T) {
	r := newWebRig(t)
	r.relay.Close()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	r.must(err)
	nobody := free.Addr().(*net.TCPAddr).Port
	free.Close()
	on := func(command string, words ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := phonesInTerminal(context.Background(), filepath.Join(r.c.dir, "fleet.yaml"), nobody, command, "", words, false, &out); err != nil {
			t.Errorf("%s %v: %v\n%s", command, words, err, &out)
		}
		return out.String()
	}
	if out := on("up"); !strings.Contains(out, "phonecrew relay") {
		t.Errorf("up doesn't say how to keep the backend within reach:\n%s", out)
	}
	if out := on("do", "launch"); strings.Count(out, "launch done") != 2 {
		t.Errorf("launch:\n%s", out)
	}
	open, err := StartRelay(r.c, r.c.phones) // as "phonecrew relay" does in another terminal
	r.must(err)
	if out := on("up"); strings.Contains(out, "phonecrew relay") {
		t.Errorf("it doesn't see that the way is open:\n%s", out)
	}
	open.Close()
	other, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", r.c.phones[1].Port))
	r.must(err)
	defer other.Close()
	if err := phonesInTerminal(context.Background(), filepath.Join(r.c.dir, "fleet.yaml"), nobody, "up", "", nil, false, io.Discard); !errors.Is(err, errPortTaken) {
		t.Errorf("another program has the port of one phone, and it says %v", err)
	}
	on("down")
}

func TestWhatThisComputerCanRun(t *testing.T) {
	newRig(t, webGroups) // with stand-ins for all tools
	var out bytes.Buffer
	if err := checkComputer(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "ok       iPhones\n") || strings.Count(out.String(), "\n") < 3 {
		t.Errorf("it says:\n%s", &out)
	}
}
