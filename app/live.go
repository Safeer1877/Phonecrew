package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mingo023/zoes-device/android"
	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/hub"
	"github.com/mingo023/zoes-device/ios"
	"github.com/mingo023/zoes-device/server"
)

// Live shows phones in the browser as moving pictures and passes on touches
// and typing. The hard part, fast video from both kinds of phone, is done by
// the zoes-device library. Video costs processor time, so it runs only for a
// phone somebody has open.
type Live struct {
	s    *Server
	hub  *hub.Hub
	page http.Handler

	mu      sync.Mutex
	crews   map[string]*crew           // by their leader
	stories map[string][]*step         // what was done on a phone since the app or a link was opened, for phones that have to catch up
	readAt  map[string]time.Time       // when a phone's screen was last read
	scripts map[string]bool            // phones that are playing a script
	ways    map[string]<-chan struct{} // of the phones that are connected, see watchWay
	answers map[string]string          // to questions that phones asked, see dialogs.go
	looks   chan struct{}
	work    sync.WaitGroup // what crews do in the background
	capture func(ctx context.Context, phone string) (image.Image, error)

	renewing sync.Mutex // one connection that broke is dropped at a time
}

// libraries is replaced in tests.
var libraries = func(run string) []device.Backend {
	return []device.Backend{&ios.Backend{Dir: run}, android.Backend{}}
}

func newLive(s *Server) *Live {
	l := &Live{s: s, crews: map[string]*crew{}, stories: map[string][]*step{}, looks: slots(quick), readAt: map[string]time.Time{}, answers: map[string]string{}, scripts: map[string]bool{}, ways: map[string]<-chan struct{}{}}
	l.capture = s.capture
	run := filepath.Join(filepath.Dir(s.file), ".phonecrew", "run")
	var backends []device.Backend
	for _, b := range append(libraries(run), webBackend{}) {
		backends = append(backends, fleetBackend{b, s})
	}
	l.hub = hub.New(backends...)
	l.page = server.New(l.hub, server.Options{})
	return l
}

// capture takes a picture of a phone's screen.
func (s *Server) capture(ctx context.Context, phone string) (image.Image, error) {
	f, on := s.phonesIn(On)
	i := slices.IndexFunc(on, func(p *Phone) bool { return p.Name == phone })
	if i < 0 {
		return nil, errNotRunning
	}
	data, err := f.device(on[i]).Capture(ctx, on[i])
	if err != nil {
		return nil, err
	}
	return decodeScreen(data)
}

// close ends everything. The library must not lose its phones while they are
// still in use.
func (l *Live) close() {
	l.mu.Lock()
	leaders := slices.Collect(maps.Keys(l.crews))
	l.mu.Unlock()
	for _, name := range leaders {
		l.follow(name, nil)
	}
	l.work.Wait()
	l.hub.Close()
}

// open gives a phone's session. Call the function it returns when done.
func (l *Live) open(ctx context.Context, phone string) (device.Session, func(), error) {
	sess, release, err := l.running(ctx, phone)
	if err != nil || !over(sess) {
		return sess, release, err
	}
	// The library would keep a broken session for as long as somebody asks for it.
	release()
	if err := l.drop(ctx, phone); err != nil {
		return nil, nil, err
	}
	return l.running(ctx, phone)
}

// drop makes the library forget a phone's session if it is broken. Of those who
// notice at the same time only the first does it, so the new one stays.
func (l *Live) drop(ctx context.Context, phone string) error {
	l.renewing.Lock()
	defer l.renewing.Unlock()
	sess, release, err := l.running(ctx, phone)
	if err != nil {
		return err
	}
	broken := over(sess)
	release()
	if !broken {
		return nil
	}
	return l.hub.Shutdown(ctx, phone) // see fleetBackend.Shutdown
}

// over tells whether the connection to a phone is gone.
func over(sess device.Session) bool {
	select {
	case <-wayTo(sess):
		return true
	default:
		return false
	}
}

func (l *Live) running(ctx context.Context, phone string) (device.Session, func(), error) {
	sess, release, err := l.hub.Running(ctx, phone)
	if errors.Is(err, device.ErrNotFound) {
		l.s.refresh() // it may have been started a moment ago
		sess, release, err = l.hub.Running(ctx, phone)
	}
	for wait := 10 * time.Millisecond; errors.Is(err, device.ErrBusy) && wait < 2*time.Second; wait *= 2 {
		if err := pause(ctx, wait); err != nil { // its last connection is being closed
			return nil, nil, err
		}
		sess, release, err = l.hub.Running(ctx, phone)
	}
	if errors.Is(err, device.ErrNotFound) {
		return nil, nil, fmt.Errorf("%s is not running", phone)
	}
	return sess, release, err
}

// serve answers the pages that show a phone live. Only what those pages need
// is reachable.
func (l *Live) serve(w http.ResponseWriter, r *http.Request) {
	l.page.ServeHTTP(w, r)
}

func isSecureElement(e device.Element) bool {
	return e.Secure || strings.Contains(strings.ToLower(e.Type), "secure")
}

// verifyPasswordField refuses to type a password unless a password field is
// focused (web) or visible and enabled (native).
func verifyPasswordField(ctx context.Context, sess device.Session, platform string) error {
	s := original(sess)
	if ws, ok := s.(*webSession); ok {
		return ws.passwordFieldFocused(ctx)
	}
	elements, err := s.UI(ctx)
	if err != nil {
		return fmt.Errorf("could not verify password field: %w", err)
	}
	isIOS := platform == "ios" || (platform == "" && sess.Info().Platform == device.IOS)
	for _, e := range elements {
		if !e.Enabled {
			continue
		}
		if isSecureElement(e) {
			return nil
		}
		if isIOS && isField(e) && !searchWords.in(e.Label) && passwordWords.in(e.Label+" "+e.ID) {
			return nil
		}
	}
	return errors.New("refused to type password: no password field is on screen")
}

// typeLogin types a phone's own username or password into the field that is
// selected, and the same on every phone that copies it, each with its own login.
func (l *Live) typeLogin(ctx context.Context, phone, field string) error {
	sess, release, err := l.open(ctx, phone)
	if err != nil {
		return err
	}
	defer release()
	enter := func(ctx context.Context, name string, sess device.Session) error {
		c := l.s.config()
		if c == nil {
			return errors.New("the setup has changed, open the phone again")
		}
		p := c.phone(name)
		if p == nil {
			return errors.New("the setup has changed, open the phone again")
		}
		text := map[string]string{"username": p.Account.Username, "password": p.Account.Password}[field]
		if text == "" {
			return fmt.Errorf("%s has no %s in the setup", p.Name, field)
		}
		if field == "password" {
			if err := verifyPasswordField(ctx, sess, p.Platform); err != nil {
				return err
			}
		}
		return sess.Type(ctx, text)
	}
	if c := l.used(phone); c != nil {
		c.typed("its "+field, "", Step{Do: field}, func(ctx context.Context, f *follower, _ *step) error { return enter(ctx, f.name, f.sess) })
	}
	return enter(ctx, phone, original(sess))
}

// forget closes the connections to phones that are being switched off, or that
// closed by themselves. Nobody copies them any more.
func (l *Live) forget(phones []*Phone) {
	for _, p := range phones {
		l.follow(p.Name, nil)
		l.used(p.Name)
		l.letGo(p)
	}
}

// letGo closes the connection to a phone. If it copies another one, it goes on
// once it is back.
func (l *Live) letGo(p *Phone) {
	l.mu.Lock()
	crews := slices.Collect(maps.Values(l.crews))
	l.mu.Unlock()
	for _, c := range crews {
		c.mu.Lock()
		for _, f := range c.followers {
			if f.name == p.Name {
				f.reconnect()
			}
		}
		c.mu.Unlock()
	}
	l.hub.Shutdown(l.s.base, p.Name) // see fleetBackend.Shutdown
}

// readerStays is how long the library's screen reader stays connected after a
// read. Android allows only one reader, so scripts have to wait for it to go.
const readerStays = 11 * time.Second

// scripting marks phones as busy with a script.
func (l *Live) scripting(phones []*Phone) (done func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, p := range phones {
		l.scripts[p.Name] = true
		delete(l.stories, p.Name)
		if c := l.crews[p.Name]; c != nil {
			c.mu.Lock()
			c.story = nil // the script takes the phone somewhere else
			c.mu.Unlock()
		}
	}
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, p := range phones {
			delete(l.scripts, p.Name)
		}
	}
}

// free waits until Android's screen reader may be somebody else's.
func (l *Live) free(ctx context.Context, p *Phone) error {
	if p.Platform != "android" {
		return nil
	}
	l.mu.Lock()
	wait := readerStays - time.Since(l.readAt[p.Name])
	l.mu.Unlock()
	return pause(ctx, wait)
}

func (l *Live) lend(ctx context.Context, phone string) (device.Session, func(), error) {
	sess, release, err := l.open(ctx, phone)
	if err != nil {
		return nil, nil, err
	}
	return original(sess), func() {
		l.mu.Lock()
		l.readAt[phone] = time.Now()
		l.mu.Unlock()
		release()
	}, nil
}

// read lists what is on a phone's screen, from top to bottom.
func (l *Live) read(ctx context.Context, phone string) ([]device.Element, error) {
	sess, release, err := l.open(ctx, phone)
	if err != nil {
		return nil, err
	}
	defer release()
	l.mu.Lock()
	busy := l.scripts[phone]
	if !busy {
		l.readAt[phone] = time.Now()
	}
	l.mu.Unlock()
	if busy {
		return nil, fmt.Errorf("%s is playing a script, try again when it is done", phone)
	}
	defer func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.readAt[phone] = time.Now()
	}()
	return sess.UI(ctx)
}

// fleetBackend shows the library only the phones of this fleet that are on,
// under their own names. Other simulators on this computer stay out of reach.
type fleetBackend struct {
	device.Backend
	s *Server
}

// Available always says yes. When a tool is missing, Open explains it for the
// phone that needs it.
func (fleetBackend) Available(context.Context) error { return nil }

func (b fleetBackend) phones() (*Fleet, []*Phone) {
	f, on := b.s.phonesIn(On, Asleep)
	return f, slices.DeleteFunc(on, func(p *Phone) bool { return p.Platform != string(b.Platform()) })
}

func (b fleetBackend) info(p *Phone) device.Info {
	kind := device.Emulator
	if p.Platform != "android" {
		kind = device.Simulator
	}
	return device.Info{ID: p.Name, Name: p.Name, Platform: b.Platform(), Kind: kind, OS: p.Role, Booted: true}
}

func (b fleetBackend) List(context.Context) ([]device.Info, error) {
	var list []device.Info
	_, phones := b.phones()
	for _, p := range phones {
		list = append(list, b.info(p))
	}
	return list, nil
}

func (b fleetBackend) Open(ctx context.Context, name string) (device.Session, error) {
	f, phones := b.phones()
	for _, p := range phones {
		if p.Name != name {
			continue
		}
		if far, ok := f.device(p).(*farDevice); ok {
			sess, err := far.openScreen(ctx, p)
			if err != nil {
				return nil, err
			}
			b.s.live.watchWay(p, sess, true)
			return &phoneSession{sess, b.info(p), b.s.live, func() {}}, nil
		}
		if err := b.Backend.Available(ctx); err != nil {
			return nil, fmt.Errorf("a tool for live screens is missing, install Phonecrew again (%w)", err)
		}
		done, err := f.device(p).Use(ctx, p) // until the session closes
		if err != nil {
			return nil, err
		}
		id, err := f.device(p).ID(ctx, p)
		if err != nil {
			done()
			return nil, err
		}
		sess, err := b.Backend.Open(ctx, id)
		if err != nil {
			done()
			return nil, err
		}
		b.s.lookSoon() // it may just have woken up
		b.s.live.watchWay(p, sess, f.home(p) != here)
		return &phoneSession{sess, b.info(p), b.s.live, done}, nil
	}
	return nil, device.ErrNotFound
}

// watchWay lets go of a phone as soon as its browser is gone, or the connection to
// its computer, so that the next one is not taken for it.
func (l *Live) watchWay(p *Phone, sess device.Session, far bool) {
	broken := wayTo(sess)
	if broken == nil {
		return
	}
	l.mu.Lock()
	l.ways[p.Name] = broken
	l.mu.Unlock()
	go func() {
		select {
		case <-l.s.base.Done():
			return
		case <-broken:
		}
		l.mu.Lock()
		mine := l.ways[p.Name] == broken
		if mine {
			delete(l.ways, p.Name)
		}
		l.mu.Unlock()
		switch {
		case !mine:
		case far: // it runs on, and those that copy it go on when it is found again
			l.letGo(p)
		default:
			l.forget([]*Phone{p})
			l.s.refresh()
		}
	}()
}

// wayTo gives what closes when the connection to a phone is gone. It is nil for
// phones of this computer that are reached by their tools.
func wayTo(sess device.Session) <-chan struct{} {
	switch s := original(sess).(type) {
	case *webSession:
		return s.ended
	case *farSession:
		return s.gone
	}
	return nil
}

// Shutdown is how the library lets go of a phone. The phone itself is switched
// off by its Device.
func (fleetBackend) Shutdown(context.Context, string) error { return nil }

func (fleetBackend) Erase(context.Context, string) (string, error) {
	return "", device.ErrUnsupported
}

// phoneSession is one phone being used by hand. What is done on it is passed on
// to the phones that copy it.
type phoneSession struct {
	device.Session
	info device.Info
	live *Live
	done func() // lets the phone sleep again
}

func (p *phoneSession) Close() error {
	defer p.done()
	return p.Session.Close()
}

func (p *phoneSession) Info() device.Info { return p.info }

// original is the session without the passing on, so copies aren't copied.
func original(s device.Session) device.Session {
	if p, ok := s.(*phoneSession); ok {
		return p.Session
	}
	return s
}

func (p *phoneSession) Touch(ctx context.Context, t device.Touch) error {
	p.live.s.screens.moved(p.info.ID)
	if c := p.live.used(p.info.ID); c != nil {
		c.touch(t)
	} else if t.Phase == device.Up {
		p.live.answered(p.info.ID, t.X, t.Y)
	}
	return p.Session.Touch(ctx, t)
}

// Wheel turns a mouse wheel over a browser phone.
func (p *phoneSession) Wheel(ctx context.Context, at device.Touch, dx, dy float64) error {
	w, ok := p.Session.(*webSession)
	if !ok {
		return device.ErrUnsupported
	}
	p.live.s.screens.moved(p.info.ID)
	if c := p.live.used(p.info.ID); c != nil {
		c.turned(dy)
	}
	return w.wheel(ctx, at, dx, dy)
}

func (p *phoneSession) Press(ctx context.Context, b device.Button) error {
	if c := p.live.used(p.info.ID); c != nil {
		is := Step{}
		if b == device.Back {
			is.Do = "back"
		}
		c.typed("the "+string(b)+" button", "", is, func(ctx context.Context, f *follower, _ *step) error {
			if err := f.flush(ctx); err != nil {
				return err
			}
			return f.sess.Press(ctx, b)
		})
	}
	return p.Session.Press(ctx, b)
}

func (p *phoneSession) Type(ctx context.Context, text string) error {
	if c := p.live.used(p.info.ID); c != nil {
		c.typed("typing", text, Step{Do: "type"}, write)
	}
	return p.Session.Type(ctx, text)
}

func (p *phoneSession) Key(ctx context.Context, k device.Key) error {
	if c := p.live.used(p.info.ID); c != nil {
		c.key(k)
	}
	if kb, ok := p.Session.(device.Keyboard); ok {
		return kb.Key(ctx, k)
	}
	return device.ErrUnsupported
}
