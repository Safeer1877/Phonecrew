package main

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/mingo023/zoes-device/device"
)

// A view is what a phone showed at one moment.
type view struct {
	things []device.Element // with names, as far as the phone tells them
	pic    *picture
	web    *webState // of browser phones
	after  int       // how much had been done on the leader by then
}

// thingAt is the smallest thing with a name at a point, or nil. Large ones, such
// as a whole web page, don't say what is meant.
func (v *view) thingAt(x, y float64) *device.Element {
	var best *device.Element
	for i, e := range v.things {
		r := e.Frame
		if (e.Label == "" && e.ID == "") || r.W*r.H > .4 || x < r.X || y < r.Y || x > r.X+r.W || y > r.Y+r.H {
			continue
		}
		if best == nil || r.W*r.H <= best.Frame.W*best.Frame.H {
			best = &v.things[i]
		}
	}
	return best
}

func named(a, b *device.Element) bool {
	if a.ID != "" && b.ID != "" && a.ID != b.ID {
		return false
	}
	if a.Label != "" || b.Label != "" {
		return plainWords(a.Label) == plainWords(b.Label)
	}
	return a.ID != "" && a.ID == b.ID
}

func plainWords(s string) string {
	return strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s, "’", "'")))
}

func onScreen(r device.Rect) bool {
	x, y := r.X+r.W/2, r.Y+r.H/2
	return r.W > 0 && r.H > 0 && x > 0 && x < 1 && y > 0 && y < 1
}

// find looks on another phone for what v shows at a point.
func (v *view) find(x, y float64, on *view) (float64, float64, bool) {
	if target := v.thingAt(x, y); target != nil {
		var same []*device.Element
		place, count := 0, 0 // which of the things with this name is meant
		for i := range v.things {
			if e := &v.things[i]; named(e, target) && onScreen(e.Frame) {
				if e == target {
					place = count
				}
				count++
			}
		}
		for i := range on.things {
			if e := &on.things[i]; named(e, target) && onScreen(e.Frame) {
				same = append(same, e)
			}
		}
		if len(same) > 0 {
			e := same[min(place, len(same)-1)]
			if len(same) != count {
				e = slices.MinFunc(same, func(a, b *device.Element) int { return cmp.Compare(away(a, target), away(b, target)) })
			}
			if target.Enabled && !e.Enabled {
				return 0, 0, false // not yet
			}
			return within(x, target.Frame.X, target.Frame.W, e.Frame.X, e.Frame.W), within(y, target.Frame.Y, target.Frame.H, e.Frame.Y, e.Frame.H), true
		}
	}
	if v.pic == nil || on.pic == nil {
		return 0, 0, false
	}
	moved, share := v.pic.compare(on.pic)
	if nx, ny, ok := v.pic.locate(x, y, moved, on.pic); ok {
		return nx, ny, true
	}
	// The same screen with other words, such as another name in a list.
	if ny := y + moved; share >= .8 && ny > 0 && ny < 1 {
		return x, ny, true
	}
	return 0, 0, false
}

// within moves a point from one range to the same part of another.
func within(at, from, size, to, newSize float64) float64 { return to + (at-from)/size*newSize }

func away(a, b *device.Element) float64 {
	return math.Hypot(a.Frame.X-b.Frame.X, a.Frame.Y-b.Frame.Y)
}

// shifted is how much lower things are on another phone that shows the same page
// scrolled otherwise. Bars that never move don't count.
func (v *view) shifted(on *view) (by float64, ok bool) {
	var all []float64
	for i := range v.things {
		e := &v.things[i]
		if e.Label == "" || !onScreen(e.Frame) || e.Frame.W*e.Frame.H > .4 {
			continue
		}
		at, count := 0., 0
		for j := range on.things {
			if o := &on.things[j]; named(e, o) && onScreen(o.Frame) && abs(o.Frame.X-e.Frame.X) < .02 {
				at, count = o.Frame.Y-e.Frame.Y, count+1
			}
		}
		if count == 1 && abs(at) > .003 {
			all = append(all, at)
		}
	}
	if len(all) < 3 {
		return 0, false
	}
	slices.Sort(all)
	by, agree := all[len(all)/2], 0
	for _, at := range all {
		if abs(at-by) < .01 {
			agree++
		}
	}
	return by, agree*3 >= len(all)*2
}

// same tells whether another phone shows the same screen, possibly scrolled, and
// with its own data.
func (v *view) same(on *view) bool {
	if v.pic != nil && on.pic != nil {
		if _, share := v.pic.compare(on.pic); share >= samePlace {
			return true
		}
	}
	names, found := 0, 0
	for i := range v.things {
		e := &v.things[i]
		if (e.Label == "" && e.ID == "") || !onScreen(e.Frame) || e.Frame.W*e.Frame.H > .4 {
			continue
		}
		names++
		if slices.ContainsFunc(on.things, func(o device.Element) bool { return named(e, &o) }) {
			found++
		}
	}
	return names >= 4 && found*2 >= names
}

// describe says what was tapped, for people.
func describe(e *device.Element) string {
	if e == nil || e.Label == "" {
		return "what you tapped"
	}
	r := []rune(strings.Join(strings.Fields(e.Label), " "))
	if len(r) > 40 {
		r = append(r[:39], '…')
	}
	return "“" + string(r) + "”"
}
