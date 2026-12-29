package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// Scripts on iPhones and Android phones are played by maestro-runner. It can't
// reach browser phones, and it can't think, so those phones and the ready-made
// checks are played here.

// A tester uses one phone the way a person does.
type tester struct {
	f       *Fleet
	p       *Phone
	sess    device.Session
	release func()
	script  string // for the result
}

// lender gives a script the connections to phones that the live screens use.
type lender interface {
	lend(ctx context.Context, phone string) (device.Session, func(), error)
	// free waits until another reader of the screen may take over.
	free(ctx context.Context, p *Phone) error
}

func (f *Fleet) hand(ctx context.Context, p *Phone, script string) (*tester, error) {
	h := &tester{f: f, p: p, script: script, release: func() {}}
	var err error
	switch {
	case f.live != nil:
		h.sess, h.release, err = f.live.lend(ctx, p.Name)
	case p.Engine == "web":
		var id string
		if id, err = f.device(p).ID(ctx, p); err == nil {
			h.sess, err = webBackend{}.Open(ctx, id)
		}
	default:
		err = errors.New("the ready-made checks work from the Phonecrew page, open it and run them there")
	}
	return h, err
}

func (h *tester) things(ctx context.Context) ([]device.Element, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return h.sess.UI(ctx)
}

func (h *tester) screen(ctx context.Context) []byte {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	data, err := h.f.device(h.p).Capture(ctx, h.p)
	if err != nil {
		return nil // a missing picture is not worth a failed test
	}
	return data
}

// page is the path of the page on a browser phone, and "" on others.
func (h *tester) page(ctx context.Context) string {
	t := tabIn(h.sess)
	if t == nil {
		return ""
	}
	var path string
	if t.run(ctx, "location.pathname + (/^#!?\\//.test(location.hash) ? location.hash : '')", &path) != nil {
		return ""
	}
	return plainPath(path)
}

func (h *tester) press(ctx context.Context, x, y float64) error {
	at := device.Touch{X: x, Y: y}
	return stroke(ctx, h.sess, at, at, 60*time.Millisecond)
}

func (h *tester) pressOn(ctx context.Context, e *device.Element) error {
	x, y := e.Frame.X+e.Frame.W/2, e.Frame.Y+e.Frame.H/2
	return h.press(ctx, min(.99, max(.01, x)), min(.99, max(.01, y)))
}

func (h *tester) key(ctx context.Context, code string) error {
	kb, ok := h.sess.(device.Keyboard)
	if !ok {
		return device.ErrUnsupported
	}
	if err := kb.Key(ctx, device.Key{Code: code, Down: true}); err != nil {
		return err
	}
	return kb.Key(ctx, device.Key{Code: code})
}

// open starts the app from its first screen, as after a tap on its icon.
func (h *tester) open(ctx context.Context, fresh bool) error {
	if fresh {
		c, ok := h.f.device(h.p).(interface {
			Forget(context.Context, *Phone) error
		})
		if !ok {
			return errors.New("this kind of phone can't forget the app's data here")
		}
		if err := c.Forget(ctx, h.p); err != nil {
			return err
		}
	}
	return h.f.launch(ctx, h.p)
}

// wait looks at the screen until it shows what is wanted, and answers dialogs of
// the phone itself on the way.
func (h *tester) wait(ctx context.Context, limit time.Duration, wanted func([]device.Element) bool) (bool, error) {
	for began := time.Now(); ; {
		things, err := h.things(ctx)
		if err != nil && ctx.Err() != nil {
			return false, ctx.Err()
		}
		if err == nil && wanted(things) {
			return true, nil
		}
		if b := systemAnswer(&view{}, &view{things: things}); err == nil && b != nil {
			if err := h.pressOn(ctx, b); err != nil {
				return false, err
			}
			if err := pause(ctx, 700*time.Millisecond); err != nil {
				return false, err
			}
			continue
		}
		if b := cookieButton(things); err == nil && b != nil {
			h.f.say(h.p, "closed the notice about cookies with “%s”", cut(b.Label, 40))
			if err := h.pressOn(ctx, b); err != nil {
				return false, err
			}
			if err := pause(ctx, 700*time.Millisecond); err != nil {
				return false, err
			}
			continue
		}
		if time.Since(began) > limit {
			return false, err
		}
		if err := pause(ctx, 250*time.Millisecond); err != nil {
			return false, err
		}
	}
}

// How long a step waits for what it needs. The same as maestro-runner.
var (
	waitLong  = 17 * time.Second
	waitShort = 7 * time.Second
)

// words tells a step to people.
func (s Step) words() string {
	w := map[string]string{"open": "Open the app", "open-fresh": "Open the app, signed out", "tap": "Tap “%s”", "spot": "Tap the spot at %s",
		"type": "Type “%s”", "username": "Type its username", "password": "Type its password", "see": "Must show “%s”", "not-see": "Must not show “%s”",
		"find": "Scroll to “%s”", "clear": "Empty the field", "back": "Go back", "hide-keys": "Close the keyboard", "enter": "Press Enter", "photo": "Take the picture %s", "scroll": "Scroll down", "rest": "Wait a moment", "link": "Open %s"}[s.Do]
	if strings.Contains(w, "%s") {
		return fmt.Sprintf(w, s.Text)
	}
	return w
}

var spotRE = regexp.MustCompile(`^(\d{1,3}(?:\.\d+)?)%,\s*(\d{1,3}(?:\.\d+)?)%$`)

// readSpot reads a place on the screen such as "50%,30%".
func readSpot(text string) (x, y float64, ok bool) {
	m := spotRE.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return 0, 0, false
	}
	fmt.Sscan(m[1], &x)
	fmt.Sscan(m[2], &y)
	return x / 100, y / 100, x <= 100 && y <= 100
}

func spotText(x, y float64) string {
	return fmt.Sprintf("%.0f%%,%.0f%%", math.Round(x*100), math.Round(y*100))
}

// steps plays a script made with the builder.
func (h *tester) steps(ctx context.Context, steps []Step) error {
	env := flowEnv(h.p)
	delete(env, "PASSWORD")
	for _, s := range steps {
		s.Text = varRE.ReplaceAllStringFunc(s.Text, func(m string) string {
			if v, ok := env[m[2:len(m)-1]]; ok {
				return v
			}
			return m
		})
		if err := h.do(ctx, s.words(), func(spot func(x, y float64)) error { return h.step(ctx, s, spot) }); err != nil {
			return err
		}
	}
	return nil
}

const nowhere = -1.0 // the spot of a step that leaves a screen without pressing on it

// do does one step and writes it down, with the screen as it was before.
func (h *tester) do(ctx context.Context, what string, act func(spot func(x, y float64)) error) error {
	s := RunStep{Script: h.script, What: h.p.hide(what), Result: passed}
	began := time.Now()
	shot := false
	picture := func() {
		if !shot && h.f.rec != nil && h.f.rec.pictures {
			s.Picture, s.Screen = h.f.rec.picture(h.p.Name, h.screen(ctx), h.page(ctx))
		}
		shot = true
	}
	// A tap is shown on the screen that has the button, so its picture is taken
	// once the button is there.
	err := act(func(x, y float64) {
		if x != nowhere {
			s.X, s.Y = &x, &y
		}
		picture()
	})
	picture()
	s.Seconds = time.Since(began).Seconds()
	if err != nil {
		s.Result, s.Why = failed, h.p.hide(err.Error())
		if ctx.Err() != nil {
			s.Result, s.Why = skipped, ""
		}
	}
	h.f.rec.step(h.p.Name, s)
	return err
}

func (h *tester) step(ctx context.Context, s Step, spot func(x, y float64)) error {
	var target *device.Element
	shows := func(things []device.Element) bool {
		target = findNamed(things, s.Text)
		return target != nil && onScreen(target.Frame)
	}
	switch s.Do {
	case "open", "open-fresh":
		return h.open(ctx, s.Do == "open-fresh")
	case "tap":
		found, err := h.wait(ctx, waitLong, func(t []device.Element) bool { return shows(t) && target.Enabled })
		if err != nil {
			return err
		}
		if !found && target != nil {
			return fmt.Errorf("“%s” is there but can't be pressed", s.Text)
		}
		if !found {
			return h.missing(ctx, s.Text)
		}
		spot(target.Frame.X+target.Frame.W/2, target.Frame.Y+target.Frame.H/2)
		if err := h.pressOn(ctx, target); err != nil {
			return err
		}
		return pause(ctx, 250*time.Millisecond)
	case "spot":
		x, y, ok := readSpot(s.Text)
		if !ok {
			return errors.New("write the spot as 50%,30%")
		}
		spot(x, y)
		if err := h.press(ctx, x, y); err != nil {
			return err
		}
		return pause(ctx, 250*time.Millisecond)
	case "type", "username", "password":
		text := s.Text
		if s.Do != "type" {
			if text = map[string]string{"username": h.p.Account.Username, "password": h.p.Account.Password}[s.Do]; text == "" {
				return fmt.Errorf("this phone has no %s in the setup", s.Do)
			}
		}
		if s.Do == "password" {
			if err := verifyPasswordField(ctx, h.sess, h.p.Platform); err != nil {
				return err
			}
		}
		return h.sess.Type(ctx, text)
	case "see":
		found, err := h.wait(ctx, waitLong, shows)
		if err == nil && !found {
			err = h.missing(ctx, s.Text)
		}
		return err
	case "not-see":
		gone, err := h.wait(ctx, waitShort, func(t []device.Element) bool { return !shows(t) })
		if err == nil && !gone {
			err = fmt.Errorf("“%s” is still on the screen", s.Text)
		}
		return err
	case "find":
		for range 25 {
			things, err := h.things(ctx)
			if err != nil {
				return err
			}
			if shows(things) {
				return nil
			}
			if err := h.scroll(ctx); err != nil {
				return err
			}
		}
		return h.missing(ctx, s.Text)
	case "clear":
		for range 50 {
			if err := h.key(ctx, "Backspace"); err != nil {
				return err
			}
		}
		return nil
	case "enter":
		if err := h.key(ctx, "Enter"); err != nil {
			return err
		}
		return pause(ctx, 250*time.Millisecond)
	case "back":
		if err := h.sess.Press(ctx, device.Back); err != nil {
			return err
		}
		return pause(ctx, 250*time.Millisecond)
	case "scroll":
		return h.scroll(ctx)
	case "rest":
		return pause(ctx, time.Second)
	case "hide-keys", "photo": // no keyboard covers a browser phone, and every step has its picture
		return nil
	case "link":
		target := h.f.c.own(h.p, s.Text)
		if err := forbidsServerPort(target, h.f.serverPort); err != nil {
			return err
		}
		if h.p.Engine == "web" {
			if err := webLinkAllowed(target); err != nil {
				return err
			}
		}
		return h.f.device(h.p).OpenURL(ctx, h.p, target)
	}
	return fmt.Errorf("unknown action %q", s.Do)
}

func (h *tester) scroll(ctx context.Context) error {
	if err := stroke(ctx, h.sess, device.Touch{X: .5, Y: .72}, device.Touch{X: .5, Y: .32}, 350*time.Millisecond); err != nil {
		return err
	}
	return pause(ctx, 400*time.Millisecond)
}

// missing explains what is on the screen instead.
func (h *tester) missing(ctx context.Context, text string) error {
	things, err := h.things(ctx)
	if err != nil {
		return err
	}
	if e := findElement(things, text); e != nil && onScreen(e.Frame) {
		return fmt.Errorf("“%s” is not on the screen, only as a part of “%s”. Write the whole text, or .*%s.* for any text with it", text, cut(strings.TrimSpace(e.Label), 60), text)
	}
	var on []string
	for _, e := range things {
		if l := strings.TrimSpace(e.Label); l != "" && onScreen(e.Frame) && !e.Secure && !slices.Contains(on, l) && len(on) < 5 {
			on = append(on, cut(l, 30))
		}
	}
	if len(on) == 0 {
		return fmt.Errorf("“%s” is not on the screen, which shows nothing readable", text)
	}
	return fmt.Errorf("“%s” is not on the screen. It shows: %s", text, strings.Join(on, ", "))
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

// byHand plays a check, or a script on a phone that tests a website.
func (f *Fleet) byHand(ctx context.Context, p *Phone, flow, text string) error {
	name := strings.TrimSuffix(filepath.Base(flow), ".yaml")
	var steps []Step
	c := checkCalled(flow)
	if c == nil {
		var err error
		if steps, err = StepsToPlay(text); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	} else {
		name = c.Name
	}
	h, err := f.hand(ctx, p, name)
	if err != nil {
		return err
	}
	defer h.release()
	if c != nil {
		err = c.play(h, ctx)
	} else {
		err = h.steps(ctx, steps)
	}
	if f.rec != nil && ctx.Err() == nil {
		f.rec.last(p.Name, h.screen(ctx), h.page(ctx))
	}
	return err
}
