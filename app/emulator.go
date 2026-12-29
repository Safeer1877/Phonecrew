package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// emulatorDevice runs phones on Google's emulator, as copies of one light
// master (see master.go and disk.go). Android keeps the processor busy even when nobody uses
// it, so a phone that waits is put to sleep and wakes when it is used.
type emulatorDevice struct {
	androidDevice
	c                *Config
	tell             func(string)
	opening          sync.Mutex
	upMu             sync.Mutex
	upLocks          map[string]chan struct{}
	clockCallTimeout time.Duration
}

func newEmulator(c *Config, tell func(string)) *emulatorDevice {
	d := &emulatorDevice{c: c, tell: tell, upLocks: map[string]chan struct{}{}}
	d.androidDevice = androidDevice{serial: d.running, reach: d.answer}
	return d
}

func (d *emulatorDevice) lockUp(ctx context.Context, name string) (func(), error) {
	d.upMu.Lock()
	if d.upLocks == nil {
		d.upLocks = map[string]chan struct{}{}
	}
	ch := d.upLocks[name]
	if ch == nil {
		ch = make(chan struct{}, 1)
		d.upLocks[name] = ch
	}
	d.upMu.Unlock()
	select {
	case ch <- struct{}{}:
		return sync.OnceFunc(func() { <-ch }), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func emulatorSerial(port int) string { return fmt.Sprintf("emulator-%d", port) }

// note is what phonecrew writes down about an emulator, in a small file. The
// file does two more jobs: whoever uses the phone holds a lock on it, and its
// date tells when the phone was last used. Because it is a file, this also works
// between the page and a phonecrew command in Terminal.
type note struct {
	pid, port int
	status    string
}

const (
	noteExt    = ".emulator"
	noteBusy   = "starts"
	noteReady  = "ready"
	noteAsleep = "asleep"
)

func (d *emulatorDevice) runDir() string { return filepath.Join(d.c.dir, ".phonecrew", "run") }
func (d *emulatorDevice) noteFile(name string) string {
	return filepath.Join(d.runDir(), name+noteExt)
}

// note reads what is known about an emulator that is running. ok is false when
// it isn't.
func (d *emulatorDevice) note(name string) (n note, ok bool) {
	data, err := os.ReadFile(d.noteFile(name))
	if err != nil {
		return note{}, false
	}
	fmt.Sscan(string(data), &n.pid, &n.port, &n.status)
	// Computers reuse process numbers, so check that this one is still our emulator.
	if n.pid <= 1 || !strings.Contains(commandLine(n.pid), fmt.Sprintf("\x00-port\x00%d\x00", n.port)) {
		return note{}, false
	}
	return n, true
}

// write replaces the note in one go and always with the same length, so nobody
// ever reads half of it.
func (d *emulatorDevice) write(name string, n note) error {
	f, err := os.OpenFile(d.noteFile(name), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteAt(fmt.Appendf(nil, "%-10d %-5d %-6s\n", n.pid, n.port, n.status), 0)
	return errors.Join(err, f.Close())
}

// Names lists the phones that are on or have a disk.
func (d *emulatorDevice) Names(context.Context) ([]string, error) {
	var names []string
	for dir, ext := range map[string]string{d.runDir(): noteExt, d.avdHome(): ".ini"} {
		files, err := filepath.Glob(filepath.Join(dir, "*"+ext))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			names = append(names, strings.TrimSuffix(filepath.Base(f), ext))
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// Rename gives a phone to another name in the setup. It stays on, and keeps what
// is on it.
func (d *emulatorDevice) Rename(_ context.Context, from, to *Phone) error {
	was, is := d.c.deviceName(from), d.c.deviceName(to)
	files := [][2]string{{d.iniFile(was), d.iniFile(is)}, {d.noteFile(was), d.noteFile(is)}}
	var linked []string
	for _, f := range files {
		err := os.Link(f[0], f[1]) // unlike a move, never replaces another phone
		if errors.Is(err, os.ErrNotExist) {
			continue // it has no disk, or it is off
		}
		if err != nil {
			for _, l := range linked {
				os.Remove(l)
			}
			return err
		}
		linked = append(linked, f[1])
	}
	for _, f := range files {
		if err := os.Remove(f[0]); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// State doesn't ask the phone, which may be too busy to answer.
func (d *emulatorDevice) State(_ context.Context, p *Phone) (State, error) {
	n, _ := d.note(d.c.deviceName(p))
	switch n.status {
	case noteReady:
		return On, nil
	case noteAsleep:
		return Asleep, nil
	}
	return Off, nil
}

// hold keeps an emulator from falling asleep until the file is closed.
func (d *emulatorDevice) hold(ctx context.Context, name string) (*os.File, error) {
	return d.holdLock(ctx, name, false)
}

func (d *emulatorDevice) holdLock(ctx context.Context, name string, alone bool) (*os.File, error) {
	f, err := os.Open(d.noteFile(name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, errNotRunning
	}
	if err != nil {
		return nil, err
	}
	for {
		err := lockFile(f, alone)
		if err == errLocked { // it is just falling asleep or waking up
			err = pause(ctx, 20*time.Millisecond)
			if err == nil {
				continue
			}
		}
		if err != nil {
			f.Close()
			return nil, err
		}
		return f, nil
	}
}

func (d *emulatorDevice) Use(ctx context.Context, p *Phone) (func(), error) {
	name := d.c.deviceName(p)
	for {
		held, err := d.hold(ctx, name)
		if err != nil {
			return nil, err
		}
		n, ok := d.note(name)
		if !ok {
			held.Close()
			return nil, errNotRunning
		}
		if n.status != noteAsleep {
			return sync.OnceFunc(func() {
				now := time.Now()
				os.Chtimes(d.noteFile(name), now, now)
				held.Close()
			}), nil
		}
		// Release shared lock before taking exclusive lock in wake to avoid upgrade deadlock.
		held.Close()
		if err := d.wake(ctx, p); err != nil {
			return nil, err
		}
	}
}

func (d *emulatorDevice) wake(ctx context.Context, p *Phone) error {
	name := d.c.deviceName(p)
	if n, ok := d.note(name); !ok {
		return errNotRunning
	} else if n.status != noteAsleep {
		return nil
	}
	excl, err := d.holdLock(ctx, name, true)
	if err != nil {
		return err
	}
	defer excl.Close()
	n, ok := d.note(name)
	if !ok {
		return errNotRunning
	}
	if n.status != noteAsleep {
		return nil
	}
	serial := emulatorSerial(n.port)
	if err := console(ctx, serial, "avd", "resume"); err != nil {
		return err
	}
	if err := d.answer(ctx, p, serial); err != nil {
		return err
	}
	if err := d.setClock(ctx, name, serial); err != nil {
		return err
	}
	// adb forgets the way to the relay if it lost sight of the phone meanwhile.
	if err := d.Connect(ctx, p); err != nil {
		return err
	}
	n.status = noteReady
	return d.write(name, n)
}

// Sleep stops a phone's processor when nobody has used the phone for a while.
// It keeps its memory and continues where it was. It tells whether the phone
// went to sleep now.
func (d *emulatorDevice) Sleep(ctx context.Context, p *Phone, unused time.Duration) (bool, error) {
	name := d.c.deviceName(p)
	f, err := os.Open(d.noteFile(name))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	if err := lockFile(f, true); err != nil {
		return false, nil // in use
	}
	info, err := f.Stat()
	n, ok := d.note(name)
	if err != nil || !ok || n.status != noteReady || time.Since(info.ModTime()) < unused {
		return false, err
	}
	// Write it down first: if phonecrew ends here, the next use wakes the phone.
	n.status = noteAsleep
	if err := d.write(name, n); err != nil {
		return false, err
	}
	if err := console(ctx, emulatorSerial(n.port), "avd", "pause"); err != nil {
		console(context.WithoutCancel(ctx), emulatorSerial(n.port), "avd", "resume")
		n.status = noteReady
		return false, errors.Join(err, d.write(name, n))
	}
	return true, nil
}

// console gives an order to the emulator itself, not to the phone inside it.
func console(ctx context.Context, serial string, order ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := adb(ctx, serial, append([]string{"emu"}, order...)...)
	if err == nil && strings.Contains(out, "KO") {
		err = fmt.Errorf("the emulator refused %s: %s", strings.Join(order, " "), strings.TrimSpace(out))
	}
	return err
}

// Capture never wakes a phone, and doesn't count as using it.
func (d *emulatorDevice) Capture(ctx context.Context, p *Phone) ([]byte, error) {
	name := d.c.deviceName(p)
	held, err := d.hold(ctx, name)
	if err != nil {
		return nil, err
	}
	defer held.Close()
	if n, _ := d.note(name); n.status != noteReady {
		return nil, errNotRunning
	}
	return d.androidDevice.Capture(ctx, p)
}

func (d *emulatorDevice) Up(ctx context.Context, p *Phone) error {
	name := d.c.deviceName(p)
	unlock, err := d.lockUp(ctx, name)
	if err != nil {
		return err
	}
	defer unlock()
	n, on := d.note(name)
	if on && n.status != noteBusy {
		done, err := d.Use(ctx, p)
		if err != nil {
			return err
		}
		defer done()
		return d.Connect(ctx, p)
	}
	switch {
	case on: // somebody else is starting it
		err = d.booted(ctx, name, n.port, nil)
	case d.keeps():
		n, err = d.openOwn(ctx, p)
	default:
		n, err = d.openCopy(ctx, p)
	}
	if err != nil {
		return err
	}
	if err := d.setClock(ctx, name, emulatorSerial(n.port)); err != nil {
		if !on {
			d.abortStart(name, n, nil)
		}
		return err
	}
	n.status = noteReady
	if err := d.write(name, n); err != nil {
		if !on {
			d.abortStart(name, n, nil)
		}
		return err
	}
	if err := d.Connect(ctx, p); err != nil {
		if !on {
			d.abortStart(name, n, nil)
		}
		return err
	}
	return nil
}

// abortStart stops an emulator started by this call and removes its note even if
// the caller's context was cancelled.
func (d *emulatorDevice) abortStart(name string, n note, exited <-chan struct{}) {
	if n.pid > 1 {
		_ = endNow(n.pid)
	}
	if exited != nil {
		select {
		case <-exited:
		case <-time.After(2 * time.Second):
		}
	} else {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = d.gone(cleanCtx, name)
		cancel()
	}
	_ = os.Remove(d.noteFile(name))
}

// openCopy starts a phone that forgets everything when it closes: a second look
// at the running master, as it was saved.
func (d *emulatorDevice) openCopy(ctx context.Context, p *Phone) (n note, err error) {
	name := d.c.deviceName(p)
	var w way
	if err := d.master(ctx, p.Slot, func(chosen way) error { w = chosen; return nil }); err != nil {
		return note{}, err
	}
	n, exited, err := d.start(name, masterAVD, p.Slot, w, "-read-only")
	if err != nil {
		return note{}, err
	}
	if err := d.booted(ctx, name, n.port, exited); err != nil {
		d.abortStart(name, n, exited)
		return note{}, err
	}
	if err := d.first(ctx, name, n); err != nil {
		d.abortStart(name, n, exited)
		return note{}, err
	}
	return n, nil
}

const defaultClockCallLimit = 10 * time.Second

// setClock makes sure that a phone knows the time. It continues from the moment
// it was saved or fell asleep. The emulator should correct the clock itself; if
// it didn't, set it, or where phones are locked, ask Android to get the time
// from the internet.
func (d *emulatorDevice) setClock(ctx context.Context, name, serial string) error {
	limit := d.clockCallTimeout
	if limit <= 0 {
		limit = defaultClockCallLimit
	}
	runADB := func(args ...string) (string, error) {
		execOnce := func() (string, error) {
			cctx, cancel := context.WithTimeout(ctx, limit)
			defer cancel()
			return adb(cctx, serial, args...)
		}
		out, err := execOnce()
		if err != nil && ctx.Err() == nil && adbLostRE.MatchString(err.Error()) {
			if _, ok := d.note(name); !ok {
				return "", errNotRunning
			}
			if waitErr := waitFor(ctx, "the phone's answer", adbPatience, func() (bool, error) {
				if adbReady(ctx, serial) {
					return true, nil
				}
				if _, ok := d.note(name); !ok {
					return false, errNotRunning
				}
				return false, nil
			}); waitErr != nil {
				return "", waitErr
			}
			return execOnce()
		}
		return out, err
	}
	right := func() (bool, error) {
		out, err := runADB("shell", "date", "+%s")
		if err != nil {
			return false, err
		}
		phone, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
		return err == nil && abs(time.Since(time.Unix(phone, 0)).Seconds()) < 5, err
	}
	if ok, err := right(); ok || err != nil {
		return err
	}
	if _, err := runADB("shell", "su", "0", "date", fmt.Sprintf("@%d", time.Now().Unix())); err != nil {
		runADB("shell", "cmd", "network_time_update_service", "force_refresh")
	}
	if waitFor(ctx, "setting the clock", clockLimit, right) != nil {
		d.tell("Warning: the clock of " + name + " is wrong. Logins and times in your app may fail on it.")
	}
	return ctx.Err()
}

// booted waits until Android has started.
func (d *emulatorDevice) booted(ctx context.Context, name string, port int, exited <-chan struct{}) error {
	err := waitFor(ctx, "starting Android", bootLimit, func() (bool, error) {
		select {
		case <-exited:
			return false, &closedError{"the emulator", emulatorProblem(d.logFile(name)), d.logFile(name)}
		default:
			return adbReady(ctx, emulatorSerial(port)), nil
		}
	})
	var closed *closedError
	if err != nil && !errors.As(err, &closed) && ctx.Err() == nil {
		return &bootTimeoutError{err: err, log: d.logFile(name)}
	}
	return err
}

// bootTimeoutError tells that an emulator stayed running without finishing boot.
type bootTimeoutError struct {
	err error
	log string
}

func (e *bootTimeoutError) Error() string { return e.err.Error() }
func (e *bootTimeoutError) Unwrap() error { return e.err }

// closedError tells that an emulator or a browser closed while its phone started.
type closedError struct{ who, problem, log string }

func (e *closedError) Error() string {
	return fmt.Sprintf("%s closed while starting: %s (more in %s)", e.who, e.problem, e.log)
}

// emulatorProblem finds the first complaint in an emulator's log, or its last line.
func emulatorProblem(file string) string {
	data, _ := os.ReadFile(file)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	for _, line := range lines {
		for _, level := range []string{"FATAL", "ERROR"} {
			if rest, ok := strings.CutPrefix(line, level); ok {
				return strings.TrimLeft(rest, " |:")
			}
		}
	}
	return lines[len(lines)-1]
}

var emulatorVersionRE = regexp.MustCompile(`Android emulator version (\d[\d.]*\d)`)

// emulatorVersion reads the version from an emulator's log, if it says one.
func emulatorVersion(file string) string {
	data, _ := os.ReadFile(file)
	if v := emulatorVersionRE.FindSubmatch(data); v != nil {
		return string(v[1])
	}
	return ""
}

func (d *emulatorDevice) logFile(name string) string {
	return filepath.Join(d.c.dir, ".phonecrew", "logs", name+".log")
}

// emulatorFeatures changes what Google's emulator does by default.
//   - Without WiFiPacketStream each phone gets its own Wi-Fi. With it, all copies
//     join one network as the same phone, and only one of them gets through.
//   - Bluetooth and Uwb would start one more program and serve no test here.
var emulatorFeatures = []string{"-feature", "-WiFiPacketStream", "-feature", "-BluetoothEmulation", "-feature", "-Uwb"}

// A way is one of the ways to start the emulator. The master and its copies must
// use the same one.
type way struct {
	name   string   // stable name saved on disk and in the master stamp
	args   []string // which chip draws, and where the memory is kept
	costs  string   // compared to the first way, for people
	stock  bool     // leave Google's network services as they are
	memory int      // at least this much, in MB
	plain  bool     // like Android Studio does it, with a window and the original's settings
}

// resolveWay maps a saved strategy name (or legacy positional index) to a way.
func resolveWay(ways []way, saved string) (int, bool) {
	saved = strings.TrimSpace(saved)
	if saved == "" || len(ways) == 0 {
		return 0, false
	}
	for i, w := range ways {
		if w.name == saved {
			return i, true
		}
	}
	if idx, err := strconv.Atoi(saved); err == nil && idx >= 0 && idx < len(ways) {
		return idx, true
	}
	return 0, false
}

// ways lists them, lightest first. Which ones work depends on the version of the
// emulator, on the computer's system and on its graphics chip, so the first
// start tries them in this order (see master).
func (d *emulatorDevice) ways() []way {
	chip := "auto"
	if runtime.GOOS == "darwin" {
		// Without a window the emulator would draw with the processor, which is
		// several times slower than the Mac's graphics chip.
		chip = "host"
	}
	const processor = "swiftshader_indirect"
	const sharedMemory = "QuickbootFileBacked"
	const draws, own = "the processor draws the screens, which is slower", "every phone needs its own memory, so fewer fit"
	const enough = 2560 // from here the emulator doesn't treat a phone as a small one
	// A phone with its own disk starts from there, so no memory is saved or shared.
	alone := []string{"-gpu", chip, "-feature", "-" + sharedMemory}
	// Vulkan runs through one more layer on a Mac. Google names doing without it as
	// a way around trouble with graphics.
	const noVulkan = "phones draw without Vulkan, which a few games need"
	// Each way gives up one more thing that Phonecrew does differently from
	// Android Studio. The last one gives up all of them.
	ways := []way{
		{name: "default", args: alone},
		{name: "stock", args: alone, stock: true, costs: "the emulator's own network services run too"},
		{name: "no-vulkan", args: slices.Concat(alone, []string{"-feature", "-Vulkan"}), stock: true, costs: noVulkan},
		{name: "more-memory", args: alone, stock: true, memory: enough, costs: "every Android phone takes about twice the memory, so fewer fit"},
		{name: "software-gpu", args: []string{"-gpu", processor, "-feature", "-" + sharedMemory}, costs: draws},
		{name: "plain", args: []string{"-gpu", chip}, stock: true, memory: enough, plain: true, costs: "as Android Studio does it, with a window for every phone and twice the memory, so fewer fit"},
	}
	if !d.keeps() {
		// Copies can share the memory of the saved master, and use more only for
		// what they change. Google switches that off with the words "stability issues".
		ways = []way{
			{name: "shared", args: []string{"-gpu", chip, "-feature", sharedMemory}},
			{name: "shared-software-gpu", args: []string{"-gpu", processor, "-feature", sharedMemory}, costs: draws},
			{name: "own-memory", args: alone, costs: own},
			{name: "own-memory-software-gpu", args: []string{"-gpu", processor, "-feature", "-" + sharedMemory}, costs: draws + ", and " + own},
		}
	}
	// The setup may have chosen already.
	return slices.DeleteFunc(ways, func(w way) bool {
		return slices.Contains(d.c.Android.ExtraArgs, "-gpu") && w.args[1] == processor
	})
}

// lastPort is the last one where Android's own tools look for emulators.
const lastPort = 5584

// portsGiven are the ports of emulators that began a moment ago and don't listen
// yet. A computer can run phones for two setups, its own and another one's.
var portsGiven = struct {
	sync.Mutex
	to map[int]portGiven
}{to: map[int]portGiven{}}

type portGiven struct {
	name string
	at   time.Time
}

// freePort gives a phone the port of its place in the setup, or else any other.
// A phone from an earlier setup, or one opened in Android Studio, may be there.
func (d *emulatorDevice) freePort(name string, slot int) (int, error) {
	taken := map[int]bool{}
	names, err := d.Names(context.Background())
	if err != nil {
		return 0, err
	}
	for _, name := range names {
		n, _ := d.note(name)
		taken[n.port] = true
	}
	portsGiven.Lock()
	defer portsGiven.Unlock()
	for port, to := range portsGiven.to {
		if to.name != name && time.Since(to.at) < time.Minute {
			taken[port] = true
		}
	}
	first := d.c.Android.FirstPort
	ports := []int{first + 2*slot}
	for p := first; p <= lastPort; p += 2 {
		ports = append(ports, p)
	}
	for _, p := range ports {
		if taken[p] {
			continue
		}
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", p), time.Second)
		if err != nil {
			portsGiven.to[p] = portGiven{name, time.Now()}
			return p, nil
		}
		conn.Close()
	}
	return 0, errors.New("Android's tools have no place for another emulator: switch off some Android phones, also the ones in Android Studio")
}

// start opens an emulator on an AVD, which is a disk's or the master's, and
// returns a channel that closes when the emulator does.
func (d *emulatorDevice) start(name, avd string, slot int, w way, more ...string) (n note, exited <-chan struct{}, err error) {
	d.opening.Lock() // so two phones never pick the same port
	defer d.opening.Unlock()
	port, err := d.freePort(name, slot)
	if err != nil {
		return note{}, nil, err
	}
	a := d.c.Android
	args := slices.Concat([]string{"-avd", avd, "-port", strconv.Itoa(port), "-no-audio", "-no-boot-anim", "-no-metrics"}, w.args, more)
	if !w.stock {
		args = append(args, emulatorFeatures...)
	}
	if w.memory > a.MemoryMB {
		args = append(args, "-memory", strconv.Itoa(w.memory))
	} else if a.MemoryMB < 2560 {
		// Without this, the emulator quietly raises small sizes to 2560 MB.
		args = append(args, "-lowram")
	}
	if !a.Show && !w.plain {
		args = append(args, "-no-window")
	}
	for _, f := range []string{d.logFile(name), d.noteFile(name)} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			return note{}, nil, err
		}
	}
	logf, err := os.Create(d.logFile(name))
	if err != nil {
		return note{}, nil, err
	}
	defer logf.Close()
	cmd := exec.Command("emulator", append(args, a.ExtraArgs...)...)
	cmd.Env = append(os.Environ(), "ANDROID_AVD_HOME="+d.avdHome())
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = outliving() // keeps running after phonecrew ends
	if err := cmd.Start(); err != nil {
		return note{}, nil, err
	}
	gone := make(chan struct{})
	go func() {
		cmd.Wait()
		portsGiven.Lock()
		if portsGiven.to[port].name == name {
			delete(portsGiven.to, port)
		}
		portsGiven.Unlock()
		close(gone)
	}()
	n = note{cmd.Process.Pid, port, noteBusy}
	if err := d.write(name, n); err != nil {
		cmd.Process.Kill() // without a note, nothing could close it later
		return note{}, nil, err
	}
	return n, gone, nil
}

// running finds a phone's emulator. The port comes from the note, because the
// fleet file may have changed since.
func (d *emulatorDevice) running(_ context.Context, p *Phone) (string, error) {
	n, ok := d.note(d.c.deviceName(p))
	if !ok {
		return "", errNotRunning
	}
	return emulatorSerial(n.port), nil
}

// answer gives a busy phone time. Only a phone whose emulator is gone counts as
// switched off.
func (d *emulatorDevice) answer(ctx context.Context, p *Phone, serial string) error {
	return waitFor(ctx, "the phone's answer", adbPatience, func() (bool, error) {
		if adbReady(ctx, serial) {
			return true, nil
		}
		_, err := d.running(ctx, p)
		return false, err
	})
}

// Down closes the emulator. What is on the phone stays on its disk.
func (d *emulatorDevice) Down(ctx context.Context, p *Phone, erase bool) error {
	name := d.c.deviceName(p)
	if err := d.stop(ctx, name); err != nil || !erase {
		return err
	}
	return d.eraseDisk(name)
}

// copiesMaster tells whether a running emulator only looks at the master.
func copiesMaster(n note) bool {
	return strings.Contains(commandLine(n.pid), "\x00-avd\x00"+masterAVD+"\x00")
}

func (d *emulatorDevice) stop(ctx context.Context, name string) error {
	held, err := d.hold(ctx, name)
	if err == nil {
		defer held.Close()
	}
	if n, ok := d.note(name); ok {
		if n.status == noteAsleep { // it can't close in its sleep
			console(ctx, emulatorSerial(n.port), "avd", "resume")
		}
		if n.status != noteBusy && !copiesMaster(n) {
			d.powerOff(ctx, name, n)
		}
		// Ask politely first; the emulator may be too stuck to listen.
		if _, on := d.note(name); on {
			console(ctx, emulatorSerial(n.port), "kill")
		}
		if err := d.gone(ctx, name); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := endNow(n.pid); err != nil {
				return err
			}
			if err := d.gone(ctx, name); err != nil {
				return err
			}
		}
	}
	held.Close() // Windows keeps a file for as long as it is open
	if err := os.Remove(d.noteFile(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (d *emulatorDevice) gone(ctx context.Context, name string) error {
	return waitFor(ctx, "closing the emulator", closeLimit, func() (bool, error) {
		_, ok := d.note(name)
		return !ok, nil
	})
}

var closeLimit, clockLimit = 30 * time.Second, 15 * time.Second
