package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// iOS and Android ask things on their own, and not on all phones at the same
// moment. Phonecrew answers such a question where the first phone doesn't show
// it: like the person did before on any of the phones, or else yes to what an
// app needs and no to offers. In most languages the words tell which is which.
// On Android the names of the buttons do, in every language.

// buttonIDs are Android's own names of the buttons to press, best first.
var buttonIDs = []string{
	"permission_allow_foreground_only_button", // while using the app
	"permission_allow_all_button",             // all photos
	"permission_allow_button",
	"permission_allow_one_time_button",
	"autofill_save_no",
	"aerr_wait", // the app doesn't answer
}

// dialogs are the questions in English: the buttons that tell them, and the one
// to press.
var dialogs = []struct {
	buttons []string
	press   string
}{
	{[]string{"allow while using app", "don't allow"}, "allow while using app"},
	{[]string{"allow full access", "don't allow"}, "allow full access"},
	{[]string{"allow", "don't allow"}, "allow"},
	{[]string{"ok", "don't allow"}, "ok"},
	{[]string{"ask app not to track", "allow"}, "ask app not to track"},
	{[]string{"while using the app", "don't allow"}, "while using the app"},
	{[]string{"save password", "not now"}, "not now"},
	{[]string{"update", "not now"}, "not now"},
	{[]string{"save", "not now"}, "not now"},
	{[]string{"close app", "wait"}, "wait"},
	{[]string{"remind me later"}, "remind me later"},
}

// In other languages it is enough to know how iOS writes "Don't Allow" and "Not
// Now": the places of the buttons tell the rest.
var (
	refusals = []string{"nicht erlauben", "ne pas autoriser", "no permitir", "non consentire", "não permitir", "sta niet toe",
		"tillat ikke", "tillåt inte", "tillad ikke", "älä salli", "nie pozwalaj", "nepovolit", "nu permiteți", "запретить", "не разрешать",
		"не дозволяти", "να μην επιτρέπεται", "izin verme", "عدم السماح", "אל תאפשר", "अनुमति न दें", "اجازت نہ دیں", "jangan izinkan",
		"không cho phép", "ไม่อนุญาต", "許可しない", "不允许", "不允許", "허용 안 함", "허용 안함"}
	laters = []string{"nicht jetzt", "jetzt nicht", "pas maintenant", "plus tard", "ahora no", "non ora", "non adesso", "agora não", "niet nu",
		"ikke nå", "inte nu", "ikke nu", "ei nyt", "nie teraz", "teď ne", "nu acum", "не сейчас", "не зараз", "όχι τώρα", "şimdi değil",
		"ليس الآن", "לא עכשיו", "अभी नहीं", "ابھی نہیں", "jangan sekarang", "lain kali", "để sau", "ไว้ทีหลัง", "今はしない", "以后", "稍后", "稍後",
		"以後再說", "나중에", "지금 안 함"}
)

func isButton(e *device.Element) bool { return strings.HasSuffix(e.Type, "Button") }

// button is the one with a name, or nil.
func (v *view) button(name string) *device.Element {
	for i, e := range v.things {
		if plainWords(e.Label) == name && onScreen(e.Frame) && !strings.HasSuffix(e.Type, "Text") {
			return &v.things[i]
		}
	}
	return nil
}

// byID is the button that Android itself gave a name, or nil.
func (v *view) byID(id string) *device.Element {
	for i, e := range v.things {
		if strings.HasSuffix(e.ID, ":id/"+id) && onScreen(e.Frame) {
			return &v.things[i]
		}
	}
	return nil
}

// question tells whether a view is only a small box with a few buttons, which is
// how phones ask. The key is all of its words.
func (v *view) question() (buttons []*device.Element, key string) {
	var words []string
	for i := range v.things {
		e := &v.things[i]
		r := e.Frame
		if e.Label == "" || !onScreen(r) || r.W*r.H > .4 {
			continue
		}
		if r.X < .03 || r.X+r.W > .97 || r.Y < .15 {
			return nil, "" // a page has something at its edges
		}
		if words = append(words, plainWords(e.Label)); isButton(e) {
			buttons = append(buttons, e)
		}
	}
	if len(buttons) == 0 || len(buttons) > 4 || len(words) > 8 || len(words) == len(buttons) {
		return nil, ""
	}
	return buttons, strings.Join(words, "\n")
}

// answer is the button to press on v where a phone asks something that the
// leader doesn't show, or nil. The leader's own answer comes by itself.
func (l *Live) answer(leader, v *view) *device.Element {
	if _, key := v.question(); key != "" {
		_, theirs := leader.question()
		l.mu.Lock()
		learned := l.answers[key]
		l.mu.Unlock()
		if b := v.button(learned); key != theirs && b != nil {
			return b
		}
	}
	return systemAnswer(leader, v)
}

// systemAnswer is the same without what people have answered before.
func systemAnswer(leader, v *view) *device.Element {
	for _, id := range buttonIDs {
		if b := v.byID(id); b != nil {
			if leader.byID(id) != nil {
				return nil
			}
			return b
		}
	}
	buttons, key := v.question()
	if _, theirs := leader.question(); key != "" && key == theirs {
		return nil
	}
	for _, d := range dialogs {
		missing := func(on *view) bool {
			return slices.ContainsFunc(d.buttons, func(name string) bool { return on.button(name) == nil })
		}
		if missing(v) {
			continue
		}
		if !missing(leader) {
			return nil
		}
		return v.button(d.press)
	}
	is := func(words []string) int {
		return slices.IndexFunc(buttons, func(b *device.Element) bool { return slices.Contains(words, plainWords(b.Label)) })
	}
	if no := is(refusals); no >= 0 && len(buttons) == 2 {
		return buttons[1-no]
	} else if no >= 0 && len(buttons) == 3 {
		return buttons[1] // Allow Once, Allow While Using App, Don't Allow
	}
	if later := is(laters); later >= 0 {
		return buttons[later]
	}
	return nil
}

// learn remembers which button somebody pressed when a phone asked something.
func (l *Live) learn(v *view, x, y float64) {
	if v == nil {
		return
	}
	_, key := v.question()
	e := v.thingAt(x, y)
	if key == "" || e == nil || !isButton(e) {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.answers[key] = plainWords(e.Label)
}

// answered hears of a tap by hand on a phone that follows another one. When that
// phone waits for an answer, all the others get to know it.
func (l *Live) answered(phone string, x, y float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.crews {
		c.mu.Lock()
		for _, f := range c.followers {
			if f.name != phone {
				continue
			}
			f.mu.Lock()
			v := f.asks
			f.asks, f.helped = nil, time.Now()
			f.mu.Unlock()
			f.waken() // it may go on now
			l.work.Go(func() { l.learn(v, x, y) })
		}
		c.mu.Unlock()
	}
}

// closeDialog answers a dialog that this phone shows and the leader doesn't.
func (f *follower) closeDialog(ctx context.Context, leader, v *view) (bool, error) {
	b := f.crew.live.answer(leader, v)
	if b == nil {
		return false, nil
	}
	f.mu.Lock()
	rest := time.Until(f.helped.Add(time.Second))
	f.mu.Unlock()
	if rest > 0 { // this may be from before the answer by hand, and a second tap would hit what is behind it
		return true, pause(ctx, rest)
	}
	f.crew.live.s.log.add(fmt.Sprintf("%s: a dialog came up, answered with %s", f.name, describe(b)))
	if err := f.press(ctx, b.Frame.X+b.Frame.W/2, b.Frame.Y+b.Frame.H/2, 0); err != nil {
		return false, err
	}
	return true, pause(ctx, 700*time.Millisecond)
}

// asked is why a phone can't go on, when that is a question nobody has answered
// yet. Otherwise it is the other reason.
func (f *follower) asked(leader, v *view, other string) string {
	_, key := v.question()
	_, theirs := leader.question()
	f.mu.Lock()
	defer f.mu.Unlock()
	if key == "" || key == theirs {
		f.asks = nil
		return other
	}
	f.asks = v
	first, _, _ := strings.Cut(key, "\n")
	for i := range v.things {
		if plainWords(v.things[i].Label) == first {
			first = describe(&v.things[i])
		}
	}
	return "Asks " + first + ". Answer it here once, and the others do the same"
}
