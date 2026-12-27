package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// shopSite is a sign-up page as shops have them: longer than the screen, with
// fields, choices, a list that scrolls by itself, and a second page.
func shopSite(t *testing.T) *httptest.Server {
	const style = `<!doctype html><meta name=viewport content="width=device-width,initial-scale=1"><title>Shop</title><style>html{scroll-behavior:smooth}body{font:16px sans-serif;margin:20px}#row{display:flex;overflow-x:auto;gap:10px}#row p{flex:none;width:200px;background:#eee}label{display:block;margin:16px 0}input[type=text],select{display:block;width:100%;height:48px;margin:6px 0;box-sizing:border-box;font-size:16px}button{width:100%;height:52px}#list{height:200px;overflow:auto;border:1px solid}</style>`
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, style, `<h1>Open your shop</h1>`)
		for _, name := range []string{"Shop name", "Shop link", "Your email", "WhatsApp number"} {
			fmt.Fprintf(w, `<label>%s<input type=text placeholder="%s"></label><p>We ask for this only once.</p>`, name, name)
		}
		fmt.Fprint(w, `<label>Registered?<select><option>Choose<option>Yes<option>No</select></label><label>Size of your team<input type=range id=range min=0 max=100 value=0 style="width:100%"></label><label>Opens on<input type=date id=date></label><div id=row><p>Clothes<p>Shoes<p>Books<p>Toys<p>Tools</div><label><input type=checkbox id=terms> I agree to the terms</label><div id=list>`)
		for i := range 60 {
			fmt.Fprintf(w, `<p>Town number %d</p>`, i)
		}
		fmt.Fprint(w, `</div><div onclick="this.dataset.n=+this.dataset.n+1" data-n=0 id=plain style="height:60px;margin:20px 0;background:#eee"></div>`)
		for i := range 30 {
			fmt.Fprintf(w, `<p>Rule %d of this shop is short.</p>`, i)
		}
		fmt.Fprint(w, `<button onclick="location='/next'">Continue</button><p>Need help?</p>`)
	})
	mux.HandleFunc("GET /next", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, style, `<h1>Choose a plan</h1>`, strings.Repeat("<p>Everything a shop needs.</p>", 60), `<button onclick="history.back()">Change my details</button>`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// mouse is a person who uses the first browser phone on the page, with the
// messages that the page sends (see web/view.js).
type mouse struct {
	*desk
	ctx context.Context
	ws  *websocket.Conn
	on  []string

	history string // what the first phone showed
}

func newMouse(t *testing.T, n int, site *httptest.Server) *mouse {
	return newMouseFor(t, fmt.Sprintf("{name: shops, platform: web, count: %d}", n), site)
}

func newMouseFor(t *testing.T, groups string, site *httptest.Server) *mouse {
	needBrowser(t)
	d := newDesk(t, "groups: ["+groups+"]")
	file := filepath.Join(d.c.dir, "fleet.yaml")
	text, err := os.ReadFile(file)
	d.must(err)
	d.must(os.WriteFile(file, []byte(strings.Replace(string(text), "backend: "+d.c.Backend, "backend: "+site.URL, 1)), 0o600))
	d.s.reload()
	t.Cleanup(func() { d.finish(request{Action: "erase"}) })
	d.must(d.finish(request{Action: "start"}))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	m := &mouse{desk: d, ctx: ctx}
	for _, p := range d.s.fleet.c.phones {
		m.on = append(m.on, p.Name)
	}
	m.ws, _, err = websocket.Dial(ctx, strings.Replace(d.web.URL, "http", "ws", 1)+"/api/film/"+m.on[0], &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + d.s.key}}})
	d.must(err)
	t.Cleanup(func() { m.ws.CloseNow() })
	m.ws.SetReadLimit(8 << 20)
	go func() {
		for {
			if _, _, err := m.ws.Read(ctx); err != nil {
				return
			}
		}
	}()
	d.s.live.follow(m.on[0], m.on[1:])
	return m
}

func (m *mouse) send(what map[string]any) {
	data, _ := json.Marshal(what)
	m.must(m.ws.Write(m.ctx, websocket.MessageText, data))
}

// what a phone shows, as the page itself knows it.
func (m *mouse) state(phone string) (out string) {
	m.t.Helper()
	tab, err := m.fleetTab(phone)
	m.must(err)
	tab.run(m.ctx, `[location.pathname, 'y' + Math.round(scrollY), ...[...document.querySelectorAll('input,select')].map(e => e.type === 'checkbox' ? e.checked : e.value), document.querySelector('phonecrew-list') ? 'list open' : '', Math.round(document.querySelector('#row')?.scrollLeft), document.querySelector('#list')?.scrollTop | 0, document.querySelector('#plain')?.dataset.n].join('|')`, &out)
	return out
}

// option is something in an open drop-down list.
func option(text string) string {
	return "[...document.querySelector('phonecrew-list').shadowRoot.querySelectorAll('button')].find(b => b.textContent === " + strconv.Quote(text) + ")"
}

// spot is the middle of something on the first phone: a selector, or a script.
func (m *mouse) spot(selector string) (x, y float64) {
	m.t.Helper()
	tab, err := m.fleetTab(m.on[0])
	m.must(err)
	if !strings.HasPrefix(selector, "[...") {
		selector = "document.querySelector(" + strconv.Quote(selector) + ")"
	}
	var at []float64
	m.must(tab.run(m.ctx, `(r => [(r.left + r.width / 2) / innerWidth, (r.top + r.height / 2) / innerHeight])((`+selector+`).getBoundingClientRect())`, &at))
	return at[0], at[1]
}

func (m *mouse) tap(selector string) {
	x, y := m.spot(selector)
	m.send(map[string]any{"touch": "down", "x": x, "y": y})
	time.Sleep(60 * time.Millisecond)
	m.send(map[string]any{"touch": "up", "x": x, "y": y})
}

// drag moves a finger sideways, slowly enough not to throw anything.
func (m *mouse) drag(selector string, from, by float64) {
	_, y := m.spot(selector)
	m.send(map[string]any{"touch": "down", "x": from, "y": y})
	for i := 1; i <= 20; i++ {
		time.Sleep(16 * time.Millisecond)
		m.send(map[string]any{"touch": "move", "x": from + by*float64(i)/20, "y": y})
	}
	time.Sleep(100 * time.Millisecond)
	m.send(map[string]any{"touch": "up", "x": from + by, "y": y})
}

// wheel turns the wheel over a point, many small turns a second as a trackpad does.
func (m *mouse) wheel(x, y, by float64, turns int) {
	for range turns {
		m.send(map[string]any{"wheel": true, "x": x, "y": y, "dy": by})
		time.Sleep(8 * time.Millisecond)
	}
}

// swipe drags the page with a finger and lets go while it moves.
func (m *mouse) swipe(x, y, by float64) {
	m.send(map[string]any{"touch": "down", "x": x, "y": y})
	for i := 1; i <= 10; i++ {
		time.Sleep(12 * time.Millisecond)
		m.send(map[string]any{"touch": "move", "x": x, "y": y + by*float64(i)/10})
	}
	m.send(map[string]any{"touch": "up", "x": x, "y": y + by})
}

// together waits until all phones show the same as the first, and says how long
// that took once the first had come to rest.
func (m *mouse) together(what string, limit time.Duration) time.Duration {
	m.t.Helper()
	leader := m.state(m.on[0])
	rest, began := time.Now(), time.Now()
	for {
		same, seen := 0, []string{}
		if now := m.state(m.on[0]); now != leader {
			leader, rest = now, time.Now()
		}
		for _, p := range m.on[1:] {
			s := m.state(p)
			if s == leader {
				same++
			}
			seen = append(seen, s)
		}
		if same == len(m.on)-1 && time.Since(rest) > 300*time.Millisecond {
			m.history += leader + "\n"
			took := max(0, time.Since(rest)-300*time.Millisecond)
			for began := time.Now(); ; time.Sleep(10 * time.Millisecond) { // and Phonecrew knows it
				if crew := m.s.live.state()[0]; len(crew.Behind)+len(crew.Coming) == 0 {
					m.t.Logf("%-28s %4d ms after the first phone was at rest", what, took.Milliseconds())
					return took
				} else if time.Since(began) > 3*time.Second {
					m.t.Errorf("%s: all are together, but the page is told %+v", what, crew)
					return took
				}
			}
		}
		if time.Since(began) > limit {
			m.t.Errorf("%s: %d of %d are not where the first phone is, %s\nthey: %s\nstate %+v\n%s", what, len(m.on)-1-same, len(m.on)-1, leader, strings.Join(seen, "\n      "), m.s.live.state(), strings.Join(m.s.log.list(0), "\n"))
			return limit
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestBrowserPhonesFollow(t *testing.T) {
	n := 4
	if more, err := strconv.Atoi(os.Getenv("BROWSERS")); err == nil {
		n = more
	}
	m := newMouse(t, n, shopSite(t))
	const limit = 20 * time.Second
	m.together("the start", limit)
	m.wheel(.5, .5, .01, 60)
	m.together("wheel down", limit)
	m.wheel(.5, .5, .03, 80)
	m.together("wheel to the end", limit)
	m.wheel(.5, .5, -.03, 120)
	m.together("wheel to the top", limit)
	m.tap("input")
	m.together("tap a field", limit)
	for _, r := range "Sunny" {
		m.send(map[string]any{"text": string(r)})
		time.Sleep(40 * time.Millisecond)
	}
	m.together("type a name", limit)
	m.wheel(.5, .5, .012, 50)
	m.together("wheel to the terms", limit)
	m.tap("select")
	m.together("open a drop-down list", limit)
	tab, err := m.fleetTab(m.on[1])
	m.must(err)
	things, err := tab.things(m.ctx) // what scripts and AIs find
	m.must(err)
	if names := inWords(things); !strings.Contains(names, `"label":"Yes"`) || strings.Contains(names, "Shop name") {
		t.Errorf("an open list should be all there is: %s", names)
	}
	m.tap(option("Yes"))
	m.together("choose in it", limit)
	m.drag("#range", .1, .5)
	m.together("move a slider", limit)
	m.drag("#row", .8, -.5)
	m.together("push a row aside", limit)
	m.tap("#date")
	for _, r := range "12312026" {
		m.send(map[string]any{"text": string(r)})
	}
	m.together("type a date", limit)
	m.tap("#terms")
	m.together("tick the terms", limit)
	m.tap("#terms")
	m.together("untick them", limit)
	m.must(tab.run(m.ctx, "document.querySelector('#terms').click()", nil)) // on one phone they are ticked already
	m.tap("#terms")
	m.together("tick them, also where they were", limit)
	x, y := m.spot("#list")
	m.wheel(x, y, .01, 20)
	m.together("wheel in a list", limit)
	m.tap("#plain")
	m.together("tap something without a name", limit)
	m.wheel(.05, .3, .03, 80)
	m.together("wheel to the end again", limit)
	m.tap("button")
	m.together("go to the next page", limit)
	m.wheel(.5, .5, .02, 60)
	m.together("wheel there", limit)
	m.swipe(.5, .3, .5)
	m.together("throw it with a finger", limit)
	if want := "|Sunny||||Yes|61|2026-12-31|true|"; !strings.Contains(m.history, want) {
		t.Errorf("the first phone never showed %q:\n%s", want, m.history)
	}
}

// Phones that show their own data, load slower, or have something in the way.
func TestBrowserPhonesCloseCookieNotices(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><meta name=viewport content="width=device-width"><h1>Hello</h1><button style="height:44px" onclick="this.textContent='Saved'">Save</button><p>One<p>Two<p>Three`)
		if strings.HasSuffix(r.Header.Get("X-Forwarded-For"), ".2") { // the others have seen it before
			fmt.Fprint(w, `<div id=n style="position:fixed;inset:0;background:#fff">We use cookies<button onclick="done('all')">Accept all</button><button onclick="done('few')">Only necessary</button></div><script>const done = x => { document.title = x; n.remove(); }</script>`)
		}
	})
	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)
	m := newMouse(t, 3, site)
	m.tap("button")
	tab, err := m.fleetTab(m.on[1])
	m.must(err)
	var got string
	if err := waitFor(m.ctx, "the button behind the notice", 5*time.Second, func() (bool, error) {
		tab.run(m.ctx, "document.title + document.querySelector('button').textContent", &got)
		return got == "fewSaved", nil
	}); err != nil {
		t.Errorf("%v: %s\n%s", err, got, strings.Join(m.s.log.list(0), "\n"))
	}
}

func TestBrowserPhonesDiffer(t *testing.T) {
	const style = `<!doctype html><meta name=viewport content="width=device-width"><style>body{font:16px sans-serif;margin:20px}a,button{display:block;height:44px}p{height:60px}</style>`
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		who, _ := r.Cookie("who")
		if who == nil {
			who = &http.Cookie{}
		}
		fmt.Fprintf(w, `%s<h1>Hello %s</h1>`, style, who.Value)
		for i := range len(who.Value) { // the lists are not equally long
			fmt.Fprintf(w, `<p>%s has task %d</p>`, who.Value, i)
		}
		fmt.Fprint(w, `<a href="/details">Details</a>`, strings.Repeat("<p>The rules are the same for all.</p>", 20))
		if who.Value == "Bo" {
			fmt.Fprint(w, `<div id=box style="position:fixed;inset:0;background:#fffc">News for Bo</div>`)
		}
	})
	mux.HandleFunc("GET /details", func(w http.ResponseWriter, r *http.Request) {
		if who, _ := r.Cookie("who"); who != nil && who.Value == "Carla" {
			time.Sleep(1500 * time.Millisecond)
		}
		fmt.Fprint(w, style, `<h1>Details</h1><button onclick="this.textContent='Saved'">Save</button><p>One<p>Two<p>Three`)
	})
	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)
	m := newMouse(t, 3, site)
	for i, who := range []string{"Ann", "Bo", "Carla"} {
		tab, err := m.fleetTab(m.on[i])
		m.must(err)
		m.must(tab.run(m.ctx, "document.cookie = 'who="+who+"'; void setTimeout(() => location.reload())", nil))
	}
	time.Sleep(500 * time.Millisecond)
	crew := func() CrewState { return m.s.live.state()[0] }
	until := func(what string, ok func() bool) {
		t.Helper()
		for began := time.Now(); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Since(began) > 10*time.Second {
				t.Fatalf("%s: %+v\n%s", what, crew(), strings.Join(m.s.log.list(0), "\n"))
			}
		}
	}
	at := func(phone int) (path string) {
		tab, _ := m.fleetTab(m.on[phone])
		tab.run(m.ctx, "location.pathname + (document.querySelector('button')?.textContent ?? '')", &path)
		return path
	}
	m.tap("a")
	until("the phone with something in the way says so", func() bool { return crew().Behind[m.on[1]] == "Something covers “Details”" })
	until("the slow one gets there by itself", func() bool {
		return at(2) == "/detailsSave" && len(crew().Coming) == 0 && len(crew().Behind) == 1
	})
	m.tap("button")
	until("and does the next step", func() bool { return at(2) == "/detailsSaved" })
	if got := at(1); got != "/" {
		t.Errorf("the phone with something in the way is at %s", got)
	}
	tab, _ := m.fleetTab(m.on[1])
	m.must(tab.run(m.ctx, "document.querySelector('#box').remove()", nil)) // somebody closes it by hand
	until("then it does all that it missed", func() bool { return at(1) == "/detailsSaved" && len(crew().Behind)+len(crew().Coming) == 0 })
}

// Every role has a page of its own behind the same button, and a phone that is
// asked to sign in there is still told apart.
func TestBrowserPhonesOfOtherRoles(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><meta name=viewport content="width=device-width"><style>body{font:16px sans-serif}a{display:block;height:44px}p{height:40px}</style><a id=home href="/">Home</a><a id=today href="/today">Today</a>`)
		who, _ := r.Cookie("who")
		switch {
		case r.URL.Path == "/":
			fmt.Fprint(w, `<h1>Hello</h1><p>One<p>Two<p>Three<p>Four<p>Five`)
		case who == nil:
			fmt.Fprint(w, `<h1>Your shift</h1><p>Harbour Gate<p>Patrol<p>Clock in`)
		case who.Value == "out":
			fmt.Fprint(w, `<h1>Please sign in</h1><label>E-mail<input></label><label>Password<input type=password></label><button>Sign in</button>`)
		default:
			fmt.Fprint(w, `<h1>Your team</h1><p>Amina<p>Tom<p>Lena<p>Omar<p>Rosa<p>Jin<p>Maya<p>Noah`)
		}
	})
	site := httptest.NewServer(mux)
	t.Cleanup(site.Close)
	m := newMouseFor(t, "{name: guards, platform: web, count: 2}, {name: supervisors, platform: web, count: 2}", site)
	for phone, who := range map[string]string{"supervisors-1": "supervisor", "supervisors-2": "out"} {
		tab, err := m.fleetTab(phone)
		m.must(err)
		m.must(tab.run(m.ctx, "void (document.cookie = 'who="+who+"')", nil))
	}
	crew := func() CrewState { return m.s.live.state()[0] }
	level := func() (bool, error) { st := crew(); return len(st.Own)+len(st.Coming)+len(st.Behind) == 0, nil }
	m.must(waitFor(m.ctx, "all level", 5*time.Second, level))
	m.tap("#today")
	m.must(waitFor(m.ctx, "own screens", 3*time.Second, func() (bool, error) {
		return strings.Join(crew().Own, " ") == "supervisors-1" && strings.Join(crew().Coming, " ") == "supervisors-2", nil
	}))
	m.must(waitFor(m.ctx, "the phone without a login", 10*time.Second, func() (bool, error) {
		st := crew()
		return len(st.Behind) == 1 && st.Behind["supervisors-2"] == "Asks for a login", nil
	}))
	m.tap("#home")
	m.must(waitFor(m.ctx, "all level again", 5*time.Second, level))
}

// A browser that crashes is noticed at once, and takes part again after a start.
func TestBrowserPhoneCrashes(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<!doctype html><meta name=viewport content="width=device-width"><h1>Hello</h1><button style="height:44px" onclick="this.textContent = 'Saved'">Save</button>`)
	}))
	t.Cleanup(site.Close)
	m := newMouse(t, 3, site)
	crew := func() CrewState { return m.s.live.state()[0] }
	level := func() (bool, error) { return len(crew().Behind)+len(crew().Coming) == 0, nil }
	m.must(waitFor(m.ctx, "all level", 5*time.Second, level))

	p := m.s.config().phone(m.on[1])
	device := m.s.fleet.device(p).(*webDevice)
	pid, ok := device.pid(m.c.deviceName(p))
	if !ok {
		t.Fatal("it does not run")
	}
	process, err := os.FindProcess(pid)
	m.must(err)
	m.must(process.Kill())
	m.must(waitFor(m.ctx, "the phone counts as off", 5*time.Second, func() (bool, error) {
		_, off := m.s.phonesIn(Off)
		return len(off) == 1 && strings.HasPrefix(crew().Behind[m.on[1]], "It is off"), nil
	}))
	if log := strings.Join(m.s.log.list(0), "\n"); !strings.Contains(log, m.on[1]+" closed by itself") {
		t.Error(log)
	}
	m.must(m.finish(request{Action: "start", Only: []string{m.on[1]}}))
	m.must(waitFor(m.ctx, "all level again", 8*time.Second, level))
	m.tap("button")
	m.must(waitFor(m.ctx, "all saved", 5*time.Second, func() (bool, error) {
		for _, phone := range m.on {
			tab, err := m.fleetTab(phone)
			if err != nil {
				return false, err
			}
			var text string
			if tab.run(m.ctx, "document.querySelector('button').textContent", &text); text != "Saved" {
				return false, nil
			}
		}
		return true, nil
	}))
}
