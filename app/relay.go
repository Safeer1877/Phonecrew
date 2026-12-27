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
type Relay struct {
	servers []*http.Server
	counts  map[string]*atomic.Int64
	network *network
	wg      sync.WaitGroup
}

func StartRelay(c *Config, phones []*Phone) (*Relay, error) {
	return openRelay(c, phones, &network{state: map[string]string{}})
}

var errPortTaken = errors.New("another program has it, maybe a second Phonecrew. Close that, or change relay.first_port in the setup")

func openRelay(c *Config, phones []*Phone, n *network) (*Relay, error) {
	r := &Relay{counts: map[string]*atomic.Int64{}, network: n}
	if err := c.keepPorts(); err != nil {
		return nil, err
	}
	for _, p := range phones {
		if p.Port == 0 { // no backend to pass anything to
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
		count := &atomic.Int64{}
		r.counts[p.Name] = count
		srv := &http.Server{Handler: relayHandler(c, p, count, n), ReadHeaderTimeout: 30 * time.Second}
		r.servers = append(r.servers, srv)
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			if err := srv.Serve(ln); err != http.ErrServerClosed {
				log.Printf("relay for %s stopped: %v", p.Name, err)
			}
		}()
	}
	return r, nil
}

// Count is how many requests a phone has sent through the relay.
func (r *Relay) Count(phone string) int64 {
	if n := r.counts[phone]; n != nil {
		return n.Load()
	}
	return 0
}

func (r *Relay) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, s := range r.servers {
		if s.Shutdown(ctx) != nil {
			s.Close()
		}
	}
	r.wg.Wait()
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
		count.Add(1)
		n.through(p.Name, proxy, w, req)
	})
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
