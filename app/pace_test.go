package main

import (
	"slices"
	"testing"
	"time"
)

// wire is a made-up network: pictures wait for each other, then take the way.
type wire struct {
	speed float64 // bytes a second
	way   time.Duration
	free  time.Time
}

func (w *wire) carry(now time.Time, size int) (there time.Time) {
	if w.free.Before(now) {
		w.free = now
	}
	w.free = w.free.Add(time.Duration(float64(size) / w.speed * float64(time.Second)))
	return w.free.Add(w.way)
}

// A phone that scrolls all the time makes 60 pictures a second. Whatever the
// network, what is on the page has to stay close to what the phone shows.
func TestPicturesDontQueue(t *testing.T) {
	sizes := []int{200_000, 110_000, 55_000, 22_000}
	for _, c := range []struct {
		name  string
		mbit  float64
		way   time.Duration
		fps   int           // at least
		late  time.Duration // at most, on top of the way itself
		level int           // at most
	}{
		{"this computer", 10000, 2 * time.Millisecond, 55, 20 * time.Millisecond, 0},
		{"good Wi-Fi", 200, 5 * time.Millisecond, 50, 60 * time.Millisecond, 1},
		{"weak Wi-Fi", 20, 10 * time.Millisecond, 15, 100 * time.Millisecond, 3},
		{"far away", 50, 150 * time.Millisecond, 15, 100 * time.Millisecond, 3},
		{"hardly any", 4, 60 * time.Millisecond, 8, 200 * time.Millisecond, 3},
	} {
		w, p := &wire{speed: c.mbit * 1e6 / 8, way: c.way}, newPace()
		began := time.Unix(1000, 0)
		var there []time.Time
		var took []time.Duration
		var late []time.Duration
		for i := range 60 * 60 { // a minute
			now := began.Add(time.Duration(i) * time.Second / 60)
			for len(there) > 0 && !there[0].After(now) {
				p.arrived(there[0])
				if i > 60*20 { // after it got used to the network
					late = append(late, took[0])
				}
				there, took = there[1:], took[1:]
			}
			if ok, _ := p.may(now); ok {
				p.went(now)
				at := w.carry(now, sizes[p.level])
				there, took = append(there, at), append(took, at.Sub(now)-c.way)
			}
		}
		slices.Sort(late)
		fps, worst := len(late)/40, late[len(late)*95/100] // it may try something better now and then
		t.Logf("%s: %d pictures a second, %v late, level %d", c.name, fps, worst.Round(time.Millisecond), p.level)
		if fps < c.fps || worst > c.late || p.level > c.level {
			t.Errorf("%s: %d pictures a second, %v late, level %d", c.name, fps, worst, p.level)
		}
	}
}

// An old page never says that a picture arrived. It still has to get some.
func TestPicturesForASilentPage(t *testing.T) {
	p, now, went := newPace(), time.Unix(1000, 0), 0
	for range 600 {
		if ok, _ := p.may(now); ok {
			p.went(now)
			went++
		}
		now = now.Add(time.Second / 60)
	}
	if went < 9 || went > 25 {
		t.Errorf("%d pictures in 10 seconds", went)
	}
}
