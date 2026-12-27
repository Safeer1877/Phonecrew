package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// A Check is a ready-made test that needs no script. It can stand wherever a
// script can: in a group, in a routine, at a set time, and for AI apps.
type Check struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	About string `json:"about"`
	play  func(*tester, context.Context) error
}

var checks = []Check{
	{"check:works", "Does it open", "Opens the app and watches it for a few seconds. Fails when it crashes, stays empty or shows an error page.", (*tester).works},
	{"check:sign-in", "Sign in", "Opens the app and signs in with each phone’s own login. Fails when the app doesn’t let it in.", (*tester).signIn},
	{"check:signed-in", "Still signed in", "Opens the app and makes sure that it doesn’t ask for a login again.", (*tester).stillIn},
	{"check:explore", "Explore the app", "Signs in, then walks through the app by itself and takes a picture of every screen it finds. It leaves alone what sounds like sending, paying, deleting or signing out.", (*tester).explore},
}

const checkPrefix = "check:"

// checkCalled finds a check by what a setup calls it.
func checkCalled(flow string) *Check {
	if i := slices.IndexFunc(checks, func(c Check) bool { return c.ID == flow }); i >= 0 {
		return &checks[i]
	}
	return nil
}

func (h *tester) start(ctx context.Context) error {
	return h.do(ctx, "Open the app", func(func(x, y float64)) error {
		if err := h.open(ctx, false); err != nil {
			return err
		}
		return h.healthy(ctx)
	})
}

// healthy makes sure that the app is still running, and that a website has not
// answered with an error.
func (h *tester) healthy(ctx context.Context) error {
	if d, ok := h.f.device(h.p).(interface {
		Healthy(context.Context, *Phone) error
	}); ok {
		return d.Healthy(ctx, h.p)
	}
	return nil
}

func (h *tester) works(ctx context.Context) error {
	if err := h.start(ctx); err != nil {
		return err
	}
	began := time.Now()
	err := h.do(ctx, "Shows its first screen", func(func(x, y float64)) error {
		shown, err := h.wait(ctx, 30*time.Second, func(t []device.Element) bool { return len(readable(t)) > 0 })
		if err := h.healthy(ctx); err != nil {
			return err
		}
		if err == nil && !shown {
			err = errors.New("nothing readable came up in 30 seconds")
		}
		return err
	})
	if err != nil {
		return err
	}
	h.f.say(h.p, "showed something after %.1f s", time.Since(began).Seconds())
	return h.do(ctx, "Keeps running", func(func(x, y float64)) error {
		for range 5 {
			if err := pause(ctx, time.Second); err != nil {
				return err
			}
			if err := h.healthy(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

func readable(things []device.Element) []device.Element {
	return slices.DeleteFunc(slices.Clone(things), func(e device.Element) bool {
		return strings.TrimSpace(e.Label+e.Value) == "" || !onScreen(e.Frame) || e.Frame.W*e.Frame.H > .9
	})
}

/* Signing in. */

func isField(e device.Element) bool {
	t := strings.ToLower(e.Type)
	return e.Secure || strings.Contains(t, "field") || strings.Contains(t, "edittext")
}

// loginFields finds where the username and the password go, nil for what isn't
// there.
func loginFields(things []device.Element) (user, password *device.Element) {
	var fields []*device.Element
	for i, e := range things {
		if isField(e) && e.Enabled && onScreen(e.Frame) && !searchWords.in(e.Label) {
			fields = append(fields, &things[i])
		}
	}
	name := func(e *device.Element) string { return e.Label + " " + e.ID }
	for _, e := range fields {
		if e.Secure || strings.Contains(strings.ToLower(e.Type), "secure") || passwordWords.in(name(e)) {
			password = e
			break
		}
	}
	for _, e := range fields {
		if e != password && userWords.in(name(e)) {
			return e, password
		}
	}
	if password != nil { // then it is the field right above it
		for _, e := range fields {
			if e != password && e.Frame.Y <= password.Frame.Y && (user == nil || e.Frame.Y > user.Frame.Y) {
				user = e
			}
		}
	}
	return user, password
}

func pressable(e device.Element) bool {
	return e.Enabled && onScreen(e.Frame) && !isField(e) && !strings.HasSuffix(e.Type, "StaticText") && e.Type != "Text" && e.Frame.W*e.Frame.H < .3
}

func matching(things []device.Element, w words) *device.Element {
	for i, e := range things {
		if pressable(e) && w.in(e.Label) {
			return &things[i]
		}
	}
	return nil
}

// cookieButton is the way out of a notice about cookies, the one that allows the
// least if there is a choice. It is nil when there is no such notice.
func cookieButton(things []device.Element) *device.Element {
	if !slices.ContainsFunc(things, func(e device.Element) bool { return onScreen(e.Frame) && cookieWords.in(e.Label) }) {
		return nil
	}
	if no := matching(things, noThanks); no != nil {
		return no
	}
	return matching(things, allRight)
}

// loading tells whether a screen only says that there will be more.
func loading(things []device.Element) bool {
	if slices.ContainsFunc(things, func(e device.Element) bool {
		return onScreen(e.Frame) && (strings.Contains(e.Type, "ActivityIndicator") || strings.Contains(e.Type, "ProgressBar"))
	}) {
		return true
	}
	texts := readable(things)
	return len(texts) <= 4 && slices.ContainsFunc(texts, func(e device.Element) bool { return loadingWords.in(e.Label) })
}

// onward is the button that leads through an introduction, or nil. On a screen
// with more on it, "Next" could mean anything.
func onward(things []device.Element) *device.Element {
	if slices.ContainsFunc(things, isField) {
		return nil
	}
	if skip := matching(things, skipWords); skip != nil {
		return skip
	}
	buttons := 0
	for _, e := range things {
		if pressable(e) && strings.TrimSpace(e.Label) != "" {
			buttons++
		}
	}
	if buttons > 2 {
		return nil
	}
	return matching(things, nextWords)
}

func (h *tester) signIn(ctx context.Context) error {
	if err := h.start(ctx); err != nil {
		return err
	}
	in, err := h.enter(ctx)
	if err != nil {
		return err
	}
	what := "Is signed in"
	if !in { // the picture shows which of the two it is
		what = "Was signed in already, or asks for no login"
	}
	return h.do(ctx, what, func(func(x, y float64)) error { return h.healthy(ctx) })
}

// enter signs in, and tells whether that was needed.
func (h *tester) enter(ctx context.Context) (needed bool, err error) {
	var user, password, door *device.Element
	var intro *device.Element
	empty, waits := true, false
	look := func() error {
		settled, before := 0, ""
		_, err := h.wait(ctx, 25*time.Second, func(t []device.Element) bool {
			empty, waits, intro = len(readable(t)) == 0, loading(t), nil
			user, password = loginFields(t)
			door = matching(t, enterWords)
			if password != nil || door != nil || user != nil && matching(t, submitWords) != nil {
				return true
			}
			user = nil // a field for something else
			// No sign-in to be seen, but it may still be loading.
			now := key(t)
			if now == before && !empty && !waits {
				settled++
			} else {
				settled = 0
			}
			before = now
			if settled >= 3 {
				intro = onward(t)
			}
			return settled >= 12 || intro != nil
		})
		return err
	}
	if err := look(); err != nil {
		return false, err
	}
	for pages := 0; intro != nil && pages < 8; pages++ {
		e := intro
		if err := h.do(ctx, "Tap “"+cut(e.Label, 40)+"”", func(spot func(x, y float64)) error {
			spot(e.Frame.X+e.Frame.W/2, e.Frame.Y+e.Frame.H/2)
			if err := h.pressOn(ctx, e); err != nil {
				return err
			}
			return pause(ctx, 500*time.Millisecond)
		}); err != nil {
			return false, err
		}
		if err := look(); err != nil {
			return false, err
		}
	}
	if user == nil && password == nil {
		if door == nil {
			if empty {
				return false, errors.New("nothing readable came up")
			}
			if waits {
				return false, errors.New("the app was still loading after 25 seconds")
			}
			return false, nil
		}
		// A welcome screen, with the sign-in behind a button. But many apps have a
		// button of this name on pages that need no login too, so it has to lead there.
		e := door
		if err := h.do(ctx, "Tap “"+cut(e.Label, 40)+"”", func(spot func(x, y float64)) error {
			spot(e.Frame.X+e.Frame.W/2, e.Frame.Y+e.Frame.H/2)
			return h.pressOn(ctx, e)
		}); err != nil {
			return true, err
		}
		found, err := h.wait(ctx, waitLong, func(t []device.Element) bool {
			user, password = loginFields(t)
			return user != nil || password != nil
		})
		if err != nil {
			return true, err
		}
		if !found {
			return true, errors.New("no fields for a login came up")
		}
	}
	if h.p.Account.Username == "" && h.p.Account.Password == "" {
		return true, errors.New("the app asks for a login, and this phone has none in the setup")
	}
	if user != nil {
		if err := h.fill(ctx, "username", user); err != nil {
			return true, err
		}
	}
	things, err := h.things(ctx)
	if err != nil {
		return true, err
	}
	_, password = loginFields(things)
	if password == nil { // it asks for one after the other
		if err := h.submit(ctx, user); err != nil {
			return true, err
		}
		found, err := h.wait(ctx, waitLong, func(t []device.Element) bool { _, password = loginFields(t); return password != nil })
		if err != nil {
			return true, err
		}
		if !found {
			return true, h.refused(ctx, "no field for the password came up")
		}
	}
	if err := h.fill(ctx, "password", password); err != nil {
		return true, err
	}
	var said []string // what was there before is no answer to this login
	if things, err := h.things(ctx); err == nil {
		for _, e := range readable(things) {
			said = append(said, e.Label)
		}
	}
	if err := h.submit(ctx, password); err != nil {
		return true, err
	}
	// In once there is no field for a password any more, and that stays so.
	calm, refusals := 0, 0
	gone, err := h.wait(ctx, 30*time.Second, func(t []device.Element) bool {
		if _, p := loginFields(t); p != nil || len(readable(t)) == 0 {
			calm = 0
			if complaint(t) != "" && !slices.Contains(said, complaint(t)) {
				refusals++
			}
			return refusals >= 8
		}
		calm++
		return calm >= 3
	})
	if err != nil {
		return true, err
	}
	if !gone || refusals >= 8 {
		return true, h.do(ctx, "Check the login", func(func(x, y float64)) error {
			still := "still on the sign-in screen after 30 seconds"
			if things, err := h.things(ctx); err == nil {
				for _, e := range readable(things) { // in the app's own language
					if !isField(e) && !pressable(e) && !slices.Contains(said, e.Label) {
						still += ", which now says: " + cut(h.p.hide(e.Label), 160)
						break
					}
				}
			}
			return h.refused(ctx, still)
		})
	}
	if things, err := h.things(ctx); err == nil && slices.ContainsFunc(things, isField) &&
		slices.ContainsFunc(readable(things), func(e device.Element) bool { return codeWords.in(e.Label) }) {
		return true, h.do(ctx, "Check the login", func(func(x, y float64)) error {
			return errors.New("the app wants a code from a message or another app, which Phonecrew can't get. Use a test account without one, or type it by hand once: the phone stays signed in")
		})
	}
	return true, nil
}

// fill types the phone's own login into a field.
func (h *tester) fill(ctx context.Context, what string, field *device.Element) error {
	text := map[string]string{"username": h.p.Account.Username, "password": h.p.Account.Password}[what]
	return h.do(ctx, "Type its "+what, func(spot func(x, y float64)) error {
		if text == "" {
			return fmt.Errorf("this phone has no %s in the setup", what)
		}
		spot(field.Frame.X+field.Frame.W/2, field.Frame.Y+field.Frame.H/2)
		if field.Value == text {
			return nil // remembered by the app
		}
		if err := h.pressOn(ctx, field); err != nil {
			return err
		}
		if err := pause(ctx, 500*time.Millisecond); err != nil { // the keyboard comes up
			return err
		}
		if field.Value != "" && field.Value != field.Label {
			for range []rune(field.Value) {
				if err := h.key(ctx, "Backspace"); err != nil {
					break
				}
			}
		}
		if err := h.sess.Type(ctx, text); err != nil {
			return err
		}
		return h.typed(ctx, field, text)
	})
}

// typed makes sure that a text got into its field. A phone that is very busy
// can miss the tap on the field, and then the text goes nowhere.
func (h *tester) typed(ctx context.Context, field *device.Element, text string) error {
	for range 2 {
		empty := false
		if _, err := h.wait(ctx, 1500*time.Millisecond, func(t []device.Element) bool {
			i := slices.IndexFunc(t, func(e device.Element) bool {
				return isField(e) && abs(e.Frame.Y-field.Frame.Y) < .02 && abs(e.Frame.X-field.Frame.X) < .02
			})
			empty = i >= 0 && t[i].Value == field.Value && (t[i].Value == "" || t[i].Value == t[i].Label)
			return !empty
		}); err != nil {
			return err
		}
		if !empty {
			return nil
		}
		if err := h.pressOn(ctx, field); err != nil {
			return err
		}
		if err := pause(ctx, time.Second); err != nil {
			return err
		}
		for range []rune(text) { // in case it is there, and the field keeps that to itself
			if err := h.key(ctx, "Backspace"); err != nil {
				return nil
			}
		}
		if err := h.sess.Type(ctx, text); err != nil {
			return err
		}
	}
	return nil // some fields never tell what is in them
}

// submit presses the button of a form, or Enter when it has none.
func (h *tester) submit(ctx context.Context, field *device.Element) error {
	return h.do(ctx, "Send the login", func(spot func(x, y float64)) error {
		var button *device.Element
		_, err := h.wait(ctx, 3*time.Second, func(t []device.Element) bool {
			button = nil
			for i, e := range t {
				if !pressable(e) || !submitWords.in(e.Label) {
					continue
				}
				below := func(b *device.Element) float64 {
					if d := b.Frame.Y - field.Frame.Y; d >= 0 {
						return d
					}
					return 2 // above the field: hardly
				}
				if button == nil || below(&t[i]) < below(button) {
					button = &t[i]
				}
			}
			return button != nil
		})
		if err != nil {
			return err
		}
		if button == nil {
			return h.key(ctx, "Enter")
		}
		spot(button.Frame.X+button.Frame.W/2, button.Frame.Y+button.Frame.H/2)
		if err := h.pressOn(ctx, button); err != nil {
			return err
		}
		return pause(ctx, 500*time.Millisecond)
	})
}

// refused gives the app's own words for why a login didn't work, if it has any.
func (h *tester) refused(ctx context.Context, otherwise string) error {
	things, err := h.things(ctx)
	if err != nil {
		return err
	}
	if said := complaint(things); said != "" {
		return fmt.Errorf("the app says: %s", cut(h.p.hide(said), 160))
	}
	return errors.New(otherwise)
}

func complaint(things []device.Element) string {
	for _, e := range readable(things) {
		if !isField(e) && !(pressable(e) && strings.HasSuffix(e.Type, "Button")) && wrongWords.in(e.Label) {
			return e.Label
		}
	}
	return ""
}

func (h *tester) stillIn(ctx context.Context) error {
	if err := h.start(ctx); err != nil {
		return err
	}
	return h.do(ctx, "Asks for no login", func(func(x, y float64)) error {
		var asks bool
		began := time.Now()
		shown, err := h.wait(ctx, 30*time.Second, func(t []device.Element) bool {
			_, password := loginFields(t)
			asks = password != nil
			return asks || len(readable(t)) > 0 && !loading(t) && time.Since(began) > 6*time.Second
		})
		switch {
		case err != nil:
			return err
		case asks:
			return errors.New("the app asks for a login again")
		case !shown:
			return errors.New("nothing readable came up")
		}
		return h.healthy(ctx)
	})
}

/* Walking through an app. */

// How far a walk goes. More would take long on many phones.
var (
	walkSteps   = 40
	walkMinutes = 6 * time.Minute
	fromScreen  = 6 // different things to press on one screen
)

// key tells one screen from another by the names on it. Numbers and times change
// all by themselves, so they don't count.
func key(things []device.Element) string {
	var names []string
	for _, e := range readable(things) {
		if !isField(e) {
			names = append(names, strings.Map(func(r rune) rune {
				if r >= '0' && r <= '9' {
					return '0'
				}
				return r
			}, plainWords(e.Label)))
		}
	}
	slices.Sort(names)
	return strings.Join(slices.Compact(names), "\n")
}

func (h *tester) explore(ctx context.Context) error {
	if err := h.start(ctx); err != nil {
		return err
	}
	if _, err := h.enter(ctx); err != nil {
		return err
	}
	pressed, screens := map[string]bool{}, map[string]int{}
	seen := atlas{leads: map[passage]string{}, used: map[passage]int{}, left: map[string]bool{}}
	var last *passage
	origin := h.where(ctx)
	restarts, barren := 0, 0
	for began := time.Now(); len(pressed) < walkSteps && time.Since(began) < walkMinutes; {
		now, err := h.settle(ctx)
		if err != nil {
			return err
		}
		here := key(now)
		if last != nil {
			seen.leads[*last] = here
			last = nil
		}
		next := h.next(now, pressed)
		if h.where(ctx) != origin {
			next = nil // it left the app's own site
		}
		fresh := next != nil && screens[here] < fromScreen
		seen.left[here] = fresh
		if fresh {
			screens[here]++
			pressed[plainWords(next.Label)] = true
		} else {
			next = seen.toward(here, now)
		}
		if next != nil {
			last = &passage{here, plainWords(next.Label)}
			barren = 0
			if err := h.do(ctx, "Tap “"+cut(strings.TrimSpace(next.Label), 40)+"”", func(spot func(x, y float64)) error {
				spot(next.Frame.X+next.Frame.W/2, next.Frame.Y+next.Frame.H/2)
				if err := h.pressOn(ctx, next); err != nil {
					return err
				}
				if err := pause(ctx, 700*time.Millisecond); err != nil {
					return err
				}
				return h.healthy(ctx)
			}); err != nil {
				return err
			}
			continue
		}
		// Nothing new here, so back, and from the start when that leads nowhere.
		if barren++; barren <= 3 {
			err := h.back(ctx, now)
			if err == nil {
				now, err = h.settle(ctx)
			}
			if err != nil && !errors.Is(err, device.ErrUnsupported) {
				return err
			}
			if err == nil && key(now) != here {
				continue
			}
		}
		restarts++
		if known := slices.Contains(slices.Collect(maps.Values(seen.left)), true); restarts > 2 || restarts > 1 && !known {
			break
		}
		barren = 0
		if err := h.start(ctx); err != nil {
			return err
		}
		if _, err := h.wait(ctx, waitLong, func(t []device.Element) bool { return len(readable(t)) > 0 }); err != nil {
			return err
		}
	}
	h.f.say(h.p, "walked through %d different screens", len(screens))
	return h.healthy(ctx)
}

// A passage is a button on a screen.
type passage struct{ screen, button string }

// atlas is what a walk has learned about an app: where its buttons lead, and which
// screens still have something new.
type atlas struct {
	leads map[passage]string
	used  map[passage]int // to get somewhere again
	left  map[string]bool
}

// toward is the button here that begins the shortest known way to a screen with
// something new on it, or nil. Many apps have no other way back than their own
// buttons.
func (a atlas) toward(here string, now []device.Element) *device.Element {
	buttons := map[string]*device.Element{}
	for i, e := range now {
		if name := plainWords(e.Label); pressable(e) && buttons[name] == nil {
			buttons[name] = &now[i]
		}
	}
	// A button that was not pressed on this screen most likely leads where the
	// one of the same name on another screen does.
	for w, to := range a.leads {
		w.screen = here
		if _, known := a.leads[w]; !known && buttons[w.button] != nil {
			a.leads[w] = to
		}
	}
	type stop struct {
		screen string
		first  string // the button to press here
	}
	var todo []stop
	been := map[string]bool{here: true}
	visit := func(from, first string) {
		for w, to := range a.leads {
			if w.screen == from && !been[to] && (from != here || buttons[w.button] != nil && a.used[w] < 3) {
				been[to] = true
				todo = append(todo, stop{to, cmp.Or(first, w.button)})
			}
		}
	}
	visit(here, "")
	for i := 0; i < len(todo); i++ {
		if at := todo[i]; a.left[at.screen] {
			a.used[passage{here, at.first}]++
			return buttons[at.first]
		} else {
			visit(at.screen, at.first)
		}
	}
	return nil
}

// next is something to press that was not pressed before: what a page is made of
// first, and the bars at its edges, which are on every page, after that.
func (h *tester) next(things []device.Element, pressed map[string]bool) *device.Element {
	var list []*device.Element
	for i, e := range things {
		name := plainWords(e.Label)
		if name == "" || len([]rune(name)) > 60 || !pressable(e) || pressed[name] || carefulWords.in(name) || name == "back" {
			continue
		}
		if e.Type == "Switch" || strings.HasSuffix(e.Type, "Switch") || strings.HasSuffix(e.Type, "CheckBox") || strings.HasSuffix(e.Type, "Image") {
			continue
		}
		list = append(list, &things[i])
	}
	if len(list) == 0 {
		return nil
	}
	edge := func(e *device.Element) int {
		if y := e.Frame.Y + e.Frame.H/2; y < .12 || y > .88 {
			return 1
		}
		return 0
	}
	return slices.MinFunc(list, func(a, b *device.Element) int {
		return cmp.Or(cmp.Compare(edge(a), edge(b)), cmp.Compare(math.Round(a.Frame.Y*50), math.Round(b.Frame.Y*50)), cmp.Compare(a.Frame.X, b.Frame.X))
	})
}

func (h *tester) back(ctx context.Context, now []device.Element) error {
	x, y, press := nowhere, nowhere, func() error { return h.sess.Press(ctx, device.Back) }
	if h.p.Platform == "ios" { // no button for it: the arrow at the top left
		i := slices.IndexFunc(now, func(e device.Element) bool {
			return pressable(e) && e.Frame.Y < .14 && e.Frame.X < .15 && !carefulWords.in(e.Label)
		})
		if i < 0 {
			return device.ErrUnsupported
		}
		x, y = now[i].Frame.X+now[i].Frame.W/2, now[i].Frame.Y+now[i].Frame.H/2
		press = func() error { return h.pressOn(ctx, &now[i]) }
	}
	return h.do(ctx, "Go back", func(spot func(x, y float64)) error {
		spot(x, y)
		return press()
	})
}

// where is the website a browser phone is on, and empty for apps.
func (h *tester) where(ctx context.Context) (site string) {
	if w, ok := h.sess.(*webSession); ok {
		w.run(ctx, "location.origin", &site)
	}
	return site
}

// settle waits until the screen stays the same, and answers dialogs.
func (h *tester) settle(ctx context.Context) (now []device.Element, err error) {
	before, same := "\x00", 0
	_, err = h.wait(ctx, 8*time.Second, func(t []device.Element) bool {
		now = t
		k := key(t)
		if k == before {
			same++
		} else {
			same = 0
		}
		before = k
		return same >= 1 && len(readable(t)) > 0
	})
	return now, err
}
