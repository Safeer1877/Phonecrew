package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
)

// here stands for this computer, where the others have the fingerprint of their
// key.
const here = ""

// thisComputer is how a setup says that a group's phones run on this computer.
const thisComputer = "this"

// homes remembers which computer each phone lives on. The apps and sign-ins of
// a phone are on that computer's disk, so a phone stays where it first started.
type homes struct {
	path string

	mu sync.Mutex
	at map[string]string // by the name of the phone
}

// loadHomes reads them. Without the file, phones are looked for where they are.
func loadHomes(dir string) *homes {
	h := &homes{path: filepath.Join(dir, ".phonecrew", "homes.json"), at: map[string]string{}}
	readJSON(h.path, &h.at)
	return h
}

func (h *homes) of(phone string) (computer string, known bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	computer, known = h.at[phone]
	return computer, known
}

func (h *homes) change(with func(at map[string]string)) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	next := maps.Clone(h.at)
	if with(next); maps.Equal(next, h.at) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return err
	}
	if err := writeJSON(h.path, next); err != nil {
		return err
	}
	h.at = next
	return nil
}

func (h *homes) set(phone, computer string) error {
	return h.change(func(at map[string]string) { at[phone] = computer })
}

func (h *homes) forget(phone string) error {
	return h.change(func(at map[string]string) { delete(at, phone) })
}

// only forgets the phones of computers that are no longer joined. They start
// anew elsewhere, unless their computer comes back first, see find.
func (h *homes) only(joined []string) error {
	return h.change(func(at map[string]string) {
		maps.DeleteFunc(at, func(_, home string) bool { return home != here && !slices.Contains(joined, home) })
	})
}

func (h *homes) rename(from, to string) error {
	return h.change(func(at map[string]string) {
		if home, known := at[from]; known {
			at[to] = home
			delete(at, from)
		}
	})
}

// home is the computer that a phone lives on.
func (f *Fleet) home(p *Phone) string {
	if p.kept != nil {
		return *p.kept
	}
	at, _ := f.homes.of(p.Name)
	return at
}

// room is how much more a computer can take.
type room struct {
	at       string
	name     string
	memoryMB int // that phones may still use
	cores    int
	on       int // phones that run there
	runs     map[string]bool
}

// A phone needs about this much memory. An Android phone needs a bit more than
// its own size, for the emulator around it.
func needMB(p *Phone, a AndroidConfig) int {
	switch p.Engine {
	case "web":
		return 200
	case "ios":
		return 900
	}
	return a.MemoryMB + 350
}

// left is how many more phones like this one the computer can take well. The
// processor counts too: browser phones rest most of the time, the others don't.
func (r room) left(p *Phone, need int) int {
	dense := 2 * r.cores
	if p.Engine != "web" {
		dense = r.cores * 3 / 2
	}
	return min(r.memoryMB/need, dense-r.on)
}

// settle decides which computer each phone lives on, for those that never
// started, and moves the ones whose group has another computer now. It returns
// the phones for which that didn't work.
func (f *Fleet) settle(ctx context.Context, phones []*Phone) map[*Phone]error {
	failed := map[*Phone]error{}
	if f.others.none() {
		return failed // they are all here, and start writes that down
	}
	var rooms []room
	var found map[string]string
	for _, p := range phones {
		if p.kept != nil {
			continue
		}
		at, known := f.homes.of(p.Name)
		to, wished, err := f.wish(p)
		if err != nil {
			failed[p] = err
			continue
		}
		if known && (!wished || to == at) {
			continue
		}
		if !known && !wished {
			if found == nil {
				found = f.find(ctx)
				rooms = f.rooms(ctx)
			}
			var exists bool
			if to, exists = found[p.Engine+" "+p.Name]; !exists {
				var fits bool
				if to, fits = f.roomiest(rooms, p); !fits {
					continue // this computer's tools say what is missing, and later another one may have it
				}
			}
		}
		if known {
			f.move(ctx, p, at, to)
		}
		if err := f.homes.set(p.Name, to); err != nil {
			failed[p] = err
		}
	}
	return failed
}

// wish is the computer that the setup asks for.
func (f *Fleet) wish(p *Phone) (computer string, wished bool, err error) {
	switch {
	case p.Computer == thisComputer, p.Engine == "redroid":
		return here, true, nil
	case p.Computer == "":
		return "", false, nil
	}
	id := f.others.called(p.Computer)
	if id == "" {
		return "", false, fmt.Errorf("no computer called %s is joined: join it, or choose another one for %s in the setup", p.Computer, p.Group)
	}
	return id, true, nil
}

// move switches a phone off where it was. What is on it stays there, so that
// nothing gets lost if somebody changes their mind.
func (f *Fleet) move(ctx context.Context, p *Phone, from, to string) {
	f.installed.Delete(p.Name)
	f.say(p, "moves from %s to %s, where it starts as a new phone", f.others.nameOf(from), f.others.nameOf(to))
	old := *p
	old.kept = &from
	if err := f.device(&old).Down(ctx, &old, false); err != nil && ctx.Err() == nil {
		f.say(p, "could not be switched off on %s: %v", f.others.nameOf(from), err)
	}
}

// find looks for phones that exist already although nobody wrote down where:
// those that an older version made, or that were removed from the setup.
func (f *Fleet) find(ctx context.Context) map[string]string {
	found := map[string]string{}
	for at, looked := range f.others.lookAt(ctx, f) {
		for engine, names := range looked.Names {
			for _, name := range names {
				found[engine+" "+name] = at
			}
		}
	}
	for _, engine := range engines {
		names, _ := f.names(ctx, engine) // a tool that fails here says why when a phone starts
		for _, name := range names {
			found[engine+" "+name] = here
		}
	}
	return found
}

// rooms lists the computers that can take phones, this one first.
func (f *Fleet) rooms(ctx context.Context) []room {
	states, _ := f.States(ctx)
	on := map[string]int{}
	for _, p := range f.c.phones {
		if s := states[p.Name]; s == On || s == Asleep {
			on[f.home(p)]++
		}
	}
	reserve := *f.c.Limits.MinFreePercent
	var out []room
	if m, err := f.memory(ctx); err == nil {
		out = append(out, room{at: here, name: computerName(), memoryMB: totalMemoryMB() * (m.FreePercent - reserve) / 100, cores: runtime.NumCPU(), on: on[here], runs: canRun(readiness(ctx))})
	}
	for _, r := range f.others.rooms(reserve) {
		r.on = on[r.at]
		out = append(out, r)
	}
	return out
}

// roomiest chooses where a new phone fits best, and takes the room. It fits
// nowhere if no computer has the tools for it.
func (f *Fleet) roomiest(rooms []room, p *Phone) (at string, fits bool) {
	need := needMB(p, f.c.Android)
	best := -1
	for i, r := range rooms {
		if r.runs[p.Platform] && (best < 0 || r.left(p, need) > rooms[best].left(p, need)) {
			best = i
		}
	}
	if best < 0 {
		return here, false
	}
	rooms[best].memoryMB -= need
	rooms[best].on++
	return rooms[best].at, true
}

// canRun tells which kinds of phones a computer has everything for.
func canRun(w Welcome) map[string]bool {
	return map[string]bool{"ios": w.IPhone.OK, "android": w.Android.OK, "web": w.Web.OK}
}

var errNoComputer = errors.New("this phone lives on another computer, which can't be asked from here")
