package main

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mingo023/zoes-device/device"
)

// A tape is what was done on a phone since recording began. It turns into steps
// that any phone can play: a tap becomes "that button", and the phone's own
// login becomes "its username".
type tape struct {
	steps []*step
}

func (c *crew) taped() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tape != nil
}

// record begins to write down what is done by hand on a phone.
func (l *Live) record(phone string) error {
	c := l.s.config()
	if c == nil || c.phone(phone) == nil {
		return errors.New("there is no such phone")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.scripts[phone] {
		return errors.New("this phone is playing a script, record when it is done")
	}
	cr := l.crews[phone]
	if cr == nil {
		cr = l.newCrew(phone)
	}
	cr.mu.Lock()
	cr.tape = &tape{}
	cr.mu.Unlock()
	cr.poked()
	return nil
}

// recorded ends the recording and gives its steps.
func (l *Live) recorded(phone string) ([]Step, error) {
	c := l.crewOf(phone)
	if c == nil || !c.taped() {
		return nil, errors.New("this phone is not being recorded")
	}
	c.mu.Lock()
	t, alone := c.tape, len(c.followers) == 0
	c.tape = nil
	c.mu.Unlock()
	if alone {
		l.follow(phone, nil)
	}
	var p *Phone
	if cfg := l.s.config(); cfg != nil {
		p = cfg.phone(phone)
	}
	return t.script(p), nil
}

func (t *tape) script(p *Phone) []Step {
	out := []Step{}
	add := func(s Step) { out = append(out, s) }
	typed, scrolled := "", false
	flush := func() {
		switch {
		case typed == "":
		case p != nil && typed == p.Account.Username:
			add(Step{Do: "username"})
		case p != nil && typed == p.Account.Password:
			add(Step{Do: "password"})
		default:
			add(Step{Do: "type", Text: typed})
		}
		typed = ""
	}
	for _, s := range t.steps {
		switch {
		case s.is.Do == "type":
			typed += s.text
			continue
		case s.is.Do == "erase":
			if typed != "" {
				_, last := utf8.DecodeLastRuneInString(typed)
				typed = typed[:len(typed)-last]
			}
			continue
		case s.is.Do != "":
			flush()
			add(s.is)
			scrolled = false
			continue
		case s.moves != nil:
			flush()
			scrolled = s.went() != 0
			continue
		case s.seen == nil:
			continue // a key let go, or the home button
		}
		flush()
		<-s.seen.ready
		name := nameToTap(s.seen.view, s.x, s.y)
		if name == "" && s.late && s.seen.before != nil { // it was looked at too late
			name = nameToTap(s.seen.before, s.x, s.y)
		}
		if name == "" {
			add(Step{Do: "spot", Text: spotText(s.x, s.y)})
			continue
		}
		if scrolled {
			add(Step{Do: "find", Text: name})
		}
		add(Step{Do: "tap", Text: name})
		scrolled = false
	}
	flush()
	return out
}

// nameToTap is the name that finds a thing again, or "" when there is none that
// means only this one.
func nameToTap(v *view, x, y float64) string {
	if v == nil {
		return ""
	}
	target := v.thingAt(x, y)
	if target == nil {
		return ""
	}
	name := strings.Join(strings.Fields(target.Label), " ")
	if name == "" { // its id is no text that a script could look for
		return ""
	}
	if utf8.RuneCountInString(name) > 80 {
		return ""
	}
	things := slices.DeleteFunc(slices.Clone(v.things), func(e device.Element) bool { return !onScreen(e.Frame) })
	if found := findNamed(things, name); found == nil || found.Frame != target.Frame && !holds(found.Frame, x, y) {
		return "" // the first thing of that name is another one
	}
	return name
}

func holds(r device.Rect, x, y float64) bool {
	return x >= r.X && x <= r.X+r.W && y >= r.Y && y <= r.Y+r.H
}

// tapes tells which phones are being recorded.
func (l *Live) tapes() map[string]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]bool{}
	for name, c := range l.crews {
		out[name] = c.taped()
	}
	return out
}
