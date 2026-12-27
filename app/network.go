package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"
)

// A phone's way to the backend can be made bad on purpose, to see what the app
// does in a lift or in a cellar. It is about the backend only: the phone's own
// connection to the rest of the internet stays as it is.
const (
	netNormal  = "normal"
	netSlow    = "slow"
	netOffline = "offline"
)

const (
	slowDelay = 600 * time.Millisecond // before every answer
	slowSpeed = 50 << 10               // bytes a second, a weak mobile connection
)

type network struct {
	mu    sync.Mutex
	state map[string]string // by phone, without the normal ones
}

func (n *network) of(phone string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if s := n.state[phone]; s != "" {
		return s
	}
	return netNormal
}

func (n *network) set(phones []string, state string) error {
	if !slices.Contains([]string{netNormal, netSlow, netOffline}, state) {
		return errors.New("the connection can be normal, slow or offline")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, p := range phones {
		if state == netNormal {
			delete(n.state, p)
		} else {
			n.state[p] = state
		}
	}
	return nil
}

// through passes a request on the way the phone's connection is now.
func (n *network) through(phone string, next http.Handler, w http.ResponseWriter, r *http.Request) {
	switch n.of(phone) {
	case netOffline:
		panic(http.ErrAbortHandler) // hang up, as when there is no network
	case netSlow:
		if pause(r.Context(), slowDelay) != nil {
			return
		}
		r.Body = &slowReader{r.Body, r.Context()}
		w = &slowWriter{w, r.Context()}
	}
	next.ServeHTTP(w, r)
}

type slowReader struct {
	io.ReadCloser
	ctx context.Context
}

func (s *slowReader) Read(p []byte) (int, error) {
	n, err := s.ReadCloser.Read(p[:min(len(p), slowSpeed/10)])
	pause(s.ctx, time.Duration(n)*time.Second/slowSpeed)
	return n, err
}

type slowWriter struct {
	http.ResponseWriter
	ctx context.Context
}

func (s *slowWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter } // for upgrades to live connections

func (s *slowWriter) Write(p []byte) (done int, err error) {
	for len(p) > 0 && err == nil {
		var n int
		n, err = s.ResponseWriter.Write(p[:min(len(p), slowSpeed/10)])
		done, p = done+n, p[n:]
		if err == nil {
			http.NewResponseController(s.ResponseWriter).Flush()
			err = pause(s.ctx, time.Duration(n)*time.Second/slowSpeed)
		}
	}
	return done, err
}

func (s *Server) setNetwork(only []string, state string) error {
	c := s.config()
	if c == nil {
		return errNoSetup
	}
	if c.Backend == "" {
		return errors.New("this works on the way to your backend, so tell its address in the setup first")
	}
	phones, err := c.Select(joined(only))
	if err != nil {
		return err
	}
	var names []string
	for _, p := range phones {
		names = append(names, p.Name)
	}
	if err := s.network.set(names, state); err != nil {
		return err
	}
	who := "All phones"
	if len(only) > 0 {
		who = joined(names)
	}
	s.log.add(who + ": the connection to the backend is " + state + " now")
	return nil
}
