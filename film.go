package main

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/mingo023/zoes-device/device"
)

// film shows a browser phone live: pictures go to the page, and what the hand
// does on them comes back. The library's own viewer is for video, which only
// real phones make.
func (l *Live) film(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("phone")
	sess, release, err := l.open(r.Context(), name)
	if err != nil {
		reply(w, nil, err)
		return
	}
	defer release()
	web, ok := original(sess).(*webSession)
	if !ok {
		http.Error(w, "only browser phones are shown this way", http.StatusUnprocessableEntity)
		return
	}
	ws, err := websocket.Accept(w, r, nil) // checks that the page is ours
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(l.s.base)
	defer cancel()
	pictures, look, stop, err := web.watch(ctx, 0)
	if err != nil {
		ws.Close(websocket.StatusInternalError, "no picture")
		return
	}
	defer stop()
	drawn, did := make(chan struct{}, mostOnTheWay), make(chan deed, 1000)
	go func() {
		defer cancel()
		defer close(did)
		for {
			_, data, err := ws.Read(ctx)
			if err != nil {
				return
			}
			if string(data) == pictureDrawn {
				select {
				case drawn <- struct{}{}:
				default: // more than were sent
				}
				continue
			}
			var d deed
			if json.Unmarshal(data, &d) == nil {
				did <- d
			}
		}
	}()
	go func() {
		for d := range newest(did) {
			if err := d.do(ctx, sess); err != nil && ctx.Err() == nil {
				l.s.log.add(name + ": " + err.Error())
			}
		}
	}()
	// While something moves, the pictures are as good as the network lets them
	// be. Once it rests, one good picture follows, because now somebody may read.
	// On this computer itself no network is in the way.
	way, shown, moving := newPace(), 0, 0
	afar := fromAfar(r.Context())
	rest, again := time.NewTimer(time.Hour), time.NewTimer(time.Hour)
	defer rest.Stop()
	defer again.Stop()
	var last time.Time
	show := func(level int) {
		if level != shown {
			shown, moving = level, 0
			look(level)
		}
	}
	for {
		next := pictures
		if ok, wait := way.may(time.Now()); !ok {
			next = nil // meanwhile only the newest one is kept
			again.Reset(wait)
		}
		select {
		case <-ctx.Done():
			return
		case <-again.C:
		case <-drawn:
			way.arrived(time.Now())
			if afar && moving >= 4 {
				show(way.level)
			}
		case <-rest.C:
			show(0)
		case <-web.ended: // it was switched off
			ws.Close(websocket.StatusGoingAway, "off")
			return
		case picture := <-next:
			now := time.Now()
			if moving++; now.Sub(last) > 200*time.Millisecond {
				moving = 1 // a blinking cursor is no movement
			}
			last = now
			way.went(now)
			rest.Reset(400 * time.Millisecond)
			late, done := context.WithTimeout(ctx, 10*time.Second)
			err := ws.Write(late, websocket.MessageBinary, picture)
			done()
			if err != nil {
				return
			}
		}
	}
}

// pictureDrawn is what the page says after each picture.
const pictureDrawn = `{"drawn":true}`

// A deed is one thing that the page says a hand did.
type deed struct {
	Touch  string
	X, Y   float64
	Key    string
	Down   bool
	Text   string
	Button string
	Wheel  bool
	DX, DY float64 // how far it turned, as parts of the screen
}

// newest passes deeds on. A trackpad makes more moves than a busy page can take,
// and then those that wait become one: a phone in the hand must never lag behind
// it.
func newest(did <-chan deed) iter.Seq[deed] {
	return func(yield func(deed) bool) {
		d, more := <-did
		for more {
			next, waits := deed{}, false
			for !waits && more {
				select {
				case next, more = <-did:
					switch waits = more; {
					case more && d.Touch == "move" && next.Touch == "move":
						d, waits = next, false
					case more && d.Wheel && next.Wheel:
						next.DX, next.DY = next.DX+d.DX, next.DY+d.DY
						d, waits = next, false
					}
					continue
				default:
				}
				break
			}
			if !yield(d) {
				return
			}
			if waits {
				d = next
			} else if more {
				d, more = <-did
			}
		}
	}
}

func (d deed) do(ctx context.Context, sess device.Session) error {
	phases := map[string]device.Phase{"down": device.Down, "move": device.Move, "up": device.Up}
	phase, touch := phases[d.Touch]
	switch {
	case touch:
		return sess.Touch(ctx, device.Touch{Phase: phase, X: min(1, max(0, d.X)), Y: min(1, max(0, d.Y))})
	case d.Wheel:
		at := device.Touch{X: min(1, max(0, d.X)), Y: min(1, max(0, d.Y))}
		if p, ok := sess.(*phoneSession); ok {
			return p.Wheel(ctx, at, d.DX, d.DY)
		}
		return device.ErrUnsupported
	case d.Key != "":
		return sess.(device.Keyboard).Key(ctx, device.Key{Code: d.Key, Down: d.Down})
	case d.Text != "":
		return sess.Type(ctx, d.Text)
	case d.Button != "":
		return sess.Press(ctx, device.Button(d.Button))
	}
	return nil
}

// floor shows a browser phone in the hand and those that do the same, in small
// pictures that move together. Each message is a phone's name, a zero, and a JPEG
// file.
func (l *Live) floor(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx, cancel := context.WithCancel(l.s.base)
	pictures, drawn, filming := make(chan []byte), make(chan struct{}, mostOnTheWay), map[string]context.CancelFunc{}
	var work sync.WaitGroup
	defer work.Wait()
	defer cancel()
	go func() {
		defer cancel()
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				return
			}
			select { // all it ever says is that a picture is drawn
			case drawn <- struct{}{}:
			default:
			}
		}
	}()
	work.Go(func() {
		defer cancel()
		way, again := newPace(), time.NewTimer(time.Hour)
		defer again.Stop()
		for {
			next := pictures
			if ok, wait := way.may(time.Now()); !ok {
				next = nil
				again.Reset(wait)
			}
			select {
			case <-ctx.Done():
				return
			case <-again.C:
			case <-drawn:
				way.arrived(time.Now())
			case p := <-next:
				way.went(time.Now())
				late, done := context.WithTimeout(ctx, 10*time.Second)
				err := ws.Write(late, websocket.MessageBinary, p)
				done()
				if err != nil {
					return
				}
			}
		}
	})
	for {
		_, news := l.s.news.now()
		want := l.webCrews()
		for name, stop := range filming {
			if !slices.Contains(want, name) {
				stop()
				delete(filming, name)
			}
		}
		for _, name := range want {
			if filming[name] == nil {
				one, stop := context.WithCancel(ctx)
				filming[name] = stop
				work.Go(func() {
					defer stop()
					l.small(one, name, pictures)
				})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-news:
		}
	}
}

// small shows a phone until nobody looks any more, also when the way to it breaks
// in between.
func (l *Live) small(ctx context.Context, name string, pictures chan<- []byte) {
	for ctx.Err() == nil {
		l.filmSmall(ctx, name, pictures)
		pause(ctx, time.Second)
	}
}

func (l *Live) filmSmall(ctx context.Context, name string, pictures chan<- []byte) {
	t := l.tabOf(ctx, name)
	if t == nil {
		return
	}
	shots, _, stop, err := t.watch(ctx, thumbs)
	if err != nil {
		return
	}
	defer stop()
	defer l.s.screens.filmed(name, nil)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.ended:
			return
		case shot := <-shots:
			l.s.screens.filmed(name, shot)
			select {
			case pictures <- slices.Concat([]byte(name), []byte{0}, shot):
			case <-ctx.Done():
				return
			}
			pause(ctx, smallEvery) // the one in the hand makes many more
		}
	}
}

// webCrews lists the browser phones that do the same as another, and that one.
func (l *Live) webCrews() (names []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.crews {
		c.mu.Lock()
		for _, f := range c.followers {
			if f.web {
				names = append(names, f.name)
			}
		}
		if c.tab != nil && len(c.followers) > 0 {
			names = append(names, c.name)
		}
		c.mu.Unlock()
	}
	return names
}
