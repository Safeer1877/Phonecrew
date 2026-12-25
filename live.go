package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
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
	copies  map[string][]*follower // leader phone, and who copies it
	readAt  map[string]time.Time   // when a phone's screen was last read
	scripts map[string]bool        // phones that are playing a script
}

// libraries is replaced in tests.
var libraries = func(run string) []device.Backend {
	return []device.Backend{&ios.Backend{Dir: run}, android.Backend{}}
}

func newLive(s *Server) *Live {
	l := &Live{s: s, copies: map[string][]*follower{}, readAt: map[string]time.Time{}, scripts: map[string]bool{}}
	run := filepath.Join(filepath.Dir(s.file), ".phonecrew", "run")
	var backends []device.Backend
	for _, b := range libraries(run) {
		backends = append(backends, fleetBackend{b, s})
	}
	l.hub = hub.New(backends...)
	l.page = server.New(l.hub, server.Options{})
	return l
}

// open gives a phone's session. Call the function it returns when done.
func (l *Live) open(ctx context.Context, phone string) (device.Session, func(), error) {
	sess, release, err := l.hub.Running(ctx, phone)
	if errors.Is(err, device.ErrNotFound) {
		l.s.refresh() // it may have been started a moment ago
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

// typeLogin types a phone's own username or password into the field that is
// selected, and the same on every phone that copies it, each with its own login.
func (l *Live) typeLogin(ctx context.Context, phone, field string) error {
	c := l.s.config()
	enter := func(ctx context.Context, sess device.Session) error {
		p := c.phone(sess.Info().ID)
		if p == nil {
			return errors.New("the setup has changed, open the phone again")
		}
		text := map[string]string{"username": p.Account.Username, "password": p.Account.Password}[field]
		if text == "" {
			return fmt.Errorf("%s has no %s in the setup", p.Name, field)
		}
		return original(sess).Type(ctx, text)
	}
	sess, release, err := l.open(ctx, phone)
	if err != nil {
		return err
	}
	defer release()
	l.pass(phone, enter)
	return enter(ctx, sess)
}

// forget closes the connections to phones that are being switched off.
func (l *Live) forget(phones []*Phone) {
	for _, p := range phones {
		l.follow(p.Name, nil)
		l.hub.Shutdown(l.s.base, p.Name) // see fleetBackend.Shutdown
	}
}

// readerStays is how long the library's screen reader stays connected after a
// read. Android allows only one reader, so scripts have to wait for it to go.
const readerStays = 11 * time.Second

// scripting marks phones as busy with a script, and waits until their screens
// are free for it.
func (l *Live) scripting(ctx context.Context, phones []*Phone) (done func(), err error) {
	l.mu.Lock()
	var wait time.Duration
	for _, p := range phones {
		l.scripts[p.Name] = true
		if p.Platform == "android" {
			wait = max(wait, readerStays-time.Since(l.readAt[p.Name]))
		}
	}
	l.mu.Unlock()
	done = func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		for _, p := range phones {
			delete(l.scripts, p.Name)
		}
	}
	select {
	case <-ctx.Done():
		done()
		return nil, ctx.Err()
	case <-time.After(wait):
		return done, nil
	}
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

// follower is a phone that repeats what is done on another one. It has its own
// line of work, so a slow phone never holds up the one in your hand.
type follower struct {
	name   string
	inputs chan func(context.Context, device.Session) error
	stop   context.CancelFunc
}

// follow makes phones repeat everything done by hand on the leader, until it
// is called again. No phones means no more copying.
func (l *Live) follow(leader string, phones []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range l.copies[leader] {
		f.stop()
	}
	delete(l.copies, leader)
	for _, name := range phones {
		if name == leader {
			continue
		}
		ctx, cancel := context.WithCancel(l.s.base)
		f := &follower{name: name, inputs: make(chan func(context.Context, device.Session) error, 256), stop: cancel}
		l.copies[leader] = append(l.copies[leader], f)
		go l.repeat(ctx, f)
	}
}

func (l *Live) repeat(ctx context.Context, f *follower) {
	sess, release, err := l.open(ctx, f.name)
	if err != nil {
		if ctx.Err() == nil {
			l.s.log.add(fmt.Sprintf("%s can't copy your touches: %v", f.name, err))
		}
		return
	}
	defer release()
	for {
		select {
		case <-ctx.Done():
			return
		case input := <-f.inputs:
			if err := input(ctx, sess); err != nil && ctx.Err() == nil {
				l.s.log.add(fmt.Sprintf("%s missed a touch: %v", f.name, err))
			}
		}
	}
}

// pass sends an input to every phone that copies the leader.
func (l *Live) pass(leader string, input func(context.Context, device.Session) error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range l.copies[leader] {
		select {
		case f.inputs <- input:
		default: // hopelessly behind, or never opened
		}
	}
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
	if p.Platform == "ios" {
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
		return &phoneSession{sess, b.info(p), b.s.live, done}, nil
	}
	return nil, device.ErrNotFound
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
	p.live.pass(p.info.ID, func(ctx context.Context, s device.Session) error { return original(s).Touch(ctx, t) })
	return p.Session.Touch(ctx, t)
}

func (p *phoneSession) Press(ctx context.Context, b device.Button) error {
	p.live.pass(p.info.ID, func(ctx context.Context, s device.Session) error { return original(s).Press(ctx, b) })
	return p.Session.Press(ctx, b)
}

func (p *phoneSession) Type(ctx context.Context, text string) error {
	p.live.pass(p.info.ID, func(ctx context.Context, s device.Session) error { return original(s).Type(ctx, text) })
	return p.Session.Type(ctx, text)
}

func (p *phoneSession) Key(ctx context.Context, k device.Key) error {
	press := func(ctx context.Context, s device.Session) error {
		if kb, ok := original(s).(device.Keyboard); ok {
			return kb.Key(ctx, k)
		}
		return device.ErrUnsupported
	}
	p.live.pass(p.info.ID, press)
	return press(ctx, p)
}
