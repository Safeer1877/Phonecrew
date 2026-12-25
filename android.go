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
	"syscall"
	"time"
)

var errNotRunning = errors.New("not running, start it with `phonecrew up`")

func adb(ctx context.Context, serial string, args ...string) (string, error) {
	return output(ctx, nil, "adb", append([]string{"-s", serial}, args...)...)
}

// quote makes text safe for the phone's own shell.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func adbReady(ctx context.Context, serial string) bool {
	out, err := adb(ctx, serial, "shell", "getprop", "sys.boot_completed")
	return err == nil && strings.TrimSpace(out) == "1"
}

// androidDevice holds what both kinds of Android phone share. Each kind has its
// own way to find a running phone.
type androidDevice struct {
	id func(ctx context.Context, p *Phone) (string, error)
}

func (d androidDevice) ID(ctx context.Context, p *Phone) (string, error) { return d.id(ctx, p) }

func (d androidDevice) Connect(ctx context.Context, p *Phone) error {
	if p.Port == 0 {
		return nil
	}
	port := fmt.Sprintf("tcp:%d", p.Port)
	_, err := d.adb(ctx, p, "reverse", port, port)
	return err
}

func (d androidDevice) Install(ctx context.Context, p *Phone) error {
	_, err := d.adb(ctx, p, "install", "-r", "-g", p.App.Path)
	return err
}

func (d androidDevice) Launch(ctx context.Context, p *Phone) error {
	if err := d.Connect(ctx, p); err != nil { // the relay port may have changed since Up
		return err
	}
	out, err := d.adb(ctx, p, "shell", "cmd", "package", "resolve-activity", "--brief",
		"-a", "android.intent.action.MAIN", "-c", "android.intent.category.LAUNCHER", quote(p.App.ID))
	if err != nil {
		return err
	}
	lines := strings.Fields(out)
	if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], "/") {
		return fmt.Errorf("%s is not installed on this phone", p.App.ID)
	}
	args := []string{"shell", "am", "start", "-S", "-n", quote(lines[len(lines)-1])}
	if address := p.BackendURL(); address != "" {
		args = append(args, "--es", "BACKEND_URL", quote(address))
	}
	return amResult(d.adb(ctx, p, args...))
}

func (d androidDevice) Stop(ctx context.Context, p *Phone) error {
	_, err := d.adb(ctx, p, "shell", "am", "force-stop", quote(p.App.ID))
	return err
}

func (d androidDevice) OpenURL(ctx context.Context, p *Phone, url string) error {
	return amResult(d.adb(ctx, p, "shell", "am", "start", "-a", "android.intent.action.VIEW", "-d", quote(url)))
}

func (d androidDevice) Screenshot(ctx context.Context, p *Phone, file string) error {
	png, err := d.adb(ctx, p, "exec-out", "screencap", "-p")
	if err != nil {
		return err
	}
	return os.WriteFile(file, []byte(png), 0o644)
}

func (d androidDevice) adb(ctx context.Context, p *Phone, args ...string) (string, error) {
	serial, err := d.id(ctx, p)
	if err != nil {
		return "", err
	}
	return adb(ctx, serial, args...)
}

// amResult catches the errors Android prints while still reporting success.
func amResult(out string, err error) error {
	if i := strings.Index(out, "Error:"); err == nil && i >= 0 {
		return errors.New(strings.TrimSpace(out[i:]))
	}
	return err
}

// emulatorDevice runs phones on Google's emulator, as copies of one light
// master (see master.go).
type emulatorDevice struct {
	androidDevice
	c *Config
}

func newEmulator(c *Config) *emulatorDevice {
	d := &emulatorDevice{c: c}
	d.androidDevice.id = d.running
	return d
}

// A note remembers the process and port of each running emulator.
func (d *emulatorDevice) runDir() string { return filepath.Join(d.c.dir, ".phonecrew", "run") }
func (d *emulatorDevice) noteFile(name string) string {
	return filepath.Join(d.runDir(), name+noteExt)
}

const noteExt = ".emulator"

// names lists the emulators phonecrew has a note about.
func (d *emulatorDevice) names() ([]string, error) {
	files, err := filepath.Glob(filepath.Join(d.runDir(), "*"+noteExt))
	for i, f := range files {
		files[i] = strings.TrimSuffix(filepath.Base(f), noteExt)
	}
	return files, err
}

func emulatorSerial(port int) string { return fmt.Sprintf("emulator-%d", port) }

// process finds a running emulator through its note. The port comes from there
// because the fleet file may have changed since. pid is 0 when it is not running.
func (d *emulatorDevice) process(ctx context.Context, name string) (pid, port int) {
	data, err := os.ReadFile(d.noteFile(name))
	if err != nil {
		return 0, 0
	}
	if n, _ := fmt.Sscanf(string(data), "%d %d", &pid, &port); n != 2 || pid <= 1 {
		return 0, 0
	}
	// Computers reuse process numbers, so check that this one is still our emulator.
	out, err := output(ctx, nil, "ps", "-ww", "-o", "command=", "-p", strconv.Itoa(pid))
	if err != nil || !strings.Contains(out, fmt.Sprintf("-port %d ", port)) {
		return 0, 0
	}
	return pid, port
}

func (d *emulatorDevice) Up(ctx context.Context, p *Phone) error {
	name := d.c.deviceName(p)
	var exited <-chan struct{}
	_, port := d.process(ctx, name)
	if port == 0 {
		port = d.c.Android.FirstPort + 2*p.Slot
		if err := d.master(ctx, port); err != nil {
			return err
		}
		var err error
		if exited, err = d.start(name, port, "-read-only"); err != nil {
			return err
		}
	}
	if err := d.booted(ctx, name, port, exited); err != nil {
		return err
	}
	if exited != nil && d.c.Android.OwnIDs {
		if err := d.ownID(ctx, emulatorSerial(port)); err != nil {
			return err
		}
		if err := d.booted(ctx, name, port, exited); err != nil {
			return err
		}
	}
	if err := d.setClock(ctx, name, emulatorSerial(port)); err != nil {
		return err
	}
	pid, _ := d.process(ctx, name)
	if err := os.WriteFile(d.noteFile(name), fmt.Appendf(nil, "%d %d %s\n", pid, port, noteReady), 0o600); err != nil {
		return err
	}
	return d.Connect(ctx, p)
}

const noteReady = "ready"

// setClock makes sure that a phone knows the time. It continues from the moment
// the master was saved, which can be weeks ago. The emulator should correct the
// clock itself; if it didn't, ask Android to get the time from the internet.
func (d *emulatorDevice) setClock(ctx context.Context, name, serial string) error {
	right := func() (bool, error) {
		out, err := adb(ctx, serial, "shell", "date", "+%s")
		if err != nil {
			return false, err
		}
		phone, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
		return err == nil && abs(time.Since(time.Unix(phone, 0)).Seconds()) < 5, err
	}
	if ok, err := right(); ok || err != nil {
		return err
	}
	adb(ctx, serial, "shell", "cmd", "network_time_update_service", "force_refresh")
	if waitFor(ctx, "setting the clock", clockLimit, right) != nil {
		d.c.say("Warning: the clock of " + name + " is wrong. Logins and times in your app may fail on it.")
	}
	return ctx.Err()
}

// on tells at once whether a phone has started, without asking the phone,
// which may be too busy to answer.
func (d *emulatorDevice) on(ctx context.Context, p *Phone) bool {
	name := d.c.deviceName(p)
	note, err := os.ReadFile(d.noteFile(name))
	if err != nil || !strings.Contains(string(note), noteReady) {
		return false
	}
	pid, _ := d.process(ctx, name)
	return pid != 0
}

// booted waits until Android has started.
func (d *emulatorDevice) booted(ctx context.Context, name string, port int, exited <-chan struct{}) error {
	return waitFor(ctx, "starting Android", bootLimit, func() (bool, error) {
		select {
		case <-exited:
			return false, fmt.Errorf("the emulator closed while starting: %s (more in %s)", emulatorProblem(d.logFile(name)), d.logFile(name))
		default:
			return adbReady(ctx, emulatorSerial(port)), nil
		}
	})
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

func (d *emulatorDevice) logFile(name string) string {
	return filepath.Join(d.c.dir, ".phonecrew", "logs", name+".log")
}

// emulatorFeatures changes what Google's emulator does by default.
//   - QuickbootFileBacked lets copies share the memory of the saved master, and
//     use more only for what they change. Google switches it off with the words
//     "stability issues"; if phones crash, android.extra_args can do the same.
//   - Without WiFiPacketStream each phone gets its own Wi-Fi. With it, all copies
//     join one network as the same phone, and only one of them gets through.
//   - Bluetooth and Uwb would start one more program and serve no test here.
var emulatorFeatures = []string{"-feature", "QuickbootFileBacked", "-feature", "-WiFiPacketStream", "-feature", "-BluetoothEmulation", "-feature", "-Uwb"}

// start opens an emulator on the master, and returns a channel that closes
// when the emulator does.
func (d *emulatorDevice) start(name string, port int, more ...string) (<-chan struct{}, error) {
	if conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err == nil {
		conn.Close()
		return nil, fmt.Errorf("port %d is already used by another emulator: close it, or change android.first_port in the fleet file", port)
	}
	a := d.c.Android
	// -port must not come last: process looks for the space after it.
	args := slices.Concat([]string{"-avd", masterAVD, "-port", strconv.Itoa(port), "-no-audio", "-no-boot-anim", "-no-metrics"}, emulatorFeatures, more)
	if a.MemoryMB < 2560 {
		// Without this, the emulator quietly raises small sizes to 2560 MB.
		args = append(args, "-lowram")
	}
	if !a.Show {
		args = append(args, "-no-window")
	}
	if runtime.GOOS == "darwin" {
		// Without a window the emulator would draw with the processor, which is
		// several times slower than the Mac's graphics chip.
		args = append(args, "-gpu", "host")
	}
	for _, f := range []string{d.logFile(name), d.noteFile(name)} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			return nil, err
		}
	}
	logf, err := os.Create(d.logFile(name))
	if err != nil {
		return nil, err
	}
	defer logf.Close()
	cmd := exec.Command("emulator", append(args, a.ExtraArgs...)...)
	cmd.Env = append(os.Environ(), "ANDROID_AVD_HOME="+d.avdHome())
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // keeps running after phonecrew ends
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait()
		close(exited)
	}()
	note := fmt.Sprintf("%d %d\n", cmd.Process.Pid, port)
	if err := os.WriteFile(d.noteFile(name), []byte(note), 0o600); err != nil {
		cmd.Process.Kill() // without a note, nothing could close it later
		return nil, err
	}
	return exited, nil
}

// running gives a busy phone time to answer. Only a phone whose emulator is
// gone counts as switched off.
func (d *emulatorDevice) running(ctx context.Context, p *Phone) (string, error) {
	name := d.c.deviceName(p)
	_, port := d.process(ctx, name)
	if port == 0 {
		return "", errNotRunning
	}
	err := waitFor(ctx, "the phone's answer", adbPatience, func() (bool, error) {
		if adbReady(ctx, emulatorSerial(port)) {
			return true, nil
		}
		if pid, _ := d.process(ctx, name); pid == 0 {
			return false, errNotRunning
		}
		return false, nil
	})
	return emulatorSerial(port), err
}

// Down closes the emulator. There is nothing more to erase: copies forget
// everything when they close.
func (d *emulatorDevice) Down(ctx context.Context, p *Phone, _ bool) error {
	return d.stop(ctx, d.c.deviceName(p))
}

func (d *emulatorDevice) stop(ctx context.Context, name string) error {
	if pid, port := d.process(ctx, name); pid != 0 {
		// Ask politely first; the emulator may be too stuck to listen.
		adb(ctx, emulatorSerial(port), "emu", "kill")
		if err := d.gone(ctx, name); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
				return err
			}
			if err := d.gone(ctx, name); err != nil {
				return err
			}
		}
	}
	if err := os.Remove(d.noteFile(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (d *emulatorDevice) gone(ctx context.Context, name string) error {
	return waitFor(ctx, "closing the emulator", closeLimit, func() (bool, error) {
		pid, _ := d.process(ctx, name)
		return pid == 0, nil
	})
}

var closeLimit, clockLimit = 30 * time.Second, 15 * time.Second

// redroidDevice runs phones as containers, the lightest kind of Android. It
// needs Docker on a Linux kernel with binder (see docs/android-containers.md).
type redroidDevice struct {
	androidDevice
	c *Config
}

func newRedroid(c *Config) *redroidDevice {
	d := &redroidDevice{c: c}
	d.androidDevice.id = d.running
	return d
}

// serialLabel records a container's adb address on the container itself,
// because the fleet file may change after the container was created.
const serialLabel = "phonecrew.serial"

// container returns empty texts when this phone's container doesn't exist.
func (d *redroidDevice) container(ctx context.Context, p *Phone) (state, serial string, err error) {
	out, err := output(ctx, nil, "docker", "ps", "-a",
		"--filter", "name=^/?"+regexp.QuoteMeta(d.c.deviceName(p))+"$",
		"--format", `{{.State}} {{.Label "`+serialLabel+`"}}`)
	state, serial, _ = strings.Cut(strings.TrimSpace(out), " ")
	return state, serial, err
}

func (d *redroidDevice) names(ctx context.Context) ([]string, error) {
	out, err := output(ctx, nil, "docker", "ps", "-a", "--filter", "label="+serialLabel, "--format", "{{.Names}}")
	return strings.Fields(out), err
}

func (d *redroidDevice) Up(ctx context.Context, p *Phone) error {
	state, serial, err := d.container(ctx, p)
	if err != nil {
		return err
	}
	name := d.c.deviceName(p)
	switch state {
	case "running":
	case "":
		serial = fmt.Sprintf("127.0.0.1:%d", d.c.Android.ContainerPort+p.Slot)
		mem := fmt.Sprintf("%dm", d.c.Android.ContainerMemoryMB)
		args := []string{"run", "-d", "--privileged", "--name", name, "--label", serialLabel + "=" + serial, "--memory", mem,
			"-v", name + ":/data", "-p", serial + ":5555", d.c.Android.Image,
			"androidboot.redroid_width=720", "androidboot.redroid_height=1280",
			"androidboot.redroid_dpi=320", "androidboot.redroid_fps=15"}
		err = run(ctx, "docker", append(args, d.c.Android.ExtraArgs...)...)
	default:
		err = run(ctx, "docker", "start", name)
	}
	if err != nil {
		return err
	}
	restarted := false
	err = waitFor(ctx, "starting Android", bootLimit, func() (bool, error) {
		s, _, err := d.container(ctx, p)
		if err != nil {
			return false, err
		}
		if s != "running" && !restarted {
			// Now and then a container stops during its very first start.
			restarted = true
			return false, run(ctx, "docker", "start", name)
		}
		if s != "running" {
			why, _ := output(ctx, nil, "docker", "inspect", "--format", "exit code {{.State.ExitCode}}, out of memory: {{.State.OOMKilled}}", name)
			return false, fmt.Errorf("the Android container stopped while starting (%s), see `docker logs %s`", strings.TrimSpace(why), name)
		}
		output(ctx, nil, "adb", "connect", serial) // refused until Android listens
		return adbReady(ctx, serial), nil
	})
	if err != nil {
		return err
	}
	return d.Connect(ctx, p)
}

func (d *redroidDevice) running(ctx context.Context, p *Phone) (string, error) {
	state, serial, err := d.container(ctx, p)
	if err != nil {
		return "", err
	}
	if state != "running" {
		return "", errNotRunning
	}
	if !adbReady(ctx, serial) {
		// adb forgets containers when it restarts.
		output(ctx, nil, "adb", "connect", serial)
		if !adbReady(ctx, serial) {
			return "", errNotRunning
		}
	}
	return serial, nil
}

func (d *redroidDevice) Down(ctx context.Context, p *Phone, erase bool) error {
	state, serial, err := d.container(ctx, p)
	if err != nil {
		return err
	}
	name := d.c.deviceName(p)
	if state == "running" {
		output(ctx, nil, "adb", "disconnect", serial)
		if err := run(ctx, "docker", "stop", name); err != nil {
			return err
		}
	}
	if !erase || state == "" {
		return nil
	}
	if err := run(ctx, "docker", "rm", name); err != nil {
		return err
	}
	return run(ctx, "docker", "volume", "rm", "-f", name)
}
