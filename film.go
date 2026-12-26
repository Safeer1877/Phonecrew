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
	pictures, stop, err := web.watch(ctx)
	if err != nil {
		ws.Close(websocket.StatusInternalError, "no picture")
		return
	}
	defer stop()
	go func() {
		defer cancel()
		for {
			_, data, err := ws.Read(ctx)
			if err != nil {
				return
			}
			if err := hands(ctx, sess, data); err != nil && ctx.Err() == nil {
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
