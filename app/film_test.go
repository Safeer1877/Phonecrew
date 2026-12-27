package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// The live view of a browser phone sends pictures, and does what the hand does.
func TestLiveBrowserPhone(t *testing.T) {
	d := newWebDesk(t)
	d.must(d.finish(request{Action: "start", Only: []string{"guards-1"}}))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	address := strings.Replace(d.web.URL, "http", "ws", 1) + "/api/film/guards-1"
	if ws, _, err := websocket.Dial(ctx, address, nil); err == nil {
		ws.CloseNow()
		t.Error("the live view opens without the key")
	}
	ws, _, err := websocket.Dial(ctx, address, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + d.s.key}}})
	d.must(err)
	defer ws.CloseNow()
	ws.SetReadLimit(8 << 20)
	kind, picture, err := ws.Read(ctx)
	d.must(err)
	if kind != websocket.MessageBinary || !bytes.HasPrefix(picture, []byte("\xff\xd8")) {
		t.Fatalf("no picture but %.20q", picture)
	}
	go func() { // take the pictures, or the phone waits
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				return
			}
		}
	}()
	page := &tester{f: d.s.fleet, p: d.s.fleet.c.phones[0]}
	sess, err := webBackend{}.Open(ctx, d.s.fleet.device(page.p).(*webDevice).dir(d.s.fleet.c.deviceName(page.p)))
	d.must(err)
	page.sess = sess
	things, err := page.things(ctx)
	d.must(err)
	user, _ := loginFields(things)
	if user == nil {
		t.Fatal("no field to type in")
	}
	send := func(m map[string]any) {
		data, _ := json.Marshal(m)
		d.must(ws.Write(ctx, websocket.MessageText, data))
	}
	x, y := user.Frame.X+user.Frame.W/2, user.Frame.Y+user.Frame.H/2
	send(map[string]any{"touch": "down", "x": x, "y": y})
	send(map[string]any{"touch": "up", "x": x, "y": y})
	send(map[string]any{"text": "ann"})
	for began := time.Now(); ; {
		things, _ = page.things(ctx)
		if user, _ = loginFields(things); user != nil && user.Value == "ann" {
			return
		}
		if time.Since(began) > 5*time.Second {
			t.Fatalf("typed, but the field has %+v", user)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
