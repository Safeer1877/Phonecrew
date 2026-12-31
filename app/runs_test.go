package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// newWebDesk is the page with browser phones on it, which are real ones.
func newWebDesk(t *testing.T) *desk {
	needBrowser(t)
	site := staffSite(t)
	d := newDesk(t, webGroups)
	file := filepath.Join(d.c.dir, "fleet.yaml")
	text, err := os.ReadFile(file)
	d.must(err)
	d.must(os.WriteFile(file, []byte(strings.Replace(string(text), "backend: "+d.c.Backend, "backend: "+site.URL, 1)), 0o600))
	d.s.reload()
	t.Cleanup(func() { d.finish(request{Action: "erase"}) })
	return d
}

// latest is the newest result.
func (d *desk) latest() *Run {
	d.t.Helper()
	list := d.s.runs.list()
	if len(list) == 0 {
		d.t.Fatal("no results")
	}
	run, err := d.s.runs.get(list[0].ID)
	d.must(err)
	return run
}

func (r *Run) did(phone int) string {
	var out []string
	for _, s := range r.Phones[phone].Steps {
		out = append(out, s.What+" "+s.Result)
	}
	return strings.Join(out, ", ")
}

func TestChecksAndResults(t *testing.T) {
	d := newWebDesk(t)

	// Signing in switches the phones on first, uses each one's own login and
	// writes down every step.
	d.must(d.finish(request{Action: "run", Script: "check:sign-in", Start: true, By: "clock"}))
	run := d.latest()
	if run.Result != passed || run.Name != "Sign in" || run.By != "clock" || len(run.Phones) != 2 {
		t.Fatalf("%+v", run)
	}
	want := "Open the app passed, Type its username passed, Type its password passed, Send the login passed, Is signed in passed"
	if got := run.did(1); got != want {
		t.Errorf("did %q", got)
	}
	steps := run.Phones[0].Steps
	if s := steps[3]; s.X == nil || *s.Y < .1 || s.Picture == "" || run.Phones[0].Last == "" {
		t.Errorf("no picture or place of the tap: %+v", s)
	}
	if steps[1].Screen != steps[3].Screen || steps[3].Screen == steps[4].Screen || steps[4].Screen != run.Phones[1].Screen {
		t.Errorf("screens are not told apart: %+v and %d", steps, run.Phones[1].Screen)
	}
	raw, err := os.ReadFile(filepath.Join(d.s.runs.dir, run.ID, "run.json"))
	d.must(err)
	if strings.Contains(string(raw), "secret-") {
		t.Error("a password is in the result")
	}

	// The next day it is still signed in. A changed password shows, in the app's words.
	d.must(d.finish(request{Action: "run", Script: "check:signed-in"}))
	d.must(d.finish(request{Action: "run", Script: "check:sign-in", Only: []string{"guards-1"}}))
	if got := d.latest().did(0); got != "Open the app passed, Was signed in already, or asks for no login passed" {
		t.Errorf("signed in twice: %s", got)
	}
	file := filepath.Join(d.c.dir, "fleet.yaml")
	text, _ := os.ReadFile(file)
	d.must(os.WriteFile(file, []byte(strings.Replace(string(text), "secret-bob", "secret-old", 1)), 0o600))
	d.s.reload()
	d.must(d.s.scripts.Save("sign out", scriptHead+"- tapOn: Sign out\n- assertVisible: Welcome\n"))
	d.must(d.finish(request{Action: "run", Script: "sign out"}))
	if err := d.finish(request{Action: "run", Script: "check:signed-in"}); err == nil || !strings.Contains(err.Error(), "asks for a login again") {
		t.Errorf("signed out, and got %v", err)
	}
	waited := waitLong
	defer func() { waitLong = waited }()
	if err := d.finish(request{Action: "run", Script: "check:sign-in"}); err == nil {
		t.Error("a wrong password passed")
	}
	run = d.latest()
	if run.Result != failed || run.Phones[0].Result != passed || run.Phones[1].Result != failed || !strings.Contains(run.Phones[1].Why, "Wrong password") {
		t.Errorf("a wrong password: %s, %+v", run.Phones[0].Result, run.Phones[1])
	}

	// A script says what it missed, and what was there instead.
	waitLong = 0
	d.must(d.s.scripts.Save("lost", scriptHead+"- tapOn: Payslips\n"))
	if d.finish(request{Action: "run", Script: "lost", Only: []string{"guards-1"}, Pictures: "end"}) == nil {
		t.Error("a missing button passed")
	}
	if p := d.latest().Phones[0]; !strings.Contains(p.Why, "Tap “Payslips”: “Payslips” is not on the screen. It shows: Hello ann") || p.Steps[0].Picture != "" || p.Last == "" {
		t.Errorf("%+v", p)
	}

	// The page can read, show, hand on and delete results.
	var list struct{ Runs []RunLine }
	_, body := d.call("GET", "/api/runs", nil, nil)
	d.must(json.Unmarshal([]byte(body), &list))
	if len(list.Runs) != 7 || list.Runs[0].Count[failed] != 1 {
		t.Errorf("list %+v", list)
	}
	id := list.Runs[0].ID
	if code, body := d.call("GET", "/api/runs/"+id+"/report", nil, nil); code != http.StatusOK || !strings.Contains(body, "data:image/jpeg") || !strings.Contains(body, "Payslips") {
		t.Errorf("report %d, %d bytes", code, len(body))
	}
	if code, body := d.call("GET", "/api/runs/"+id+"/"+d.latest().Phones[0].Last, nil, nil); code != http.StatusOK || !strings.HasPrefix(body, "\xff\xd8") {
		t.Errorf("picture %d", code)
	}
	for _, bad := range []string{"/api/runs/" + id + "/..%2f..%2fkey", "/api/runs/..%2f..", "/api/runs/" + id + "/run.txt"} {
		if code, body := d.call("GET", bad, nil, nil); code == http.StatusOK {
			t.Errorf("%s gives %q", bad, body)
		}
	}
	if code, _ := d.call("DELETE", "/api/runs/"+id, nil, nil); code != http.StatusOK || len(d.s.runs.list()) != 6 {
		t.Errorf("delete %d", code)
	}
}

func TestExplore(t *testing.T) {
	d := newWebDesk(t)
	d.must(d.finish(request{Action: "run", Script: "check:explore", Start: true, Only: []string{"guards-1"}}))
	run := d.latest()
	did := run.did(0)
	if !strings.Contains(did, "Tap “My shifts”") || strings.Contains(did, "Sign out") || strings.Contains(did, "Clock in") {
		t.Errorf("walked %s", did)
	}
	// Every move is a step of its own, else the map would show ways that aren't there.
	if !strings.Contains(did, "Go back") || strings.Count(did, "Open the app") < 2 {
		t.Errorf("moves are missing: %s", did)
	}
	if _, err := d.fleetTab("guards-1"); err != nil {
		t.Error(err)
	}
}

func (d *desk) fleetTab(phone string) (*tab, error) {
	p := d.s.config().phone(phone)
	return d.s.fleet.device(p).(interface {
		tab(context.Context, *Phone) (*tab, error)
	}).tab(context.Background(), p)
}

func TestLoginFields(t *testing.T) {
	at := func(kind, label string, y float64) device.Element {
		return device.Element{Type: kind, Label: label, Enabled: true, Frame: device.Rect{X: .1, Y: y, W: .8, H: .05}}
	}
	for name, c := range map[string]struct {
		screen         []device.Element
		user, password string
	}{
		"both":           {[]device.Element{at("TextField", "Email", .3), at("SecureTextField", "Password", .4)}, "Email", "Password"},
		"without names":  {[]device.Element{at("TextField", "", .2), at("TextField", "abc", .3), {Type: "EditText", Secure: true, Enabled: true, Label: "x", Frame: device.Rect{X: .1, Y: .4, W: .8, H: .05}}}, "abc", "x"},
		"one at a time":  {[]device.Element{at("TextField", "Phone number", .3)}, "Phone number", ""},
		"only a search":  {[]device.Element{at("TextField", "Search staff", .1), at("Button", "Sign out", .9)}, "", ""},
		"nothing to say": {nil, "", ""},
	} {
		user, password := loginFields(c.screen)
		label := func(e *device.Element) string {
			if e == nil {
				return ""
			}
			return e.Label
		}
		if label(user) != c.user || label(password) != c.password {
			t.Errorf("%s: %q and %q", name, label(user), label(password))
		}
	}
}

// What a person does on one phone becomes a script for all of them.
func TestRecording(t *testing.T) {
	d := newWebDesk(t)
	ctx := context.Background()
	d.must(d.finish(request{Action: "start"}))
	d.s.refresh()
	d.ask("/api/record", map[string]string{"phone": "guards-1"})
	d.must(d.finish(request{Action: "launch", Only: []string{"guards-1"}}))
	sess, release, err := d.s.live.open(ctx, "guards-1")
	d.must(err)
	defer release()
	tap := func(name string) {
		t.Helper()
		d.must(pause(ctx, 900*time.Millisecond)) // a person looks first
		things, err := d.s.live.read(ctx, "guards-1")
		d.must(err)
		e := findElement(things, name)
		if e == nil {
			t.Fatalf("no %q in %s", name, describeScreen(things))
		}
		at := device.Touch{X: e.Frame.X + e.Frame.W/2, Y: e.Frame.Y + e.Frame.H/2}
		d.must(stroke(ctx, sess, at, at, 60*time.Millisecond))
	}
	tap("Email")
	for _, letter := range "anm" {
		d.must(sess.Type(ctx, string(letter)))
	}
	press := func(code string) {
		for _, down := range []bool{true, false} {
			d.must(sess.(device.Keyboard).Key(ctx, device.Key{Code: code, Down: down}))
		}
	}
	press("Backspace")
	press("KeyN")
	tap("Password")
	d.must(d.s.live.typeLogin(ctx, "guards-1", "password"))
	press("Enter")
	tap("My shifts")
	d.must(pause(ctx, 900*time.Millisecond))
	for range 14 {
		d.must(stroke(ctx, sess, device.Touch{X: .5, Y: .8}, device.Touch{X: .5, Y: .2}, 60*time.Millisecond))
	}
	tap("Take this shift")
	d.must(pause(ctx, 900*time.Millisecond))
	at := device.Touch{X: .97, Y: .97}
	d.must(stroke(ctx, sess, at, at, 60*time.Millisecond))

	var out struct{ Steps []Step }
	d.must(json.Unmarshal([]byte(d.ask("/api/recorded", map[string]string{"phone": "guards-1"})), &out))
	want := []Step{{"open", ""}, {"tap", "Email"}, {"username", ""}, {"tap", "Password"}, {"password", ""}, {"enter", ""},
		{"tap", "My shifts"}, {"find", "Take this shift"}, {"tap", "Take this shift"}, {"spot", "97%,97%"}}
	if !slices.Equal(out.Steps, want) {
		t.Fatalf("recorded %+v", out.Steps)
	}
	if len(d.s.live.crews) != 0 {
		t.Error("something still watches the phone")
	}
	d.ask("/api/scripts", scriptInput{Name: "take a shift", Steps: append(out.Steps, Step{"see", "Shift is yours"})})
	d.must(d.finish(request{Action: "run", Script: "take a shift", Only: []string{"guards-2"}}))
	if got, simple := ScriptToSteps(d.script("take a shift")); !simple || len(got) != len(want)+1 {
		t.Errorf("the builder can't show it: %+v", got)
	}
}

func (d *desk) script(name string) string {
	text, err := d.s.scripts.Read(name)
	d.must(err)
	return text
}

// The report of maestro-runner becomes steps with small pictures, and the large
// ones go.
func TestPlayerReport(t *testing.T) {
	d := newDesk(t, crewOfThree)
	d.must(d.s.scripts.Save("signin", scriptHead+"- tapOn: Email\n- inputText: ${PASSWORD}\n- assertVisible: Hello\n"))
	report := filepath.Join(d.state, "report")
	d.must(os.MkdirAll(filepath.Join(report, "assets"), 0o755))
	d.must(os.MkdirAll(filepath.Join(report, "flows"), 0o755))
	d.must(os.WriteFile(filepath.Join(report, "report.json"), []byte(`{"flows":[{"dataFile":"flows/flow-000.json"}]}`), 0o644))
	d.must(os.WriteFile(filepath.Join(report, "flows", "flow-000.json"), []byte(`{"commands":[
		{"type":"tapOn","yaml":"tapOn: Email","status":"passed","duration":1500,"element":{"bounds":{"x":100,"y":320,"width":200,"height":0}},"artifacts":{"screenshotBefore":"assets/a.png","screenshotAfter":"assets/a.png"}},
		{"type":"inputText","yaml":"inputText: secret3","status":"passed","artifacts":{}},
		{"type":"assertVisible","yaml":"assertVisible: Hello","status":"failed","error":{"message":"secret3 is wrong"},"artifacts":{"screenshotAfter":"assets/a.png"}}]}`), 0o644))
	screen, err := os.ReadFile(filepath.Join(d.state, "screen.png"))
	d.must(err)
	d.must(os.WriteFile(filepath.Join(report, "assets", "a.png"), screen, 0o644))
	d.must(d.finish(request{Action: "run", Script: "signin", Only: []string{"bosses"}, Start: true}))
	p := d.latest().Phones[0]
	if len(p.Steps) != 3 || p.Steps[0].What != "Tap “Email”" || p.Steps[1].What != "Type its password" || p.Steps[2].Why != "•••• is wrong" || p.Steps[0].Seconds != 1.5 {
		t.Fatalf("%+v", p.Steps)
	}
	if s := p.Steps[0]; s.X == nil || *s.X != 200./720 || *s.Y != .25 || s.Picture == "" || p.Steps[1].Picture == "" || p.Last == "" {
		t.Errorf("%+v", s)
	}
	big, _ := filepath.Glob(filepath.Join(d.c.dir, ".phonecrew", "reports", "*", "*", "*", "assets"))
	if len(big) != 0 {
		t.Errorf("large pictures stay: %v", big)
	}
	if !strings.Contains(d.calls(), "--artifacts always") {
		t.Error("no pictures were asked for")
	}
}

// A script that looks for a text must not be content with a part of another one.
func TestScriptsWantTheWholeText(t *testing.T) {
	things := []device.Element{{Type: "Text", Label: "Sign in to see your shifts."}, {Type: "Text", Label: "Save (draft)"}, {Type: "Button", Label: "SIGN IN"}, {Type: "Text", Label: "Hello Tom"}}
	for text, want := range map[string]string{"Shifts": "", "Sign in": "SIGN IN", ".*shifts.*": "Sign in to see your shifts.", "Save (draft)": "Save (draft)", "Hello .*": "Hello Tom", "Hello": "", "(": ""} {
		got := ""
		if e := findNamed(things, text); e != nil {
			got = e.Label
		}
		if got != want {
			t.Errorf("%q finds %q, want %q", text, got, want)
		}
	}
	if e := findElement(things, "shifts"); e == nil {
		t.Error("an AI can't point at a part of a text any more")
	}
}

// What was tested before a crash is not lost, and says that it is not all.
func TestResultsSurviveACrash(t *testing.T) {
	before := &runs{dir: t.TempDir(), changed: func() {}, open: map[string]*recorder{}}
	rec, err := before.begin("Sign in", "you", request{}, []*Phone{{Name: "a"}, {Name: "b"}, {Name: "c"}})
	if err != nil {
		t.Fatal(err)
	}
	rec.begins("a")
	rec.ends("a", time.Second, nil)
	rec.saved = time.Time{} // two seconds later
	rec.begins("b")

	after := &runs{dir: before.dir, changed: func() {}, open: map[string]*recorder{}}
	list := after.list()
	if len(list) != 1 || list[0].Result != stopped || list[0].Why == "" || list[0].Ended.IsZero() || list[0].Count[passed] != 1 || list[0].Count[stopped] != 1 || list[0].Count[skipped] != 1 {
		t.Errorf("%+v", list)
	}
}

func TestSetupRepairedByHand(t *testing.T) {
	d := newDesk(t, webGroups)
	file := filepath.Join(d.c.dir, "fleet.yaml")
	good, err := os.ReadFile(file)
	d.must(err)
	d.must(os.WriteFile(file, []byte("groups: [{"), 0o600))
	d.s.reload()
	d.s.repaired()
	if d.s.config() != nil {
		t.Fatal("a broken setup was taken")
	}
	d.must(os.WriteFile(file, good, 0o600))
	d.must(os.Chtimes(file, time.Now(), time.Now().Add(time.Second)))
	d.s.repaired()
	if d.s.config() == nil {
		t.Error("the repaired setup was not read")
	}
}

// Two pages with one layout and another colour at the top are two screens. The
// same page with other words, or in the colours of another role, is one.
func TestScreensToldApart(t *testing.T) {
	page := func(top color.RGBA, rows ...int) image.Image {
		img := image.NewRGBA(image.Rect(0, 0, 300, 650))
		fill := func(r image.Rectangle, c color.Color) {
			draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
		}
		fill(img.Bounds(), color.White)
		fill(image.Rect(0, 40, 300, 180), top)
		for i, wide := range rows {
			fill(image.Rect(20, 220+i*70, 20+wide, 250+i*70), color.Black)
		}
		return img
	}
	green, blue := color.RGBA{20, 110, 70, 255}, color.RGBA{30, 90, 190, 255}
	r := &recorder{run: &Run{}}
	home := r.screenOf("a", newLook(page(green, 200, 180, 220, 120, 90)))
	for name, c := range map[string]struct {
		picture image.Image
		same    bool
	}{
		"with a changed word":         {page(green, 200, 180, 220, 150, 90), true},
		"in the colours of a role":    {page(blue, 200, 180, 220, 120, 90), true},
		"another page laid out alike": {page(blue, 200, 180, 240, 200, 200), false},
		"another page":                {page(green, 60, 250), false},
	} {
		if got := (&recorder{run: r.run, screens: r.screens[:1:1]}).screenOf("a", newLook(c.picture)); (got == home) != c.same {
			like, _ := newLook(c.picture).same(r.screens[0])
			t.Errorf("%s: the same is %v, %d%% alike", name, got == home, like)
		}
	}
}

// Not every app begins with a plain form.
func TestSignInsOfManyKinds(t *testing.T) {
	needBrowser(t)
	const style, form = `<!doctype html><meta name=viewport content="width=device-width"><style>button{display:block;height:44px}</style>`,
		`<label>Email<input id=u></label><label>Password<input id=p type=password></label><button onclick="enter(p.value === 'ok-' + u.value)">Sign in</button>`
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, style, form, `<script>const enter = ok => parent.postMessage(ok, '*')</script>`)
	}))
	t.Cleanup(other.Close)
	const inside = `document.body.innerHTML = '<h1>My day</h1>'`
	pages := []string{
		// A notice about cookies, and the form comes from another website.
		`<h1>Harbour</h1><iframe style="width:100%;height:300px" src="` + other.URL + `"></iframe><script>onmessage = e => { if (e.data === true) ` + inside + ` }</script>` +
			`<div id=n style="position:fixed;inset:0;background:#0008"><p>We use cookies.</p><button onclick="n.remove()">Accept all</button></div>`,
		// It loads for a while, and introduces itself.
		`<h1>Loading…</h1><script>const enter = ok => { if (ok) ` + inside + ` }; setTimeout(() => document.body.innerHTML = '<div id=i><h1>Plan your week</h1><button>Next</button><button onclick="i.remove(); f.hidden = false">Skip</button></div><div id=f hidden>' + ` + "`" + form + "`" + ` + '</div>', 4500)</script>`,
		form + `<script>const enter = () => { document.body.innerHTML = '<h1>Check your messages</h1><p>Enter the 6-digit code</p><input placeholder="Code">' }</script>`,
		`<h1>News</h1><p>For everybody`,
		// Flutter draws everything, and tells what it is once somebody clicks here.
		`<canvas></canvas><flt-semantics-placeholder style="position:absolute;inset:0"></flt-semantics-placeholder><script>const enter = ok => { if (ok) ` + inside + ` };
			const p1 = document.querySelector('flt-semantics-placeholder'); p1.onclick = e => { const r = p1.getBoundingClientRect(); if (Math.hypot(e.clientX - r.width / 2, e.clientY - r.height / 2) < 1) document.body.innerHTML = ` + "`" + form + "`" + ` }</script>`,
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from := r.Header.Get("X-Forwarded-For")
		fmt.Fprint(w, style, pages[from[len(from)-1]-'1'])
	}))
	t.Cleanup(site.Close)
	accounts := []string{}
	for i := range pages {
		accounts = append(accounts, fmt.Sprintf("{username: u%d, password: ok-u%d}", i, i))
	}
	d := newDesk(t, fmt.Sprintf("groups: [{name: guards, platform: web, count: %d, accounts: [%s]}]", len(pages), strings.Join(accounts, ", ")))
	file := filepath.Join(d.c.dir, "fleet.yaml")
	text, err := os.ReadFile(file)
	d.must(err)
	d.must(os.WriteFile(file, []byte(strings.Replace(string(text), "backend: "+d.c.Backend, "backend: "+site.URL, 1)), 0o600))
	d.s.reload()
	t.Cleanup(func() { d.finish(request{Action: "erase"}) })
	d.finish(request{Action: "run", Script: "check:sign-in", Start: true}) // one of them fails
	run := d.latest()
	for i, want := range []string{"Is signed in passed", "Is signed in passed", "Check the login failed", "Was signed in already, or asks for no login passed", "Is signed in passed"} {
		if did := run.did(i); !strings.HasSuffix(did, want) {
			t.Errorf("phone %d: %s (%s)", i+1, did, run.Phones[i].Why)
		}
	}
	if why := run.Phones[2].Why; !strings.Contains(why, "wants a code") {
		t.Error(why)
	}
	if did := run.did(1); !strings.Contains(did, "Tap “Skip”") {
		t.Error(did)
	}
}

func TestOnTheWayToASignIn(t *testing.T) {
	screen := func(names ...string) (out []device.Element) {
		for i, name := range names {
			kind, name := "Button", name
			if text, ok := strings.CutPrefix(name, "="); ok {
				kind, name = "StaticText", text
			}
			out = append(out, device.Element{Type: kind, Label: name, Enabled: true, Frame: device.Rect{X: .1, Y: .1 + .06*float64(i), W: .5, H: .05}})
		}
		return out
	}
	name := func(e *device.Element) string {
		if e == nil {
			return ""
		}
		return e.Label
	}
	for _, c := range []struct {
		screen         []device.Element
		cookie, onward string
	}{
		{screen("=We use cookies", "Accept all", "Only necessary"), "Only necessary", ""},
		{screen("=Diese Website verwendet Cookies", "Einstellungen", "Alle akzeptieren"), "Alle akzeptieren", ""},
		{screen("=Accept this shift?", "Accept", "Decline"), "", ""},
		{screen("=Plan your week", "Next", "Skip"), "", "Skip"},
		{screen("=Bienvenue", "Suivant"), "", "Suivant"},
		{screen("=Order 12", "Next", "Shifts", "Messages"), "", ""},
	} {
		if got := name(cookieButton(c.screen)); got != c.cookie {
			t.Errorf("%s: closes cookies with %q", key(c.screen), got)
		}
		if got := name(onward(c.screen)); got != c.onward {
			t.Errorf("%s: goes on with %q", key(c.screen), got)
		}
	}
	for text, want := range map[string]bool{"Loading…": true, "Bitte warten": true, "Loading bay 3": true, "Shifts": false} {
		if loading(screen("="+text)) != want {
			t.Errorf("loading %q", text)
		}
	}
	if loading(screen("=Loading bay 3", "Shifts", "Messages", "Me", "Today")) {
		t.Error("a full screen is not loading")
	}
}

// A walk goes back with the app's own buttons.
func TestAtlas(t *testing.T) {
	now := []device.Element{{Type: "Button", Label: "Back home", Enabled: true, Frame: device.Rect{X: .1, Y: .1, W: .5, H: .05}}}
	a := atlas{leads: map[passage]string{{"roster", "back home"}: "home", {"home", "menu"}: "menu", {"home", "roster"}: "roster"}, used: map[passage]int{}, left: map[string]bool{"menu": true}}
	for range 3 {
		if b := a.toward("chat", now); b == nil || b.Label != "Back home" {
			t.Fatalf("%v", b)
		}
	}
	if b := a.toward("chat", now); b != nil {
		t.Error("goes around in circles")
	}
	a.left["menu"], a.used = false, map[passage]int{}
	if b := a.toward("chat", now); b != nil {
		t.Error("goes on though nothing is new")
	}
}

func TestRecorderPlayerBlocksPathTraversal(t *testing.T) {
	base := t.TempDir()
	outsideFlow := filepath.Join(base, "outside-flow.json")
	if err := os.WriteFile(outsideFlow, []byte(`{"commands":[{"type":"assertVisible","yaml":"assertVisible: secret","status":"passed","artifacts":{}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{R: 200, G: 10, B: 10, A: 255}}, image.Point{}, draw.Src)
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	outsidePNG := filepath.Join(base, "outside-secret.png")
	if err := os.WriteFile(outsidePNG, pngBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	flowFile := filepath.Join(base, "signin.yaml")
	if err := os.WriteFile(flowFile, []byte(scriptHead+"- assertVisible: ok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &Phone{Name: "bosses-1", Group: "bosses", Platform: "android"}

	newRec := func(t *testing.T) *recorder {
		t.Helper()
		store := &runs{dir: t.TempDir(), changed: func() {}, open: map[string]*recorder{}}
		rec, err := store.begin("test", "you", request{}, []*Phone{p})
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}

	t.Run("dataFile dotdot", func(t *testing.T) {
		reportDir := filepath.Join(base, "report-data-dotdot")
		if err := os.MkdirAll(reportDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(reportDir, "report.json"), []byte(`{"flows":[{"dataFile":"../outside-flow.json"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		rec := newRec(t)
		rec.player(p, flowFile, reportDir)
		if got := len(rec.run.Phones[0].Steps); got != 0 {
			t.Fatalf("imported %d steps from outside dataFile, want 0", got)
		}
	})

	t.Run("dataFile symlink", func(t *testing.T) {
		reportDir := filepath.Join(base, "report-data-symlink")
		if err := os.MkdirAll(filepath.Join(reportDir, "flows"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsideFlow, filepath.Join(reportDir, "flows", "escape.json")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(reportDir, "report.json"), []byte(`{"flows":[{"dataFile":"flows/escape.json"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		rec := newRec(t)
		rec.player(p, flowFile, reportDir)
		if got := len(rec.run.Phones[0].Steps); got != 0 {
			t.Fatalf("imported %d steps from symlink dataFile, want 0", got)
		}
	})

	t.Run("screenshot dotdot", func(t *testing.T) {
		reportDir := filepath.Join(base, "report-shot-dotdot")
		if err := os.MkdirAll(filepath.Join(reportDir, "flows"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(reportDir, "report.json"), []byte(`{"flows":[{"dataFile":"flows/flow-000.json"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		flowData := `{"commands":[{"type":"assertVisible","yaml":"assertVisible: ok","status":"passed","artifacts":{"screenshotBefore":"../outside-secret.png","screenshotAfter":"../outside-secret.png"}}]}`
		if err := os.WriteFile(filepath.Join(reportDir, "flows", "flow-000.json"), []byte(flowData), 0o600); err != nil {
			t.Fatal(err)
		}
		rec := newRec(t)
		rec.player(p, flowFile, reportDir)
		rp := rec.run.Phones[0]
		if len(rp.Steps) != 1 {
			t.Fatalf("got %d steps, want 1", len(rp.Steps))
		}
		if rp.Steps[0].Picture != "" || rp.Last != "" {
			t.Fatalf("read outside screenshot: picture=%q last=%q", rp.Steps[0].Picture, rp.Last)
		}
	})

	t.Run("screenshot symlink", func(t *testing.T) {
		reportDir := filepath.Join(base, "report-shot-symlink")
		if err := os.MkdirAll(filepath.Join(reportDir, "flows"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(reportDir, "assets"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outsidePNG, filepath.Join(reportDir, "assets", "escape.png")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(reportDir, "report.json"), []byte(`{"flows":[{"dataFile":"flows/flow-000.json"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		flowData := `{"commands":[{"type":"assertVisible","yaml":"assertVisible: ok","status":"passed","artifacts":{"screenshotBefore":"assets/escape.png","screenshotAfter":"assets/escape.png"}}]}`
		if err := os.WriteFile(filepath.Join(reportDir, "flows", "flow-000.json"), []byte(flowData), 0o600); err != nil {
			t.Fatal(err)
		}
		rec := newRec(t)
		rec.player(p, flowFile, reportDir)
		rp := rec.run.Phones[0]
		if len(rp.Steps) != 1 {
			t.Fatalf("got %d steps, want 1", len(rp.Steps))
		}
		if rp.Steps[0].Picture != "" || rp.Last != "" {
			t.Fatalf("read symlink screenshot: picture=%q last=%q", rp.Steps[0].Picture, rp.Last)
		}
	})
}
