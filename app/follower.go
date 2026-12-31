package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mingo023/zoes-device/device"
	"golang.org/x/image/draw"
)

// A follower does its steps one after the other, at its own pace, so a slow
// phone never holds up the one in the hand.
type follower struct {
	crew *crew
	name string
	web  bool // a browser phone
	sess device.Session
	tab  *tab // of a browser phone that follows another
	stop context.CancelFunc
	wake chan struct{}

	mu     sync.Mutex
	steps  []*step
	cancel context.CancelFunc // of the step it is doing
	note   string             // why it can't go on, empty when all is well
	sure   int                // how much was done on the leader when this phone was last seen to show the same
	doing  bool               // the first step has begun
	closed bool               // the phone was switched off, or closed by itself
	anew   bool               // what is remembered from before doesn't count any more
	own    bool               // it did the same, and shows the screen of its own role
	asks   *view              // a question that nobody has answered yet, see dialogs.go
	helped time.Time          // when a person last answered on this very phone

	// Only used by run:
	held    string  // the start of the leader's own login, see write
	slop    float64 // how far a finger moves before this phone scrolls
	x, y    float64 // where it was last tapped
	skipped bool    // the last tap was not needed here
	went    float64 // which way the last drag went, 0 after anything else
	turning *step   // the wheel it followed last, and how far
	turned  float64
	last    time.Time
	rested  [2]*view // the leader and this phone when it was last taken to be where it belongs
}

func (f *follower) add(s *step) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// A comparison is old as soon as something else has to be done.
	f.steps = append(slices.DeleteFunc(f.steps, func(s *step) bool { return s.spare }), s)
	f.waken()
}

// addOnce adds a step that is still changing, unless it waits already.
func (f *follower) addOnce(s *step) {
	f.mu.Lock()
	n := len(f.steps)
	waits := n > 0 && f.steps[n-1] == s && (n > 1 || !f.doing)
	f.mu.Unlock()
	if !waits {
		f.add(s)
	}
}

// confirm takes note that this phone shows the same as the leader did.
func (f *follower) confirm(number int) { f.confirmed(number, false) }

func (f *follower) confirmed(number int, own bool) {
	f.mu.Lock()
	changed := f.sure != number || f.own != own
	f.sure, f.own = number, own
	f.mu.Unlock()
	if changed {
		f.crew.live.s.news.happened()
	}
}

func (f *follower) waken() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// restart drops what the phone was doing, and gives it other steps.
func (f *follower) restart(steps []*step) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.steps, f.note, f.anew, f.sure = steps, "", true, -1
	if f.cancel != nil {
		f.cancel()
	}
	f.waken()
}

func (f *follower) say(note string) {
	f.mu.Lock()
	changed := f.note != note
	f.note = note
	f.mu.Unlock()
	if !changed {
		return
	}
	if note != "" {
		f.crew.live.s.log.add(f.name + ": " + note)
	}
	f.crew.live.s.news.happened()
}

// reconnect lets go of a phone that is no longer there.
func (f *follower) reconnect() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	if f.cancel != nil {
		f.cancel()
	}
	f.waken()
}

// run does the steps. A phone that goes away meanwhile takes part again as soon as
// it is back.
func (f *follower) run(ctx context.Context) {
	defer f.stop()
	for {
		f.mu.Lock()
		f.closed = false
		f.mu.Unlock()
		sess, release, err := f.crew.live.open(ctx, f.name)
		if err == nil {
			f.say("")
			f.sess, f.tab = original(sess), tabIn(sess)
			f.follow(ctx)
			release()
			f.restart(nil) // it can't do what it missed out of the blue, see catchUp
		}
		if ctx.Err() != nil {
			return
		}
		for off := true; off; {
			state := f.crew.live.s.stateOf(f.name)
			switch off = state != On && state != Asleep; {
			case state == Away:
				f.say("Its computer can't be reached. It goes on once it is back")
			case off:
				f.say("It is off. Press Start, and it goes on")
			case err != nil:
				f.say("Can't be used: " + err.Error())
			}
			if pause(ctx, time.Second) != nil {
				return
			}
		}
		f.crew.poked() // then it is compared
	}
}

// follow does the steps until the phone is gone.
func (f *follower) follow(ctx context.Context) {
	var before *step
	for {
		f.mu.Lock()
		if f.closed {
			f.mu.Unlock()
			return
		}
		var s *step
		if len(f.steps) > 0 {
			s = f.steps[0]
		}
		f.doing = s != nil
		busy, cancel := context.WithCancel(ctx)
		f.cancel = cancel
		if f.anew {
			before, f.held, f.went, f.anew, f.rested = nil, "", 0, false, [2]*view{}
		}
		f.mu.Unlock()
		if s == nil {
			select {
			case <-ctx.Done():
				return
			case <-f.wake:
			case <-f.unsaid(): // a held back beginning that turned out to be something else
				f.flush(ctx)
			}
			continue
		}
		if before != nil && !s.spare {
			// A phone that is behind still needs its moment, for example until a
			// field takes letters.
			most := 600 * time.Millisecond
			if f.tab != nil {
				most = 100 * time.Millisecond // its page tells when something is there
			}
			pause(busy, min(s.at.Sub(before.at), most)-time.Since(f.last))
		}
		err := s.act(busy, f, s)
		stopped := busy.Err() != nil
		cancel()
		if ctx.Err() != nil {
			return
		}
		if stopped {
			continue // it was given other steps
		}
		if err != nil {
			f.crew.live.s.log.add(fmt.Sprintf("%s missed %s: %v", f.name, s.what, err))
		}
		if !s.spare {
			before, f.last, f.went = s, time.Now(), s.went()
			f.crew.live.s.screens.moved(f.name)
		}
		f.mu.Lock()
		if len(f.steps) > 0 && f.steps[0] == s {
			f.steps = f.steps[1:]
		}
		f.doing = false
		f.mu.Unlock()
	}
}

func (f *follower) look(ctx context.Context, picture bool) (*view, error) {
	return f.crew.live.look(ctx, f.name, picture)
}

func (f *follower) press(ctx context.Context, x, y float64, long time.Duration) error {
	f.x, f.y, f.skipped = x, y, false
	at := device.Touch{X: x, Y: y}
	return stroke(ctx, f.sess, at, at, max(long, 50*time.Millisecond))
}

// tap presses what the leader pressed. While that isn't on this phone's screen,
// it waits: pages load, and people put things right by hand.
func tap(ctx context.Context, f *follower, s *step) error {
	if err := f.flush(ctx); err != nil {
		return err
	}
	if s.again {
		if f.skipped {
			return nil
		}
		return f.press(ctx, f.x, f.y, s.long)
	}
	if f.tab != nil && s.spot != nil {
		return f.webTap(ctx, s)
	}
	if s.seen == nil {
		return f.press(ctx, s.x, s.y, s.long)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.seen.ready:
	}
	then := s.seen.view
	if then == nil { // the leader could not be looked at
		return f.press(ctx, s.x, s.y, s.long)
	}
	f.skipped = true // until it is pressed
	if s.halts && f.crew.stood(ctx, s) {
		return nil
	}
	views := []*view{then}
	if s.late && s.seen.before != nil {
		views = append(views, s.seen.before)
	}
	find := func(v *view) (x, y float64, found bool) {
		for _, seen := range views {
			if x, y, found = seen.find(s.x, s.y, v); found {
				break
			}
		}
		return x, y, found
	}
	target := then.thingAt(s.x, s.y)
	began, wait := time.Now(), 150*time.Millisecond
	for {
		v, err := f.look(ctx, target == nil)
		if err != nil {
			return err
		}
		x, y, found := find(v)
		if !found && v.pic == nil {
			if v.pic, err = f.crew.live.picture(ctx, f.name); err != nil {
				return err
			}
			x, y, found = find(v)
		}
		if found {
			f.say("")
			if already, err := f.already(ctx, s, then, v); already || err != nil {
				return err
			}
			return f.press(ctx, x, y, s.long)
		}
		if closed, err := f.closeDialog(ctx, then, v); closed || err != nil {
			if err != nil {
				return err
			}
			continue
		}
		if moved, share := then.pic.compare(v.pic); moved != 0 && share >= samePlace {
			if at := s.y + moved; at < .08 || at > .92 { // it is there, but outside
				if err := f.scroll(ctx, -moved); err != nil {
					return err
				}
				continue
			}
		}
		if time.Since(began) > time.Second && f.caughtUp(v) {
			f.say("")
			return nil
		}
		if time.Since(began) > giveNotice {
			f.lost(ctx, f.asked(then, v, "Can't find "+describe(target)))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
			wait = min(wait*3/2, 5*time.Second)
		}
	}
}

// already tells whether this phone shows what the tap has led to on the leader.
// Another tap would undo that.
func (f *follower) already(ctx context.Context, s *step, then, v *view) (bool, error) {
	after := f.crew.shownAfter(s)
	if !then.has(s.x, s.y, after, v) {
		if after == nil || v.pic != nil || then.thingAt(s.x, s.y) == nil {
			return false, nil
		}
		var err error
		if v.pic, err = f.crew.live.picture(ctx, f.name); err != nil {
			return false, err
		}
		return then.has(s.x, s.y, after, v), nil
	}
	if v.pic != nil {
		return true, nil
	}
	// The tap before this one may still be on its way.
	if err := pause(ctx, switchTakes); err != nil {
		return false, err
	}
	v, err := f.look(ctx, false)
	return err == nil && then.has(s.x, s.y, after, v), err
}

// shownAfter is what the leader showed at rest after a step, or nil when it did
// not rest before the next one.
func (c *crew) shownAfter(s *step) *view {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now != nil && c.now.after == s.number {
		return c.now
	}
	for _, next := range c.story {
		if next.number > s.number && next.seen != nil {
			select {
			case <-next.seen.ready:
				if v := next.seen.view; v != nil && v.after == s.number {
					return v
				}
			default:
			}
			break
		}
	}
	return nil
}

// stood tells whether a tap only stopped a page that was still moving, as phones
// do: then nothing on the screen is different after it.
func (c *crew) stood(ctx context.Context, s *step) bool {
	for range 40 {
		c.mu.Lock()
		now, inputs := c.now, c.inputs
		c.mu.Unlock()
		if now != nil && now.after >= s.number {
			if now.pic == nil || s.seen == nil || s.seen.view == nil || s.seen.view.pic == nil {
				return false
			}
			moved, share := s.seen.view.pic.compare(now.pic)
			return moved == 0 && share > .97
		}
		if inputs > s.number || pause(ctx, 100*time.Millisecond) != nil {
			break
		}
	}
	return false
}

// caughtUp drops the steps whose result this phone shows already, for example
// because a dialog came up only on the leader. The leader may be further by now.
func (f *follower) caughtUp(v *view) bool {
	f.crew.mu.Lock()
	rests := slices.Clone(f.crew.rests)
	f.crew.mu.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.steps) == 0 {
		return false
	}
	head := f.steps[0]
	for _, s := range f.steps[1:] { // what it showed when the next thing was done
		if s.spare || s.late || s.seen == nil {
			continue
		}
		select {
		case <-s.seen.ready:
			if then := s.seen.view; then != nil {
				rests = append(rests, &view{things: then.things, pic: then.pic, web: then.web, after: s.number - 1})
			}
		default:
		}
	}
	done := -1
	for _, then := range rests {
		if then.after >= head.number && then.after > done && then.matches(v) {
			done = then.after
		}
	}
	if done < 0 {
		return false
	}
	f.steps = append([]*step{head}, slices.DeleteFunc(f.steps[1:], func(s *step) bool { return s.number <= done && !s.spare })...)
	return true
}

// matches tells whether two phones show nearly the same.
func (v *view) matches(on *view) bool {
	switch {
	case v.web != nil && on.web != nil:
		return v.web.Page == on.web.Page && v.alike(on) >= .85
	case v.pic == nil || on.pic == nil:
		return false
	}
	_, share := v.pic.compare(on.pic)
	return share >= .85
}

// drag makes the same movement at the same speed. The end is made equal when the
// leader has come to rest.
func drag(ctx context.Context, f *follower, s *step) error {
	if err := f.flush(ctx); err != nil {
		return err
	}
	f.mu.Lock()
	lost := f.note != ""
	f.mu.Unlock()
	if lost {
		return nil // on another screen it would do something else
	}
	if f.crew.leads(f) {
		if needed, err := f.webDrag(ctx, s); err != nil || !needed {
			return err
		}
	}
	began := time.Now()
	for i := 0; ; {
		moves, err := s.moves.from(ctx, i)
		if err != nil || len(moves) == 0 {
			return err
		}
		for _, m := range moves {
			if late := time.Since(began) - m.at; late > 0 {
				began = began.Add(late) // hurrying after it would become a stronger swipe
			}
			if err := pause(ctx, m.at-time.Since(began)); err != nil {
				// Never leave a finger on the screen.
				m.Phase = device.Up
				f.sess.Touch(context.WithoutCancel(ctx), m.Touch)
				return err
			}
			if err := f.sess.Touch(ctx, m.Touch); err != nil {
				return err
			}
		}
		i += len(moves)
	}
}

// compare brings this phone to where the leader has come to rest. A phone that
// shows something else is told apart after a moment, and looked at again and
// again: a page may only have been slow.
func compare(ctx context.Context, f *follower, s *step) error {
	if f.tab != nil && s.seen.view.web != nil {
		return f.webCompare(ctx, s)
	}
	began, last := time.Now(), (*view)(nil)
	for wait := time.Duration(0); ; wait = min(max(2*wait, time.Second), slowLook) {
		if err := f.rest(ctx, wait); err != nil || f.busier(s) {
			return err
		}
		if time.Since(began) > slowLook { // the leader's page may have gone on by itself
			if v, err := f.crew.again(ctx, s.number); err != nil {
				return err
			} else if v != nil {
				s.seen = seen(v)
			}
		}
		want := s.seen.view
		v, err := f.look(ctx, true)
		if err != nil {
			return err
		}
		if closed, err := f.closeDialog(ctx, want, v); closed || err != nil {
			if err != nil {
				return err
			}
			if v, err = f.look(ctx, true); err != nil {
				return err
			}
		}
		if !want.same(v) && wait > 0 && f.went != 0 {
			if there, err := f.chase(ctx, s); err != nil {
				return err
			} else if there != nil {
				v = there
			}
		}
		if want.same(v) {
			f.say("")
			if err := f.level(ctx, s, v); err != nil {
				return err
			}
			if !f.busier(s) {
				f.rested = [2]*view{want, v}
				f.confirm(s.number)
			}
			return nil
		}
		if f.settledOwn(s, want, v, last) {
			return nil
		}
		last = v
		if time.Since(began) > slowPage && !f.busier(s) {
			f.lost(ctx, f.asked(want, v, f.elsewhere(want, v)))
		}
	}
}

// settledOwn tells whether this phone has come to rest on a screen that belongs
// to its own role. It found every button so far, and a supervisor's first page is
// not a guard's, so that is no reason to call it behind.
func (f *follower) settledOwn(s *step, want, v, before *view) bool {
	c := f.crew.live.s.config()
	if c == nil {
		return false
	}
	mine, theirs := c.phone(f.name), c.phone(f.crew.name)
	if before == nil || mine == nil || theirs == nil || mine.Group == theirs.Group || f.busier(s) || !v.rests(before) {
		return false
	}
	_, asks := v.question()
	_, asked := want.question()
	switch {
	case asks != "" && asks != asked, asksLogin(v) && !asksLogin(want):
		return false // something is in its way
	case len(readable(v.things)) == 0 && len(readable(want.things)) > 0:
		return false // nothing came up yet
	case f.rested[1] != nil && v.rests(f.rested[1]) && !want.rests(f.rested[0]):
		return false // the leader has gone on, and here nothing happened
	}
	f.rested = [2]*view{want, v}
	f.say("")
	f.confirmed(s.number, true)
	return true
}

// rests tells whether nothing is different since an earlier look at the same phone.
func (v *view) rests(before *view) bool {
	if v.web != nil && before.web != nil {
		return v.web.Page == before.web.Page && before.alike(v) >= .95
	}
	if v.pic == nil || before.pic == nil {
		return false
	}
	if ok, exact := before.pic.still(v.pic, .95); exact {
		return ok
	}
	moved, share := before.pic.compare(v.pic)
	return moved == 0 && share > .95
}

func asksLogin(v *view) bool {
	_, password := loginFields(v.things)
	return password != nil
}

// elsewhere says in what way a phone shows something else.
func (f *follower) elsewhere(want, v *view) string {
	if asksLogin(v) && !asksLogin(want) && f.rested[1] != nil && !v.rests(f.rested[1]) {
		return "Asks for a login"
	}
	return "Shows another screen"
}

const (
	slowPage = 6 * time.Second  // from here a phone that shows something else counts as behind
	slowLook = 10 * time.Second // how often it is looked at then
)

// rest waits, but not when there is something else to do.
func (f *follower) rest(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-f.wake:
	case <-time.After(d):
	}
	return ctx.Err()
}

// lost says why this phone can't go on. The first time it also keeps a picture
// of it and the leader side by side, which tells more than words.
func (f *follower) lost(ctx context.Context, note string) {
	f.mu.Lock()
	known := f.note == note
	f.mu.Unlock()
	f.say(note)
	if known {
		return
	}
	c := f.crew.live.s.config()
	if c == nil {
		return
	}
	file := filepath.Join(c.dir, ".phonecrew", "logs", "behind-"+f.name+".jpg")
	if err := f.keepBoth(ctx, file); err != nil {
		return // it is only a help
	}
	f.crew.live.s.log.add(fmt.Sprintf("%s: both screens, %s on the left, are in %s", f.name, f.crew.name, file))
}

func (f *follower) keepBoth(ctx context.Context, file string) error {
	left, err := f.crew.live.capture(ctx, f.crew.name)
	if err != nil {
		return err
	}
	right, err := f.crew.live.capture(ctx, f.name)
	if err != nil {
		return err
	}
	const wide = 400
	high := func(img image.Image) int { return img.Bounds().Dy() * wide / max(1, img.Bounds().Dx()) }
	both := image.NewRGBA(image.Rect(0, 0, 2*wide+20, max(high(left), high(right))))
	draw.ApproxBiLinear.Scale(both, image.Rect(0, 0, wide, high(left)), left, left.Bounds(), draw.Src, nil)
	draw.ApproxBiLinear.Scale(both, image.Rect(wide+20, 0, 2*wide+20, high(right)), right, right.Bounds(), draw.Src, nil)
	var data bytes.Buffer
	if err := jpeg.Encode(&data, both, &jpeg.Options{Quality: 80}); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return writeFile(file, data.Bytes(), 0o600)
}

// chase looks for the leader's place on a page after a swipe that took this
// phone much further, or less far, than the leader.
func (f *follower) chase(ctx context.Context, s *step) (*view, error) {
	way := -f.went
	f.went = 0 // once is enough
	for _, tries := range []int{6, 12} {
		var before *picture
		for range tries {
			if err := f.scroll(ctx, -.4*way); err != nil || f.busier(s) {
				return nil, err
			}
			pic, err := f.crew.live.picture(ctx, f.name)
			if err != nil {
				return nil, err
			}
			if _, share := s.seen.view.pic.compare(pic); share >= samePlace {
				return &view{pic: pic}, nil
			}
			if before != nil {
				if moved, share := before.compare(pic); moved == 0 && share > .95 {
					break // the page ends here
				}
			}
			before = pic
		}
		way = -way
	}
	return nil, nil
}

// busier tells whether there is more to do than comparing.
func (f *follower) busier(s *step) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.steps) > 0 && f.steps[0] != s || len(f.steps) > 1
}

// level scrolls until the page is at the same place as the leader's.
func (f *follower) level(ctx context.Context, s *step, v *view) error {
	still := 0
	for range 8 {
		moved, share := s.seen.view.pic.compare(v.pic)
		if share < samePlace && !f.busier(s) { // too far apart to see it, but names may tell
			by, ok := s.seen.view.shifted(v)
			if !ok {
				return nil
			}
			if err := f.scroll(ctx, -by); err != nil {
				return err
			}
			next, err := f.look(ctx, true)
			if err != nil {
				return err
			}
			v = next
			continue
		}
		if abs(moved) < .003 || f.busier(s) {
			return nil
		}
		if err := f.scroll(ctx, -moved); err != nil {
			return err
		}
		pic, err := f.crew.live.picture(ctx, f.name)
		if err != nil {
			return err
		}
		if rest, share := s.seen.view.pic.compare(pic); share >= samePlace && abs(moved) < .4 {
			if abs(rest-moved) < .002 {
				if still++; still == 3 {
					return nil // the page ends here
				}
				f.slop = min(.04, f.slop+.006) // it takes more to move this phone
			} else {
				// Phones ignore the first bit of a drag, and here is how much.
				still, f.slop = 0, min(.04, max(0, f.slop+math.Copysign(rest, rest*moved)))
			}
		}
		v = &view{pic: pic}
	}
	return nil
}

// scroll moves the page by a part of the screen's height. The finger rests at
// the end, so that the page doesn't run on.
func (f *follower) scroll(ctx context.Context, by float64) error {
	by = max(-.4, min(.4, by))
	by += math.Copysign(f.slop, by)
	const x = .12 // away from the edges, where swipes mean something else
	from := .5 - by/2
	touch := func(phase device.Phase, part float64) error {
		return f.sess.Touch(ctx, device.Touch{Phase: phase, X: x, Y: from + by*part})
	}
	if err := touch(device.Down, 0); err != nil {
		return err
	}
	defer func() {
		if ctx.Err() != nil { // never leave a finger on the screen
			f.sess.Touch(context.WithoutCancel(ctx), device.Touch{Phase: device.Up, X: x, Y: from + by})
		}
	}()
	const moves = 14
	for i := 1; i <= moves+6; i++ {
		if err := pause(ctx, 16*time.Millisecond); err != nil {
			return err
		}
		if err := touch(device.Move, min(1, float64(i)/moves)); err != nil {
			return err
		}
	}
	if err := touch(device.Up, 1); err != nil {
		return err
	}
	return pause(ctx, 100*time.Millisecond) // until it shows
}

/* What is typed. */

// write types text. When it turns into the leader's own username or password,
// this phone types its own instead. Until that is clear the text is held back.
func write(ctx context.Context, f *follower, s *step) error {
	var mine, theirs *Phone
	if c := f.crew.live.s.config(); c != nil {
		mine, theirs = c.phone(f.name), c.phone(f.crew.name)
	}
	text := f.held + s.text
	if mine != nil && theirs != nil {
		for _, pair := range [][2]string{{theirs.Account.Username, mine.Account.Username}, {theirs.Account.Password, mine.Account.Password}} {
			if pair[0] == "" || pair[1] == "" || pair[0] == pair[1] || !strings.HasPrefix(pair[0], text) {
				continue
			}
			if f.held = text; text == pair[0] {
				f.held = ""
				return f.sess.Type(ctx, pair[1])
			}
			return nil
		}
	}
	f.held = ""
	return f.sess.Type(ctx, text)
}

func (f *follower) flush(ctx context.Context) error {
	text := f.held
	if f.held = ""; text == "" {
		return nil
	}
	return f.sess.Type(ctx, text)
}

// unsaid is when a short text is typed after all. A long one is surely a login
// that somebody types slowly.
func (f *follower) unsaid() <-chan time.Time {
	if f.held == "" || len(f.held) > 2 {
		return nil
	}
	return time.After(2 * time.Second)
}

// letter is what a key types on a US keyboard, or nothing for other keys.
func letter(code string, shift bool) string {
	pick := func(plain, shifted string) string {
		if shift {
			return shifted
		}
		return plain
	}
	if l, ok := strings.CutPrefix(code, "Key"); ok && len(l) == 1 {
		return pick(strings.ToLower(l), l)
	}
	if d, ok := strings.CutPrefix(code, "Digit"); ok && len(d) == 1 && d >= "0" && d <= "9" {
		return pick(d, string(")!@#$%^&*("[d[0]-'0']))
	}
	if two, ok := signs[code]; ok {
		return pick(two[:1], two[1:])
	}
	return ""
}

var signs = map[string]string{"Space": "  ", "Minus": "-_", "Equal": "=+", "BracketLeft": "[{", "BracketRight": "]}", "Backslash": `\|`,
	"Semicolon": ";:", "Quote": `'"`, "Backquote": "`~", "Comma": ",<", "Period": ".>", "Slash": "/?"}
