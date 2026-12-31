package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Computers join over one connection that either of them makes, whichever can
// reach the other: a laptop behind a router reaches a computer in the office,
// and that one reaches a server on the internet. What the two are for each other
// has nothing to do with who called.

// knockAt uses the code that another computer shows. After it, the person there
// has to say yes.
func knockAt(ctx context.Context, me identity, text, reason string) (*Far, error) {
	code, err := parseCode(text)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// Whoever answers has to prove that it knows the code. Until then it learns
	// only this computer's name.
	conn, err := (&tls.Dialer{NetDialer: &net.Dialer{Timeout: 2 * dialLimit}, Config: me.tls(func(string) error { return nil })}).DialContext(ctx, "tcp", code.at.String())
	if err != nil {
		return nil, fmt.Errorf("nothing answers at %s. Both computers have to be in the same network or VPN, and the other one has to stay awake. If it asks whether Phonecrew may accept connections, allow it", code.at.Addr())
	}
	defer conn.Close()
	id := fingerprint(conn.(*tls.Conn).ConnectionState().PeerCertificates[0])
	if id == me.id {
		return nil, errors.New("this code is from this same computer: type it on the other one")
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, DialTLSContext: func(context.Context, string, string) (net.Conn, error) { return conn, nil }}}
	ask, _ := json.Marshal(joinAsk{Link: linkVersion, For: reason, Name: computerName(), System: systemName, Proof: code.proof("guest", id, me.id)})
	r, _ := http.NewRequestWithContext(ctx, "POST", "https://far/link/join", bytes.NewReader(ask))
	resp, err := client.Do(r)
	if err != nil {
		return nil, fmt.Errorf("the other computer did not answer: %w", err)
	}
	defer resp.Body.Close()
	var got struct{ Proof, Name, System, Error string }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&got); err != nil {
		return nil, errOtherVersion
	}
	if got.Error != "" {
		return nil, errors.New(got.Error)
	}
	if !hmac.Equal([]byte(got.Proof), []byte(code.proof("main", id, me.id))) {
		return nil, errStranger
	}
	return &Far{ID: id, Name: cleanName(got.Name), System: cleanName(got.System), Addresses: []string{code.at.String()}}, nil
}

// pinned are the TLS rules for talking to one computer only.
func (me identity) pinned(id string) *tls.Config {
	return me.tls(func(got string) error {
		if got != id {
			return errStranger
		}
		return nil
	})
}

// dialFar connects to a computer at an address, and makes sure that it is the one.
func dialFar(ctx context.Context, conf *tls.Config, address string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dialLimit)
	defer cancel()
	d := tls.Dialer{NetDialer: &net.Dialer{KeepAlive: 15 * time.Second}, Config: conf}
	return d.DialContext(ctx, "tcp", address)
}

// sayHello asks a computer that let this one in whether it is there.
func sayHello(ctx context.Context, t http.RoundTripper) (w welcomeBack, waiting bool, took time.Duration, err error) {
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	began := time.Now()
	r, _ := http.NewRequestWithContext(ctx, "GET", "https://far/link/hello", nil)
	resp, err := t.RoundTrip(r)
	if err != nil {
		return w, false, 0, err
	}
	defer resp.Body.Close()
	took = time.Since(began)
	switch resp.StatusCode {
	case http.StatusOK:
		err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&w)
	case http.StatusAccepted:
		waiting = true
	case http.StatusForbidden:
		err = errMayNot
	default:
		err = errors.New(resp.Status)
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10)) // so the connection can be used again
	return w, waiting, took, err
}

/* ---------- Connections that change hands ---------- */

// switched is the answer that turns a request into a plain connection, which
// both sides may then use as they like.
const switched = "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: phonecrew\r\n\r\n"

// handOver takes a connection out of the hands of the web server.
func handOver(w http.ResponseWriter) (net.Conn, error) {
	conn, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "this needs a connection of its own", http.StatusInternalServerError)
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	if _, err := io.WriteString(conn, switched); err != nil {
		conn.Close()
		return nil, err
	}
	return &readAhead{conn, buf.Reader}, nil
}

// takeOver asks for that on a new connection.
func takeOver(ctx context.Context, conn net.Conn, path string) (net.Conn, error) {
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Unix(1, 0)) })
	r, _ := http.NewRequest("POST", "https://far"+path, nil)
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Upgrade", "phonecrew")
	err := r.Write(conn)
	in := bufio.NewReader(conn)
	if err == nil {
		var resp *http.Response
		if resp, err = http.ReadResponse(in, r); err == nil && resp.StatusCode != http.StatusSwitchingProtocols {
			err = errors.New(resp.Status)
			if resp.StatusCode == http.StatusForbidden {
				err = errMayNot
			}
		}
	}
	if !stop() || err != nil {
		conn.Close()
		return nil, errors.Join(err, ctx.Err())
	}
	return &readAhead{conn, in}, nil
}

// search asks at each place until the computer is found. It may have changed its
// door, because another program was at the old one when Phonecrew started. So where
// something answers but the computer doesn't, its other doors are asked too.
func search(places []string, ask func(place string) error) error {
	err, asked := error(errAway), map[string]bool{}
	found := func(place string) bool {
		asked[place] = true
		err = ask(place)
		return err == nil || errors.Is(err, errMayNot)
	}
	silent := func() bool {
		var slow net.Error
		var unknown *net.DNSError
		return errors.As(err, &unknown) || errors.As(err, &slow) && slow.Timeout()
	}
	var hosts []string
	for _, place := range places {
		if found(place) {
			return err
		}
		if host, _, bad := net.SplitHostPort(place); bad == nil && !silent() && !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}
	for _, host := range hosts {
		for port := doorPort; port < doorPort+doorPorts; port++ {
			place := net.JoinHostPort(host, strconv.Itoa(port))
			if asked[place] {
				continue
			}
			if found(place) {
				return err
			}
			if silent() {
				break // a firewall, which lets every question run out of time
			}
		}
	}
	return err
}

// readAhead is a connection of which a little was read already.
type readAhead struct {
	net.Conn
	r *bufio.Reader
}

func (c *readAhead) Read(p []byte) (int, error) { return c.r.Read(p) }

// join lets two connections be one, until either ends.
func joinConns(a, b net.Conn) {
	var both sync.WaitGroup
	for _, way := range [][2]net.Conn{{a, b}, {b, a}} {
		both.Go(func() {
			io.Copy(way[0], way[1])
			way[0].Close()
			way[1].Close()
		})
	}
	both.Wait()
}

/* ---------- Computers that this one calls ---------- */

// bonds are the computers that this one reaches by itself, either to run phones
// for them or to have phones run by them. Those that come by themselves are the
// door's guests. The computer that this one controls is remote's.
type bonds struct {
	s    *Server
	me   identity
	path string

	mu   sync.Mutex
	all  []*bond
	note string // what happened to the last one
}

type bond struct {
	Far
	For string `json:"for"` // forLending: this computer runs phones for it

	stop  context.CancelFunc
	at    string // the address that works
	delay time.Duration
	seen  time.Time
}

func newBonds(s *Server, me identity, dir string) (*bonds, error) {
	b := &bonds{s: s, me: me, path: filepath.Join(dir, "joined.json")}
	return b, readJSON(b.path, &b.all)
}

func (b *bonds) begin() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, one := range b.all {
		b.follow(one)
	}
}

// follow stays in touch with a computer. Call it with the lock held.
func (b *bonds) follow(one *bond) {
	ctx, stop := context.WithCancel(b.s.base)
	one.stop = stop
	go b.keepUp(ctx, one)
}

// join uses the code of another computer, to run phones for it or to have it run
// phones for this one.
func (b *bonds) join(ctx context.Context, code, reason string) error {
	if reason != forLending && reason != forUsing {
		return errors.New("say what the computers are for each other")
	}
	if reason == forLending && b.s.lent.host() != "" {
		return errors.New("this computer already runs phones for another one: end that first")
	}
	far, err := knockAt(ctx, b.me, code, reason)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.drop(far.ID, "")
	one := &bond{Far: *far, For: reason}
	b.all = append(b.all, one)
	b.follow(one)
	b.s.news.happened()
	return writeJSON(b.path, b.all)
}

// drop forgets a computer. Call it with the lock held.
func (b *bonds) drop(id, note string) {
	b.note = note
	b.all = slices.DeleteFunc(b.all, func(one *bond) bool {
		if one.ID == id {
			one.stop()
		}
		return one.ID == id
	})
	b.s.soon(b.s.joined)
}

// leave ends it from this side, and tells the other one.
func (b *bonds) leave(ctx context.Context, id string) error {
	b.mu.Lock()
	i := slices.IndexFunc(b.all, func(one *bond) bool { return one.ID == id })
	if i < 0 {
		b.mu.Unlock()
		return nil
	}
	at := b.all[i].at
	b.drop(id, "")
	err := writeJSON(b.path, b.all)
	b.mu.Unlock()
	if at != "" { // if it can't be reached, its owner can remove this computer there
		ctx, cancel := context.WithTimeout(ctx, askLimit)
		defer cancel()
		t := &http.Transport{DisableKeepAlives: true, DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialFar(ctx, b.me.pinned(id), at)
		}}
		r, _ := http.NewRequestWithContext(ctx, "POST", "https://far/link/leave", nil)
		if resp, err := t.RoundTrip(r); err == nil {
			resp.Body.Close()
		}
	}
	return err
}

// with lists the bonds of one kind whose other side said yes.
func (b *bonds) with(reason string) (out []bond) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, one := range b.all {
		if one.For == reason && one.In {
			out = append(out, *one)
		}
	}
	return out
}

// dial connects to a bond's computer at the address that works.
func (b *bonds) dial(ctx context.Context, id string) (net.Conn, error) {
	b.mu.Lock()
	at := ""
	for _, one := range b.all {
		if one.ID == id {
			at = one.at
		}
	}
	b.mu.Unlock()
	if at == "" {
		return nil, errAway
	}
	return dialFar(ctx, b.me.pinned(id), at)
}

var errAway = errors.New("that computer can't be reached now")

// keepUp looks for the other computer until it is there, and notices when it is
// gone.
func (b *bonds) keepUp(ctx context.Context, one *bond) {
	b.mu.Lock()
	id, reason := one.ID, one.For
	b.mu.Unlock()
	var atMu sync.Mutex
	var at string
	getAt := func() string {
		atMu.Lock()
		defer atMu.Unlock()
		return at
	}
	t := &http.Transport{MaxIdleConnsPerHost: 1, DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialFar(ctx, b.me.pinned(id), getAt())
	}}
	defer t.CloseIdleConnections()
	offering, stopOffer := false, func() {}
	defer func() { stopOffer() }()
	for ; ctx.Err() == nil; pause(ctx, askEvery) {
		b.mu.Lock()
		places := slices.Clone(one.Addresses)
		if one.at != "" {
			places = append([]string{one.at}, slices.DeleteFunc(places, func(a string) bool { return a == one.at })...)
		}
		b.mu.Unlock()
		var w welcomeBack
		var waiting bool
		var took time.Duration
		var err error
		err = search(places, func(place string) (err error) {
			atMu.Lock()
			at = place
			atMu.Unlock()
			if w, waiting, took, err = sayHello(ctx, t); err != nil {
				t.CloseIdleConnections()
			}
			return err
		})
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errMayNot) {
			b.mu.Lock()
			defer b.mu.Unlock()
			if ctx.Err() != nil { // the person ended it at the same moment
				return
			}
			note := one.Name + " did not say yes."
			if one.In {
				note = one.Name + " ended it. To join again, use a new code."
			}
			b.drop(id, note)
			if err := writeJSON(b.path, b.all); err != nil {
				b.s.log.add(err.Error())
			}
			b.s.news.happened()
			return
		}
		moved, news := b.heard(one, getAt(), w, waiting, took, err)
		if offering && (err != nil || moved) {
			stopOffer()
			offering = false
		}
		if err == nil && !waiting && reason == forLending && !offering {
			offering = true
			there := getAt()
			stopOffer = b.s.lent.offer(ctx, func(ctx context.Context) (net.Conn, error) {
				conn, err := dialFar(ctx, b.me.pinned(id), there)
				if err != nil {
					return nil, err
				}
				return takeOver(ctx, conn, "/link/spare")
			})
		}
		if news {
			b.s.joined()
			b.s.news.happened()
		}
	}
}

// heard takes in an answer, or that there was none. moved means that the
// computer is at another address now, and news that the page shows a change.
func (b *bonds) heard(one *bond, at string, w welcomeBack, waiting bool, took time.Duration, err error) (moved, news bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil || waiting {
		news = one.at != ""
		if one.at = ""; waiting {
			one.seen = time.Now()
		}
		return false, news
	}
	moved, news = one.at != at, one.at != at
	one.at, one.delay, one.seen = at, took, time.Now()
	now := Far{ID: one.ID, Name: cleanName(w.Name), System: cleanName(w.System), Version: w.Version, Addresses: knownPlaces(at, w.Addresses), In: true}
	if now.Name != one.Name || now.Version != one.Version || !one.In || !slices.Equal(now.Addresses, one.Addresses) {
		one.Far, news = now, true
		if err := writeJSON(b.path, b.all); err != nil {
			b.s.log.add("The other computer could not be remembered: " + err.Error())
		}
	}
	return moved, news
}

// knownPlaces are the addresses to try next time. The one that works stays, even
// if the other side doesn't know it.
func knownPlaces(works string, said []string) []string {
	if !slices.Contains(said, works) {
		said = append([]string{works}, said...)
	}
	return said[:min(len(said), 12)]
}
