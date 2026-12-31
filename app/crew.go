package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/mingo023/zoes-device/device"
)

// A crew is one phone in somebody's hand and the phones that do the same. They
// don't repeat the finger blindly: phones load at different speeds, scroll
// differently far and show dialogs of their own, and then the same spot is a
// different button. So a tap is passed on as "that button", and every phone
// looks for it on its own screen, waits for it, or stops and says so. When the
// leader comes to rest, the others are brought to the same place.
type crew struct {
	live *Live
	name string // the leader
	ctx  context.Context
	stop context.CancelFunc
	poke chan struct{} // something was done on the leader

	mu        sync.Mutex
	followers []*follower
	finger    *finger // on the leader's screen now
	inputs    int     // done on the leader so far
	now       *view   // its screen when it was last at rest
	rests     []*view // the last few of those
	lastTap   *step
	lastDrag  time.Time // zero once the screen came to rest again
	shift     bool
	story     []*step // see Live.stories
	tape      *tape   // set while it is recorded
	lastUse   time.Time
	stir      bool // something was done, and nobody was told to compare since

	// Of browser phones, see webpage.go:
	tab     *tab
	trail   *trail // of the last finger that moved
	glide   *step  // the scrolling that is going on, nil after anything else
	clicked time.Time
}

// finger is a touch that has not ended yet.
type finger struct {
	device.Touch
	began time.Time
	seen  *sight
	spot  *webSpot
	moves *trail // set once it moves
}

// trail is the way of a finger that drags. The others follow it while it is
// still being made, and a phone that starts over follows it again later.
type trail struct {
	mu    sync.Mutex
	moves []move
	ended bool
	page  bool          // it scrolled the page of a browser phone
	more  chan struct{} // closed and replaced with every move
}

type move struct {
	device.Touch
	at time.Duration
}

func (t *trail) add(m move) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.moves = append(t.moves, m)
	t.ended = m.Phase == device.Up
	close(t.more)
	t.more = make(chan struct{})
}

func (t *trail) scrolls() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.page = true
}

// sofar tells what a finger has done by now.
func (t *trail) sofar() (scrolled, ended bool, far float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	first, last := t.moves[0], t.moves[len(t.moves)-1]
	return t.page, t.ended, math.Hypot(last.X-first.X, last.Y-first.Y)
}

// from returns the moves from the i-th on, and waits for the next one.
func (t *trail) from(ctx context.Context, i int) ([]move, error) {
	for {
		t.mu.Lock()
		moves, ended, more := t.moves[min(i, len(t.moves)):], t.ended, t.more
		t.mu.Unlock()
		if len(moves) > 0 || ended {
			return moves, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-more:
		}
	}
}

// sight is a view that may still be on its way.
type sight struct {
	ready  chan struct{}
	view   *view
	before *view // the one before, in case this one came too late
}

// A step is one thing done on the leader that the others have to do too.
type step struct {
	number int
	at     time.Time
	what   string // for people
	act    func(ctx context.Context, f *follower, s *step) error
	spare  bool // of no use any more once there is another step

	// Of a touch:
	x, y  float64
	long  time.Duration
	seen  *sight
	spot  *webSpot // on a browser phone, what it hit
	moves *trail
	again bool // the second tap of a double tap
	halts bool // may only have stopped a page that was still moving
	late  bool // seen may show what came after the tap

	places map[string]webPlace // of a page that scrolls, guarded by the crew's lock
	turned *sum                // by the wheel, as parts of the screen

	text string
	is   Step // for recording, where that is clear
}

// sum is a number that several add to.
type sum struct {
	mu sync.Mutex
	of float64
}

func (s *sum) add(n float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.of += n
}

func (s *sum) get() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.of
}

// went is which way a drag moved the page: 1 for down, -1 for up.
func (s *step) went() float64 {
	if s.turned != nil {
		return s.turned.get()
	}
	if s.moves == nil {
		return 0
	}
	s.moves.mu.Lock()
	defer s.moves.mu.Unlock()
	first, last := s.moves.moves[0], s.moves.moves[len(s.moves.moves)-1]
	if abs(last.Y-first.Y) < abs(last.X-first.X) {
		return 0
	}
	return math.Copysign(1, first.Y-last.Y)
}

const (
	slip       = .012 // a finger that moves further than this part of the screen drags
	restAfter  = 250 * time.Millisecond
	doubleTap  = 350 * time.Millisecond
	samePlace  = .6 // of the rows have to be the same for the same screen
	giveNotice = 3 * time.Second
	longStory  = 300
)

func (l *Live) crewOf(leader string) *crew {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.crews[leader]
}

// used gives the crew that does the same as a phone that is being used now. A
// phone without a crew has gone its own way then, and nobody could catch up.
func (l *Live) used(phone string) *crew {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.crews[phone] == nil {
		delete(l.stories, phone)
	}
	return l.crews[phone]
}

// follow makes phones do everything that is done by hand on the leader, until it
// is called again. No phones means no more copying.
func (l *Live) follow(leader string, phones []string) {
	phones = slices.DeleteFunc(slices.Clone(phones), func(name string) bool { return name == leader })
	l.mu.Lock()
	c := l.crews[leader]
	for _, name := range phones {
		delete(l.stories, name) // from now on it does what the leader does
	}
	if len(phones) == 0 && (c == nil || !c.taped()) {
		delete(l.crews, leader)
		if c != nil {
			c.mu.Lock()
			l.stories[leader] = c.story // it may get a crew again
			c.mu.Unlock()
		}
		l.mu.Unlock()
		if c != nil {
			c.stop()
			l.s.news.happened()
		}
		return
	}
	if c == nil {
		c = l.newCrew(leader)
	}
	l.mu.Unlock()

	c.mu.Lock()
	c.followers = slices.DeleteFunc(c.followers, func(f *follower) bool {
		gone := !slices.Contains(phones, f.name)
		if gone {
			f.stop()
		}
		return gone
	})
	for _, name := range phones {
		if !slices.ContainsFunc(c.followers, func(f *follower) bool { return f.name == name }) {
			f := &follower{crew: c, name: name, web: l.isWeb(name), sure: -1, wake: make(chan struct{}, 1), slop: .012}
			ctx, stop := context.WithCancel(c.ctx)
			f.stop = stop
			c.followers = append(c.followers, f)
			l.work.Go(func() { f.run(ctx) })
		}
	}
	c.mu.Unlock()
	c.poked()
	l.s.news.happened()
}

// newCrew makes a crew. Call it with the lock held.
func (l *Live) newCrew(leader string) *crew {
	c := &crew{live: l, name: leader, poke: make(chan struct{}, 1), story: l.stories[leader]}
	if n := len(c.story); n > 0 {
		c.inputs = c.story[n-1].number
	}
	c.ctx, c.stop = context.WithCancel(l.s.base)
	l.crews[leader] = c
	l.work.Go(c.watch)
	return c
}

func (c *crew) poked() {
	select {
	case c.poke <- struct{}{}:
	default:
	}
}

// look reads a phone's screen. Things without names are missing, and so are all
// of them when the phone can't tell.
func (l *Live) look(ctx context.Context, phone string, picture bool) (*view, error) {
	if l.crewOf(phone) == nil { // the phone in the hand never waits for the others
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		select {
		case l.looks <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if ctx.Err() != nil {
			<-l.looks
			return nil, ctx.Err()
		}
		defer func() { <-l.looks }()
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	v := &view{}
	var wg sync.WaitGroup
	wg.Go(func() {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		v.things, _ = l.read(ctx, phone) // pictures do as well
	})
	var err error
	if t := l.tabOf(ctx, phone); t != nil {
		if v.web, err = t.state(ctx); err != nil {
			v.web = nil
		}
	}
	if picture {
		v.pic, err = l.picture(ctx, phone)
	}
	wg.Wait()
	return v, err
}

func (l *Live) picture(ctx context.Context, phone string) (*picture, error) {
	img, err := l.capture(ctx, phone)
	if err != nil {
		return nil, err
	}
	return newPicture(img), nil
}

/* What is done on the leader. */

// sight is what the leader shows right now. Usually that is known, because
// nothing was done since it was last looked at. Call it with the lock held.
func (c *crew) sight() *sight {
	s := &sight{ready: make(chan struct{})}
	if c.now != nil && c.now.pic != nil && c.now.after == c.inputs {
		s.view = c.now
		close(s.ready)
		return s
	}
	if c.now != nil && c.now.after < c.inputs {
		s.before = c.now
	}
	c.live.work.Go(func() {
		defer close(s.ready)
		if v, err := c.live.look(c.ctx, c.name, true); err == nil {
			s.view = v
		}
	})
	return s
}

// touch takes note of a touch on the leader, before the phone gets it.
func (c *crew) touch(t device.Touch) {
	c.mu.Lock()
	now := time.Now()
	c.lastUse = now
	f := c.finger
	switch {
	case t.Phase == device.Down:
		f = &finger{Touch: t, began: now}
		tab := c.tab
		if !c.direct() {
			f.seen = c.sight()
		}
		c.mu.Unlock()
		if tab != nil { // the page knows what is there, and says so within a few milliseconds
			ctx, cancel := context.WithTimeout(c.ctx, 400*time.Millisecond)
			f.spot, _ = tab.spot(ctx, t.X, t.Y)
			cancel()
		}
		c.mu.Lock()
		if f.spot == nil && f.seen == nil {
			f.seen = c.sight()
		}
		c.finger = f
		c.mu.Unlock()
		return
	case f == nil:
		c.mu.Unlock()
		return
	}
	if f.moves == nil && math.Hypot(t.X-f.X, t.Y-f.Y) > slip {
		f.moves = &trail{moves: []move{{f.Touch, 0}}, more: make(chan struct{})}
		c.trail = f.moves
		c.pass(&step{what: "swipe", act: drag, x: f.X, y: f.Y, seen: f.seen, moves: f.moves})
		c.stirred()
	}
	if f.moves != nil {
		f.moves.add(move{t, now.Sub(f.began)})
	}
	if t.Phase != device.Up {
		c.mu.Unlock()
		return
	}
	c.finger = nil
	if f.moves != nil {
		c.lastDrag = now
		c.done()
		c.mu.Unlock()
		return
	}
	s := &step{what: "a tap", act: tap, x: f.X, y: f.Y, long: now.Sub(f.began), seen: f.seen, spot: f.spot, halts: now.Sub(c.lastDrag) < 2*time.Second}
	if last := c.lastTap; last != nil && now.Sub(last.at) < doubleTap && math.Hypot(last.x-f.X, last.y-f.Y) < .03 {
		s.again = true
	}
	s.at = now
	c.lastTap = s
	if f.seen == nil {
		c.pass(s)
		c.done()
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()

	// The tap may change the screen, so it waits until the screen has been seen.
	// That takes a moment only right after another touch.
	select {
	case <-f.seen.ready:
	case <-time.After(max(0, 400*time.Millisecond-now.Sub(f.began))):
		s.late = true
	}
	if !s.late {
		c.live.learn(f.seen.view, f.X, f.Y)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pass(s)
	c.done()
}

// pass gives a step to every phone of the crew. Call it with the lock held.
func (c *crew) pass(s *step) {
	c.glide = nil
	s.number = c.inputs + 1
	if s.at.IsZero() {
		s.at = time.Now()
	}
	for _, f := range c.followers {
		f.add(s)
	}
	if c.tape != nil {
		c.tape.steps = append(c.tape.steps, s)
	}
	if len(c.story) > 0 {
		if c.story = append(c.story, s); len(c.story) > longStory {
			c.story = nil
		}
	}
}

// done counts what was done. Call it with the lock held.
func (c *crew) done() {
	c.inputs++
	c.lastUse = time.Now()
	c.stirred()
	c.poked()
}

// stirred lets the page know that the others have something to do now. Call it
// with the lock held.
func (c *crew) stirred() {
	if !c.stir {
		c.stir = true
		c.live.s.news.happened()
	}
}

// typed passes on text, or a key that isn't text.
func (c *crew) typed(what, text string, is Step, act func(context.Context, *follower, *step) error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pass(&step{what: what, text: text, is: is, act: act})
	c.done()
}

// key takes note of a key on the leader. Letters are passed on as text, so that
// a login can be told from other text.
func (c *crew) key(k device.Key) {
	if strings.HasPrefix(k.Code, "Shift") {
		c.mu.Lock()
		c.shift = k.Down
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	shift := c.shift
	c.mu.Unlock()
	if text := letter(k.Code, shift); text != "" {
		if k.Down {
			c.typed("typing", text, Step{Do: "type"}, write)
		}
		return
	}
	is := Step{}
	if k.Down {
		is.Do = map[string]string{"Backspace": "erase", "Enter": "enter", "NumpadEnter": "enter"}[k.Code]
	}
	c.typed(k.Code, k.Code, is, func(ctx context.Context, f *follower, s *step) error {
		if k.Code == "Backspace" && f.held != "" {
			if k.Down {
				_, last := utf8.DecodeLastRuneInString(f.held)
				f.held = f.held[:len(f.held)-last]
			}
			return nil
		}
		if err := f.flush(ctx); err != nil {
			return err
		}
		if kb, ok := f.sess.(device.Keyboard); ok {
			return kb.Key(ctx, k)
		}
		return device.ErrUnsupported
	})
}

// fresh tells that an app or a link was opened, which is a beginning that every
// phone can go back to.
func (l *Live) fresh(phones []*Phone, what string, is Step, open func(ctx context.Context, phone string) error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	named := func(name string) bool {
		return slices.ContainsFunc(phones, func(p *Phone) bool { return p.Name == name })
	}
	for _, p := range phones {
		s := &step{number: 1, at: time.Now(), what: what, act: func(ctx context.Context, f *follower, _ *step) error { return open(ctx, f.name) }}
		c := l.crews[p.Name]
		if c == nil {
			l.stories[p.Name] = []*step{s}
			continue
		}
		c.mu.Lock()
		s.number = c.inputs + 1
		c.story = []*step{s}
		if s.is = is; c.tape != nil {
			c.tape.steps = append(c.tape.steps, s)
		}
		for _, f := range c.followers {
			f.restart(nil)
			if !named(f.name) {
				f.add(s)
			}
		}
		c.done()
		c.mu.Unlock()
	}
}

// watch looks at the leader when it comes to rest, and lets the others compare.
func (c *crew) watch() {
	var gone <-chan struct{} // when the leader's browser can't be reached any more
	var retry <-chan time.Time
	hear := func() {
		t := c.live.tabOf(c.ctx, c.name)
		c.mu.Lock()
		c.tab = t
		c.mu.Unlock()
		gone, retry = nil, nil
		if t != nil {
			t.hear(c.heard)
			gone = t.ended
		} else if c.live.isWeb(c.name) {
			retry = time.After(2 * time.Second)
		}
	}
	hear()
	defer func() {
		if c.tab != nil {
			c.tab.hear(nil)
		}
	}()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-gone:
			hear()
			continue
		case <-retry:
			hear()
			continue
		case <-c.poke:
		}
		v := c.settle()
		if v == nil {
			continue // gone, or something else was done meanwhile
		}
		c.mu.Lock()
		if v.after == c.inputs && c.finger == nil {
			c.now, c.lastDrag, c.stir, c.glide = v, time.Time{}, false, nil
			if c.rests = append(c.rests, v); len(c.rests) > 12 {
				c.rests = slices.Delete(c.rests, 0, 1)
			}
			for _, f := range c.followers {
				f.add(&step{number: c.inputs, what: "comparing", act: compare, seen: seen(v), spare: true})
			}
		}
		c.mu.Unlock()
	}
}

// again looks at the leader once more, unless something was done on it since.
func (c *crew) again(ctx context.Context, number int) (*view, error) {
	idle := func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.inputs == number && c.finger == nil
	}
	if !idle() {
		return nil, nil
	}
	c.mu.Lock()
	direct := c.direct()
	c.mu.Unlock()
	v, err := c.live.look(ctx, c.name, !direct)
	if err != nil || !idle() {
		return nil, ctx.Err() // it may only be busy
	}
	v.after = number
	return v, nil
}

func seen(v *view) *sight {
	s := &sight{ready: make(chan struct{}), view: v}
	close(s.ready)
	return s
}

// settle waits until the leader's screen stays the same. A page that never rests
// is taken as it is after a while.
func (c *crew) settle() (last *view) {
	c.mu.Lock()
	direct := c.direct()
	c.mu.Unlock()
	if direct {
		return c.webSettle()
	}
	for range 8 {
		select {
		case <-c.ctx.Done():
			return nil
		case <-c.poke:
			c.poked()
			return nil
		case <-time.After(restAfter):
		}
		c.mu.Lock()
		inputs, busy := c.inputs, c.finger != nil
		c.mu.Unlock()
		if busy {
			continue
		}
		v, err := c.live.look(c.ctx, c.name, true)
		if err != nil {
			if last == nil {
				continue
			}
			return last
		}
		v.after = inputs
		if last != nil && last.after == v.after {
			if moved, share := last.pic.compare(v.pic); moved == 0 && share > .9 {
				return v
			}
		}
		last = v
	}
	return last
}

/* For the page. */

// CrewState is who does the same as a phone, and what keeps some of them from it.
type CrewState struct {
	Leader  string            `json:"leader"`
	Phones  []string          `json:"phones"`
	Behind  map[string]string `json:"behind"`  // phone, and why
	Own     []string          `json:"own"`     // did the same, and show the screen of their own role
	Coming  []string          `json:"coming"`  // still doing it, or not yet known to show the same
	CanRedo bool              `json:"canRedo"` // there is a beginning to go back to
	LastTap bool              `json:"lastTap"` // the last thing done was a tap, which can be repeated
}

func (l *Live) state() []CrewState {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []CrewState{}
	for _, c := range l.crews {
		c.mu.Lock()
		st := CrewState{Leader: c.name, Phones: []string{}, Behind: map[string]string{}, Own: []string{}, Coming: []string{}, CanRedo: len(c.story) > 0,
			LastTap: c.lastTap != nil && c.lastTap.number == c.inputs}
		for _, f := range c.followers {
			f.mu.Lock()
			st.Phones = append(st.Phones, f.name)
			if f.note != "" {
				st.Behind[f.name] = f.note
			} else if c.stir || f.sure < c.inputs || slices.ContainsFunc(f.steps, func(s *step) bool { return !s.spare }) {
				st.Coming = append(st.Coming, f.name)
			} else if f.own {
				st.Own = append(st.Own, f.name)
			}
			f.mu.Unlock()
		}
		c.mu.Unlock()
		if len(st.Phones) > 0 {
			out = append(out, st)
		}
	}
	slices.SortFunc(out, func(a, b CrewState) int { return cmp.Compare(a.Leader, b.Leader) })
	return out
}

// tapAgain repeats the last tap on one phone. A phone that was busy may have
// missed it, and only a person can know that it does no harm twice.
func (l *Live) tapAgain(leader, phone string) error {
	c := l.crewOf(leader)
	if c == nil {
		return errors.New("nobody copies this phone now")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lastTap == nil || c.lastTap.number != c.inputs {
		return errors.New("something else was done since the last tap")
	}
	for _, f := range c.followers {
		if f.name == phone {
			// Its own copy, which is never the second half of a double tap.
			last := c.lastTap
			f.restart([]*step{{number: last.number, at: last.at, what: last.what, act: tap, x: last.x, y: last.y, long: last.long, seen: last.seen, spot: last.spot, late: last.late}})
			c.poked()
			return nil
		}
	}
	return fmt.Errorf("%s doesn't copy this phone", phone)
}

// catchUp makes a phone start over from where the app or the link was opened,
// and do everything since then.
func (l *Live) catchUp(leader, phone string) error {
	c := l.crewOf(leader)
	if c == nil {
		return errors.New("nobody copies this phone now")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.story) == 0 {
		return errors.New("open the app or a link first, on all phones together. From then on a phone can catch up")
	}
	for _, f := range c.followers {
		if f.name == phone {
			f.restart(slices.Clone(c.story))
			c.poked()
			return nil
		}
	}
	return fmt.Errorf("%s doesn't copy this phone", phone)
}
