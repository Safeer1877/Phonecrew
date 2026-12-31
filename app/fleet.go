package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Fleet runs commands on many phones at once.
type Fleet struct {
	c       *Config
	tell    Report
	devices map[string]Device // by engine
	boots   chan struct{}     // starting phones take turns here, whoever starts them

	installed  *sync.Map // which build of the app each phone has, by phone name
	memory     func(context.Context) (Memory, error)
	totalMem   func() int
	disk       func(dir string) (freeMB int, err error)
	admit      *admission // pointer so reportingTo shallow copies share pending reservations
	relay      *Relay     // set when somebody else keeps the relay open
	anyway     bool       // start phones even when memory is low
	live       lender     // connections to phones that the page keeps, nil without a page
	rec        *recorder  // writes down what scripts do, nil when nobody wants to know
	homes      *homes     // which computer each phone lives on
	others     *helpers   // the computers that run phones for this one, nil without a page
	serverPort int
}

type admission struct {
	mu            sync.Mutex
	pendingMemMB  int
	pendingDiskMB int
}

// Report tells the person what happened on a phone, or in general when p is nil.
type Report func(p *Phone, text string)

// printTo reports in a terminal.
func printTo(w io.Writer) Report {
	var mu sync.Mutex
	return func(p *Phone, text string) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintln(w, reportLine(p, text))
	}
}

func reportLine(p *Phone, text string) string {
	if p == nil {
		return text
	}
	return fmt.Sprintf("%-20s %s", p.Name, text)
}

// engines lists every kind of phone.
var engines = []string{"ios", "emulator", "redroid", "web"}

func NewFleet(c *Config, tell Report) *Fleet {
	general := func(text string) { tell(nil, text) }
	return &Fleet{c: c, tell: tell, memory: readMemory, totalMem: totalMemoryMB, disk: freeDiskMB, admit: &admission{}, installed: &sync.Map{}, homes: loadHomes(c.dir), boots: make(chan struct{}, c.Limits.BootTogether),
		devices: map[string]Device{"ios": newIOS(c, general), "emulator": newEmulator(c, general), "redroid": newRedroid(c), "web": newWeb(c)}}
}

// reportingTo is the same fleet for one job, which wants to hear only its own news.
func (f *Fleet) reportingTo(tell Report) *Fleet {
	one := *f
	one.tell = tell
	return &one
}

func (f *Fleet) say(p *Phone, format string, args ...any) { f.tell(p, fmt.Sprintf(format, args...)) }

func (f *Fleet) device(p *Phone) Device {
	if at := f.home(p); at != here {
		return f.others.device(f, at, p.Engine)
	}
	return f.devices[p.Engine]
}

// with does something on a phone, and keeps the phone awake meanwhile.
func (f *Fleet) with(ctx context.Context, p *Phone, do func(Device) error) error {
	d := f.device(p)
	done, err := d.Use(ctx, p)
	if err != nil {
		return err
	}
	defer done()
	return do(d)
}

// each runs do on every phone, as many at a time as there is room for in its
// lane. One phone failing doesn't stop the others.
func (f *Fleet) each(ctx context.Context, phones []*Phone, lane lanes, do func(*Phone) error) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed, reasons := 0, map[string]bool{}
	waiting := map[chan struct{}][]*Phone{}
	for _, p := range phones {
		slots := lane(p)
		waiting[slots] = append(waiting[slots], p)
	}
	for slots, phones := range waiting {
		wg.Go(func() {
			for _, p := range phones {
				if ctx.Err() != nil {
					return
				}
				select {
				case slots <- struct{}{}:
				case <-ctx.Done():
					return
				}
				if ctx.Err() != nil {
					<-slots
					return
				}
				wg.Go(func() {
					defer func() { <-slots }()
					if err := do(p); err != nil {
						f.say(p, "FAILED: %v", err)
						mu.Lock()
						failed++
						reasons[err.Error()] = true
						mu.Unlock()
					}
				})
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if failed == 0 {
		return nil
	}
	why := ""
	if len(reasons) == 1 { // the same for all of them, so it is worth saying once more
		why = ": " + slices.Collect(maps.Keys(reasons))[0]
	}
	return fmt.Errorf("%d of %d phones failed%s", failed, len(phones), why)
}

// slots makes room for n phones at a time.
func slots(n int) chan struct{} { return make(chan struct{}, max(1, n)) }

// lanes says which phones wait for each other.
type lanes func(*Phone) chan struct{}

// together lets n phones of all do something at a time.
func together(n int) lanes {
	room := slots(n)
	return func(*Phone) chan struct{} { return room }
}

// perComputer lets n phones of each computer do it, so nobody waits for a slow one.
func (f *Fleet) perComputer(n int) lanes {
	rooms := map[string]chan struct{}{}
	return func(p *Phone) chan struct{} {
		at := f.home(p)
		if rooms[at] == nil {
			rooms[at] = slots(n)
		}
		return rooms[at]
	}
}

// starting is where phones take turns to start.
func (f *Fleet) starting(p *Phone) chan struct{} {
	if at := f.home(p); at != here {
		return f.others.boots(at, f.c.Limits.BootTogether)
	}
	return f.boots
}

// quick is how many phones do short things at the same time.
const quick = 4

var errLowMemory = errors.New("not started, this computer is low on memory")

func (f *Fleet) checkMemory(ctx context.Context) error {
	return f.checkMemoryWithPending(ctx, 0)
}

func (f *Fleet) checkMemoryWithPending(ctx context.Context, pendingMB int) error {
	limit := *f.c.Limits.MinFreePercent
	if limit == 0 || f.anyway {
		return nil
	}
	m, err := f.memory(ctx)
	if err != nil {
		return fmt.Errorf("%w (set limits.min_free_percent: 0 to skip this check)", err)
	}
	if m.Pressure >= urgent {
		return fmt.Errorf("%w (the Mac says it is about to run out)", errLowMemory)
	}
	freePercent := m.FreePercent
	if pendingMB > 0 && f.totalMem != nil {
		if total := f.totalMem(); total > 0 {
			freePercent = (total*m.FreePercent/100 - pendingMB) * 100 / total
		}
	}
	if freePercent < limit {
		return fmt.Errorf("%w (%d%% free, limit %d%%)", errLowMemory, freePercent, limit)
	}
	return nil
}

// minDiskMB is what has to be free before a phone starts. A phone that finds the
// disk full in the middle of its work can lose what is on it.
const minDiskMB = 4 << 10

func needDiskMB(p *Phone) int {
	switch p.Engine {
	case "ios", "emulator":
		return 1024
	default:
		return 256
	}
}

func (f *Fleet) checkDisk() error {
	return f.checkDiskWithPending(0)
}

func (f *Fleet) checkDiskWithPending(pendingMB int) error {
	free, err := f.disk(f.c.dir)
	if err != nil || free-pendingMB >= minDiskMB {
		return err
	}
	return fmt.Errorf("not started, this computer's disk is almost full (%.1f GB free, phones need %d GB to be safe)", float64(free-pendingMB)/1024, minDiskMB>>10)
}

// reserve serializes memory/disk admission and holds a pending reservation
// until the phone finishes starting.
func (f *Fleet) reserve(ctx context.Context, p *Phone) (func(), error) {
	if f.admit == nil {
		if err := errors.Join(f.checkMemory(ctx), f.checkDisk()); err != nil {
			return nil, err
		}
		return func() {}, nil
	}
	memMB := needMB(p, f.c.Android)
	diskMB := needDiskMB(p)
	f.admit.mu.Lock()
	defer f.admit.mu.Unlock()
	if err := errors.Join(f.checkMemoryWithPending(ctx, f.admit.pendingMemMB), f.checkDiskWithPending(f.admit.pendingDiskMB)); err != nil {
		return nil, err
	}
	f.admit.pendingMemMB += memMB
	f.admit.pendingDiskMB += diskMB
	return sync.OnceFunc(func() {
		f.admit.mu.Lock()
		f.admit.pendingMemMB -= memMB
		f.admit.pendingDiskMB -= diskMB
		f.admit.mu.Unlock()
	}), nil
}

// bringLimit covers creating and starting a phone, and then installing its app.
// Without it, one stuck phone would hold up the whole fleet forever.
const bringLimit = 15 * time.Minute

// masterLimit comes on top for the first Android phones of a computer. One makes
// the master, in up to six ways, and the others wait for it.
const masterLimit = 45 * time.Minute

// start switches a phone on.
func (f *Fleet) start(ctx context.Context, p *Phone) error {
	limit := bringLimit
	if p.Engine == "emulator" {
		limit += masterLimit
	}
	within, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	err := f.device(p).Up(within, p)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return fmt.Errorf("it didn't start within %s", limit)
	}
	if _, known := f.homes.of(p.Name); err == nil && !known && p.kept == nil && f.others != nil && f.others.none() {
		return f.homes.set(p.Name, here) // for when another computer joins
	}
	return err
}

// bring starts one phone and installs its app.
func (f *Fleet) bring(ctx context.Context, p *Phone) error {
	looking, looked := context.WithTimeout(ctx, bringLimit)
	state, err := f.device(p).State(looking, p)
	looked()
	if err != nil {
		return err
	}
	var release func()
	if state == Off {
		f.installed.Delete(p.Name)
		if f.home(p) == here { // others look for themselves
			if release, err = f.reserve(ctx, p); err != nil {
				return err
			}
		}
	}
	err = f.start(ctx, p)
	if release != nil {
		release()
	}
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, bringLimit)
	defer cancel()
	if at := loadPlace(f.c.dir, p.Name); at != nil && state == Off {
		if err := f.with(ctx, p, func(d Device) error { return locate(ctx, d, p, *at) }); err != nil {
			f.say(p, "could not be put back at %s: %v", *at, err)
		}
	}
	if p.App.Path == "" {
		return nil
	}
	build, err := buildOf(p.App.Path)
	if err != nil {
		return err
	}
	if has, _ := f.installed.Load(p.Name); has == build {
		return nil
	}
	return f.install(ctx, p)
}

func (f *Fleet) install(ctx context.Context, p *Phone) error {
	build, err := buildOf(p.App.Path)
	if err != nil {
		return err
	}
	if err := f.with(ctx, p, func(d Device) error { return d.Install(ctx, p) }); err != nil {
		return err
	}
	f.installed.Store(p.Name, build)
	return nil
}

// buildOf changes whenever an app is built again. It is an .apk file, or a
// folder for iPhone apps.
func buildOf(path string) (string, error) {
	files, size, newest := 0, int64(0), time.Time{}
	err := filepath.WalkDir(path, func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		files++
		size += info.Size()
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("the app is not at %s any more: build it again, or choose it again in the setup", path)
	}
	return fmt.Sprintf("%s %d %d %d", path, files, size, newest.UnixNano()), err
}

// launch opens the app from the setup. When that fails although the app was
// installed earlier, somebody may have removed it, so it is installed again.
func (f *Fleet) launch(ctx context.Context, p *Phone) error {
	open := func() error {
		return f.with(ctx, p, func(d Device) error {
			if p.App.website() {
				return d.OpenURL(ctx, p, f.c.own(p, p.App.Web))
			}
			return d.Launch(ctx, p)
		})
	}
	err := open()
	if err == nil || p.App.Path == "" || ctx.Err() != nil {
		return err
	}
	if f.install(ctx, p) != nil {
		return err
	}
	return open()
}

// alternate mixes iPhones and Android phones, so that the first two phones make
// both masters at the same time instead of one after the other.
func alternate(phones []*Phone) []*Phone {
	kinds := map[string][]*Phone{}
	for _, p := range phones {
		kinds[p.Platform] = append(kinds[p.Platform], p)
	}
	var out []*Phone
	out = append(out, kinds["web"]...) // they start within a second
	for a, b := kinds["ios"], kinds["android"]; len(a)+len(b) > 0; {
		for _, kind := range []*[]*Phone{&a, &b} {
			if len(*kind) > 0 {
				out = append(out, (*kind)[0])
				*kind = (*kind)[1:]
			}
		}
	}
	return out
}

// Up starts the phones and installs the app, and opens it if asked to.
func (f *Fleet) Up(ctx context.Context, phones []*Phone, open bool) error {
	if m, err := f.memory(ctx); err == nil && m.Pressure == filled {
		f.say(nil, "The memory is already well used. Phones start, but closing apps you don't need leaves room for more of them.")
	}
	ctx = batch(ctx)
	homeless := f.settle(ctx, phones)
	return f.each(ctx, alternate(phones), f.starting, func(p *Phone) error {
		if err := homeless[p]; err != nil {
			return err
		}
		start := time.Now()
		f.say(p, "starting")
		if err := f.bring(ctx, p); err != nil {
			return err
		}
		if open && !p.App.none() {
			if err := f.launch(ctx, p); err != nil {
				return err
			}
		}
		f.say(p, "ready in %s", time.Since(start).Round(time.Second))
		return nil
	})
}

func (f *Fleet) Down(ctx context.Context, phones []*Phone, erase bool) error {
	return f.each(ctx, phones, f.perComputer(quick), func(p *Phone) error {
		f.installed.Delete(p.Name)
		if err := f.device(p).Down(ctx, p, erase); err != nil {
			return err
		}
		if erase {
			if p.kept == nil { // it may live anywhere next time
				if err := f.homes.forget(p.Name); err != nil {
					return err
				}
			}
			f.say(p, "off and erased")
		} else {
			f.say(p, "off")
		}
		return nil
	})
}

// leftovers finds phones of this fleet that still exist although the fleet
// file no longer lists them, for example after a count was lowered, or although
// they moved to another computer.
func (f *Fleet) leftovers(ctx context.Context) ([]*Phone, error) {
	listed := map[string]bool{}
	for _, p := range f.c.phones {
		listed[f.home(p)+" "+p.Engine+" "+p.Name] = true
	}
	var out []*Phone
	add := func(at, engine, name string) {
		platform := "android"
		if engine == "ios" || engine == "web" {
			platform = engine
		}
		if !listed[at+" "+engine+" "+name] {
			out = append(out, &Phone{Name: name, Group: "-", Platform: platform, Engine: engine, kept: &at})
		}
	}
	for _, engine := range engines {
		names, err := f.names(ctx, engine)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			add(here, engine, name)
		}
	}
	for at, looked := range f.others.lookAt(ctx, f) {
		for engine, names := range looked.Names {
			for _, name := range names {
				add(at, engine, name)
			}
		}
	}
	return out, nil
}

// names lists the phones of one kind that this fleet has on this computer.
func (f *Fleet) names(ctx context.Context, engine string) ([]string, error) {
	all, err := f.devices[engine].Names(ctx)
	var out []string
	for _, n := range all {
		if name, ours := strings.CutPrefix(n, f.c.devicePrefix()); ours {
			out = append(out, name)
		}
	}
	return out, err
}

// Rename keeps the phones of a group that got another name. Engines that can't
// do that start new phones.
func (f *Fleet) Rename(ctx context.Context, from, to *Phone) error {
	d, ok := f.device(from).(interface {
		Rename(ctx context.Context, from, to *Phone) error
	})
	if !ok || from.Engine != to.Engine {
		return nil
	}
	if err := d.Rename(ctx, from, to); err != nil {
		return err
	}
	return f.homes.rename(from.Name, to.Name)
}

// EraseMasters deletes what new phones are copied from.
func (f *Fleet) EraseMasters(ctx context.Context) error {
	var err error
	for _, engine := range engines {
		if d, ok := f.devices[engine].(interface{ EraseMasters(context.Context) error }); ok {
			err = errors.Join(err, d.EraseMasters(ctx))
		}
	}
	return errors.Join(err, f.others.eraseMasters(ctx, f))
}

// States tells which phones are on. Phones it can't tell about are left out.
func (f *Fleet) States(ctx context.Context) (map[string]State, error) {
	states, failed := map[string]State{}, map[string]error{}
	far := f.others.lookAt(ctx, f)
	for _, p := range f.c.phones {
		if at := f.home(p); at != here {
			if looked, there := far[at]; !there {
				states[p.Name] = Away
			} else if state, known := looked.States[p.Name]; known {
				states[p.Name] = state
			}
			continue
		}
		if failed[p.Engine] != nil {
			continue // the same tool would fail again
		}
		state, err := f.device(p).State(ctx, p)
		if err != nil {
			failed[p.Engine] = err
			continue
		}
		states[p.Name] = state
	}
	return states, errors.Join(slices.Collect(maps.Values(failed))...)
}

// Sleep lets phones sleep that nobody has used for a while, where that saves
// something. It tells whether any did.
func (f *Fleet) Sleep(ctx context.Context, phones []*Phone, unused time.Duration) (any bool, err error) {
	for _, p := range phones {
		d, ok := f.device(p).(interface {
			Sleep(context.Context, *Phone, time.Duration) (bool, error)
		})
		if !ok {
			continue
		}
		slept, serr := d.Sleep(ctx, p, unused)
		any, err = any || slept, errors.Join(err, serr)
	}
	return any, err
}

func (f *Fleet) Status(ctx context.Context, phones []*Phone) error {
	for _, p := range phones {
		if !p.IP.IsValid() {
			f.say(p, "%-8s no longer in the fleet file, `phonecrew down --erase` removes it", p.Platform)
			continue
		}
		state, err := f.device(p).State(ctx, p)
		if err != nil {
			state = State(err.Error())
		}
		where := ""
		if !f.others.none() {
			where = ", " + f.others.nameOf(f.home(p))
		}
		f.say(p, "%-8s %-15s %-22s %s%s", p.Platform, p.IP, p.BackendURL(), state, where)
	}
	return ctx.Err()
}
