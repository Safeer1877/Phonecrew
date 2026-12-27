package main

import (
	"bytes"
	"context"
	"hash/maphash"
	"image"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"sync"
	"time"

	"golang.org/x/image/draw"
)

// screens keeps a recent small picture of every phone that is on. It works only
// while a page asks for it, and looks less often at phones where nothing moves,
// because pictures cost processor time.
type screens struct {
	s      *Server
	mu     sync.Mutex
	shots  map[string]*shot
	wanted time.Time // until when a page wants pictures
	active bool
	poke   chan struct{} // something moved
}

type shot struct {
	picture []byte
	count   int    // goes up with every new picture, 0 without any
	seen    uint64 // hash of the screen it was made from
	gap     time.Duration
	next    time.Time
	filmed  bool // its pictures come by themselves, see Live.floor
}

// How often a phone's screen is looked at: often while it changes, and less and
// less while it doesn't.
const shortGap, longGap = 4 * time.Second, 16 * time.Second

func newScreens(s *Server) *screens {
	return &screens{s: s, shots: map[string]*shot{}, poke: make(chan struct{}, 1)}
}

// shot returns the entry of a phone. Call it with the lock held.
func (sc *screens) shot(phone string) *shot {
	if sc.shots[phone] == nil {
		sc.shots[phone] = &shot{gap: shortGap}
	}
	return sc.shots[phone]
}

func (sc *screens) counts() map[string]int {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	out := map[string]int{}
	for phone, sh := range sc.shots {
		out[phone] = sh.count
	}
	return out
}

// moved tells that something is going on at a phone, so its picture is worth
// looking at soon.
func (sc *screens) moved(phone string) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sh := sc.shot(phone)
	sh.gap = shortGap
	if soon := time.Now().Add(shortGap / 10); sh.next.After(soon) {
		sh.next = soon
	}
	select {
	case sc.poke <- struct{}{}:
	default:
	}
}

// filmed takes in a picture that came by itself. Without one, the phone is
// looked at again like the others.
func (sc *screens) filmed(phone string, picture []byte) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	sh := sc.shot(phone)
	if sh.filmed = picture != nil; !sh.filmed {
		sh.next = time.Now()
		return
	}
	sh.picture = picture
	sh.count = max(1, sh.count)
}

// setLive is called again and again by an open page. Pictures stop shortly
// after the last call, so a closed page costs nothing.
func (sc *screens) setLive(on bool) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if !on {
		sc.wanted = time.Time{}
		return
	}
	sc.wanted = time.Now().Add(liveStays)
	if !sc.active {
		sc.active = true
		go sc.loop()
	}
}

const liveStays = 45 * time.Second

func (sc *screens) loop() {
	for {
		began := time.Now()
		sc.round()
		// Never spend more than about a quarter of the time on pictures.
		if pause(sc.s.base, max(shortGap/10, 3*time.Since(began))) != nil {
			return
		}
		select { // a phone that is being used is not kept waiting
		case <-sc.poke:
		case <-time.After(time.Second):
		}
		sc.mu.Lock()
		if time.Now().After(sc.wanted) {
			sc.active = false
			sc.mu.Unlock()
			return
		}
		sc.mu.Unlock()
	}
}

// round looks at every phone whose turn it is.
func (sc *screens) round() {
	f, phones := sc.s.phonesIn(On)
	room := slots(2)
	var wg sync.WaitGroup
	for _, p := range phones {
		sc.mu.Lock()
		due := !sc.shot(p.Name).filmed && !sc.shot(p.Name).next.After(time.Now())
		sc.mu.Unlock()
		if !due {
			continue
		}
		room <- struct{}{}
		wg.Go(func() {
			defer func() { <-room }()
			sc.look(f, p)
		})
	}
	wg.Wait()
}

var hashSeed = maphash.MakeSeed()

// look takes a new picture of a phone if its screen has changed. A missed
// picture is not worth a message.
func (sc *screens) look(f *Fleet, p *Phone) {
	ctx, cancel := context.WithTimeout(sc.s.base, 20*time.Second)
	defer cancel()
	data, err := f.device(p).Capture(ctx, p)
	seen := maphash.Bytes(hashSeed, data)
	sc.mu.Lock()
	sh := sc.shot(p.Name)
	if sh.filmed { // meanwhile, and those pictures are newer
		sc.mu.Unlock()
		return
	}
	if err != nil || sh.count > 0 && sh.seen == seen {
		sh.gap = min(sh.gap*2, longGap)
		sh.next = time.Now().Add(sh.gap)
		sc.mu.Unlock()
		return
	}
	sc.mu.Unlock()

	picture, err := thumbnail(data)
	if err != nil {
		return
	}
	sc.mu.Lock()
	sh.picture, sh.seen, sh.gap, sh.next = picture, seen, shortGap, time.Now().Add(shortGap)
	sh.count++
	sc.mu.Unlock()
	sc.s.news.happened()
}

func (sc *screens) serve(w http.ResponseWriter, r *http.Request) {
	sc.mu.Lock()
	var picture []byte
	if sh := sc.shots[r.PathValue("phone")]; sh != nil {
		picture = sh.picture
	}
	sc.mu.Unlock()
	if picture == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(picture)
}

// thumbWidth is wide enough to read a phone's screen in the grid and by an AI.
const thumbWidth = 400

// thumbnail makes a small picture of a screen, about 30 kB instead of 4 MB.
func thumbnail(screen []byte) ([]byte, error) {
	full, err := decodeScreen(screen)
	if err != nil {
		return nil, err
	}
	b := full.Bounds()
	width := min(thumbWidth, b.Dx())
	small := image.NewRGBA(image.Rect(0, 0, width, b.Dy()*width/b.Dx()))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), full, b, draw.Src, nil)
	var out bytes.Buffer
	err = jpeg.Encode(&out, small, &jpeg.Options{Quality: 75})
	return out.Bytes(), err
}
