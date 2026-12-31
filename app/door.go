package main

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// The door lets other computers control the phones of this one. It is closed
// until the person opens it, and then lets in only computers the person allowed.
// What comes through reaches the phones and their setup, but not the door itself.
type door struct {
	s       *Server
	me      identity
	path    string // of the file that remembers all this
	mayUse  http.Handler
	changed func()

	mu     sync.Mutex
	saved  doorFile
	stop   func() // closes it, nil while it is closed
	port   int
	why    string // it could not be opened
	invite *invite
	knocks []*knock
	lines  map[*line]string // open connections, and whose they are
	seen   map[string]time.Time
	using  string // the computer that controls the phones
	usedAt time.Time
}

// doorFile is what is remembered.
type doorFile struct {
	On      bool       `json:"on"`
	Guests  []Guest    `json:"guests"`
	Address netip.Addr `json:"address,omitzero"` // see alsoAt
}

// What a computer comes for. A computer can have more than one of these.
const (
	forControl = ""     // it controls the phones of this computer
	forLending = "lend" // it runs phones for this computer
	forUsing   = "use"  // it has phones of its own run by this computer
)

var purposes = []string{forControl, forLending, forUsing}

// Guest is a computer that may come in.
type Guest struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	System string    `json:"system"`
	For    []string  `json:"for"`
	Since  time.Time `json:"since"`
	Seen   time.Time `json:"seen"`
}

// invite is a code that waits for its computer. It works once.
type invite struct {
	secret [5]byte
	until  time.Time
	wrong  int
}

// knock is a computer that knew the code and waits for the person's yes.
type knock struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	System  string    `json:"system"`
	Address string    `json:"address"`
	For     string    `json:"for"`
	at      time.Time // when it last asked
}

const (
	inviteLasts  = 10 * time.Minute
	wrongCodes   = 5                // then a new code is needed
	knockLasts   = 30 * time.Second // after the other computer stopped asking
	awayAfter    = 10 * time.Second
	useEndsAfter = time.Minute // without anybody looking at the page
)

func newDoor(s *Server, me identity, dir string) (*door, error) {
	d := &door{s: s, me: me, path: filepath.Join(dir, "computers.json"), changed: s.news.happened, lines: map[*line]string{}, seen: map[string]time.Time{}}
	err := readJSON(d.path, &d.saved)
	for i, g := range d.saved.Guests {
		if len(g.For) == 0 { // from version 1.3 or 1.4
			d.saved.Guests[i].For = []string{forControl}
		}
	}
	return d, err
}

// readJSON reads a file that Phonecrew wrote. One that isn't there is empty.
func readJSON(path string, into any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil {
		err = json.Unmarshal(data, into)
	}
	if err != nil {
		return fmt.Errorf("%s can't be read: %w", path, err)
	}
	return nil
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(path, data, 0o600)
}

// begin opens the door again if it was open last time.
func (d *door) begin() {
	d.mu.Lock()
	on := d.saved.On
	d.mu.Unlock()
	if on {
		d.open()
	}
}

// set opens or closes the door, now and after the next start.
func (d *door) set(on bool) error {
	d.mu.Lock()
	d.saved.On = on
	err := writeJSON(d.path, d.saved)
	d.mu.Unlock()
	if err != nil {
		return err
	}
	if on {
		return d.open()
	}
	d.close()
	return nil
}

func (d *door) open() error {
	defer d.changed()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stop != nil {
		return nil
	}
	var ln net.Listener
	var err error
	for d.port = doorPort; d.port < doorPort+doorPorts; d.port++ {
		if ln, err = net.Listen("tcp4", fmt.Sprintf(":%d", d.port)); err == nil {
			break
		}
	}
	if err != nil {
		d.why = "Other computers can't be let in: " + err.Error()
		return errors.New(d.why)
	}
	d.why = ""
	ctx, cancel := context.WithCancel(d.s.base)
	srv := &http.Server{Handler: d.handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10,
		ErrorLog:    log.New(io.Discard, "", 0), // strangers' broken handshakes are no news
		BaseContext: func(net.Listener) context.Context { return ctx },
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, lineKey{}, c.(*tls.Conn).NetConn())
		}}
	d.stop = func() {
		cancel()
		srv.Close()
	}
	go srv.Serve(tls.NewListener(doorListener{ln, d}, d.me.tls(func(string) error { return nil }))) // the handler asks who it is
	go d.watch(ctx)
	return nil
}

// close turns everyone away.
func (d *door) close() {
	d.mu.Lock()
	stop := d.stop
	d.stop, d.invite, d.knocks, d.using, d.why = nil, nil, nil, "", ""
	d.mu.Unlock()
	if stop != nil {
		stop()
	}
	d.mu.Lock()
	d.hangUp(func(string) bool { return true }) // live pictures, which the server no longer knows about
	d.mu.Unlock()
	d.changed()
}

// A line is one connection from another computer. The door keeps track of them,
// so that removing a computer cuts it off at once, live pictures included.
type line struct {
	net.Conn
	d    *door
	once sync.Once
}

type lineKey struct{}

type doorListener struct {
	net.Listener
	d *door
}

func (l doorListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	in := &line{Conn: c, d: l.d}
	l.d.mu.Lock()
	l.d.lines[in] = ""
	l.d.mu.Unlock()
	return in, nil
}

func (l *line) Close() error {
	l.once.Do(func() {
		l.d.mu.Lock()
		delete(l.d.lines, l)
		l.d.mu.Unlock()
	})
	return l.Conn.Close()
}

// hangUp cuts off connections by whose they are. Call it with the lock held.
func (d *door) hangUp(whose func(id string) bool) {
	for l, id := range d.lines {
		if whose(id) {
			delete(d.lines, l)
			l.Conn.Close()
		}
	}
}

/* ---------- What the person does ---------- */

// newCode makes a code for one computer. An older one is void.
func (d *door) newCode() error {
	d.mu.Lock()
	defer d.changed()
	defer d.mu.Unlock()
	if d.stop == nil {
		return errors.New("let other computers in first")
	}
	d.invite = &invite{until: time.Now().Add(inviteLasts)}
	_, err := rand.Read(d.invite.secret[:])
	return err
}

func (d *door) dropCode() {
	d.mu.Lock()
	d.invite = nil
	d.mu.Unlock()
	d.changed()
}

// answer lets a computer that knocks in, or not.
func (d *door) answer(id string, yes bool) error {
	defer d.changed()
	d.mu.Lock()
	defer d.mu.Unlock()
	i := slices.IndexFunc(d.knocks, func(k *knock) bool { return k.ID == id })
	if i < 0 {
		return errors.New("that computer is no longer waiting: make a new code and try again")
	}
	k := d.knocks[i]
	d.knocks = slices.Delete(d.knocks, i, i+1)
	if !yes {
		return nil
	}
	if k.For == forUsing {
		if other := d.s.lent.host(); other != "" && other != id {
			return errors.New("this computer already runs phones for another one: end that first")
		}
	}
	reasons := []string{k.For}
	d.saved.Guests = slices.DeleteFunc(d.saved.Guests, func(g Guest) bool {
		if g.ID == id {
			reasons = append(reasons, slices.DeleteFunc(g.For, func(f string) bool { return f == k.For })...)
		}
		return g.ID == id
	})
	d.saved.Guests = append(d.saved.Guests, Guest{ID: id, Name: k.Name, System: k.System, For: reasons, Since: time.Now(), Seen: time.Now()})
	d.s.log.add(map[string]string{forControl: k.Name + " may now control these phones", forLending: k.Name + " runs phones for this computer now",
		forUsing: "This computer now runs phones for " + k.Name}[k.For])
	defer d.s.soon(d.s.joined)
	return writeJSON(d.path, d.saved)
}

// remove takes a computer's access away at once.
func (d *door) remove(id string) error {
	defer d.changed()
	d.mu.Lock()
	defer d.mu.Unlock()
	i := slices.IndexFunc(d.saved.Guests, func(g Guest) bool { return g.ID == id })
	if i < 0 {
		return nil
	}
	d.s.log.add(d.saved.Guests[i].Name + " was removed and can't come in any more")
	defer d.s.soon(d.s.joined)
	d.saved.Guests = slices.Delete(d.saved.Guests, i, i+1)
	delete(d.seen, id)
	if d.using == id {
		d.using = ""
	}
	d.hangUp(func(whose string) bool { return whose == id })
	return writeJSON(d.path, d.saved)
}

/* ---------- What the page shows ---------- */

type doorState struct {
	On     bool         `json:"on"`
	Why    string       `json:"why"` // it could not be opened
	Codes  []doorCode   `json:"codes"`
	Until  time.Time    `json:"until"`
	Knocks []knock      `json:"knocks"`
	Guests []guestState `json:"guests"`
}

// doorCode is the code for one way to this computer. A person with a VPN has two.
type doorCode struct {
	Way     string `json:"way"`
	Address string `json:"address"`
	Code    string `json:"code"`
}

type guestState struct {
	Guest
	Here  bool `json:"here"`
	Using bool `json:"using"`
}

func (d *door) state() *doorState {
	roads := []road{}
	d.mu.Lock()
	defer d.mu.Unlock()
	out := &doorState{On: d.saved.On, Why: d.why, Codes: []doorCode{}, Knocks: []knock{}, Guests: []guestState{}}
	if d.invite != nil {
		roads = d.roads()
		out.Until = d.invite.until
		for _, w := range roads {
			c := joinCode{netip.AddrPortFrom(w.addr, uint16(d.port)), d.invite.secret}
			out.Codes = append(out.Codes, doorCode{w.name, w.addr.String(), c.String()})
		}
		if len(roads) == 0 {
			out.Why = "This computer is not in a network that another one could reach it by. Connect it to your Wi-Fi first."
		}
	}
	for _, k := range d.knocks {
		out.Knocks = append(out.Knocks, *k)
	}
	for _, g := range d.saved.Guests {
		if at, ok := d.seen[g.ID]; ok {
			g.Seen = at
		}
		out.Guests = append(out.Guests, guestState{g, d.here(g.ID), d.usedBy() == g.ID})
	}
	return out
}

func (d *door) here(id string) bool { return time.Since(d.seen[id]) < awayAfter }

// usedBy is the computer that controls the phones now, or "".
func (d *door) usedBy() string {
	if d.using != "" && d.here(d.using) && time.Since(d.usedAt) < useEndsAfter {
		return d.using
	}
	return ""
}

// watch tells the page when a computer comes, goes or stops waiting, and keeps
// this one awake while somebody could want its phones.
func (d *door) watch(ctx context.Context) {
	var before string
	var sleep func() // while this computer is kept awake
	defer func() {
		if sleep != nil {
			sleep()
		}
	}()
	for pause(ctx, 2*time.Second) == nil {
		d.mu.Lock()
		if d.invite != nil && time.Now().After(d.invite.until) {
			d.invite = nil
		}
		d.knocks = slices.DeleteFunc(d.knocks, func(k *knock) bool { return time.Since(k.at) > knockLasts })
		now, anyone := fmt.Sprint(d.invite == nil, len(d.knocks), d.usedBy()), false
		for _, id := range slices.Sorted(maps.Keys(d.seen)) {
			anyone = anyone || d.here(id)
			now += fmt.Sprint(" ", id, d.here(id))
		}
		news := now != before
		if news {
			for i, g := range d.saved.Guests {
				if at := d.seen[g.ID]; at.After(g.Seen) {
					d.saved.Guests[i].Seen = at
				}
			}
			writeJSON(d.path, d.saved) // only when they were last here: losing that is no harm
		}
		d.mu.Unlock()
		if news {
			before = now
			d.changed()
		}
		if anyone && sleep == nil {
			sleep = stayAwake(ctx)
		} else if !anyone && sleep != nil {
			sleep()
			sleep = nil
		}
	}
}

func stayAwake(ctx context.Context) (sleep func()) {
	ctx, sleep = context.WithCancel(ctx)
	keepAwake(ctx)
	return sleep
}

/* ---------- What comes from other computers ---------- */

type guestKey struct{}

// fromAfar tells whether a request came from another computer.
func fromAfar(ctx context.Context) bool { return ctx.Value(guestKey{}) != nil }

// linkVersion goes up when two Phonecrews could no longer understand each other.
const linkVersion = 1

type joinAsk struct {
	Link   int    `json:"link"`
	For    string `json:"for,omitempty"`
	Name   string `json:"name"`
	System string `json:"system"`
	Proof  string `json:"proof"`
}

// welcomeBack is what a computer that was let in hears every few seconds.
type welcomeBack struct {
	Link      int      `json:"link"`
	Name      string   `json:"name"`
	System    string   `json:"system"`
	Version   string   `json:"version"`
	Addresses []string `json:"addresses"` // where else to find this computer
	Busy      string   `json:"busy"`      // the other computer that controls the phones now
}

func (d *door) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /link/join", d.join)
	mux.HandleFunc("GET /link/hello", func(w http.ResponseWriter, r *http.Request) {
		id := d.guest(r)
		if id == "" {
			http.Error(w, "this computer may not come in", d.waiting(r))
			return
		}
		d.mu.Lock()
		_, before := d.seen[id]
		d.seen[id] = time.Now()
		busy := d.usedBy()
		out := welcomeBack{Link: linkVersion, Name: computerName(), System: systemName, Version: version, Addresses: d.addresses()}
		if busy != "" && busy != id {
			out.Busy = d.nameOf(busy)
		}
		d.mu.Unlock()
		if !before {
			d.changed()
		}
		reply(w, out, nil)
	})
	guests := func(do func(w http.ResponseWriter, r *http.Request, id string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if id := d.guest(r); id != "" {
				do(w, r, id)
				return
			}
			http.Error(w, "this computer may not come in", http.StatusForbidden)
		}
	}
	mux.HandleFunc("POST /link/leave", guests(func(w http.ResponseWriter, _ *http.Request, id string) {
		reply(w, nil, nil)
		http.NewResponseController(w).Flush()
		d.remove(id) // which hangs up, so after the answer
	}))
	mux.HandleFunc("POST /link/take", guests(func(w http.ResponseWriter, _ *http.Request, id string) {
		if !d.isFor(id, forControl) {
			http.Error(w, "it was not allowed to do that", http.StatusForbidden)
			return
		}
		d.take(id)
		reply(w, nil, nil)
	}))
	mux.HandleFunc("POST /link/spare", guests(func(w http.ResponseWriter, r *http.Request, id string) {
		if !d.isFor(id, forLending) {
			http.Error(w, "it was not allowed to do that", http.StatusForbidden)
			return
		}
		if conn, err := handOver(w); err == nil {
			d.s.others.spare(id, conn)
		}
	}))
	mux.HandleFunc("/lend/", guests(func(w http.ResponseWriter, r *http.Request, id string) {
		if !d.isFor(id, forUsing) {
			http.Error(w, "it was not allowed to do that", http.StatusForbidden)
			return
		}
		d.s.lent.ServeHTTP(w, r)
	}))
	mux.HandleFunc("/", guests(func(w http.ResponseWriter, r *http.Request, id string) {
		if !d.isFor(id, forControl) {
			http.Error(w, "it was not allowed to do that", http.StatusForbidden)
			return
		}
		if other := d.use(id); other != "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{"error": other + " controls these phones now"})
			return
		}
		d.mayUse.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), guestKey{}, id)))
	}))
	return mux
}

// caller is the fingerprint of who is asking. TLS has proven it.
func caller(r *http.Request) string { return fingerprint(r.TLS.PeerCertificates[0]) }

// guest is the caller, if it may come in, or "".
func (d *door) guest(r *http.Request) string {
	id := caller(r)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.nameOf(id) == "" {
		return ""
	}
	l := r.Context().Value(lineKey{}).(*line)
	if _, open := d.lines[l]; !open { // it was removed this very moment
		return ""
	}
	d.lines[l] = id
	return id
}

// isFor tells whether a computer was let in for this.
func (d *door) isFor(id, reason string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.ContainsFunc(d.saved.Guests, func(g Guest) bool { return g.ID == id && slices.Contains(g.For, reason) })
}

// guestsFor lists the computers that were let in for this.
func (d *door) guestsFor(reason string) (out []Guest) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, g := range d.saved.Guests {
		if slices.Contains(g.For, reason) {
			out = append(out, g)
		}
	}
	return out
}

func (d *door) nameOf(id string) string {
	for _, g := range d.saved.Guests {
		if g.ID == id {
			return g.Name
		}
	}
	return ""
}

// waiting is the answer to a computer that is not in yet.
func (d *door) waiting(r *http.Request) int {
	id := caller(r)
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, k := range d.knocks {
		if k.ID == id {
			k.at = time.Now()
			return http.StatusAccepted
		}
	}
	return http.StatusForbidden
}

// use gives the phones to a computer, unless another one controls them: then it
// returns the name of that one. Apple lets only one computer at a time use a
// Mac's simulators from afar, and two hands on one phone would help nobody.
func (d *door) use(id string) (other string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if by := d.usedBy(); by != "" && by != id {
		return d.nameOf(by)
	}
	if d.using != id {
		defer d.changed()
	}
	d.using, d.usedAt, d.seen[id] = id, time.Now(), time.Now()
	return ""
}

// take gives the phones to this computer, and ends what another one is doing.
func (d *door) take(id string) {
	d.mu.Lock()
	was := d.using
	d.using, d.usedAt, d.seen[id] = id, time.Now(), time.Now()
	if was != id {
		d.hangUp(func(whose string) bool { return whose == was && whose != "" })
	}
	d.mu.Unlock()
	d.changed()
}

// join checks that the caller knows the code, proves to it that this computer
// does too, and asks the person.
func (d *door) join(w http.ResponseWriter, r *http.Request) {
	var ask joinAsk
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&ask); err != nil {
		http.Error(w, "unreadable request", http.StatusBadRequest)
		return
	}
	if ask.Link != linkVersion || !slices.Contains(purposes, ask.For) {
		reply(w, nil, errOtherVersion)
		return
	}
	id := caller(r)
	d.mu.Lock()
	in := d.invite
	if in == nil || time.Now().After(in.until) || in.wrong >= wrongCodes {
		d.mu.Unlock()
		reply(w, nil, errors.New("that code no longer works: make a new one on the other computer"))
		return
	}
	in.wrong++ // counted before the slow part, so that guesses at the same moment count too
	d.mu.Unlock()
	code := joinCode{secret: in.secret}
	right := hmac.Equal([]byte(code.proof("guest", d.me.id, id)), []byte(ask.Proof))
	d.mu.Lock()
	defer d.changed()
	defer d.mu.Unlock()
	if !right || d.invite != in { // or somebody else was faster
		if in.wrong >= wrongCodes && d.invite == in {
			d.invite = nil
			d.s.log.add("A code was tried wrong too often, so it no longer works. Make a new one to add a computer.")
		}
		reply(w, nil, errors.New("this is not the code that the other computer shows: look at it once more"))
		return
	}
	d.invite = nil
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	d.knocks = append(slices.DeleteFunc(d.knocks, func(k *knock) bool { return k.ID == id }),
		&knock{ID: id, Name: cleanName(ask.Name), System: cleanName(ask.System), Address: host, For: ask.For, at: time.Now()})
	reply(w, map[string]string{"proof": code.proof("main", d.me.id, id), "name": computerName(), "system": systemName}, nil)
}

var errOtherVersion = errors.New("the two computers have versions of Phonecrew that don't fit together: update both")

// cleanName makes a name from another computer fit for showing.
func cleanName(name string) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, name)), " ")
	if letters := []rune(name); len(letters) > 40 {
		name = string(letters[:40])
	}
	return cmp.Or(name, "A computer")
}

/* ---------- This computer ---------- */

var systemName = map[string]string{"darwin": "Mac", "windows": "Windows", "linux": "Linux"}[runtime.GOOS]

// computerName is what its owner calls this computer.
var computerName = sync.OnceValue(func() string {
	if runtime.GOOS == "darwin" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if name, err := output(ctx, nil, "scutil", "--get", "ComputerName"); err == nil && strings.TrimSpace(name) != "" {
			return cleanName(name)
		}
	}
	name, _ := os.Hostname()
	return cleanName(strings.TrimSuffix(name, ".local"))
})

// road is an address at which other computers can reach this one.
type road struct {
	name string
	addr netip.Addr
}

// hostName is this computer's name in the home network. Tests change it.
var hostName = os.Hostname

// roadsHere lists them, the most likely one first. Tests change it.
var roadsHere = func() []road {
	var roads []road
	cards, _ := net.Interfaces()
	for _, c := range cards {
		if c.Flags&net.FlagUp == 0 || c.Flags&net.FlagLoopback != 0 || slices.ContainsFunc([]string{"docker", "br-", "bridge", "veth", "vmnet", "virbr", "awdl", "llw"}, func(p string) bool { return strings.HasPrefix(c.Name, p) }) {
			continue // the networks of virtual machines end at this computer
		}
		addrs, _ := c.Addrs()
		for _, a := range addrs {
			at, err := netip.ParsePrefix(a.String())
			if err != nil || !at.Addr().Unmap().Is4() || at.Addr().Unmap().IsLinkLocalUnicast() {
				continue
			}
			w := road{"Same network", at.Addr().Unmap()}
			if !w.addr.IsPrivate() {
				w.name = internet
			}
			if c.Flags&net.FlagPointToPoint != 0 || netip.MustParsePrefix("100.64.0.0/10").Contains(w.addr) { // point to point
				w.name = "VPN"
			}
			roads = append(roads, w)
		}
	}
	slices.SortStableFunc(roads, func(a, b road) int { return cmp.Compare(rank(a), rank(b)) })
	return roads
}

func rank(w road) int {
	switch {
	case w.name == "VPN":
		return 1
	case w.addr.IsPrivate():
		return 0
	}
	return 2 // an address on the internet
}

const internet = "Internet"

// roads are the ways to this computer. A cloud server doesn't know the address
// that it has on the internet, so a person may have named that one. Call it with
// the lock held.
func (d *door) roads() []road {
	roads := roadsHere()
	if at := d.saved.Address; at.IsValid() && !slices.ContainsFunc(roads, func(w road) bool { return w.addr == at }) {
		roads = append([]road{{internet, at}}, roads...)
	}
	return roads
}

// alsoAt notes an address that others reach this computer by, although it isn't
// its own: a router or a cloud passes on what comes there.
func (d *door) alsoAt(text string) error {
	at, err := netip.ParseAddr(strings.TrimSpace(text))
	if err != nil || !at.Is4() || at.IsLoopback() || at.IsUnspecified() {
		return fmt.Errorf("%q is not an address that other computers could reach: it looks like 203.0.113.7", text)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.saved.Address = at
	return writeJSON(d.path, d.saved)
}

// addresses are all the places to look for this computer later, its name in the
// home network too: that one stays when the router gives it another address.
// Call it with the lock held.
func (d *door) addresses() []string {
	port := fmt.Sprint(d.port)
	var out []string
	for _, w := range d.roads() {
		out = append(out, net.JoinHostPort(w.addr.String(), port))
	}
	if name, err := hostName(); err == nil {
		out = append(out, net.JoinHostPort(strings.TrimSuffix(name, ".local")+".local", port))
	}
	return out
}
