package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// handset stands in for a phone in the live view and writes down what is done
// to it. The picture answers every touch at once.
type handset struct {
	device.Session
	id     string
	inputs *notes
	stream *film
}

type notes struct {
	mu    sync.Mutex
	lines []string
}

func (n *notes) add(line string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.lines = append(n.lines, line)
}

func (n *notes) has(line string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Contains(n.lines, line)
}

func (h *handset) Screen() device.Screen { return device.Screen{Width: 720, Height: 1280} }
func (h *handset) Close() error          { return nil }
func (h *handset) Touch(_ context.Context, t device.Touch) error {
	if t.Phase == device.Down {
		h.inputs.add(fmt.Sprintf("%s touch %.2f %.2f", h.id, t.X, t.Y))
	}
	if h.stream != nil {
		h.stream.show(1000)
	}
	return nil
}
func (h *handset) Press(_ context.Context, b device.Button) error {
	h.inputs.add(h.id + " press " + string(b))
	return nil
}
func (h *handset) Type(_ context.Context, text string) error {
	h.inputs.add(h.id + " type " + text)
	return nil
}
func (h *handset) UI(context.Context) ([]device.Element, error) {
	return []device.Element{
		{Type: "android.widget.Button", Label: "Clock in", Enabled: true, Frame: device.Rect{X: .4, Y: .7, W: .2, H: .1}},
		{Type: "android.widget.EditText", Label: "PIN", Value: "1234", Secure: true, Enabled: true},
	}, nil
}
func (h *handset) OpenStream(context.Context, device.StreamOptions) (device.Stream, error) {
	h.stream = &film{frames: make(chan device.Frame, 1000)}
	h.stream.show(20)
	return h.stream, nil
}

type film struct{ frames chan device.Frame }

func (f *film) show(size int)               { f.frames <- device.Frame{Data: make([]byte, size), At: time.Now()} }
func (f *film) Frames() <-chan device.Frame { return f.frames }
func (f *film) Err() error                  { return nil }
func (f *film) Close() error                { return nil }

type shelf struct {
	platform device.Platform
	inputs   *notes
}

func (s shelf) Platform() device.Platform                   { return s.platform }
func (s shelf) Available(context.Context) error             { return nil }
func (s shelf) List(context.Context) ([]device.Info, error) { return nil, errors.New("not used") }
func (s shelf) Open(_ context.Context, id string) (device.Session, error) {
	return &handset{id: id, inputs: s.inputs}, nil
}

type desk struct {
	*rig
	s      *Server
	web    *httptest.Server
	inputs *notes
}

func newDesk(t *testing.T, rest string) *desk {
	t.Helper()
	d := &desk{rig: newRig(t, rest), inputs: &notes{}}
	real := libraries
	libraries = func(string) []device.Backend {
		return []device.Backend{shelf{device.IOS, d.inputs}, shelf{device.Android, d.inputs}}
	}
	t.Cleanup(func() { libraries = real })
	var err error
	d.s, err = NewServer(context.Background(), filepath.Join(d.c.dir, "fleet.yaml"), 8700)
	d.must(err)
	d.s.reload()
	if d.s.fleet != nil {
		d.s.fleet.memory = d.memory
	}
	d.web = httptest.NewServer(d.s.handler())
	t.Cleanup(func() {
		if d.s.c != nil {
			d.s.fleet.Down(context.Background(), d.s.c.phones, true)
		}
		d.s.quit()
		d.s.close()
		d.web.Close()
	})
	return d
}

func (d *desk) call(method, path string, body any, change func(*http.Request)) (int, string) {
	d.t.Helper()
	data, _ := json.Marshal(body)
	r, _ := http.NewRequest(method, d.web.URL+path, bytes.NewReader(data))
	r.Header.Set("Authorization", "Bearer "+d.s.key)
	if change != nil {
		change(r)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(r)
	d.must(err)
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

func (d *desk) ask(path string, body any) string {
	d.t.Helper()
	code, out := d.call("POST", path, body, nil)
	if code != 200 {
		d.t.Fatalf("%s: %d %s", path, code, out)
	}
	return out
}

func (d *desk) finish(in request) error {
	d.t.Helper()
	job, err := d.s.start(in)
	d.must(err)
	<-job.done
	return job.err
}

const crewOfThree = `
android: {first_port: 5584}
groups:
  - {name: guards, platform: ios, count: 2, app: crew, flow: clock-in.yaml, accounts: [{username: g1, password: secret1}, {username: g2, password: secret2}]}
  - {name: bosses, platform: android, count: 1, app: crew, accounts: [{username: b1, password: secret3}]}
`

func TestOnlyTheOwnerGetsIn(t *testing.T) {
	d := newDesk(t, crewOfThree)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest("GET", d.web.URL+"/?key="+d.s.key, nil)
	resp, err := client.Do(req)
	d.must(err)
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("the start link answered %d, want a redirect that drops the key", resp.StatusCode)
	}
	var sessionCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "phonecrew" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("start link did not set phonecrew session cookie")
	}
	for name, tc := range map[string]struct {
		change func(*http.Request)
		want   int
	}{
		"with the key":       {nil, 200},
		"without a key":      {func(r *http.Request) { r.Header.Del("Authorization") }, 401},
		"with a wrong key":   {func(r *http.Request) { r.Header.Set("Authorization", "Bearer x") }, 401},
		"from another site":  {func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, 403},
		"under another name": {func(r *http.Request) { r.Host = "evil.example:8700" }, 403},
		"with the session cookie": {func(r *http.Request) {
			r.Header.Del("Authorization")
			r.AddCookie(&http.Cookie{Name: "phonecrew", Value: sessionCookie.Value})
		}, 200},
		"with raw master key in cookie": {func(r *http.Request) {
			r.Header.Del("Authorization")
			r.AddCookie(&http.Cookie{Name: "phonecrew", Value: d.s.key})
		}, 401},
	} {
		for _, path := range []string{"/api/state", "/live/api/devices", "/"} {
			if code, _ := d.call("GET", path, nil, tc.change); code != tc.want {
				t.Errorf("%s %s: %d, want %d", path, name, code, tc.want)
			}
		}
	}
	if who := readers(t, filepath.Join(d.c.dir, ".phonecrew", "key")); who != "" {
		t.Errorf("others can read the key: %s", who)
	}
	if _, out := d.call("GET", "/api/state", nil, nil); strings.Contains(out, "secret") {
		t.Error("the page's state contains a password")
	}
}

func TestSessionCookieNotMasterKeyAndSecFetchSite(t *testing.T) {
	d := newDesk(t, crewOfThree)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	launchReq, _ := http.NewRequest("GET", d.web.URL+"/?key="+d.s.key, nil)
	launchReq.Header.Set("Sec-Fetch-Site", "none")
	resp, err := client.Do(launchReq)
	d.must(err)
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("GET /?key= with Sec-Fetch-Site: none = %d, want 303", resp.StatusCode)
	}
	var sessionCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "phonecrew" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("missing phonecrew session cookie")
	}
	if sessionCookie.Value == "" || sessionCookie.Value == d.s.key {
		t.Errorf("session cookie value must be random and distinct from master key")
	}
	if !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie flags: HttpOnly=%v SameSite=%v, want true and Strict", sessionCookie.HttpOnly, sessionCookie.SameSite)
	}
	if sessionCookie.MaxAge <= 0 || sessionCookie.MaxAge > 12*3600 {
		t.Errorf("cookie MaxAge = %d, want (0, %d]", sessionCookie.MaxAge, 12*3600)
	}

	if code, _ := d.call("GET", "/api/state", nil, func(r *http.Request) {
		r.Header.Del("Authorization")
		r.AddCookie(&http.Cookie{Name: "phonecrew", Value: sessionCookie.Value})
	}); code != http.StatusOK {
		t.Errorf("GET /api/state with session cookie = %d, want 200", code)
	}

	if code, _ := d.call("GET", "/api/state", nil, func(r *http.Request) {
		r.Header.Del("Authorization")
		r.AddCookie(&http.Cookie{Name: "phonecrew", Value: d.s.key})
	}); code != http.StatusUnauthorized {
		t.Errorf("GET /api/state with raw master key cookie = %d, want 401", code)
	}

	for _, tc := range []struct {
		name   string
		method string
		path   string
		site   string
		want   int
	}{
		{"cross-site POST", "POST", "/api/jobs", "cross-site", http.StatusForbidden},
		{"cross-site GET", "GET", "/api/state", "cross-site", http.StatusForbidden},
		{"same-site POST", "POST", "/api/jobs", "same-site", http.StatusForbidden},
		{"same-site GET", "GET", "/api/state", "same-site", http.StatusForbidden},
		{"none POST", "POST", "/api/jobs", "none", http.StatusForbidden},
		{"same-origin GET", "GET", "/api/state", "same-origin", http.StatusOK},
	} {
		if code, _ := d.call(tc.method, tc.path, map[string]any{}, func(r *http.Request) {
			r.Header.Del("Authorization")
			r.AddCookie(&http.Cookie{Name: "phonecrew", Value: sessionCookie.Value})
			r.Header.Set("Sec-Fetch-Site", tc.site)
		}); code != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, code, tc.want)
		}
	}
}

func TestPhonesFromThePage(t *testing.T) {
	d := newDesk(t, crewOfThree)
	d.must(d.finish(request{Action: "start"}))
	st := d.s.state()
	for _, p := range st.Phones {
		if p.State != On || !strings.HasPrefix(p.Note, "ready in ") {
			t.Errorf("%s: %s, %q", p.Name, p.State, p.Note)
		}
	}
	d.s.screens.round()
	code, picture := d.call("GET", "/api/screen/bosses-1", nil, nil)
	if small, kind, err := image.Decode(strings.NewReader(picture)); code != 200 || err != nil || kind != "jpeg" || small.Bounds().Dx() != thumbWidth {
		t.Errorf("small picture: %d %s %v", code, kind, err)
	}

	// Touches go to the copying phones too, and each types its own login.
	d.ask("/api/follow", map[string]any{"phone": "guards-1", "phones": []string{"guards-1", "guards-2"}})
	for _, phase := range []string{"down", "up"} {
		d.ask("/live/api/devices/guards-1/input", map[string]any{"type": "touch", "phase": phase, "x": .5, "y": .25})
	}
	d.ask("/api/type-login", map[string]string{"phone": "guards-1", "field": "password"})
	first, second := "UDID-phonecrew.demo.guards-1", "UDID-phonecrew.demo.guards-2"
	d.must(waitFor(context.Background(), "the copy", 5*time.Second, func() (bool, error) { return d.inputs.has(second + " type secret2"), nil }))
	for _, want := range []string{first + " touch 0.50 0.25", second + " touch 0.50 0.25", first + " type secret1"} {
		if !d.inputs.has(want) {
			t.Errorf("missing: %s, got %v", want, d.inputs.lines)
		}
	}
	d.ask("/api/follow", map[string]any{"phone": "guards-1", "phones": []string{}})
	d.ask("/live/api/devices/guards-1/input", map[string]any{"type": "press", "button": "home"})
	time.Sleep(50 * time.Millisecond)
	if d.inputs.has(second + " press home") {
		t.Error("a phone went on copying after it was told to stop")
	}
	if code, _ := d.call("GET", "/live/api/devices/USER-OWN/screenshot", nil, nil); code == 200 {
		t.Error("the user's own simulator can be seen")
	}

	d.must(d.finish(request{Action: "run", Only: []string{"guards"}}))
	if len(d.visits) != 2 {
		t.Errorf("backend saw %d visits, want 2", len(d.visits))
	}
	d.must(d.finish(request{Action: "stop"}))
	if _, err := d.s.live.read(context.Background(), "guards-1"); err == nil {
		t.Error("a phone that is off can still be used")
	}
}

func TestOneJobAtATime(t *testing.T) {
	d := newDesk(t, crewOfThree)
	d.must(d.finish(request{Action: "start", Only: []string{"guards"}}))
	d.must(d.s.scripts.Save("hang.yaml", "appId: x\n---\n- back\n"))
	job, err := d.s.start(request{Action: "run", Script: "hang.yaml", Only: []string{"guards"}})
	d.must(err)
	if _, err := d.s.start(request{Action: "start"}); !errors.Is(err, errBusy) {
		t.Errorf("a second job was accepted: %v", err)
	}
	if err := d.s.save(Settings{}); !errors.Is(err, errBusy) {
		t.Errorf("the setup changed during a job: %v", err)
	}
	d.s.cancel(0)
	select {
	case <-job.done:
	case <-time.After(15 * time.Second):
		t.Fatal("the job did not stop")
	}
	if lines := d.s.log.list(0); !strings.HasSuffix(lines[len(lines)-1], "Stopped: "+job.Name) {
		t.Errorf("last message: %v", d.s.log.list(0))
	}
}

func TestWhatHappened(t *testing.T) {
	d := newDesk(t, crewOfThree)
	if past := d.s.state().Past; past == nil || len(past) != 0 { // the page counts on a list
		t.Errorf("before anything happened: %v", past)
	}
	d.must(d.finish(request{Action: "start", Only: []string{"guards"}}))
	d.must(d.s.scripts.Save("wrong.yaml", "appId: x\n---\n- tapOn: Nowhere\n"))
	if err := d.finish(request{Action: "run", Script: "wrong.yaml", Only: []string{"bosses"}}); err == nil {
		t.Fatal("a script ran on a phone that is off")
	}
	past := d.s.state().Past
	if len(past) != 2 || past[0].Result != "failed" || past[1].Result != "done" || past[1].Ended.Before(past[1].Began) {
		t.Fatalf("past: %+v", past)
	}
	if !strings.Contains(past[0].News, "Problem: ") {
		t.Errorf("the problem is not told: %q", past[0].News)
	}
	_, all := d.call("GET", "/api/log", nil, nil)
	_, one := d.call("GET", fmt.Sprintf("/api/log?job=%d", past[1].ID), nil, nil)
	if !strings.Contains(all, "bosses-1") || strings.Contains(one, "bosses-1") || !strings.Contains(one, "guards-2") {
		t.Errorf("log of everything:\n%s\nof the first job:\n%s", all, one)
	}

	d.s.log.add("Making a master") // news of no job, while one runs
	if got := d.s.log.latest(past[0].ID); got != "Making a master" {
		t.Errorf("latest: %q", got)
	}
}

func TestThePageItself(t *testing.T) {
	d := newDesk(t, crewOfThree)
	_, index := d.call("GET", "/", nil, nil)
	for file, want := range map[string]string{"main.js": "import", "style.css": ":root", "logo.svg": "<svg"} {
		if code, text := d.call("GET", "/"+file, nil, nil); code != 200 || !strings.Contains(text, want) {
			t.Errorf("%s: %d", file, code)
		}
		if !strings.Contains(index, file) {
			t.Errorf("the page doesn't use %s", file)
		}
	}
	for _, body := range []map[string]string{{"leader": "guards-1", "phone": "guards-2"}, {}} {
		if code, _ := d.call("POST", "/api/catch-up", body, nil); code == 200 {
			t.Errorf("catching up without a crew: %v", body)
		}
	}
}

func TestSetupFromNothing(t *testing.T) {
	d := newDesk(t, crewOfThree)
	os.Remove(d.s.file)
	d.s.reload()
	if st := d.s.state(); st.Ready || st.Problem != "" {
		t.Errorf("a new user sees a problem: %+v", st)
	}
	in := Settings{Backend: "https://staging.example.com",
		Apps: []AppSetting{{Name: "crew", IOSID: "com.example.crew", IOSPath: "/apps/Crew.app"}},
		Groups: []GroupSetting{{Name: "guards", Platform: "ios", Count: 2, App: "crew", Push: true,
			Accounts: []LoginSetting{{"g1", "a"}, {"g2", "b"}}}}}
	d.must(d.s.scripts.Save("clock-in.yaml", "appId: x\n---\n- back\n"))
	in.Groups[0].Script = "clock-in.yaml"
	in.Routines = []RoutineSetting{{"shift", []map[string]string{{"guards": "clock-in.yaml"}}}}
	d.ask("/api/settings", in)
	if who := readers(t, d.s.file); who != "" {
		t.Errorf("others can read the logins: %s", who)
	}
	got, err := d.s.settings()
	d.must(err)
	in.Groups[0].Was = "guards"
	if fmt.Sprint(got) != fmt.Sprint(in) {
		t.Errorf("saved and read back:\n%+v\nwant:\n%+v", got, in)
	}
	if err := d.s.deleteScript("clock-in.yaml"); err == nil {
		t.Error("deleted a script that is in use")
	}

	before, _ := os.ReadFile(d.s.file)
	in.Groups[0].Count = 3 // but only two logins
	if code, out := d.call("POST", "/api/settings", in, nil); code == 200 || !strings.Contains(out, "guards") {
		t.Errorf("a mistake was accepted: %d %s", code, out)
	}
	if after, _ := os.ReadFile(d.s.file); !bytes.Equal(before, after) {
		t.Error("a mistake changed the file")
	}
}

func TestPhonesFollowTheSetup(t *testing.T) {
	d := newDesk(t, crewOfThree)
	d.must(d.finish(request{Action: "start"}))
	save := func(change func(*Settings)) {
		t.Helper()
		in, err := d.s.settings()
		d.must(err)
		change(&in)
		d.ask("/api/settings", in)
		d.must(waitFor(context.Background(), "the page to be up to date", 10*time.Second, func() (bool, error) {
			d.s.refresh()
			return len(d.s.state().Jobs) == 0, nil
		}))
	}

	// Phones of a group with another name stay on, as the same phones.
	save(func(in *Settings) { in.Groups[0].Name, in.Groups[1].Name = "patrol", "leads" })
	for _, p := range d.s.state().Phones {
		if p.State != On {
			t.Errorf("%s is %s after its group got another name", p.Name, p.State)
		}
	}
	d.must(d.s.scripts.Save("clock-in.yaml", "appId: x\n---\n- back\n"))
	d.must(d.finish(request{Action: "run", Script: "clock-in.yaml"}))
	if len(d.visits) != 3 || d.count("simctl clone") != 2 || d.count("emulator -avd") != 2 {
		t.Errorf("not the same phones: %d visits\n%s", len(d.visits), d.calls())
	}

	// Phones that are left out go off, and stay until they are deleted.
	save(func(in *Settings) {
		in.Groups[0].Count, in.Groups[0].Accounts, in.Groups = 1, in.Groups[0].Accounts[:1], in.Groups[:1]
	})
	if st := d.s.state(); len(st.Phones) != 1 || st.Phones[0].State != On || st.Removed != 2 {
		t.Errorf("after leaving out an iPhone and an Android phone: %+v", st)
	}
	if left, _ := os.ReadDir(filepath.Join(d.state, "android")); len(left) != 0 {
		t.Error("an Android phone that nobody can see is still on")
	}
	if data, _ := os.ReadFile(filepath.Join(d.state, "ios", "UDID-phonecrew.demo.guards-2")); !strings.HasPrefix(string(data), "Shutdown ") {
		t.Errorf("an iPhone that nobody can see: %s", data)
	}
	d.must(d.finish(request{Action: "clear"}))
	if st := d.s.state(); st.Removed != 0 || st.Phones[0].State != On {
		t.Errorf("after deleting the phones that were left out: %+v", st)
	}
}

func TestRelayWaitsForAnOlderVersion(t *testing.T) {
	d := newDesk(t, crewOfThree)
	older := d.s.relay
	d.s.relay = nil // so it stays open, as if another program had it
	d.s.reload()
	if st := d.s.state(); !strings.Contains(st.Problem, "another program has it") {
		t.Errorf("problem = %q", st.Problem)
	}
	older.Close()
	d.must(waitFor(context.Background(), "the relay", 10*time.Second, func() (bool, error) { return d.s.state().Problem == "", nil }))
	resp, err := http.Get(d.s.config().phones[0].BackendURL())
	d.must(err)
	resp.Body.Close()
	if len(d.visits) != 1 {
		t.Error("the phone still can't reach the backend")
	}
}

func TestSetupKeepsWhatThePageDoesNotShow(t *testing.T) {
	t.Setenv("BOSS_PW", "from outside")
	d := newDesk(t, `limits: {boot_together: 4}
groups: [{name: guards, platform: ios, count: 1, app: crew, first_ip: 10.1.1.1, env: {SITE: north}, accounts: [{username: g, password: "${BOSS_PW}"}]}]`)
	in, err := d.s.settings()
	d.must(err)
	in.Groups[0].Name = "night-guards"
	d.ask("/api/settings", in)
	p := d.s.config().phones[0]
	if p.Name != "night-guards-1" || p.IP.String() != "10.1.1.1" || p.Env["SITE"] != "north" || p.Account.Password != "from outside" || d.s.config().Limits.BootTogether != 4 {
		t.Errorf("lost part of the setup: %+v", p)
	}
	if data, _ := os.ReadFile(d.s.file); !strings.Contains(string(data), "${BOSS_PW}") || strings.Contains(string(data), "from outside") {
		t.Error("a secret from the environment was written to the file")
	}
}

func TestScriptsAndSteps(t *testing.T) {
	steps := []Step{{"open-fresh", ""}, {"tap", "Sign in: now"}, {"username", ""}, {"password", ""}, {"type", "yes"}, {"see", "Welcome"},
		{"not-see", "Error"}, {"find", "Rota"}, {"clear", ""}, {"back", ""}, {"hide-keys", ""}, {"photo", "end"}, {"link", "crew://home"}, {"open", ""}}
	text, err := StepsToScript(steps)
	if err != nil {
		t.Fatal(err)
	}
	if back, ok := ScriptToSteps(text); !ok || !slices.Equal(back, steps) {
		t.Errorf("the steps changed on the way:\n%v\n%s", back, text)
	}
	for _, other := range []string{text + "- repeat:\n    times: 3\n    commands: [back]\n", strings.Replace(text, "---", "tags: [x]\n---", 1), "# note\n" + text, "", "appId: ${APP_ID}\n---\n- tapOn:\n    id: x\n"} {
		if _, ok := ScriptToSteps(other); ok {
			t.Errorf("the builder would lose part of:\n%s", other)
		}
	}
	for _, bad := range [][]Step{nil, {{"tap", " "}}, {{"dance", ""}}} {
		if _, err := StepsToScript(bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
	s := Scripts{filepath.Join(t.TempDir(), "flows")}
	for _, name := range []string{"../x.yaml", ".yaml", "a/b.yaml"} {
		if s.Save(name, text) == nil {
			t.Errorf("accepted the name %q", name)
		}
	}
	if s.Save("x.yaml", "just text") == nil {
		t.Error("accepted a broken script")
	}
}

func TestAIApps(t *testing.T) {
	d := newDesk(t, crewOfThree)
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	ai, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: d.web.URL + "/mcp", HTTPClient: &http.Client{Transport: withKey(d.s.key)}}, nil)
	d.must(err)
	defer ai.Close()
	use := func(name string, args map[string]any) (string, bool) {
		t.Helper()
		res, err := ai.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if picture, ok := res.Content[0].(*mcp.ImageContent); ok {
			return picture.MIMEType, res.IsError
		}
		return res.Content[0].(*mcp.TextContent).Text, res.IsError
	}
	want := func(name string, args map[string]any, text string, fails bool) {
		t.Helper()
		if got, failed := use(name, args); failed != fails || !strings.Contains(got, text) {
			t.Errorf("%s: failed=%v\n%s\nwant: %s", name, failed, got, text)
		}
	}
	phone := map[string]any{"phone": "bosses-1"}
	want("list_phones", nil, "bosses-1: off, group bosses", false)
	want("read_screen", phone, "bosses-1 is not running", true)
	want("start_phones", map[string]any{"phones": []string{"bosses"}}, "Starting bosses: done.", false)
	want("read_screen", phone, `Button "Clock in" at 0.50, 0.75`, false)
	if got, _ := use("read_screen", phone); strings.Contains(got, "1234") {
		t.Error("a password field was read out")
	}
	want("see_screen", phone, "image/jpeg", false)
	want("tap", map[string]any{"phone": "bosses-1", "text": "clock IN"}, "Done.", false)
	want("tap", map[string]any{"phone": "bosses-1", "text": "Fly"}, `"Fly" is not on the screen`, true)
	want("type_login", map[string]any{"phone": "bosses-1", "field": "password"}, "Typed.", false)
	if !d.inputs.has("emulator-5584 touch 0.50 0.75") || !d.inputs.has("emulator-5584 type secret3") {
		t.Errorf("the phone got: %v", d.inputs.lines)
	}
	steps := []map[string]any{{"do": "open"}, {"do": "see", "text": "Clock in"}}
	want("save_script", map[string]any{"name": "look.yaml", "steps": steps}, "Saved", false)
	want("save_script", map[string]any{"name": "look.yaml", "steps": steps}, "already a script", true)
	d.s.live.readAt = map[string]time.Time{} // don't wait for the screen reader
	want("run_script", map[string]any{"phones": []string{"bosses"}, "script": "look"}, "bosses-1 (bosses): passed", false)
	want("get_result", map[string]any{"phone": "bosses-1"}, "look: passed", false)
	want("get_result", map[string]any{"phone": "nobody"}, "nobody was not part of this run", true)
	want("read_script", map[string]any{"name": "lok"}, "there is no script called lok", true)

	d.must(d.s.scripts.Save("hang.yaml", "appId: x\n---\n- back\n"))
	wait := mcpWait
	mcpWait = 100 * time.Millisecond
	want("run_script", map[string]any{"phones": []string{"bosses"}, "script": "hang.yaml"}, "still working", false)
	want("cancel_work", nil, "Stopping", false)
	mcpWait = wait
	want("get_progress", nil, "hang: stopped", false)
	want("list_phones", nil, "check:sign-in: Opens the app and signs in", false)
	want("run_script", map[string]any{"phones": []string{"bosses"}, "script": "check:nothing"}, "there is no check called", true)
	want("wait_for", map[string]any{"phone": "bosses-1", "text": "Clock in"}, "It is there", false)
	want("wait_for", map[string]any{"phone": "bosses-1", "text": "Fly", "seconds": -5}, "did not come up", true)
	want("set_network", map[string]any{"state": "offline"}, "Set.", false)
	want("list_phones", nil, "network offline", false)
	want("set_network", map[string]any{"state": "wet"}, "normal, slow or offline", true)
	want("set_place", map[string]any{"phones": []string{"guards"}, "latitude": 91, "longitude": 0}, "a place is a latitude", true)
	want("open_app", map[string]any{"phones": []string{"bosses"}}, "Opening the app on bosses: done.", false)
	want("open_link", map[string]any{"phones": []string{"bosses"}, "link": "example.com"}, "Opening a link on bosses: done.", false)

	tools, err := ai.ListTools(ctx, nil)
	d.must(err)
	for _, tool := range tools.Tools {
		if strings.Contains(tool.Name, "erase") || strings.Contains(tool.Name, "delete") {
			t.Errorf("an AI can use %s", tool.Name)
		}
		if input, _ := json.Marshal(tool.InputSchema); strings.Contains(string(input), "null") {
			t.Errorf("not every AI understands the input of %s: %s", tool.Name, input)
		}
	}
}

func TestLowMemory(t *testing.T) {
	d := newDesk(t, crewOfThree)
	m := Memory{FreePercent: 38, Pressure: urgent}
	d.s.fleet.memory = func(context.Context) (Memory, error) { return m, nil }
	on := func() (n int) {
		d.s.refresh()
		for _, p := range d.s.state().Phones {
			if p.State == On {
				n++
			}
		}
		return n
	}
	// The page looks for these words, to offer to start anyway.
	err := d.finish(request{Action: "start"})
	if err == nil || !strings.Contains(err.Error(), "3 of 3 phones failed: not started, this computer is low on memory (") || on() != 0 {
		t.Errorf("%d phones on: %v", on(), err)
	}
	d.must(d.finish(request{Action: "start", Only: []string{"guards-1"}, Anyway: true}))
	if on() != 1 {
		t.Errorf("%d phones on after starting one anyway", on())
	}
	if d.finish(request{Action: "start"}) == nil || on() != 1 {
		t.Error("the choice for one start was kept for the next")
	}
	m.Pressure = filled // usual on a Mac with many apps open
	d.must(d.finish(request{Action: "start"}))
	if on() != 3 {
		t.Errorf("%d phones on, on a Mac that still copes", on())
	}
}

func TestSpeedTest(t *testing.T) {
	d := newDesk(t, crewOfThree)
	left := 80
	d.s.fleet.memory = func(context.Context) (Memory, error) { left -= 9; return Memory{FreePercent: left}, nil }
	d.must(d.finish(request{Action: "speed"}))
	rows := d.s.state().Speed
	if len(rows) != 4 || !rows[3].All || rows[2].Phones != 3 {
		t.Fatalf("rows: %v\n%s", rows, d.s.log.of(d.s.lastID, 0))
	}
	for _, r := range rows {
		if r.Verdict != "smooth" {
			t.Errorf("%s", r)
		}
	}
	if !strings.Contains(d.s.log.of(d.s.lastID, 0), "Result: Smooth with 3 phones, and smooth with all of them used at the same moment. All phones in the setup fit.") {
		t.Errorf("no result:\n%s", d.s.log.of(d.s.lastID, 0))
	}
	// Phones that are on already are measured together, and the log says why.
	left = 80
	d.must(d.finish(request{Action: "speed"}))
	if rows := d.s.state().Speed; len(rows) != 2 || rows[0].Phones != 3 || !rows[1].All {
		t.Errorf("rows with all phones on already: %v", rows)
	}
	if !strings.Contains(d.s.log.of(d.s.lastID, 0), "3 phones are on already") {
		t.Errorf("no word about the phones that were on:\n%s", d.s.log.of(d.s.lastID, 0))
	}
	// Too little memory for another phone ends the test instead of failing it.
	d.must(d.finish(request{Action: "stop"}))
	left = 40
	d.must(d.finish(request{Action: "speed"}))
	if !strings.Contains(d.s.log.of(d.s.lastID, 0), "Stopped: another phone would not fit in memory.") {
		t.Errorf("did not stop:\n%s", d.s.log.of(d.s.lastID, 0))
	}
}

func TestSpeedTestWithoutAndroid(t *testing.T) {
	d := newDesk(t, crewOfThree)
	d.must(os.WriteFile(filepath.Join(d.state, "freezes"), []byte("-avd"), 0o600))
	d.must(d.finish(request{Action: "speed"}))
	got := d.s.state()
	if want := "Smooth with 2 phones, and smooth with all of them used at the same moment"; got.Result.Headline != want {
		t.Errorf("headline %q, want %q", got.Result.Headline, want)
	}
	if !strings.Contains(got.Result.Note, "The limit is still open: ") || !strings.Contains(got.Result.Note, " did not start") {
		t.Errorf("note %q", got.Result.Note)
	}
	slow := []SpeedRow{{Phones: 1, Verdict: "smooth"}, {Phones: 2, Verdict: "slow"}}
	if got := speedHeadline(slow); got != "Smooth with up to 1 phone" {
		t.Errorf("headline %q", got)
	}
}

func TestResize(t *testing.T) {
	d := newDesk(t, "groups: [{name: guards, platform: ios, count: 1, app: crew}]")
	d.ask("/api/resize", map[string]any{"counts": map[string]int{"guards": 3}})
	if n := len(d.s.state().Phones); n != 3 {
		t.Errorf("%d phones after adding two", n)
	}
	d.must(d.finish(request{Action: "start"}))
	d.ask("/api/resize", map[string]any{"counts": map[string]int{"guards": 1}})
	if n := len(d.s.state().Phones); n != 1 {
		t.Errorf("%d phones after removing two", n)
	}
	if code, out := d.call("POST", "/api/resize", map[string]any{"counts": map[string]int{"nobody": 1}}, nil); code == http.StatusOK {
		t.Errorf("changed a group that isn't there: %s", out)
	}
}

const smallTeam = "groups: [{name: guards, platform: ios, count: 2, app: crew}, {name: bosses, platform: android, count: 1, app: crew}]"

// Two pages, or two groups on one page, may change something at the same moment.
func TestGroupsGrowAtOnce(t *testing.T) {
	d := newDesk(t, smallTeam)
	var both sync.WaitGroup
	for range 4 {
		for _, group := range []string{"guards", "bosses"} {
			both.Go(func() { d.ask("/api/resize", map[string]any{"counts": map[string]int{group: 5}}) })
		}
		both.Wait()
		if n := len(d.s.state().Phones); n != 10 {
			t.Fatalf("%d phones after both groups grew to 5", n)
		}
		d.ask("/api/resize", map[string]any{"counts": map[string]int{"guards": 2, "bosses": 1}})
		if n := len(d.s.state().Phones); n != 3 {
			t.Fatalf("%d phones after both groups shrank in one go", n)
		}
	}
}

// Phones that are on stay on for the page while the team changes. Otherwise their
// pictures go black, and those that copy another phone stop.
func TestPhonesStayOnWhileTheTeamChanges(t *testing.T) {
	d := newDesk(t, smallTeam)
	d.must(d.finish(request{Action: "start"}))
	d.s.refresh()
	d.s.refreshing.Lock() // nobody looks again meanwhile
	defer d.s.refreshing.Unlock()
	d.must(d.s.resize(map[string]int{"guards": 3}))
	for _, p := range d.s.state().Phones {
		if want := map[bool]State{true: "", false: On}[p.Name == "guards-3"]; p.State != want {
			t.Errorf("%s is %q right after the change, not %q", p.Name, p.State, want)
		}
	}
	in, err := d.s.settings()
	d.must(err)
	in.Groups[0].Platform = "web" // the same names, but other phones
	d.must(d.s.save(in))
	if p := d.s.state().Phones[0]; p.State != "" {
		t.Errorf("%s became a browser phone, and is %q", p.Name, p.State)
	}
}

func TestRest(t *testing.T) {
	ctx := context.Background()
	if _, err := rest(ctx, func() []device.Frame { return nil }); err == nil {
		t.Error("a phone without a picture counted as resting")
	}
	last := device.Frame{Data: make([]byte, 900), At: time.Now()}
	if still, err := rest(ctx, func() []device.Frame { return []device.Frame{last} }); err != nil || still != 0 {
		t.Errorf("still %d, %v", still, err)
	}
	if time.Since(last.At) < restHome {
		t.Error("did not wait until the picture stood still")
	}
	clock := func() []device.Frame { return []device.Frame{{Data: make([]byte, 40), At: time.Now()}} }
	if still, err := rest(ctx, clock); err != nil || still != 40 {
		t.Errorf("still %d with a moving clock, %v", still, err)
	}
}

func TestFollowed(t *testing.T) {
	began := time.Now()
	at := func(ms, size int) device.Frame {
		return device.Frame{Data: make([]byte, size), At: began.Add(time.Duration(ms) * time.Millisecond)}
	}
	frames := []device.Frame{at(-300, 60), at(-200, 50), at(20, 60), at(40, 55)}
	for ms := 100; ms <= 1000; ms += 20 {
		frames = append(frames, at(ms, 900))
	}
	still := stillSize(frames[:2], began.Add(-time.Second))
	response, fps := followed(frames, still, began, time.Second)
	if response != 100*time.Millisecond || fps < 48 || fps > 52 {
		t.Errorf("response %v, %d a second", response, fps)
	}
	if _, fps := followed(frames[:4], still, began, time.Second); fps != 0 {
		t.Error("a still picture counted as movement")
	}
}

func TestSeveralJobsAtOnce(t *testing.T) {
	d := newDesk(t, crewOfThree)
	d.must(d.finish(request{Action: "start"}))
	d.must(d.s.scripts.Save("hang.yaml", "appId: x\n---\n- back\n"))
	run := func(who string) *job {
		t.Helper()
		j, err := d.s.start(request{Action: "run", Script: "hang.yaml", Only: []string{who}})
		d.must(err)
		return j
	}
	first, second := run("guards-1"), run("guards-2")
	if _, err := d.s.start(request{Action: "launch", Only: []string{"guards"}}); !errors.Is(err, errBusy) || !strings.Contains(err.Error(), "guards-1 is busy") {
		t.Errorf("used a busy phone: %v", err)
	}
	if _, err := d.s.start(request{Action: "erase"}); !errors.Is(err, errBusy) {
		t.Errorf("deleted everything under a running script: %v", err)
	}
	d.must(d.finish(request{Action: "launch", Only: []string{"bosses"}}))
	if jobs := d.s.state().Jobs; len(jobs) != 2 || jobs[0].ID != first.ID {
		t.Errorf("going on: %v", jobs)
	}
	d.ask("/api/cancel", map[string]int{"id": first.ID})
	<-first.done
	if text := d.s.log.of(first.ID, first.began); !strings.Contains(text, "guards-1") || strings.Contains(text, "guards-2") {
		t.Errorf("the first job's news:\n%s", text)
	}
	select {
	case <-second.done:
		t.Error("stopping one job stopped the other")
	default:
	}
	d.s.cancel(0)
	<-second.done
}

func TestPageWaitsForNews(t *testing.T) {
	d := newDesk(t, crewOfThree)
	for d.s.state(); d.s.lent.gage.ready() == nil; { // what can run here is news too
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	version := d.s.state().Version
	answer := make(chan stateReply)
	go func() {
		_, out := d.call("GET", fmt.Sprintf("/api/state?since=%d", version), nil, nil)
		var st stateReply
		json.Unmarshal([]byte(out), &st)
		answer <- st
	}()
	select {
	case <-answer:
		t.Fatal("answered although nothing was new")
	case <-time.After(300 * time.Millisecond):
	}
	d.s.log.add("something new")
	select {
	case st := <-answer:
		if st.Version <= version || !strings.Contains(strings.Join(d.s.log.list(0), "\n"), "something new") {
			t.Errorf("got version %d after %d", st.Version, version)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the news did not arrive")
	}
}

func TestPicturesOnlyWhenSomethingMoves(t *testing.T) {
	d := newDesk(t, crewOfThree)
	d.must(d.finish(request{Action: "start", Only: []string{"bosses"}}))
	look := func() int {
		d.s.screens.mu.Lock()
		for _, sh := range d.s.screens.shots {
			sh.next = time.Time{}
		}
		d.s.screens.mu.Unlock()
		d.s.screens.round()
		return d.s.screens.counts()["bosses-1"]
	}
	if first, second := look(), look(); first != 1 || second != 1 {
		t.Errorf("%d and %d pictures of a still screen, want 1", first, second)
	}
	if gap := d.s.screens.shots["bosses-1"].gap; gap <= shortGap {
		t.Errorf("looks at a still screen every %s", gap)
	}
	d.show(200)
	if n := look(); n != 2 {
		t.Errorf("%d pictures after the screen changed, want 2", n)
	}
	before := d.count("screencap")
	d.s.screens.round() // not its turn yet
	if d.count("screencap") != before {
		t.Error("looked again at once")
	}
}

// When Apple's tool fails for a moment, phones must not seem to be off.
func TestStatesSurviveABrokenTool(t *testing.T) {
	d := newDesk(t, crewOfThree)
	d.must(d.finish(request{Action: "start"}))
	broken := filepath.Join(d.state, "xcode-broken")
	d.must(os.WriteFile(broken, nil, 0o600))
	d.s.fleet.devices["ios"].(*iosDevice).sims.forget()
	d.s.refresh()
	st := d.s.state()
	if st.Phones[0].State != On || !strings.Contains(st.Problem, "Xcode license") {
		t.Errorf("guards-1 is %q, problem %q", st.Phones[0].State, st.Problem)
	}
	d.must(os.Remove(broken))
	d.s.refresh()
	if st := d.s.state(); st.Problem != "" {
		t.Errorf("still a problem: %s", st.Problem)
	}
}

// Opening a sleeping phone wakes it, and it can't fall asleep in your hand.
func TestOpenPhoneStaysAwake(t *testing.T) {
	d := newDesk(t, crewOfThree)
	ctx := context.Background()
	d.must(d.finish(request{Action: "start", Only: []string{"bosses"}}))
	boss := d.s.c.phones[2:]
	sleeps := func() bool {
		t.Helper()
		any, err := d.s.fleet.Sleep(ctx, boss, 0)
		d.must(err)
		d.s.refresh()
		return any
	}
	if !sleeps() || d.s.state().Phones[2].State != Asleep {
		t.Fatal("the phone does not sleep")
	}
	_, err := d.s.live.read(ctx, "bosses-1")
	d.must(err)
	if sleeps() {
		t.Error("an open phone fell asleep")
	}
	d.s.live.forget(boss)
	if !sleeps() {
		t.Error("a closed phone stays awake")
	}
}

// What the page saves comes back the same, for every kind of phone.
func TestSettingsOfEveryKind(t *testing.T) {
	d := newDesk(t, webGroups)
	read := func() (s Settings) {
		_, body := d.call("GET", "/api/settings", nil, nil)
		d.must(json.Unmarshal([]byte(body), &s))
		return s
	}
	s := read()
	s.Fresh, s.Apps = true, []AppSetting{{Name: "staff", IOSID: "com.example.staff", AndroidID: "com.example.staff", Web: "https://staff.example.com"}}
	s.Groups = []GroupSetting{
		{Name: "light", Platform: "ios", Count: 1, App: "staff", Push: true},
		{Name: "whole", Platform: "ios", Count: 2, App: "staff", Complete: true},
		{Name: "droids", Platform: "android", Google: true, Count: 1, App: "staff"},
		{Name: "web", Platform: "web", Count: 3, App: "staff"},
	}
	d.ask("/api/settings", s)
	got := read()
	if !got.Fresh || got.Apps[0].Web != "https://staff.example.com" || len(got.Groups) != 4 {
		t.Fatalf("%+v", got)
	}
	if g := got.Groups; !g[0].Push || g[0].Complete || !g[1].Complete || g[2].Platform != "android" || !g[2].Google || g[3].Platform != "web" || g[3].Count != 3 {
		t.Errorf("%+v", got.Groups)
	}
}

// A phone that can't play does not keep the others from playing, and one that
// has only a website opens it in its own browser.
func TestWebsiteOnRealPhones(t *testing.T) {
	d := newDesk(t, "android: {first_port: 5584}\ngroups:\n  - {name: spares, platform: ios, count: 1}\n")
	file := filepath.Join(d.c.dir, "fleet.yaml")
	text, err := os.ReadFile(file)
	d.must(err)
	changed := strings.Replace(string(text), "apps:\n", "apps:\n  site: {web: \""+d.c.Backend+"/sign-in\"}\n", 1)
	changed = strings.Replace(changed, "groups:\n", "groups:\n  - {name: guards, platform: ios, count: 1, app: site}\n  - {name: bosses, platform: android, count: 1, app: site}\n", 1)
	d.must(os.WriteFile(file, []byte(changed), 0o600))
	d.s.reload()
	d.s.fleet.memory = d.memory
	d.must(d.finish(request{Action: "start"}))
	if !d.s.state().App {
		t.Error("a website is not taken for an app to test")
	}
	guard, boss := d.s.config().phone("guards-1"), d.s.config().phone("bosses-1")
	for _, want := range []string{
		"openurl UDID-phonecrew.demo.guards-1 " + guard.BackendURL() + "/sign-in",
		"android.intent.action.VIEW -d '" + boss.BackendURL() + "/sign-in'",
		fmt.Sprintf("reverse tcp:%d tcp:%d", boss.Port, boss.Port),
	} {
		if !strings.Contains(d.calls(), want) {
			t.Errorf("no %q in\n%s", want, d.calls())
		}
	}
	d.must(d.s.scripts.Save("look", scriptHead+"- launchApp\n"))
	if err := d.finish(request{Action: "run", Script: "look"}); err == nil || !strings.Contains(err.Error(), "1 of 3 phones failed: there is no iPhone app") {
		t.Errorf("got %v", err)
	}
	for i, want := range []string{passed, passed, failed} {
		if p := d.latest().Phones[i]; p.Result != want {
			t.Errorf("%s %s: %s", p.Name, p.Result, p.Why)
		}
	}
	if err := d.finish(request{Action: "install", Only: []string{"guards-1"}}); err == nil || !strings.Contains(err.Error(), "nothing to install") {
		t.Errorf("got %v", err)
	}
}

func TestStepsToPlay(t *testing.T) {
	head := "appId: ${APP_ID} # any comment\n---\n"
	got, err := StepsToPlay(head + `
- launchApp
- launchApp: {appId: "${APP_ID}", clearState: true}
- tapOn: {text: "Sign in", retryTapIfNoChange: false}
- tapOn: {id: email}
- tapOn: {point: "50%,30%"}
- inputText: 1234
- extendedWaitUntil: {visible: {text: "Hello .*"}, timeout: 9000}
- extendedWaitUntil: {notVisible: "Loading"}
- scrollUntilVisible: {element: {id: last}, direction: DOWN}
- assertNotVisible: Error
- waitForAnimationToEnd
- scroll
- pressKey: Enter
- hideKeyboard
`)
	want := []Step{{Do: "open"}, {Do: "open-fresh"}, {"tap", "Sign in"}, {"tap", "email"}, {"spot", "50%,30%"}, {"type", "1234"}, {"see", "Hello .*"},
		{"not-see", "Loading"}, {"find", "last"}, {"not-see", "Error"}, {Do: "rest"}, {Do: "scroll"}, {Do: "enter"}, {Do: "hide-keys"}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
	for text, want := range map[string]string{
		"- back\n- runFlow: other.yaml\n":       "step 2 uses runFlow, which works only",
		"- tapOn: {text: OK, index: 2}\n":       `uses tapOn with "index"`,
		"- tapOn: \"\"\n":                       "does not say what to tap",
		"- pressKey: Volume Up\n":               "only Enter and Back",
		"- launchApp: {appId: com.other.app}\n": `with "appId"`,
		"":                                      "no steps",
	} {
		if _, err := StepsToPlay(head + text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gives %v", text, err)
		}
	}
}

func TestWordsInManyLanguages(t *testing.T) {
	for _, text := range []string{"Sign in", " ANMELDEN ", "Se connecter", "Войти", "تسجيل الدخول", "登录", "Giriş yap", "Jetzt anmelden", "Se connecter maintenant", "Log in to your account"} {
		if !submitWords.in(text) || !enterWords.in(text) {
			t.Errorf("%q is not taken for a way to sign in", text)
		}
	}
	for _, text := range []string{"Weiter", "Siguiente", "次へ"} {
		if !submitWords.in(text) || enterWords.in(text) {
			t.Errorf("%q should only go on", text)
		}
	}
	for _, text := range []string{"Problème de connexion", "Entrar em contato", "Sign in with Google", "Nicht anmelden"} {
		if submitWords.in(text) || enterWords.in(text) {
			t.Errorf("%q is taken for a way to sign in", text)
		}
	}
	for _, text := range []string{"Delete", "Konto löschen", "Löschung", "Cerrar sesión", "Выйти", "حذف الحساب", "删除账号", "Sil", "Submit report", "Удалить аккаунт", "Отменить", "Видалити", "Törlés", "Plătește", "Betalen", "Usuń konto", "Smazat účet"} {
		if !carefulWords.in(text) {
			t.Errorf("a walk would press %q", text)
		}
	}
	for _, text := range []string{"Monitoring", "Management", "Messages", "Coordination", "Backup", "Terminal", "Public holidays", "Meine Schichten", "Mes horaires", "我的班次"} {
		if carefulWords.in(text) {
			t.Errorf("a walk would not dare to press %q", text)
		}
	}
	for _, text := range []string{"Parolă", "Şifreniz", "Mot de passe", "Пароль", "パスワード"} {
		if !passwordWords.in(text) {
			t.Errorf("%q is not taken for a password", text)
		}
	}
	for text, wrong := range map[string]bool{"Falsches Passwort": true, "Неверный пароль": true, "Welcome": false, "密码错误": true, "Professor": false, "Chybné heslo": true, "Błędne hasło": true} {
		if wrongWords.in(text) != wrong {
			t.Errorf("%q: %v", text, !wrong)
		}
	}
}

type leftoverDevice struct {
	noDevice
	names []string
}

func (l leftoverDevice) Names(context.Context) ([]string, error) { return l.names, nil }
func (l leftoverDevice) State(context.Context, *Phone) (State, error) {
	return On, nil
}
func (l leftoverDevice) Down(context.Context, *Phone, bool) error { return nil }

func TestOffRemovedClashAndLiveForget(t *testing.T) {
	t.Run("job.clash compares phone names across distinct pointers", func(t *testing.T) {
		a := &job{Name: "active", phones: []*Phone{{Name: "gone-1"}}}
		b := &job{Name: "removed", phones: []*Phone{{Name: "gone-1"}}}
		if err := a.clash(b); err == nil {
			t.Fatal("expected clash for distinct *Phone pointers sharing the same Name")
		}
	})

	t.Run("offRemoved skips when conflicting job is active", func(t *testing.T) {
		d := newDesk(t, crewOfThree)
		d.s.fleet.devices["ios"] = leftoverDevice{names: []string{d.c.devicePrefix() + "gone-1"}}
		d.s.mu.Lock()
		d.s.jobs = []*job{{ID: 1, Name: "Speed test", alone: true, done: make(chan struct{})}}
		d.s.mu.Unlock()
		d.s.offRemoved()
		d.s.mu.Lock()
		n := len(d.s.jobs)
		d.s.mu.Unlock()
		if n != 1 {
			t.Fatalf("offRemoved started a job despite active alone job: len(jobs)=%d, want 1", n)
		}
	})

	t.Run("stopRemoved calls live.forget", func(t *testing.T) {
		d := newDesk(t, crewOfThree)
		d.s.fleet.devices["ios"] = leftoverDevice{names: []string{d.c.devicePrefix() + "gone-1"}}
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		d.s.live.mu.Lock()
		d.s.live.crews["gone-1"] = &crew{live: d.s.live, name: "gone-1", ctx: ctx, stop: stop, poke: make(chan struct{}, 1)}
		d.s.live.mu.Unlock()

		if err := d.s.stopRemoved(context.Background(), d.s.fleet, false); err != nil {
			t.Fatal(err)
		}
		d.s.live.mu.Lock()
		_, still := d.s.live.crews["gone-1"]
		d.s.live.mu.Unlock()
		if still {
			t.Fatal("stopRemoved did not call s.live.forget on removed phone")
		}
	})
}

type blockingDownDevice struct {
	noDevice
	hadDeadline atomic.Bool
}

func (b *blockingDownDevice) State(context.Context, *Phone) (State, error) { return Off, nil }
func (b *blockingDownDevice) Up(context.Context, *Phone) error             { return nil }
func (b *blockingDownDevice) Connect(context.Context, *Phone) error        { return nil }
func (b *blockingDownDevice) Install(context.Context, *Phone) error        { return nil }
func (b *blockingDownDevice) Down(ctx context.Context, _ *Phone, _ bool) error {
	if _, ok := ctx.Deadline(); ok {
		b.hadDeadline.Store(true)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(3 * time.Second):
		return nil
	}
}

func TestShutdownBoundsStuckJobsAndPlayDown(t *testing.T) {
	t.Run("Serve shutdown wait is bounded", func(t *testing.T) {
		d := newDesk(t, crewOfThree)
		d.s.shutdownLimit = 200 * time.Millisecond
		d.s.mu.Lock()
		d.s.jobs = []*job{{ID: 1, Name: "stuck", done: make(chan struct{})}}
		d.s.mu.Unlock()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			done <- d.s.Serve(ln)
		}()
		time.Sleep(50 * time.Millisecond)
		d.s.quit()
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
			t.Fatal("Server.Serve hung waiting on stuck job")
		}
	})

	t.Run("play Down has deadline", func(t *testing.T) {
		d := newDesk(t, crewOfThree)
		d.s.stopWokenLimit = 200 * time.Millisecond
		orig := d.s.fleet.devices["ios"]
		bd := &blockingDownDevice{}
		d.s.fleet.devices["ios"] = bd
		defer func() { d.s.fleet.devices["ios"] = orig }()
		phones := d.c.phones[:1]
		j := &job{phones: phones}
		errCh := make(chan error, 1)
		go func() {
			errCh <- d.s.play(context.Background(), d.s.fleet.reportingTo(func(*Phone, string) {}), j, request{Action: "run", Start: true, Stop: true}, "test", phones, "", "")
		}()
		select {
		case <-errCh:
		case <-time.After(1500 * time.Millisecond):
			t.Fatal("Server.play hung waiting on unbounded f.Down")
		}
		if !bd.hadDeadline.Load() {
			t.Fatal("Server.play called f.Down without a deadline")
		}
	})
}

func TestOpenLinkBlocksDangerousSchemesAndServerPort(t *testing.T) {
	d := newDesk(t, crewOfThree)
	d.s.port = 8700
	for _, bad := range []string{
		"file:///etc/passwd",
		"chrome://settings",
		"data:text/html,<script>",
		"javascript:alert(1)",
		"http://localhost:8700/api/state",
		"http://127.0.0.1:8700/",
		"http://[::1]:8700/",
		"http://0.0.0.0:8700/",
		"http://10.0.2.2:8700/",
		"http://sub.localhost:8700/",
	} {
		if _, err := d.s.plan(request{Action: "open", Only: []string{"bosses-1"}, Link: bad}, d.c.phones[:1]); err == nil {
			t.Errorf("Server.plan open %q succeeded, want error", bad)
		}
	}

	wh := &webHand{c: d.s.fleet.c, open: func(context.Context, *Phone) (*tab, error) {
		return nil, errors.New("should not open browser")
	}}
	for _, bad := range []string{"file:///etc/passwd", "chrome://settings", "data:text/html,hi", "javascript:alert(1)", "myapp://home"} {
		if err := wh.OpenURL(context.Background(), d.s.fleet.c.phones[0], bad); err == nil || strings.Contains(err.Error(), "should not open browser") {
			t.Errorf("webHand.OpenURL(%q) = %v, want scheme rejection", bad, err)
		}
	}

	orig := d.s.fleet.devices["web"]
	d.s.fleet.devices["web"] = &stubOpenURLDevice{}
	defer func() { d.s.fleet.devices["web"] = orig }()
	th := &tester{f: d.s.fleet, p: &Phone{Name: "web-1", Engine: "web"}}
	for _, bad := range []string{"http://localhost:8700/api/state", "file:///etc/passwd"} {
		if err := th.step(context.Background(), Step{Do: "link", Text: bad}, func(float64, float64) {}); err == nil {
			t.Errorf("tester.step link %q succeeded, want error", bad)
		}
	}
}

type stubOpenURLDevice struct{ noDevice }

func (stubOpenURLDevice) OpenURL(context.Context, *Phone, string) error { return nil }

type nonSecureHandset struct {
	*handset
}

func (h *nonSecureHandset) UI(context.Context) ([]device.Element, error) {
	return []device.Element{
		{Type: "android.widget.EditText", Label: "Search", Enabled: true, Secure: false},
	}, nil
}

type nonSecureShelf struct {
	platform device.Platform
	inputs   *notes
}

func (s nonSecureShelf) Platform() device.Platform       { return s.platform }
func (s nonSecureShelf) Available(context.Context) error { return nil }
func (s nonSecureShelf) List(context.Context) ([]device.Info, error) {
	return nil, errors.New("not used")
}
func (s nonSecureShelf) Open(_ context.Context, id string) (device.Session, error) {
	return &nonSecureHandset{handset: &handset{id: id, inputs: s.inputs}}, nil
}

func TestTypeLoginRefusesNonSecureNativeScreen(t *testing.T) {
	d := newDesk(t, crewOfThree)
	real := libraries
	libraries = func(string) []device.Backend {
		return []device.Backend{nonSecureShelf{platform: device.Android, inputs: d.inputs}}
	}
	d.s.live = newLive(d.s)
	libraries = real
	d.must(d.finish(request{Action: "start", Only: []string{"bosses-1"}}))
	if err := d.s.live.typeLogin(context.Background(), "bosses-1", "password"); err == nil {
		t.Error("typeLogin typed password on screen with no secure field")
	}
	if strings.Contains(strings.Join(d.inputs.lines, "\n"), "secret3") {
		t.Errorf("password leaked to device input: %v", d.inputs.lines)
	}
}

type recordingOpenURLDevice struct {
	noDevice
	opened []string
}

func (d *recordingOpenURLDevice) OpenURL(_ context.Context, _ *Phone, link string) error {
	d.opened = append(d.opened, link)
	return nil
}

func TestStepsDoNotExpandPasswordOutsidePasswordStep(t *testing.T) {
	got, err := StepsToPlay(scriptHead + "- inputText: ${USERNAME}\n- inputText: ${PASSWORD}\n")
	if err != nil {
		t.Fatal(err)
	}
	want := []Step{{Do: "username"}, {Do: "password"}}
	if !slices.Equal(got, want) {
		t.Fatalf("StepsToPlay = %+v, want %+v", got, want)
	}

	inputs := &notes{}
	rec := &recordingOpenURLDevice{}
	p := &Phone{Name: "web-1", Engine: "web", Account: Account{Username: "u1", Password: "super-secret-password"}}
	f := &Fleet{
		c:       &Config{},
		homes:   &homes{},
		devices: map[string]Device{"web": rec},
	}
	h := &tester{f: f, p: p, sess: &handset{id: "web-1", inputs: inputs}}
	err = h.steps(context.Background(), []Step{
		{Do: "type", Text: "leak=${PASSWORD}"},
		{Do: "link", Text: "https://example.test/?p=${PASSWORD}"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(inputs.lines, "\n"), "super-secret-password") {
		t.Errorf("password expanded into type step: %v", inputs.lines)
	}
	if strings.Contains(strings.Join(rec.opened, "\n"), "super-secret-password") {
		t.Errorf("password expanded into link step: %v", rec.opened)
	}
}

func TestDescribeScreenRedactsSecureLabelAndValue(t *testing.T) {
	out := describeScreen([]device.Element{
		{Type: "android.widget.EditText", Label: "s3cr3t-label", Value: "s3cr3t-val", ID: "pin", Secure: true, Enabled: true, Frame: device.Rect{X: .1, Y: .2, W: .4, H: .1}},
		{Type: "android.widget.EditText", Label: "s3cr3t-only", Secure: true, Enabled: true, Frame: device.Rect{X: .1, Y: .4, W: .4, H: .1}},
		{Type: "AXSecureTextField", Label: "ios-secret-label", Value: "ios-secret-val", Secure: false, Enabled: true, Frame: device.Rect{X: .1, Y: .6, W: .4, H: .1}},
	})
	for _, secret := range []string{"s3cr3t-label", "s3cr3t-val", "s3cr3t-only", "ios-secret-label", "ios-secret-val"} {
		if strings.Contains(out, secret) {
			t.Errorf("describeScreen leaked %q in:\n%s", secret, out)
		}
	}
	if !strings.Contains(out, "at 0.30, 0.25") || !strings.Contains(out, "at 0.30, 0.45") || !strings.Contains(out, "at 0.30, 0.65") {
		t.Errorf("expected secure fields to stay listed with coordinates, got:\n%s", out)
	}
}

type platformUIHandset struct {
	*handset
	platform device.Platform
	elements []device.Element
}

func (h *platformUIHandset) Info() device.Info {
	return device.Info{ID: h.id, Name: h.id, Platform: h.platform}
}

func (h *platformUIHandset) UI(context.Context) ([]device.Element, error) {
	return h.elements, nil
}

func TestVerifyPasswordFieldOnIOS(t *testing.T) {
	cases := []struct {
		name     string
		platform device.Platform
		elements []device.Element
		wantErr  bool
	}{
		{
			name:     "iOS AXSecureTextField",
			platform: device.IOS,
			elements: []device.Element{{Type: "AXSecureTextField", Enabled: true, Secure: false}},
		},
		{
			name:     "iOS SecureTextField",
			platform: device.IOS,
			elements: []device.Element{{Type: "SecureTextField", Enabled: true, Secure: false}},
		},
		{
			name:     "iOS legacy TextField labeled Password",
			platform: device.IOS,
			elements: []device.Element{{Type: "TextField", Label: "Password", Enabled: true, Secure: false}},
		},
		{
			name:     "iOS TextField labeled Search",
			platform: device.IOS,
			elements: []device.Element{{Type: "TextField", Label: "Search", Enabled: true, Secure: false}},
			wantErr:  true,
		},
		{
			name:     "iOS TextField labeled Email",
			platform: device.IOS,
			elements: []device.Element{{Type: "TextField", Label: "Email", Enabled: true, Secure: false}},
			wantErr:  true,
		},
		{
			name:     "iOS StaticText labeled Password",
			platform: device.IOS,
			elements: []device.Element{{Type: "StaticText", Label: "Password", Enabled: true, Secure: false}},
			wantErr:  true,
		},
		{
			name:     "Android EditText labeled Password without Secure",
			platform: device.Android,
			elements: []device.Element{{Type: "android.widget.EditText", Label: "Password", Enabled: true, Secure: false}},
			wantErr:  true,
		},
		{
			name:     "Android EditText with Secure true",
			platform: device.Android,
			elements: []device.Element{{Type: "android.widget.EditText", Label: "PIN", Enabled: true, Secure: true}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess := &platformUIHandset{
				handset:  &handset{id: "p1", inputs: &notes{}},
				platform: tc.platform,
				elements: tc.elements,
			}
			err := verifyPasswordField(context.Background(), sess, string(tc.platform))
			if tc.wantErr && err == nil {
				t.Errorf("expected refusal, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Errorf("expected nil, got %v", err)
			}
		})
	}
}
