package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// A toy is a phone that is good enough to be operated: it draws its screen,
// scrolls, runs on after a swipe, and opens pages. No two of them behave alike.
type toy struct {
	device.Session
	id string

	mu       sync.Mutex
	page     string
	scrolled float64
	loading  time.Duration // before a page shows up
	runsOn   float64       // how far it goes on after a swipe
	nameless bool          // like a web page on an iPhone, whose buttons have no names
	dark     bool
	dialog   string
	buttons  []string // of the dialog, if others than usual
	field    string
	typed    map[string]string
	did      []string
	on       bool              // its switch
	tellsOn  bool              // as iPhones do, see UI
	deaf     bool              // too busy for touches
	goes     map[string]string // where buttons lead for its role, if elsewhere

	down, last device.Touch
	at         time.Time
	drags      bool
}

type item struct {
	y    float64 // in pixels of a screen of 200 by 430
	text string
	kind string // button, field or text
	to   string // the page it opens
}

const toyW, toyH, toyBar = 200, 430, 34

var pages = func() map[string][]item {
	home := []item{{60, "Hello staff", "text", ""}, {90, "Clock in", "button", "clock"}, {130, "Email", "field", ""}, {160, "Password", "field", ""}, {215, "Quiet", "switch", ""}, {190, "Sign in", "button", "inside"}}
	words := strings.Fields("invoice margin supplier warranty billing stock repairs drawer counter office mobile accessory shop khata")
	for i := range 60 {
		home = append(home, item{230 + float64(i)*22, fmt.Sprintf("%s %s %d", words[i%14], words[(i*5+3)%14], i*37), "text", ""})
	}
	home = append(home, item{701, "Night shift", "button", "night"})
	page := func(title string) (out []item) {
		out = []item{{50, "Home", "button", "home"}}
		for i := range 14 {
			out = append(out, item{90 + float64(i)*24, fmt.Sprintf("%s %s %d", title, words[(i*3+len(title))%14], i), "text", ""})
		}
		return out
	}
	return map[string][]item{"home": home, "clock": page("clocked"), "inside": page("welcome"), "night": page("dark hours"), "other": page("settings")}
}()

func (t *toy) height() float64 {
	last := pages[t.page][len(pages[t.page])-1]
	return max(toyH, last.y+60)
}

// shown lists what is on the screen, with its place there.
func (t *toy) shown() []item {
	if t.dialog != "" {
		names := t.buttons
		if names == nil {
			names = []string{"Not Now", "Save Password"}
		}
		return []item{{200, t.dialog, "text", ""}, {230, names[0], "button", ""}, {260, names[1], "button", ""}}
	}
	list := []item{{12, "PHONECREW", "text", ""}}
	for _, it := range pages[t.page] {
		if it.y -= t.scrolled; it.y > toyBar && it.y < toyH-20 {
			list = append(list, it)
		}
	}
	return list
}

func (t *toy) draw() image.Image {
	t.mu.Lock()
	defer t.mu.Unlock()
	back, front := color.Gray{240}, color.Gray{20}
	if t.dark {
		back, front = front, back
	}
	img := image.NewRGBA(image.Rect(0, 0, toyW, toyH))
	for i := range img.Pix {
		img.Pix[i] = back.Y
	}
	pen := font.Drawer{Dst: img, Src: image.NewUniform(front), Face: basicfont.Face7x13}
	for _, it := range t.shown() {
		pen.Dot = fixed.P(16, int(it.y)+13)
		text := it.text
		if v := t.typed[it.text]; v != "" {
			text = v
		}
		pen.DrawString(text)
		if it.kind == "switch" {
			for y := range 16 {
				for x := range 16 {
					if img.Set(100+x, int(it.y)+y, front); t.on {
						img.Set(100+x, int(it.y)+y, back)
						img.Set(130+x, int(it.y)+y, front)
					}
				}
			}
		}
		if it.kind != "text" {
			for x := 10; x < 150; x++ {
				img.Set(x, int(it.y)-2, front)
				img.Set(x, int(it.y)+18, front)
			}
		}
	}
	return img
}

func (t *toy) UI(context.Context) ([]device.Element, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.nameless {
		return []device.Element{{Type: "WebView", Label: "Shop", Enabled: true, Frame: device.Rect{W: 1, H: 1}}}, nil
	}
	var out []device.Element
	for _, it := range t.shown() {
		value := ""
		if it.kind == "switch" && t.tellsOn {
			value = map[bool]string{true: "1", false: "0"}[t.on]
		}
		out = append(out, device.Element{Value: value, Type: map[string]string{"button": "Button", "field": "TextField", "text": "StaticText", "switch": "Switch"}[it.kind], Label: it.text,
			Enabled: true, Frame: device.Rect{X: .05, Y: (it.y - 2) / toyH, W: .7, H: 20. / toyH}})
	}
	return out, nil
}

func (t *toy) Close() error { return nil }
func (t *toy) Touch(_ context.Context, to device.Touch) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	const slop = 5
	now := time.Now()
	scroll := func(by float64) { t.scrolled = max(0, min(t.height()-toyH, t.scrolled+by)) }
	switch {
	case to.Phase == device.Down:
		t.down, t.drags = to, false
	case t.drags:
		speed := (t.last.Y - to.Y) * toyH / max(.001, now.Sub(t.at).Seconds())
		scroll((t.last.Y - to.Y) * toyH)
		if to.Phase == device.Up && math.Abs(speed) > 60 {
			scroll(speed * t.runsOn)
		}
	case math.Abs(to.Y-t.down.Y)*toyH > slop:
		t.drags = true
	case to.Phase == device.Up:
		if !t.deaf {
			t.press(to.X*toyW, to.Y*toyH)
		}
	}
	if to.Phase != device.Up || to.Y != t.last.Y {
		t.at = now
	}
	t.last = to
	return nil
}

func (t *toy) press(x, y float64) {
	t.field = ""
	for _, it := range t.shown() {
		if it.kind == "text" || x < 10 || x > 150 || y < it.y-2 || y > it.y+18 {
			continue
		}
		t.did = append(t.did, it.text)
		switch {
		case t.dialog != "":
			t.dialog = ""
		case it.kind == "switch":
			t.on = !t.on
		case it.kind == "field":
			t.field = it.text
		default:
			time.AfterFunc(t.loading, func() { t.set(func() { t.page, t.scrolled = cmp.Or(t.goes[it.to], it.to), 0 }) })
		}
		return
	}
	t.did = append(t.did, "nothing")
}

func (t *toy) Type(_ context.Context, text string) error {
	t.set(func() {
		if t.typed[t.field] += text; t.field == "" {
			t.did = append(t.did, "typed into nothing")
		}
	})
	return nil
}
func (t *toy) Key(_ context.Context, k device.Key) error { return nil }
func (t *toy) set(do func()) {
	t.mu.Lock()
	defer t.mu.Unlock()
	do()
}
func (t *toy) get() (page string, scrolled float64, did string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.page, t.scrolled, strings.Join(t.did, ", ")
}

type toyShop struct {
	device.Backend
	platform device.Platform
	toys     map[string]*toy // by the name of the phone
}

func (s toyShop) Platform() device.Platform       { return s.platform }
func (s toyShop) Available(context.Context) error { return nil }
func (s toyShop) Open(_ context.Context, id string) (device.Session, error) {
	return s.toys[strings.TrimPrefix(id, "UDID-phonecrew.demo.")], nil
}

// newCrew starts n iPhones. The first leads the others.
func newCrew(t *testing.T, n int, change func(i int, p *toy)) (*desk, []*toy) {
	t.Helper()
	return newMixedCrew(t, n, 0, change)
}

// newMixedCrew starts some supervisors too, who do the same as the guards.
func newMixedCrew(t *testing.T, guards, supervisors int, change func(i int, p *toy)) (*desk, []*toy) {
	t.Helper()
	accounts := []string{}
	toys, byID := []*toy{}, map[string]*toy{}
	for i := range guards + supervisors {
		name := phoneName("guards", i+1)
		if i < guards {
			accounts = append(accounts, fmt.Sprintf("{username: g%d@example.com, password: secret%d}", i+1, i+1))
		} else {
			name = phoneName("supervisors", i-guards+1)
		}
		p := &toy{id: name, page: "home", runsOn: .02 + .015*float64(i%4), loading: 30 * time.Millisecond, typed: map[string]string{}}
		if change != nil {
			change(i, p)
		}
		toys, byID[name] = append(toys, p), p
	}
	setup := fmt.Sprintf("groups:\n  - {name: guards, platform: ios, count: %d, app: crew, accounts: [%s]}\n", guards, strings.Join(accounts, ", "))
	if supervisors > 0 {
		setup += fmt.Sprintf("  - {name: supervisors, platform: ios, count: %d, app: crew}\n", supervisors)
	}
	d := newDesk(t, setup)
	libraries = func(string) []device.Backend { return []device.Backend{toyShop{platform: device.IOS, toys: byID}} }
	d.s.live.close()
	d.s.live = newLive(d.s)
	d.s.live.capture = func(_ context.Context, phone string) (image.Image, error) {
		return byID[phone].draw(), nil
	}
	d.must(d.finish(request{Action: "start"}))
	names := []string{}
	for _, p := range toys[1:] {
		names = append(names, p.id)
	}
	d.s.live.follow("guards-1", names)
	return d, toys
}

// hand is a person using the first phone.
type hand struct {
	*desk
	sess device.Session
}

func (d *desk) hand() hand {
	d.t.Helper()
	sess, release, err := d.s.live.open(context.Background(), "guards-1")
	d.must(err)
	d.t.Cleanup(release)
	return hand{d, sess}
}

func (h hand) tap(y float64) {
	h.t.Helper()
	at := device.Touch{X: .3, Y: y / toyH}
	h.must(stroke(context.Background(), h.sess, at, at, 60*time.Millisecond))
}

func (h hand) swipe(from, to float64, takes time.Duration) {
	h.t.Helper()
	h.must(stroke(context.Background(), h.sess, device.Touch{X: .4, Y: from / toyH}, device.Touch{X: .4, Y: to / toyH}, takes))
}

func (h hand) typeKeys(text string) {
	for _, r := range text {
		h.must(h.sess.Type(context.Background(), string(r)))
	}
}

func (h hand) until(what string, limit time.Duration, check func() bool) {
	h.t.Helper()
	if err := waitFor(context.Background(), what, limit, func() (bool, error) { return check(), nil }); err != nil {
		h.t.Fatalf("%v\nlog:\n%s", err, strings.Join(h.s.log.list(0), "\n"))
	}
}

func every(toys []*toy, ok func(p *toy) bool) func() bool {
	return func() bool { return !slices.ContainsFunc(toys, func(p *toy) bool { return !ok(p) }) }
}

func onPage(page string) func(*toy) bool {
	return func(p *toy) bool { at, _, _ := p.get(); return at == page }
}

func (d *desk) behind() map[string]string { return d.s.live.state()[0].Behind }

func TestOneHandForAllPhones(t *testing.T) {
	for _, nameless := range []bool{false, true} {
		t.Run(fmt.Sprintf("nameless %v", nameless), func(t *testing.T) {
			d, toys := newCrew(t, 5, func(i int, p *toy) {
				p.nameless, p.dark = nameless, i == 2
				if i == 3 {
					p.loading = 1200 * time.Millisecond // a slow one
				}
			})
			h := d.hand()
			level := func(p *toy) bool {
				_, first, _ := toys[0].get()
				_, own, _ := p.get()
				return math.Abs(first-own) < 3
			}
			// Every phone runs on differently far, and all end at the same place.
			h.swipe(350, 100, 150*time.Millisecond)
			h.until("the same place", 15*time.Second, every(toys, level))
			_, far, _ := toys[0].get()
			if far < 100 {
				t.Fatalf("the first phone scrolled only %.0f", far)
			}
			// The button is found where it is on each phone, even if one was moved.
			toys[4].set(func() { toys[4].scrolled -= 60 })
			h.tap(705 - far)
			h.until("the night shift", 15*time.Second, every(toys, onPage("night")))
			h.tap(56)
			h.until("the way home", 15*time.Second, every(toys, onPage("home")))
			for _, p := range toys {
				if _, _, did := p.get(); did != "Night shift, Home" {
					t.Errorf("%s pressed: %s", p.id, did)
				}
			}
			if b := d.behind(); len(b) > 0 {
				t.Errorf("behind: %v", b)
			}
		})
	}
}

func TestEveryPhoneTypesItsOwnLogin(t *testing.T) {
	d, toys := newCrew(t, 3, nil)
	h := d.hand()
	h.tap(135)
	h.typeKeys("g1@example.com")
	h.tap(165)
	h.typeKeys("secret1")
	h.tap(195)
	h.until("signed in", 15*time.Second, every(toys, onPage("inside")))
	for i, p := range toys {
		want := map[string]string{"Email": fmt.Sprintf("g%d@example.com", i+1), "Password": fmt.Sprintf("secret%d", i+1)}
		if !maps.Equal(p.typed, want) {
			t.Errorf("%s typed %v", p.id, p.typed)
		}
	}
	// Other text is the same everywhere, also if it begins like a login.
	h.tap(56)
	h.until("home", 15*time.Second, every(toys, onPage("home")))
	for _, p := range toys {
		p.set(func() { clear(p.typed) })
	}
	h.tap(135)
	h.typeKeys("g1 is late")
	h.until("the text", 15*time.Second, every(toys, func(p *toy) bool { p.mu.Lock(); defer p.mu.Unlock(); return p.typed["Email"] == "g1 is late" }))
}

func TestDialogs(t *testing.T) {
	t.Run("a known one is answered", func(t *testing.T) {
		d, toys := newCrew(t, 3, func(i int, p *toy) {
			if i == 1 {
				p.dialog = "Would you like to save this password?"
			}
		})
		d.hand().tap(95)
		d.hand().until("clocked in", 15*time.Second, every(toys, onPage("clock")))
		if _, _, did := toys[1].get(); did != "Not Now, Clock in" {
			t.Errorf("pressed: %s", did)
		}
	})
	t.Run("an unknown one stops only that phone, until it is gone", func(t *testing.T) {
		d, toys := newCrew(t, 3, func(i int, p *toy) {
			if p.nameless = true; i == 1 {
				p.dialog = "Something of its own"
			}
		})
		h := d.hand()
		h.tap(95)
		h.until("clocked in", 15*time.Second, func() bool { return onPage("clock")(toys[2]) && d.behind()["guards-2"] != "" })
		h.tap(56)
		h.until("home again", 15*time.Second, func() bool { return onPage("home")(toys[2]) })
		if _, _, did := toys[1].get(); did != "" {
			t.Errorf("the stopped phone pressed: %s", did)
		}
		toys[1].set(func() { toys[1].dialog = "" }) // by hand
		h.until("no phone behind", 20*time.Second, func() bool { return len(d.behind()) == 0 && onPage("home")(toys[1]) })
	})
	for name, pace := range map[string]time.Duration{"one that only the leader has is skipped by the others": time.Second, "also when the leader goes on at once": 100 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			d, toys := newCrew(t, 3, func(i int, p *toy) {
				if i == 0 {
					p.dialog = "Would you like to save this password?"
				}
			})
			h := d.hand()
			h.tap(236)
			h.until("closed", 5*time.Second, func() bool { _, _, did := toys[0].get(); return did == "Not Now" })
			time.Sleep(pace)
			h.tap(95)
			h.until("clocked in", 15*time.Second, every(toys, onPage("clock")))
			if _, _, did := toys[1].get(); did != "Clock in" {
				t.Errorf("pressed: %s", did)
			}
		})
	}
}

// A phone that was too busy for a tap gets it once more, but only when asked to.
func TestTapAgain(t *testing.T) {
	d, toys := newCrew(t, 3, func(i int, p *toy) { p.deaf = i == 1 })
	h := d.hand()
	h.tap(95)
	h.until("a phone behind", 15*time.Second, func() bool { return d.behind()["guards-2"] == "Shows another screen" })
	toys[1].set(func() { toys[1].deaf = false })
	if st := d.s.live.state()[0]; !st.LastTap {
		t.Error("the page is not told that the tap can be repeated")
	}
	d.ask("/api/tap-again", map[string]string{"leader": "guards-1", "phone": "guards-2"})
	h.until("clocked in", 15*time.Second, func() bool { return len(d.behind()) == 0 && onPage("clock")(toys[1]) })
	h.typeKeys("x")
	if err := d.s.live.tapAgain("guards-1", "guards-2"); err == nil {
		t.Error("repeated a tap though something was typed since")
	}
}

// Other roles have other screens behind the same button. That is not being
// behind, as long as the button did something.
func TestOtherRolesHaveOwnScreens(t *testing.T) {
	d, toys := newMixedCrew(t, 2, 1, func(i int, p *toy) {
		if i == 2 {
			p.goes = map[string]string{"clock": "other"}
		}
	})
	h := d.hand()
	own := func() string { return strings.Join(d.s.live.state()[0].Own, " ") }
	level := func() bool { st := d.s.live.state()[0]; return len(st.Behind)+len(st.Coming) == 0 }
	h.tap(95)
	h.until("the guard's page, and the supervisor's own", slowPage, func() bool { return level() && onPage("clock")(toys[1]) && own() == "supervisors-1" })
	h.tap(56)
	h.until("home", slowPage, func() bool { return level() && every(toys, onPage("home"))() && own() == "" })
	h.tap(95)
	h.until("the pages again", slowPage, func() bool { return level() && own() == "supervisors-1" })
	toys[2].set(func() { toys[2].deaf = true })
	h.tap(56)
	h.until("a phone behind", 15*time.Second, func() bool { return d.behind()["supervisors-1"] == "Shows another screen" })
	if len(d.behind()) != 1 {
		t.Errorf("behind: %v", d.behind())
	}
}

func TestPhonesCatchUp(t *testing.T) {
	d, toys := newCrew(t, 3, nil)
	h := d.hand()
	if err := d.s.live.catchUp("guards-1", "guards-2"); err == nil {
		t.Error("caught up without a beginning")
	}
	d.s.live.fresh([]*Phone{{Name: "guards-1"}, {Name: "guards-2"}, {Name: "guards-3"}}, "Opening the app", Step{Do: "open"}, func(_ context.Context, phone string) error {
		p := toys[phone[len(phone)-1]-'1']
		p.set(func() { p.page, p.scrolled = "home", 0 })
		return nil
	})
	h.tap(95)
	h.until("clocked in", 15*time.Second, every(toys, onPage("clock")))
	h.tap(56)
	h.until("home", 15*time.Second, every(toys, onPage("home")))
	d.s.live.follow("guards-1", nil) // a new crew still knows the beginning
	d.s.live.follow("guards-1", []string{"guards-2", "guards-3"})
	toys[1].set(func() { toys[1].page = "other" })
	time.Sleep(time.Second)
	h.swipe(300, 200, 200*time.Millisecond)
	h.until("a phone behind", 25*time.Second, func() bool { return d.behind()["guards-2"] != "" })
	if d.s.live.crewOf("guards-1").followers[1].note != "" {
		t.Error("the other phone is behind as well")
	}
	d.ask("/api/catch-up", map[string]string{"leader": "guards-1", "phone": "guards-2"})
	h.until("all together", 25*time.Second, func() bool {
		_, a, _ := toys[0].get()
		page, b, _ := toys[1].get()
		return len(d.behind()) == 0 && page == "home" && math.Abs(a-b) < 3
	})

	d.s.live.follow("guards-1", nil)
	h.tap(300) // alone, so the others can't know the way any more
	d.s.live.follow("guards-1", []string{"guards-2"})
	if err := d.s.live.catchUp("guards-1", "guards-2"); err == nil {
		t.Error("caught up with a phone that went its own way")
	}
}

// A phone whose switch is on already keeps it on, also when it does everything
// once more.
func TestSwitchesDontFlipBack(t *testing.T) {
	for _, tells := range []bool{true, false} {
		t.Run(fmt.Sprintf("the phone tells it %v", tells), func(t *testing.T) {
			d, toys := newCrew(t, 3, func(i int, p *toy) { p.tellsOn = tells })
			d.s.live.fresh([]*Phone{{Name: "guards-1"}, {Name: "guards-2"}, {Name: "guards-3"}}, "Opening the app", Step{Do: "open"}, func(_ context.Context, phone string) error {
				p := toys[phone[len(phone)-1]-'1']
				p.set(func() { p.page, p.scrolled = "home", 0 })
				return nil
			})
			h := d.hand()
			at := func(on bool) func() bool {
				return every(toys, func(p *toy) bool { p.mu.Lock(); defer p.mu.Unlock(); return p.on == on })
			}
			rests := func() bool { st := d.s.live.state()[0]; return len(st.Behind)+len(st.Coming) == 0 }
			time.Sleep(time.Second)
			h.tap(220)
			h.until("all on", 10*time.Second, at(true))
			h.until("rest", 10*time.Second, rests)
			h.tap(95)
			h.until("clocked in", 15*time.Second, every(toys, onPage("clock")))
			h.until("rest", 10*time.Second, rests)
			h.ask("/api/catch-up", map[string]string{"leader": "guards-1", "phone": "guards-2"})
			time.Sleep(500 * time.Millisecond)
			h.until("caught up", 15*time.Second, func() bool { return onPage("clock")(toys[1]) && rests() })
			if !at(true)() {
				t.Error("catching up switched it off again")
			}
			h.tap(56)
			h.until("home", 15*time.Second, every(toys, onPage("home")))
			h.until("rest", 10*time.Second, rests)
			h.tap(220)
			h.until("all off", 10*time.Second, at(false))
			h.until("rest", 10*time.Second, rests)
			h.tap(220)
			time.Sleep(200 * time.Millisecond) // too quick to be seen between
			h.tap(220)
			h.until("rest", 15*time.Second, rests)
			if !at(false)() {
				t.Error("two quick taps should leave all off")
			}
		})
	}
}

// A page that is slow on one phone makes it late, not lost.
func TestSlowPhoneComesBack(t *testing.T) {
	d, toys := newCrew(t, 2, func(i int, p *toy) {
		if i == 1 {
			p.loading = slowPage + 5*time.Second
		}
	})
	h := d.hand()
	h.tap(95)
	h.until("a phone behind", 20*time.Second, func() bool { return d.behind()["guards-2"] != "" })
	h.until("the phone back, without any help", 25*time.Second, func() bool { return len(d.behind()) == 0 && onPage("clock")(toys[1]) })
	if _, err := os.Stat(filepath.Join(d.s.config().dir, ".phonecrew", "logs", "behind-guards-2.jpg")); err != nil {
		t.Error(err)
	}

	// While a phone is waited for, what is done next must not wait too.
	toys[1].set(func() { toys[1].page, toys[1].loading = "other", 0 })
	h.swipe(290, 300, 100*time.Millisecond) // the page is at its top, so it stays
	h.until("a phone behind", 20*time.Second, func() bool { return d.behind()["guards-2"] != "" })
	began := time.Now()
	h.tap(56)
	h.until("home", 10*time.Second, every(toys, onPage("home")))
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("the next tap took %s", took)
	}
}

// A mouse wheel moves a browser phone, and a finger does it on the others.
func TestWheelMovesOtherPhones(t *testing.T) {
	d, toys := newCrew(t, 3, nil)
	c := d.s.live.crewOf("guards-1")
	for range 10 {
		toys[0].set(func() { toys[0].scrolled += .06 * toyH })
		c.turned(.06)
		time.Sleep(20 * time.Millisecond)
	}
	d.hand().until("all are at the same place", 15*time.Second, every(toys, func(p *toy) bool {
		_, at, _ := p.get()
		return math.Abs(at-.6*toyH) < 4
	}))
}

func TestLiveLookRespectsCancellation(t *testing.T) {
	d := newDesk(t, crewOfThree)
	l := d.s.live
	for range cap(l.looks) {
		l.looks <- struct{}{}
	}
	t.Cleanup(func() {
		for len(l.looks) > 0 {
			<-l.looks
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := l.look(ctx, "guards-2", false)
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Live.look did not return after ctx cancellation while waiting on l.looks")
	}
	if got := len(l.looks); got != cap(l.looks) {
		t.Fatalf("len(l.looks) = %d, want %d", got, cap(l.looks))
	}
}

type clearingShelf struct {
	platform device.Platform
	inputs   *notes
	clear    func()
}

func (s clearingShelf) Platform() device.Platform       { return s.platform }
func (s clearingShelf) Available(context.Context) error { return nil }
func (s clearingShelf) List(context.Context) ([]device.Info, error) {
	return nil, errors.New("not used")
}
func (s clearingShelf) Open(_ context.Context, id string) (device.Session, error) {
	s.clear()
	return &handset{id: id, inputs: s.inputs}, nil
}

func TestNilConfigAndNilPicGuards(t *testing.T) {
	t.Run("crew.stood with nil pics", func(t *testing.T) {
		c1 := &crew{now: &view{after: 1, pic: nil}}
		s1 := &step{number: 1, seen: &sight{view: &view{pic: &picture{w: 1, h: 1}}}}
		if c1.stood(context.Background(), s1) {
			t.Error("expected false when now.pic is nil")
		}
		c2 := &crew{now: &view{after: 1, pic: &picture{w: 1, h: 1}}}
		s2 := &step{number: 1, seen: &sight{view: &view{pic: nil}}}
		if c2.stood(context.Background(), s2) {
			t.Error("expected false when s.seen.view.pic is nil")
		}
		s3 := &step{number: 1, seen: nil}
		if c2.stood(context.Background(), s3) {
			t.Error("expected false when s.seen is nil")
		}
	})

	t.Run("nil server config across live, follower, record, webpage, and jobs", func(t *testing.T) {
		d := newDesk(t, crewOfThree)
		savedCfg, savedFleet := d.s.c, d.s.fleet
		t.Cleanup(func() {
			d.s.mu.Lock()
			d.s.c = savedCfg
			d.s.mu.Unlock()
		})
		d.s.mu.Lock()
		d.s.c = nil
		d.s.mu.Unlock()

		if d.s.live.isWeb("guards-1") {
			t.Error("isWeb returned true with nil config")
		}
		if err := d.s.live.record("guards-1"); err == nil {
			t.Error("record succeeded with nil config")
		}
		c := &crew{live: d.s.live, name: "guards-1", stop: func() {}, tape: &tape{steps: []*step{{is: Step{Do: "type"}, text: "hi"}}}}
		d.s.live.mu.Lock()
		d.s.live.crews["guards-1"] = c
		d.s.live.mu.Unlock()
		if steps, err := d.s.live.recorded("guards-1"); err != nil || len(steps) != 1 || steps[0].Text != "hi" {
			t.Errorf("recorded with nil config = %+v, %v", steps, err)
		}

		inputs := &notes{}
		f := &follower{crew: c, name: "guards-2", sess: &handset{id: "guards-2", inputs: inputs}}
		if f.settledOwn(&step{number: 1}, &view{}, &view{}, &view{}) {
			t.Error("settledOwn returned true with nil config")
		}
		f.lost(context.Background(), "behind")
		if err := write(context.Background(), f, &step{text: "hi"}); err != nil {
			t.Errorf("write failed with nil config: %v", err)
		}
		if !inputs.has("guards-2 type hi") {
			t.Errorf("write did not type text with nil config: %v", inputs.lines)
		}

		// Jobs fresh callback after config becomes nil.
		d.s.mu.Lock()
		d.s.c = savedCfg
		d.s.mu.Unlock()
		d.must(d.finish(request{Action: "start", Only: []string{"bosses-1"}}))
		p := savedFleet.c.phone("bosses-1")
		j, err := d.s.plan(request{Action: "launch", Only: []string{p.Name}}, []*Phone{p})
		d.must(err)
		d.must(j.work(context.Background(), savedFleet))
		d.s.mu.Lock()
		d.s.c = nil
		d.s.mu.Unlock()
		d.s.live.mu.Lock()
		story := d.s.live.stories[p.Name]
		d.s.live.mu.Unlock()
		if len(story) == 0 {
			t.Fatal("expected fresh story step after launch")
		}
		if err := story[0].act(context.Background(), &follower{name: p.Name}, nil); !errors.Is(err, errNotRunning) {
			t.Errorf("fresh callback with nil config = %v, want errNotRunning", err)
		}
	})

	t.Run("typeLogin when config becomes nil after open", func(t *testing.T) {
		d := newDesk(t, crewOfThree)
		savedCfg := d.s.c
		t.Cleanup(func() {
			d.s.mu.Lock()
			d.s.c = savedCfg
			d.s.mu.Unlock()
		})
		d.must(d.finish(request{Action: "start", Only: []string{"bosses-1"}}))
		real := libraries
		libraries = func(string) []device.Backend {
			return []device.Backend{clearingShelf{
				platform: device.Android,
				inputs:   d.inputs,
				clear: func() {
					d.s.mu.Lock()
					d.s.c = nil
					d.s.mu.Unlock()
				},
			}}
		}
		d.s.live = newLive(d.s)
		libraries = real
		if err := d.s.live.typeLogin(context.Background(), "bosses-1", "username"); err == nil {
			t.Error("expected error when config becomes nil during typeLogin")
		}
	})
}
