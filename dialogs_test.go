package main

import (
	"context"
	"testing"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// box is a view with a question: a text and buttons below each other.
func box(kind, text string, buttons ...string) *view {
	v := &view{things: []device.Element{{Type: "StaticText", Label: text, Enabled: true, Frame: device.Rect{X: .15, Y: .4, W: .7, H: .05}}}}
	for i, name := range buttons {
		e := device.Element{Type: kind, Label: name, Enabled: true, Frame: device.Rect{X: .15, Y: .5 + .06*float64(i), W: .7, H: .05}}
		v.things = append(v.things, e)
	}
	return v
}

func TestAnswersInManyLanguages(t *testing.T) {
	l := &Live{answers: map[string]string{}}
	page := &view{things: []device.Element{{Type: "Button", Label: "Clock in", Enabled: true, Frame: device.Rect{X: 0, Y: .05, W: 1, H: .05}}}}
	allow := box("android.widget.Button", "¿Permitir que Crew acceda a la ubicación?", "Mientras se usa la app", "Solo esta vez", "No permitir")
	for i, id := range []string{"permission_allow_foreground_only_button", "permission_allow_one_time_button", "permission_deny_button"} {
		allow.things[i+1].ID = "com.android.permissioncontroller:id/" + id
	}
	for _, c := range []struct {
		name string
		v    *view
		want string
	}{
		{"English", box("Button", "Allow “Crew” to use your location?", "Allow Once", "Allow While Using App", "Don’t Allow"), "Allow While Using App"},
		{"German", box("Button", "Darf „Crew“ deinen Standort verwenden?", "Einmal erlauben", "Beim Verwenden der App erlauben", "Nicht erlauben"), "Beim Verwenden der App erlauben"},
		{"Arabic", box("Button", "يرغب تطبيق Crew في إرسال إشعارات", "عدم السماح", "سماح"), "سماح"},
		{"an offer in French", box("Button", "Enregistrer ce mot de passe ?", "Enregistrer le mot de passe", "Plus tard"), "Plus tard"},
		{"Android, by its own names", allow, "Mientras se usa la app"},
		{"a question of the app itself", box("Button", "Delete this shift?", "Delete", "Cancel"), ""},
		{"a page", page, ""},
	} {
		got := ""
		if b := l.answer(page, c.v); b != nil {
			got = b.Label
		}
		if got != c.want {
			t.Errorf("%s: pressed %q, want %q", c.name, got, c.want)
		}
		if b := l.answer(c.v, c.v); b != nil {
			t.Errorf("%s: pressed %q, though the first phone asks the same", c.name, b.Label)
		}
	}

	own := box("Button", "Start your shift now?", "Start", "Later today")
	l.learn(own, .5, .59)
	if b := l.answer(page, own); b == nil || b.Label != "Later today" {
		t.Errorf("did not learn the answer: %v", b)
	}
	if b := l.answer(page, box("Button", "End your shift now?", "Start", "Later today")); b != nil {
		t.Errorf("answered another question with %q", b.Label)
	}
}

// Somebody answers on one phone what several ask.
func TestOneAnswerForAll(t *testing.T) {
	d, toys := newCrew(t, 4, func(i int, p *toy) {
		if i > 0 {
			p.dialog = "A question of its own"
			p.buttons = []string{"Rather not", "Go ahead"}
		}
	})
	h := d.hand()
	h.tap(95)
	h.until("all others ask", 15*time.Second, func() bool { return len(d.behind()) == 3 })
	if note := d.behind()["guards-3"]; note != "Asks “A question of its own”. Answer it here once, and the others do the same" {
		t.Errorf("note: %s", note)
	}
	sess, release, err := d.s.live.open(context.Background(), "guards-3")
	d.must(err)
	defer release()
	at := device.Touch{X: .3, Y: 266. / toyH}
	d.must(stroke(context.Background(), sess, at, at, 60*time.Millisecond))
	h.until("all clocked in", 20*time.Second, every(toys, onPage("clock")))
	for _, p := range toys[1:] {
		if _, _, did := p.get(); did != "Go ahead, Clock in" {
			t.Errorf("%s pressed: %s", p.id, did)
		}
	}
	h.until("nobody behind", 10*time.Second, func() bool { return len(d.behind()) == 0 })
}
