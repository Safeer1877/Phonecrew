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
	return amResult(d.adb(ctx, p, "shell", "am", "start", "-S", "-n", quote(lines[len(lines)-1]),
		"--es", "BACKEND_URL", quote(p.BackendURL())))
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

// emulatorDevice runs phones on Google's emulator. All of them start from one
// Android Studio virtual device, opened read-only.
type emulatorDevice struct {
	androidDevice
	c *Config
}

func newEmulator(c *Config) *emulatorDevice {
	d := &emulatorDevice{c: c}
	d.androidDevice.id = d.running
	return d
}

func (d *emulatorDevice) runDir() string { return filepath.Join(d.c.dir, ".phonecrew", "run") }
func (d *emulatorDevice) noteFile(p *Phone) string {
	return filepath.Join(d.runDir(), d.c.deviceName(p)+noteExt)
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

// process is the running emulator of this phone, as noted when it was started.
// The port comes from the note because the fleet file may have changed since.
// pid is 0 when the emulator is not running.
func (d *emulatorDevice) process(ctx context.Context, p *Phone) (pid, port int) {
	data, err := os.ReadFile(d.noteFile(p))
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
	exited := make(chan struct{})
	_, port := d.process(ctx, p)
	if port == 0 {
		port = d.c.Android.FirstPort + 2*p.Slot
		if err := d.start(p, port, exited); err != nil {
			return err
		}
	}
	err := waitFor(ctx, "starting Android", bootLimit, func() (bool, error) {
		select {
		case <-exited:
			return false, fmt.Errorf("the emulator closed while starting: %s (more in %s)", emulatorProblem(d.logFile(p)), d.logFile(p))
		default:
			return adbReady(ctx, emulatorSerial(port)), nil
		}
	})
	if err != nil {
		return err
	}
	return d.Connect(ctx, p)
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

func (d *emulatorDevice) logFile(p *Phone) string {
	return filepath.Join(d.c.dir, ".phonecrew", "logs", p.Name+"-emulator.log")
}

func (d *emulatorDevice) start(p *Phone, port int, exited chan struct{}) error {
	if conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err == nil {
		conn.Close()
		return fmt.Errorf("port %d is already used by another emulator: close it, run `phonecrew down`, or change android.first_port", port)
	}
	a := d.c.Android
	// -port must not come last: process looks for the space after it.
	args := []string{"-avd", a.AVD, "-read-only", "-port", strconv.Itoa(port),
		"-memory", strconv.Itoa(a.MemoryMB), "-cores", strconv.Itoa(a.Cores),
		"-no-audio", "-no-boot-anim", "-no-snapshot-save", "-no-metrics"}
	if a.MemoryMB < 2560 {
		// Without this, the emulator quietly raises small sizes to 2560 MB.
		args = append(args, "-lowram")
	}
	if !a.Show {
		args = append(args, "-no-window")
	}
	for _, f := range []string{d.logFile(p), d.noteFile(p)} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			return err
		}
	}
	logf, err := os.Create(d.logFile(p))
	if err != nil {
		return err
	}
	defer logf.Close()
	cmd := exec.Command("emulator", append(args, a.ExtraArgs...)...)
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // keeps running after phonecrew ends
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		cmd.Wait()
		close(exited)
	}()
	note := fmt.Sprintf("%d %d\n", cmd.Process.Pid, port)
	if err := os.WriteFile(d.noteFile(p), []byte(note), 0o600); err != nil {
		cmd.Process.Kill() // without a note, nothing could close it later
		return err
	}
	return nil
}

func (d *emulatorDevice) running(ctx context.Context, p *Phone) (string, error) {
	_, port := d.process(ctx, p)
	if port == 0 || !adbReady(ctx, emulatorSerial(port)) {
		return "", errNotRunning
	}
	return emulatorSerial(port), nil
}

// Down closes the emulator. There is nothing more to erase: emulators opened
// read-only forget everything when they close.
func (d *emulatorDevice) Down(ctx context.Context, p *Phone, _ bool) error {
	if pid, port := d.process(ctx, p); pid != 0 {
		// Ask politely first; the emulator may be too stuck to listen.
		adb(ctx, emulatorSerial(port), "emu", "kill")
		gone := func() (bool, error) {
			pid, _ := d.process(ctx, p)
			return pid == 0, nil
		}
		if err := waitFor(ctx, "closing the emulator", closeLimit, gone); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
				return err
			}
			if err := waitFor(ctx, "closing the emulator", closeLimit, gone); err != nil {
				return err
			}
		}
	}
	if err := os.Remove(d.noteFile(p)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

var closeLimit = 20 * time.Second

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
		serial = fmt.Sprintf("127.0.0.1:%d", d.c.Android.FirstPort+p.Slot)
		mem := fmt.Sprintf("%dm", d.c.Android.MemoryMB)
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
	err = waitFor(ctx, "starting Android", bootLimit, func() (bool, error) {
		s, _, err := d.container(ctx, p)
		if err != nil {
			return false, err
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
