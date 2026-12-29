package main

import (
	"bufio"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

// freePort finds ten free ports in a row and returns the first. They lie below
// the ones a computer gives to outgoing connections, which could take them.
func freePort(t *testing.T) int {
	t.Helper()
search:
	for range 100 {
		first := 20000 + 10*rand.IntN(1000)
		for port := first; port < first+10; port++ {
			ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
			if err != nil {
				continue search
			}
			ln.Close()
		}
		return first
	}
	t.Fatal("no free ports")
	return 0
}

func startRelay(t *testing.T, backend http.Handler, proxy *url.URL) (*Phone, *Relay, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(backend)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	c := &Config{backend: u, Relay: RelayConfig{Headers: map[string]string{"X-Relay-Key": "k1"}}}
	p := &Phone{Name: "guards-1", IP: netip.MustParseAddr("10.77.1.1"), Port: freePort(t), Proxy: proxy}
	r, err := StartRelay(c, []*Phone{p})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return p, r, srv
}

func TestBackendSeesThePhonesIP(t *testing.T) {
	var got *http.Request
	p, r, srv := startRelay(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { got = req }), nil)
	req, _ := http.NewRequest("GET", p.BackendURL()+"/shifts?day=1", nil)
	req.Header.Set("X-Forwarded-For", "6.6.6.6") // an app must not choose its own IP
	req.Header.Set("Origin", p.BackendURL())
	if _, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"X-Forwarded-For": "10.77.1.1", "X-Real-Ip": "10.77.1.1", "X-Phone": "guards-1", "X-Phone-Ip": "10.77.1.1", "X-Relay-Key": "k1", "Origin": srv.URL,
	} {
		if v := strings.Join(got.Header.Values(name), "|"); v != want {
			t.Errorf("%s = %q, want %q", name, v, want)
		}
	}
	if got.URL.String() != "/shifts?day=1" || "http://"+got.Host != srv.URL {
		t.Errorf("backend got %s for host %s", got.URL, got.Host)
	}
	if r.Count("guards-1") != 1 {
		t.Errorf("counted %d requests", r.Count("guards-1"))
	}
}

func TestLoginSurvivesTheRelay(t *testing.T) {
	p, _, _ := startRelay(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Add("Set-Cookie", "sid=a=b; Path=/; Domain=staging.example.com; Secure; HttpOnly; SameSite=None")
		w.Header().Add("Set-Cookie", "lang=en; SameSite=Lax")
		http.Redirect(w, req, "http://"+req.Host+"/home?x=1", http.StatusFound)
	}), nil)
	res, err := http.DefaultTransport.RoundTrip(httptest.NewRequest("GET", p.BackendURL()+"/login", nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Header.Get("Location"); got != "/home?x=1" {
		t.Errorf("Location = %q", got)
	}
	if got := strings.Join(res.Header.Values("Set-Cookie"), " | "); got != "sid=a=b; Path=/; HttpOnly | lang=en; SameSite=Lax" {
		t.Errorf("Set-Cookie = %q", got)
	}
}

func TestOtherWebsitesCannotUseTheRelay(t *testing.T) {
	p, _, _ := startRelay(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("reached the backend") }), nil)
	req, _ := http.NewRequest("GET", p.BackendURL(), nil)
	req.Host = fmt.Sprintf("evil.example:%d", p.Port)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusForbidden {
		t.Errorf("got %v, %v", res, err)
	}
}

func TestLiveConnection(t *testing.T) {
	p, _, _ := startRelay(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		conn, rw, _ := w.(http.Hijacker).Hijack()
		defer conn.Close()
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		rw.Flush()
		line, _ := rw.ReadString('\n')
		fmt.Fprintf(rw, "echo %s from %s\n", strings.TrimSpace(line), req.Header.Get("X-Forwarded-For"))
		rw.Flush()
	}), nil)
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", p.Port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /live HTTP/1.1\r\nHost: localhost\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	br := bufio.NewReader(conn)
	res, err := http.ReadResponse(br, nil)
	if err != nil || res.StatusCode != 101 {
		t.Fatalf("got %v, %v", res, err)
	}
	fmt.Fprintln(conn, "hello")
	if got, _ := br.ReadString('\n'); got != "echo hello from 10.77.1.1\n" {
		t.Errorf("got %q", got)
	}
}

// When the team changes, only the phones that changed get a new relay. The others
// don't lose a connection, and nobody waits for one that a browser never used.
func TestTheOthersStayConnected(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/live" {
			fmt.Fprint(w, req.Header.Get("X-Phone-IP"))
			return
		}
		conn, rw, _ := w.(http.Hijacker).Hijack()
		defer conn.Close()
		fmt.Fprintf(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		rw.Flush()
		io.Copy(conn, rw)
	}))
	defer backend.Close()
	u, _ := url.Parse(backend.URL)
	first := freePort(t)
	c := &Config{dir: t.TempDir(), backend: u}
	phone := func(i int, ip string) *Phone {
		return &Phone{Name: phoneName("guards", i), IP: netip.MustParseAddr(ip), Port: first + i}
	}
	n := &network{state: map[string]string{}}
	old, err := openRelay(c, []*Phone{phone(1, "10.77.1.1"), phone(2, "10.77.1.2"), phone(3, "10.77.1.3")}, n, nil)
	if err != nil {
		t.Fatal(err)
	}
	dial := func(i int) net.Conn {
		conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", first+i))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		return conn
	}
	live := dial(1)
	fmt.Fprintf(live, "GET /live HTTP/1.1\r\nHost: localhost\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	answers := bufio.NewReader(live)
	if res, err := http.ReadResponse(answers, nil); err != nil || res.StatusCode != 101 {
		t.Fatalf("got %v, %v", res, err)
	}
	dial(1) // never used
	dial(3)

	began := time.Now()
	now, err := openRelay(c, []*Phone{phone(1, "10.77.1.1"), phone(2, "10.77.9.9"), phone(4, "10.77.1.4")}, n, old)
	if err != nil {
		t.Fatal(err)
	}
	defer now.Close()
	if took := time.Since(began); took > time.Second {
		t.Errorf("the change took %v", took)
	}
	fmt.Fprintln(live, "hello")
	if got, _ := answers.ReadString('\n'); got != "hello\n" {
		t.Errorf("the first phone lost its connection, got %q", got)
	}
	for i, want := range map[int]string{1: "10.77.1.1", 2: "10.77.9.9", 3: "", 4: "10.77.1.4"} {
		got := ""
		if res, err := http.Get(fmt.Sprintf("http://localhost:%d/", first+i)); err == nil {
			text, _ := io.ReadAll(res.Body)
			res.Body.Close()
			got = string(text)
		}
		if got != want {
			t.Errorf("phone %d reaches the backend as %q, not %q", i, got, want)
		}
	}
}

func TestPhoneWithItsOwnProxy(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		io.WriteString(w, "via proxy "+req.Header.Get("Proxy-Authorization"))
	}))
	defer proxy.Close()
	u, _ := url.Parse(strings.Replace(proxy.URL, "http://", "http://u:p@", 1))
	p, _, _ := startRelay(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("skipped the proxy") }), u)
	res, err := http.Get(p.BackendURL())
	if err != nil {
		t.Fatal(err)
	}
	if body, _ := io.ReadAll(res.Body); string(body) != "via proxy Basic dTpw" {
		t.Errorf("got %q", body)
	}
}

func TestRelayRejectsCrossOriginCSRF(t *testing.T) {
	run := func(t *testing.T, configure func(*Config, *Phone), cases []struct {
		name   string
		origin string
		site   string
		want   int
	}) {
		t.Helper()
		var hit bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			hit = true
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()
		u, _ := url.Parse(srv.URL)
		c := &Config{backend: u, Relay: RelayConfig{Headers: map[string]string{"X-Relay-Key": "k1"}}}
		p := &Phone{Name: "guards-1", IP: netip.MustParseAddr("10.77.1.1"), Port: freePort(t)}
		if configure != nil {
			configure(c, p)
		}
		r, err := StartRelay(c, []*Phone{p})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		for _, tc := range cases {
			hit = false
			req, _ := http.NewRequest("GET", p.BackendURL()+"/api", nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.site != "" {
				req.Header.Set("Sec-Fetch-Site", tc.site)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			res.Body.Close()
			if res.StatusCode != tc.want {
				t.Errorf("%s: status = %d, want %d", tc.name, res.StatusCode, tc.want)
			}
			if tc.want == http.StatusForbidden && hit {
				t.Errorf("%s: forbidden request reached backend", tc.name)
			}
		}
	}

	t.Run("default relay origins", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { w.WriteHeader(http.StatusOK) }))
		defer srv.Close()
		u, _ := url.Parse(srv.URL)
		c := &Config{backend: u, Relay: RelayConfig{Headers: map[string]string{"X-Relay-Key": "k1"}}}
		p := &Phone{Name: "guards-1", IP: netip.MustParseAddr("10.77.1.1"), Port: freePort(t)}
		r, err := StartRelay(c, []*Phone{p})
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		for _, tc := range []struct {
			name   string
			origin string
			site   string
			want   int
		}{
			{"evil origin", "https://evil.example", "", http.StatusForbidden},
			{"other localhost port", "http://localhost:9999", "", http.StatusForbidden},
			{"null origin", "null", "", http.StatusForbidden},
			{"no origin cross-site", "", "cross-site", http.StatusForbidden},
			{"relay localhost", fmt.Sprintf("http://localhost:%d", p.Port), "", http.StatusOK},
			{"relay 127.0.0.1", fmt.Sprintf("http://127.0.0.1:%d", p.Port), "", http.StatusOK},
			{"relay 10.0.2.2", fmt.Sprintf("http://10.0.2.2:%d", p.Port), "", http.StatusOK},
			{"no origin no site", "", "", http.StatusOK},
		} {
			req, _ := http.NewRequest("GET", p.BackendURL()+"/api", nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.site != "" {
				req.Header.Set("Sec-Fetch-Site", tc.site)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			res.Body.Close()
			if res.StatusCode != tc.want {
				t.Errorf("%s: status = %d, want %d", tc.name, res.StatusCode, tc.want)
			}
		}
	})

	t.Run("configured app web origin", func(t *testing.T) {
		run(t, func(_ *Config, p *Phone) {
			p.App.Web = "https://app.example.test/login"
		}, []struct {
			name   string
			origin string
			site   string
			want   int
		}{
			{"configured app web cross-site", "https://app.example.test", "cross-site", http.StatusOK},
			{"evil origin", "https://evil.example", "", http.StatusForbidden},
		})
	})

	t.Run("web engine app id origin", func(t *testing.T) {
		run(t, func(_ *Config, p *Phone) {
			p.Engine = "web"
			p.App.ID = "https://webid.example.test/home"
		}, []struct {
			name   string
			origin string
			site   string
			want   int
		}{
			{"configured web app id cross-site", "https://webid.example.test", "cross-site", http.StatusOK},
			{"evil origin", "https://evil.example", "", http.StatusForbidden},
		})
	})
}
