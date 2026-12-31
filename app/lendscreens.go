package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/mingo023/zoes-device/device"
)

// The screens of iPhones and Android phones that run on another computer. One
// connection carries what a hand does, in its order, and the answers. The moving
// pictures come on another one, so that a finger never waits for them.

// liveAsk is one thing a hand does.
type liveAsk struct {
	N      int             `json:"n"` // 0 when nobody waits for the answer
	Do     string          `json:"do"`
	Touch  device.Touch    `json:"touch,omitzero"`
	Button device.Button   `json:"button,omitempty"`
	Text   string          `json:"text,omitempty"`
	Key    device.Key      `json:"key,omitzero"`
	Data   json.RawMessage `json:"data,omitempty"`
}

type liveSaid struct {
	N       int              `json:"n"`
	ID      string           `json:"id,omitempty"` // of the connection, in the first answer
	Screen  *device.Screen   `json:"screen,omitempty"`
	Things  []device.Element `json:"things,omitempty"`
	Picture []byte           `json:"picture,omitempty"`
	failure
}

// asPicture makes a raw picture small enough for a network.
func asPicture(screen []byte) ([]byte, error) {
	img := plainPixels(screen)
	if img == nil {
		return screen, nil
	}
	var out bytes.Buffer
	err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 90})
	return out.Bytes(), err
}

/* ---------- On the computer with the phone ---------- */

func (w *workshop) live(rw http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("phone")
	sess, done, err := w.openScreen(r.Context(), name)
	if err != nil {
		fail(rw, err)
		return
	}
	defer done()
	defer sess.Close()
	ws, err := websocket.Accept(rw, r, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(w.s.base, cancel)()
	defer context.AfterFunc(w.serveCtx(), cancel)()

	w.mu.Lock()
	w.lastID++
	id := strconv.Itoa(w.lastID)
	w.lives[id] = sess
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		delete(w.lives, id)
		w.mu.Unlock()
	}()
	say := func(m liveSaid) {
		data, err := json.Marshal(m)
		if err == nil && ws.Write(ctx, websocket.MessageText, data) != nil {
			cancel()
		}
	}
	screen := sess.Screen()
	say(liveSaid{ID: id, Screen: &screen})

	did := make(chan liveAsk, 1000)
	go func() {
		defer cancel()
		defer close(did)
		for {
			_, data, err := ws.Read(ctx)
			if err != nil {
				return
			}
			var in liveAsk
			if json.Unmarshal(data, &in) == nil {
				select {
				case did <- in:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	var reading sync.WaitGroup
	defer reading.Wait()
	for in := range did {
		switch in.Do {
		case "ui", "picture": // these take long, and a hand goes on meanwhile
			reading.Go(func() {
				out := liveSaid{N: in.N}
				var err error
				if in.Do == "ui" {
					out.Things, err = sess.UI(ctx)
				} else {
					out.Picture, err = sess.Screenshot(ctx)
				}
				out.failure = failureOf(err)
				say(out)
			})
			continue
		}
		var err error
		switch in.Do {
		case "touch":
			err = sess.Touch(ctx, in.Touch)
		case "press":
			err = sess.Press(ctx, in.Button)
		case "type":
			err = sess.Type(ctx, in.Text)
		case "key":
			err = device.ErrUnsupported
			if kb, ok := sess.(device.Keyboard); ok {
				err = kb.Key(ctx, in.Key)
			}
		default:
			err = device.ErrUnsupported
		}
		if in.N != 0 || err != nil {
			say(liveSaid{N: in.N, failure: failureOf(err)})
		}
	}
}

// openScreen connects to a phone's screen here. done lets the phone sleep again.
func (w *workshop) openScreen(ctx context.Context, name string) (device.Session, func(), error) {
	w.mu.Lock()
	f, p := w.f, w.phones[name].Phone
	w.mu.Unlock()
	if f == nil || p == nil || p.Engine == "web" {
		return nil, nil, errNotRunning
	}
	i := slices.IndexFunc(w.screens, func(b device.Backend) bool { return string(b.Platform()) == p.Platform })
	if i < 0 {
		return nil, nil, device.ErrUnsupported
	}
	b := w.screens[i]
	if err := b.Available(ctx); err != nil {
		return nil, nil, fmt.Errorf("a tool for live screens is missing on %s, install Phonecrew there again (%w)", computerName(), err)
	}
	d := f.device(p)
	done, err := d.Use(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	id, err := d.ID(ctx, p)
	if err != nil {
		done()
		return nil, nil, err
	}
	sess, err := b.Open(ctx, id)
	if err != nil {
		done()
		return nil, nil, err
	}
	return sess, done, nil
}

// What the pictures may cost on their way. Below the least, a phone is hard to
// use, and then rather fewer pictures come.
const (
	leastBits = 500_000
	lateFilm  = 400 * time.Millisecond // then the way is too narrow for them
	calmFilm  = 20 * time.Second       // then it may be wider again
)

// film sends moving pictures until the request ends. When they come out of here
// faster than the network takes them, it starts them anew with fewer details:
// what a person sees must never be old.
func (w *workshop) film(rw http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	w.mu.Lock()
	sess := w.lives[q.Get("id")]
	w.mu.Unlock()
	if sess == nil {
		fail(rw, errNotRunning)
		return
	}
	number := func(name string) float64 { n, _ := strconv.ParseFloat(q.Get(name), 64); return n }
	opts := device.StreamOptions{Bitrate: int(number("bitrate")), Scale: number("scale"), FPS: int(number("fps")), KeyInterval: time.Duration(number("key")) * time.Millisecond}
	full := opts.Bitrate
	ctx := r.Context()
	stream, err := sess.OpenStream(ctx, opts)
	if err != nil {
		fail(rw, err)
		return
	}
	defer func() { stream.Close() }()
	rw.Header().Set("Content-Type", "application/octet-stream")
	out := http.NewResponseController(rw)
	rw.WriteHeader(http.StatusOK)
	out.Flush()

	type waiting struct {
		device.Frame
		came time.Time
	}
	send := make(chan waiting, 240)
	late, sent := make(chan struct{}, 1), make(chan struct{})
	go func() {
		defer close(sent)
		defer close(late)
		for f := range send {
			if time.Since(f.came) > lateFilm {
				select {
				case late <- struct{}{}:
				default:
				}
			}
			if writeFrame(rw, f.Frame) != nil || out.Flush() != nil {
				for range send { // until the other side of this function notices
				}
				return
			}
		}
	}()
	defer func() {
		close(send)
		<-sent // it writes on what belongs to the request
	}()
	changed := time.Now()
	again := func(bits int) bool {
		if bits = max(leastBits, min(full, bits)); bits == opts.Bitrate {
			changed = time.Now()
			return true
		}
		next := opts
		next.Bitrate = bits
		fresh, err := sess.OpenStream(ctx, next)
		if err != nil {
			return false
		}
		stream.Close()
		stream, opts, changed = fresh, next, time.Now()
		return true
	}
	skipping := false // until a picture that needs no earlier one
	for {
		select {
		case <-ctx.Done():
			return
		case f, more := <-stream.Frames():
			if !more {
				return
			}
			if skipping = skipping && !f.Key; skipping {
				continue
			}
			select {
			case send <- waiting{f, time.Now()}:
			default:
				skipping = true
			}
			if opts.Bitrate < full && time.Since(changed) > calmFilm && !again(opts.Bitrate*3/2) {
				return
			}
		case _, open := <-late:
			if !open {
				return
			}
			if time.Since(changed) < time.Second {
				continue // what was on its way before the change
			}
			for len(send) > 0 {
				<-send
			}
			skipping = true
			if !again(opts.Bitrate * 3 / 5) {
				return
			}
		}
	}
}

func writeFrame(w io.Writer, f device.Frame) error {
	head := make([]byte, 5, 5+len(f.Data))
	binary.BigEndian.PutUint32(head, uint32(len(f.Data)))
	if f.Key {
		head[4] = 1
	}
	_, err := w.Write(append(head, f.Data...))
	return err
}

const largestFrame = 32 << 20

func readFrame(r io.Reader) (f device.Frame, err error) {
	var head [5]byte
	if _, err = io.ReadFull(r, head[:]); err != nil {
		return f, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n > largestFrame {
		return f, errors.New("a picture that large can't be right")
	}
	f.Data, f.Key = make([]byte, n), head[4] == 1
	_, err = io.ReadFull(r, f.Data)
	f.At = time.Now()
	return f, err
}

/* ---------- On the main computer ---------- */

// farSession is a phone's screen on another computer, as the live pages use it.
type farSession struct {
	h    *helper
	name string
	id   string
	ws   *websocket.Conn
	gone chan struct{}

	mu      sync.Mutex
	last    int
	waiting map[int]chan liveSaid
	screen  device.Screen
	problem error // of something nobody waited for

	writeTimeout time.Duration
}

func (s *farSession) writeLimit() time.Duration {
	if s.writeTimeout > 0 {
		return s.writeTimeout
	}
	return defaultWSWriteLimit
}

func (h *helper) openScreen(ctx context.Context, p *Phone) (device.Session, error) {
	if err := h.speakOf(ctx, p); err != nil { // the other side goes by the name from now on
		return nil, err
	}
	ws, resp, err := websocket.Dial(ctx, "ws://far/lend/live?phone="+url.QueryEscape(p.Name), &websocket.DialOptions{HTTPClient: h.client()})
	if err != nil {
		return nil, h.said(ctx, resp, err)
	}
	ws.SetReadLimit(64 << 20)
	s := &farSession{h: h, name: p.Name, ws: ws, gone: make(chan struct{}), waiting: map[int]chan liveSaid{}}
	_, data, err := ws.Read(ctx)
	var first liveSaid
	if err == nil {
		err = json.Unmarshal(data, &first)
	}
	if err != nil || first.Screen == nil {
		ws.CloseNow()
		return nil, h.said(ctx, nil, err)
	}
	s.id, s.screen = first.ID, *first.Screen
	go s.listen()
	return s, nil
}

func (s *farSession) listen() {
	defer close(s.gone)
	for {
		_, data, err := s.ws.Read(context.Background())
		if err != nil {
			return
		}
		var m liveSaid
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		s.mu.Lock()
		if m.N == 0 {
			s.problem = m.err()
		} else if got := s.waiting[m.N]; got != nil {
			got <- m
		}
		s.mu.Unlock()
	}
}

// tell passes something on without waiting. A finger makes more moves than there
// is time for answers from far away. A problem shows with the next one.
func (s *farSession) tell(ctx context.Context, in liveAsk) error {
	s.mu.Lock()
	err := s.problem
	s.problem = nil
	s.mu.Unlock()
	if err != nil {
		return err
	}
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// A write that is given up would close the connection, so it gets its own bounded time.
	wctx, wcancel := context.WithTimeout(context.WithoutCancel(ctx), s.writeLimit())
	defer wcancel()
	if s.ws.Write(wctx, websocket.MessageText, data) != nil {
		return s.h.away()
	}
	return nil
}

func (s *farSession) ask(ctx context.Context, in liveAsk) (liveSaid, error) {
	got := make(chan liveSaid, 1)
	s.mu.Lock()
	s.last++
	in.N = s.last
	s.waiting[in.N] = got
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.waiting, in.N)
		s.mu.Unlock()
	}()
	if err := s.tell(ctx, in); err != nil {
		return liveSaid{}, err
	}
	select {
	case m := <-got:
		return m, m.err()
	case <-s.gone:
		return liveSaid{}, s.h.away()
	case <-ctx.Done():
		return liveSaid{}, ctx.Err()
	}
}

func (s *farSession) Info() device.Info     { return device.Info{ID: s.name, Name: s.name} }
func (s *farSession) Screen() device.Screen { return s.screen }

func (s *farSession) Touch(ctx context.Context, t device.Touch) error {
	return s.tell(ctx, liveAsk{Do: "touch", Touch: t})
}

func (s *farSession) Press(ctx context.Context, b device.Button) error {
	_, err := s.ask(ctx, liveAsk{Do: "press", Button: b})
	return err
}

func (s *farSession) Type(ctx context.Context, text string) error {
	_, err := s.ask(ctx, liveAsk{Do: "type", Text: text})
	return err
}

func (s *farSession) Key(ctx context.Context, k device.Key) error {
	return s.tell(ctx, liveAsk{Do: "key", Key: k})
}

func (s *farSession) Screenshot(ctx context.Context) ([]byte, error) {
	m, err := s.ask(ctx, liveAsk{Do: "picture"})
	return m.Picture, err
}

func (s *farSession) UI(ctx context.Context) ([]device.Element, error) {
	m, err := s.ask(ctx, liveAsk{Do: "ui"})
	return m.Things, err
}

func (s *farSession) Close() error {
	s.ws.Close(websocket.StatusNormalClosure, "")
	return nil
}

type farStream struct {
	frames chan device.Frame
	stop   context.CancelFunc
	mu     sync.Mutex
	err    error
}

func (s *farSession) OpenStream(ctx context.Context, o device.StreamOptions) (device.Stream, error) {
	q := url.Values{"id": {s.id}, "bitrate": {strconv.Itoa(o.Bitrate)}, "scale": {strconv.FormatFloat(o.Scale, 'g', -1, 64)}, "fps": {strconv.Itoa(o.FPS)}, "key": {strconv.FormatInt(o.KeyInterval.Milliseconds(), 10)}}
	flowing, stop := context.WithCancel(context.Background())
	opening := context.AfterFunc(ctx, stop) // from then on only Close ends it
	resp, err := s.h.ask(flowing, "GET", "/lend/film?"+q.Encode(), nil)
	if !opening() && err == nil {
		resp.Body.Close()
		err = ctx.Err()
	}
	if err != nil {
		stop()
		return nil, err
	}
	st := &farStream{frames: make(chan device.Frame, 8), stop: stop}
	go func() {
		defer resp.Body.Close()
		defer close(st.frames)
		in := bufio.NewReaderSize(resp.Body, 64<<10)
		for {
			f, err := readFrame(in)
			if err != nil {
				if flowing.Err() == nil {
					st.mu.Lock()
					st.err = s.h.away()
					st.mu.Unlock()
				}
				return
			}
			select {
			case st.frames <- f:
			case <-flowing.Done():
				return
			}
		}
	}()
	return st, nil
}

func (s *farStream) Frames() <-chan device.Frame { return s.frames }
func (s *farStream) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}
func (s *farStream) Close() error { s.stop(); return nil }
