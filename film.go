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
	pictures, stop, err := web.watch(ctx, false)
	if err != nil {
		ws.Close(websocket.StatusInternalError, "no picture")
		return
	}
	defer stop()
	did := make(chan deed, 1000)
	go func() {
		defer cancel()
		defer close(did)
		for {
			_, data, err := ws.Read(ctx)
			if err != nil {
				return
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
	for {
		select {
		case <-ctx.Done():
			return
		case <-web.ended: // it was switched off
			ws.Close(websocket.StatusGoingAway, "off")
			return
		case picture := <-pictures:
			// A page that can't keep up gets fewer pictures, not older ones.
			late, done := context.WithTimeout(ctx, 10*time.Second)
			err := ws.Write(late, websocket.MessageBinary, picture)
			done()
			if err != nil {
				return
			}
		}
	}
}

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
	ctx, cancel := context.WithCancel(ws.CloseRead(l.s.base))
	pictures, filming := make(chan []byte), map[string]context.CancelFunc{}
	var work sync.WaitGroup
	defer work.Wait()
	defer cancel()
	work.Go(func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case p := <-pictures:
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

func (l *Live) small(ctx context.Context, name string, pictures chan<- []byte) {
	t := l.tabOf(ctx, name)
	if t == nil {
		return
	}
	shots, stop, err := t.watch(ctx, true)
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
