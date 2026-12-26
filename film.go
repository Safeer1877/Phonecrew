package main

import (
	"context"
	"encoding/json"
	"net/http"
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
	pictures, look, stop, err := web.watch(ctx)
	if err != nil {
		ws.Close(websocket.StatusInternalError, "no picture")
		return
	}
	defer stop()
	drawn := make(chan struct{}, mostOnTheWay)
	go func() {
		defer cancel()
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
			if err := hands(ctx, sess, data); err != nil && ctx.Err() == nil {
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

// hands does what the page says a hand did.
func hands(ctx context.Context, sess device.Session, data []byte) error {
	var m struct {
		Touch  string
		X, Y   float64
		Key    string
		Down   bool
		Text   string
		Button string
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	phases := map[string]device.Phase{"down": device.Down, "move": device.Move, "up": device.Up}
	phase, touch := phases[m.Touch]
	switch {
	case touch:
		return sess.Touch(ctx, device.Touch{Phase: phase, X: min(1, max(0, m.X)), Y: min(1, max(0, m.Y))})
	case m.Key != "":
		return sess.(device.Keyboard).Key(ctx, device.Key{Code: m.Key, Down: m.Down})
	case m.Text != "":
		return sess.Type(ctx, m.Text)
	case m.Button != "":
		return sess.Press(ctx, device.Button(m.Button))
	}
	return nil
}
