package main

import (
	"fmt"
	"net"
	"strings"
	"time"
)

// The control room: every computer that runs phones for this one, how it is
// doing, and what is wrong with it.

type computerState struct {
	ID string `json:"id"` // empty for this computer
	gauge
	State    string    `json:"state"` // on, coming, away or old: its Phonecrew doesn't fit this one
	Delay    int       `json:"delay"` // ms, there and back
	Seen     time.Time `json:"seen"`
	On       int       `json:"on"`     // phones of this setup that run there
	Phones   int       `json:"phones"` // that live there
	Ready    *Welcome  `json:"ready"`  // what it can run, nil until it is known
	Getting  getting   `json:"getting"`
	Paused   bool      `json:"paused"`
	Problems []string  `json:"problems"`
	Calls    bool      `json:"calls"` // it came by itself, so the door has to be open for it
}

const (
	computerOn     = "on"
	computerComing = "coming" // it was added a moment ago, and hasn't answered yet
	computerAway   = "away"
	computerOld    = "old"
)

// computers lists them, this one first.
func (s *Server) computers() []computerState {
	s.mu.Lock()
	f, states := s.fleet, s.states
	s.mu.Unlock()
	lives, on, wants := map[string]int{}, map[string]int{}, map[string]map[string]bool{}
	reserve := 20
	if f != nil {
		reserve = *f.c.Limits.MinFreePercent
		for _, p := range f.c.phones {
			at, known := f.homes.of(p.Name)
			runs := states[p.Name] == On || states[p.Name] == Asleep
			if runs {
				on[at]++
			}
			if known || runs || s.others.none() {
				lives[at]++
			}
			if p.Computer != "" { // nobody chose this for the others, so it is no problem of that computer
				if id, _, err := f.wish(p); err == nil {
					if wants[id] == nil {
						wants[id] = map[string]bool{}
					}
					wants[id][p.Platform] = true
				}
			}
		}
	}
	own := computerState{gauge: s.lent.gage.now(), State: computerOn, Seen: time.Now(), On: on[here], Phones: lives[here], Ready: s.lent.gage.ready(), Getting: s.getter.state()}
	if lent := s.lent.state(); lent != nil { // those for another computer run here too
		own.On, own.Phones = own.On+lent.On, own.Phones+lent.Phones
	}
	out := []computerState{own}
	for _, h := range s.others.list() {
		h.mu.Lock()
		c := computerState{ID: h.id, gauge: *gaugeOf(h.last), State: computerAway, Seen: h.seen, On: on[h.id], Phones: lives[h.id], Calls: h.reach == nil}
		if h.last != nil {
			c.Ready, c.Getting, c.Paused = h.last.Ready, h.last.Getting, h.last.Paused
			if h.here {
				c.State, c.Delay = computerOn, int(max(1, h.delay.Milliseconds()))
				if h.last.Link != lendVersion {
					c.State = computerOld
				}
			}
		} else if time.Since(h.added) < awayAfter {
			c.State = computerComing
		}
		h.mu.Unlock()
		c.Name = h.label
		out = append(out, c)
	}
	open := s.door.isOpen()
	for i := range out {
		out[i].Problems = out[i].problems(reserve, wants[out[i].ID], open)
	}
	return out
}

// problems says what is wrong with a computer, and what to do about it.
func (c computerState) problems(reserve int, wants map[string]bool, open bool) []string {
	out := []string{}
	switch c.State {
	case computerComing:
		return out
	case computerAway:
		if c.Calls && !open {
			return append(out, "Other computers can't come in here. Switch that on, on this page.")
		}
		return append(out, fmt.Sprintf("It can't be reached. Is %s on and awake, with Phonecrew open, and in the same network or VPN?", c.Name))
	case computerOld:
		return append(out, fmt.Sprintf("Its Phonecrew is version %s and this one is %s, and they don't fit together. Put the newest version on both.", c.Version, version))
	}
	if reserve > 0 && c.Free < reserve {
		out = append(out, fmt.Sprintf("Its memory is almost used up (%d%% free), so no more phones start there. Close other programs, or switch off some phones.", c.Free))
	}
	if c.DiskMB > 0 && c.DiskMB < minDiskMB {
		out = append(out, fmt.Sprintf("Its disk is almost full (%.1f GB free), so no more phones start there. Make some room.", float64(c.DiskMB)/1024))
	}
	if c.Getting.Problem != "" {
		out = append(out, c.Getting.Problem)
	}
	if c.Ready != nil {
		for _, k := range []struct {
			kind, what string
			ready      Ready
		}{{"ios", "iPhones", c.Ready.IPhone}, {"android", "Android phones", c.Ready.Android}, {"web", "Browser phones", c.Ready.Web}} {
			if wants[k.kind] && !k.ready.OK {
				out = append(out, k.what+" can't run there yet. "+k.ready.Do)
			}
		}
	}
	return out
}

// bondState is a computer that this one called.
type bondState struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	For     string `json:"for"`
	Waiting bool   `json:"waiting"` // for the yes there
	Here    bool   `json:"here"`
	Address string `json:"address"`
	Note    string `json:"note"` // instead of the others: what happened to the last one
}

func (b *bonds) state() []bondState {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []bondState
	for _, one := range b.all {
		at := one.at
		if at == "" && len(one.Addresses) > 0 {
			at = one.Addresses[0]
		}
		host, _, _ := net.SplitHostPort(at)
		out = append(out, bondState{ID: one.ID, Name: one.Name, For: one.For, Waiting: !one.In, Here: one.at != "", Address: strings.Trim(host, "[]")})
	}
	if b.note != "" {
		out = append(out, bondState{Note: b.note})
	}
	return out
}

func (d *door) isOpen() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.stop != nil
}
