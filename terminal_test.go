package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
	var signedIn, refused int
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if name, pass, ok := (&http.Request{Header: http.Header{"Authorization": r.Header["Proxy-Authorization"]}}).BasicAuth(); !ok || name != "ann" || pass != "p:w" {
			refused++
			w.Header().Set("Proxy-Authenticate", `Basic realm="proxy"`)
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		signedIn++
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
	if !strings.Contains(shown, "Welcome") || signedIn == 0 || refused == 0 {
		t.Errorf("signed in %d times, refused %d times, shows %q", signedIn, refused, shown)
	}
}
