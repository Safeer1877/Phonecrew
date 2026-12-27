package main

import "time"

// pace decides how many pictures of a browser phone may be on their way to the
// page at once, and how good they are. A network that gets more than it can
// carry keeps the rest in a queue, and then the hand sees what the phone did a
// second ago. So a picture counts as arrived only when the page has drawn it,
// and longer waits than the way itself takes mean that it is too much.
type pace struct {
	sent  []time.Time   // of the pictures on their way, oldest first
	room  int           // how many there may be
	level int           // into looksOf, 0 is the best
	best  time.Duration // how fast a picture can be there
	seen  time.Time     // when one last was about that fast
	moved time.Time     // when room was last changed

	// Once a second it decides whether the level is right.
	since  time.Time
	came   int // pictures in that second
	cuts   int
	calm   int // such seconds in a row without a queue
	needed int // how many it takes to try a better level
}

// pictureKind is what the pictures are like: how well they are packed, and how
// much of the detail of a screen they keep.
type pictureKind struct {
	quality int
	size    float64
}

var looksOf = []pictureKind{{80, 1}, {60, 1}, {50, .7}, {40, .5}}

const (
	mostOnTheWay = 12
	queued       = 50 * time.Millisecond // so much longer than the best means a queue
	unqueued     = 20 * time.Millisecond
	fluent       = 40          // pictures a second. With fewer, less detail is better
	lostAfter    = time.Second // a page that never says it got a picture
	stale        = 5 * time.Second
)

func newPace() *pace { return &pace{room: 2, needed: 4} }

// may tells whether another picture can go out now. If not, it is worth asking
// again after some time, or once something arrived.
func (p *pace) may(now time.Time) (bool, time.Duration) {
	for len(p.sent) > 0 && now.Sub(p.sent[0]) >= lostAfter {
		p.sent = p.sent[1:]
		p.crowded(now)
	}
	if len(p.sent) < p.room {
		return true, 0
	}
	return false, lostAfter - now.Sub(p.sent[0])
}

func (p *pace) went(now time.Time) { p.sent = append(p.sent, now) }

// arrived takes in that the page drew the oldest picture on its way.
func (p *pace) arrived(now time.Time) {
	if len(p.sent) == 0 { // it was given up already
		return
	}
	took, full := now.Sub(p.sent[0]), len(p.sent) >= p.room
	p.sent = p.sent[1:]
	if p.best == 0 || took < p.best {
		p.best = took
	}
	if took <= p.best+p.best/8+3*time.Millisecond {
		p.seen = now
	}
	if now.Sub(p.seen) > stale { // the way has become longer, or there is always a queue: empty it and see
		p.again(now)
	}
	p.came++
	switch waited := took - p.best; {
	case waited > queued:
		p.crowded(now)
	case waited < unqueued && full && now.Sub(p.moved) > p.best: // first see what the last change did
		p.room, p.moved = min(p.room+1, mostOnTheWay), now
	}
	if p.since.IsZero() {
		p.since = now
	}
	if now.Sub(p.since) < time.Second {
		return
	}
	switch {
	case p.cuts > 0 && p.came < fluent && p.level < len(looksOf)-1:
		if p.calm > 0 || p.level > 0 {
			p.needed = min(p.needed*2, 120) // the better level did not work out, so wait longer before the next try
		}
		p.level++
		p.again(now)
	case p.cuts > 0:
		p.calm = 0
	default:
		if p.calm++; p.calm >= p.needed && p.level > 0 {
			p.level--
			p.again(now)
		}
	}
	p.since, p.came, p.cuts = now, 0, 0
}

// again measures from the start, with few pictures on their way.
func (p *pace) again(now time.Time) {
	p.room, p.moved, p.seen, p.best, p.calm = (p.room+1)/2, now, now, 0, 0
}

func (p *pace) crowded(now time.Time) {
	p.cuts++
	if now.Sub(p.moved) < p.best+queued { // what is on its way now was sent before that
		return
	}
	p.room, p.moved = max(p.room*3/4, 1), now
}
