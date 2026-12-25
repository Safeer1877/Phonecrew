package main

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
)

// activity collects what happens, for the page and for AI apps.
type activity struct {
	changed func() // called after every new line
	echo    io.Writer

	mu    sync.Mutex
	lines []logLine
	total int               // lines ever written
	notes map[string]string // the last news of each phone
}

type logLine struct {
	job  int // 0 for news that belongs to no job
	text string
}

// report returns a Report for one job.
func (a *activity) report(job int) Report {
	return func(p *Phone, text string) {
		a.mu.Lock()
		defer a.changed()
		defer a.mu.Unlock()
		if p != nil {
			a.notes[p.Name] = text
		}
		line := reportLine(p, text)
		a.lines = append(a.lines, logLine{job, time.Now().Format("15:04:05") + "  " + line})
		a.total++
		if a.echo != nil {
			fmt.Fprintln(a.echo, line)
		}
		if len(a.lines) > 1000 {
			a.lines = append([]logLine(nil), a.lines[500:]...)
		}
	}
}

func (a *activity) add(text string) { a.report(0)(nil, text) }

// last returns the last news of every phone.
func (a *activity) last() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string]string, len(a.notes))
	for phone, note := range a.notes {
		out[phone] = note
	}
	return out
}

func (a *activity) tail(n int) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []string{}
	for _, l := range a.lines[max(0, len(a.lines)-n):] {
		out = append(out, l.text)
	}
	return out
}

// latest is the last news of one job, without the time.
func (a *activity) latest(job int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, l := range slices.Backward(a.lines) {
		if l.job == job {
			_, text, _ := strings.Cut(l.text, "  ")
			return text
		}
	}
	return ""
}

func (a *activity) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.total
}

// of returns the news of one job, and what belongs to no job, from the moment
// that count gave this number.
func (a *activity) of(job, count int) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, l := range a.lines[len(a.lines)-min(a.total-count, len(a.lines)):] {
		if l.job == job || l.job == 0 {
			out = append(out, l.text)
		}
	}
	return strings.Join(out, "\n")
}

// news lets a page wait for the next change, instead of asking again and again.
type news struct {
	mu      sync.Mutex
	version int64
	next    chan struct{} // closed at the next change
}

// newNews starts at the time of day, so that a page never takes the first
// versions after a restart for ones it has seen.
func newNews() *news { return &news{version: time.Now().UnixMilli(), next: make(chan struct{})} }

func (n *news) happened() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.version++
	close(n.next)
	n.next = make(chan struct{})
}

func (n *news) now() (int64, <-chan struct{}) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.version, n.next
}
