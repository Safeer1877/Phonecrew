package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// unreachable begins the answer to a phone when the backend gave none.
const unreachable = "Phonecrew could not reach the backend: "

// Relay gives every phone its own local port. Whatever arrives on that port is
// passed to the backend marked with that phone's IP.
type Relay struct{ lanes map[string]*lane }

// lane is how one phone reaches the backend.
type lane struct {
	as     string // everything that it depends on
	server *http.Server
	count  atomic.Int64
	closed chan struct{}
}

func StartRelay(c *Config, phones []*Phone) (*Relay, error) {
	return openRelay(c, phones, &network{state: map[string]string{}}, nil)
}

var errPortTaken = errors.New("another program has it, maybe a second Phonecrew. Close that, or change relay.first_port in the setup")

// openRelay takes the place of an older relay, if there is one. Phones for which
// nothing changed keep their connections, so their apps notice nothing.
func openRelay(c *Config, phones []*Phone, n *network, old *Relay) (*Relay, error) {
	r := &Relay{lanes: map[string]*lane{}}
	if old == nil {
		old = &Relay{}
	}
	for _, p := range phones {
		if w := old.lanes[p.Name]; w != nil && w.as == dependsOn(c, p) {
			r.lanes[p.Name] = w
			delete(old.lanes, p.Name)
		}
	}
	old.Close() // now the ports of the others are free
	if err := c.keepPorts(); err != nil {
		r.Close()
		return nil, err
	}
	for _, p := range phones {
		if p.Port == 0 || r.lanes[p.Name] != nil { // no backend to pass anything to, or open already
			continue
		}
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p.Port))
		if err != nil {
			r.Close()
			if portTaken(err) {
				err = errPortTaken
			}
			return nil, fmt.Errorf("%s can't reach your backend, because port %d can't be used: %w", p.Name, p.Port, err)
		}
		w := &lane{as: dependsOn(c, p), closed: make(chan struct{})}
		w.server = &http.Server{Handler: relayHandler(c, p, &w.count, n), ReadHeaderTimeout: 30 * time.Second}
		r.lanes[p.Name] = w
		go func() {
			defer close(w.closed)
			if err := w.server.Serve(ln); err != http.ErrServerClosed {
				log.Printf("relay for %s stopped: %v", p.Name, err)
			}
		}()
	}
	return r, nil
}

func dependsOn(c *Config, p *Phone) string {
	return fmt.Sprint(p.Port, p.IP, p.Proxy, c.backend, c.Relay.Headers)
}

// Count is how many requests a phone has sent through the relay.
func (r *Relay) Count(phone string) int64 {
	if w := r.lanes[phone]; w != nil {
		return w.count.Load()
	}
	return 0
}

// Close gives requests that are under way a moment to end. A browser also keeps
// connections open that it never used, and those would never end by themselves.
func (r *Relay) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	var all sync.WaitGroup
	for _, w := range r.lanes {
		all.Go(func() {
			if w.server.Shutdown(ctx) != nil {
				w.server.Close()
			}
			<-w.closed
		})
	}
	all.Wait()
}

// copyBuffers lets requests share the memory that answers pass through.
var copyBuffers = &buffers{sync.Pool{New: func() any { return new([32 << 10]byte) }}}

type buffers struct{ pool sync.Pool }

func (b *buffers) Get() []byte  { return b.pool.Get().(*[32 << 10]byte)[:] }
func (b *buffers) Put(p []byte) { b.pool.Put((*[32 << 10]byte)(p)) }

func relayHandler(c *Config, p *Phone, count *atomic.Int64, n *network) http.Handler {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxIdleConnsPerHost = 32  // apps ask for many things at once, and new connections are slow
	transport.DisableCompression = true // pass bodies on exactly as sent
	transport.Proxy = nil               // a direct connection unless this phone has its own proxy
	if p.Proxy != nil {
		transport.Proxy = http.ProxyURL(p.Proxy)
	}
	proxy := &httputil.ReverseProxy{
		Transport:     transport,
		FlushInterval: -1, // pass live updates on at once
		BufferPool:    copyBuffers,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(c.backend) // also sets the Host the backend expects
			for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-Ip"} {
				pr.Out.Header.Del(h)
			}
			pr.Out.Header.Set("X-Forwarded-For", p.IP.String())
			pr.Out.Header.Set("X-Real-IP", p.IP.String())
			// Load balancers often rewrite the two headers above. Nobody rewrites this one.
			pr.Out.Header.Set("X-Phone-IP", p.IP.String())
			pr.Out.Header.Set("X-Phone", p.Name)
			for k, v := range c.Relay.Headers {
				pr.Out.Header.Set(k, v)
			}
			// A backend that checks where a page came from must see its own address.
			if o := pr.Out.Header.Get("Origin"); o == p.BackendURL() {
				pr.Out.Header.Set("Origin", c.backend.Scheme+"://"+c.backend.Host)
			}
		},
		ModifyResponse: func(res *http.Response) error {
			localizeResponse(res, c.backend)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			http.Error(w, unreachable+err.Error(), http.StatusBadGateway)
		},
	}
	allowedOrigins := allowedRelayOrigins(c, p)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// Web pages open on this computer must not be able to borrow a phone's identity.
		host, _, err := net.SplitHostPort(req.Host)
		if err != nil {
			host = req.Host
		}
		if host != "localhost" && host != "127.0.0.1" && host != "10.0.2.2" {
			http.Error(w, "phonecrew relay only answers to localhost", http.StatusForbidden)
			return
		}
		if o := req.Header.Get("Origin"); o != "" {
			if !allowedOrigins[strings.ToLower(o)] {
				http.Error(w, "phonecrew relay rejected cross-origin request", http.StatusForbidden)
				return
			}
		} else if req.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "phonecrew relay rejected cross-site request", http.StatusForbidden)
			return
		}
		count.Add(1)
		n.through(p.Name, proxy, w, req)
	})
}

func originOf(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	return scheme + "://" + strings.ToLower(u.Host)
}

func allowedRelayOrigins(c *Config, p *Phone) map[string]bool {
	out := map[string]bool{
		fmt.Sprintf("http://localhost:%d", p.Port): true,
		fmt.Sprintf("http://127.0.0.1:%d", p.Port): true,
		fmt.Sprintf("http://10.0.2.2:%d", p.Port):  true,
	}
	if o := originOf(p.App.Web); o != "" {
		out[o] = true
	}
	if p.Engine == "web" {
		if o := originOf(p.App.ID); o != "" {
			out[o] = true
		}
	}
	return out
}

// localizeResponse fixes redirects and cookies that name the real backend, so
// the app stays on its relay port and keeps its login.
func localizeResponse(res *http.Response, backend *url.URL) {
	if loc, err := url.Parse(res.Header.Get("Location")); err == nil && strings.EqualFold(loc.Host, backend.Host) {
		loc.Scheme, loc.Host = "", ""
		if loc.Path == "" {
			loc.Path = "/"
		}
		res.Header.Set("Location", loc.String())
	}
	cookies := res.Header.Values("Set-Cookie")
	for i, raw := range cookies {
		var keep []string
		for _, part := range strings.Split(raw, ";") {
			name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
			switch {
			case strings.EqualFold(name, "Domain"), strings.EqualFold(name, "Secure"):
				continue
			case strings.EqualFold(name, "SameSite") && strings.EqualFold(value, "None"):
				continue // only valid together with Secure
			}
			keep = append(keep, strings.TrimSpace(part))
		}
		cookies[i] = strings.Join(keep, "; ")
	}
}
