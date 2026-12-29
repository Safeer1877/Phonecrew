package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const twoAndroids = "android: {first_port: 5568%s}\ngroups: [{name: a, platform: android, count: 2, app: crew}]"

func androids(t *testing.T, more string) (*rig, *emulatorDevice) {
	r := newRig(t, strings.Replace(twoAndroids, "%s", more, 1))
	t.Cleanup(func() { r.Down(context.Background(), r.c.phones, true) })
	return r, r.device(r.c.phones[0]).(*emulatorDevice)
}

// again is the fleet after Phonecrew was closed and opened, with another setup.
func (r *rig) again(change func(*Config)) {
	r.t.Helper()
	c, err := LoadConfig(filepath.Join(r.c.dir, "fleet.yaml"))
	r.must(err)
	change(c)
	memory, disk := r.memory, r.disk
	r.Fleet = NewFleet(c, printTo(r.out))
	r.memory, r.disk = memory, disk
}

// apps reads what was installed on a phone's disk.
func (r *rig) apps(p *Phone) string {
	r.t.Helper()
	k, ok, err := r.device(p).(*emulatorDevice).disk(r.c.deviceName(p))
	r.must(err)
	if !ok {
		return "no disk"
	}
	data, _ := os.ReadFile(filepath.Join(k.dir, "apps"))
	return strings.TrimSpace(string(data))
}

func TestAndroidPhonesKeepWhatIsOnThem(t *testing.T) {
	r, d := androids(t, "")
	ctx := context.Background()
	sign := func(p *Phone, as string) { r.must(d.Install(ctx, &Phone{Name: p.Name, App: Build{Path: as}})) }
	r.must(r.Up(ctx, r.c.phones, false))
	first, second := r.c.phones[0], r.c.phones[1]
	sign(first, "account-of-the-first")
	sign(second, "account-of-the-second")
	kept := func(when string) {
		t.Helper()
		if a, b := r.apps(first), r.apps(second); !strings.Contains(a, "of-the-first") || strings.Contains(a, "of-the-second") || !strings.Contains(b, "of-the-second") {
			t.Fatalf("%s, the phones have %q and %q", when, a, b)
		}
	}
	kept("at first")

	r.must(r.Down(ctx, r.c.phones, false))
	r.must(r.Up(ctx, r.c.phones, false))
	kept("after switching them off")
	if n := r.count("shell reboot -p"); n != 3 { // the master and both phones
		t.Errorf("%d phones were switched off the way that saves everything, want 3", n)
	}

	// The computer stops without warning.
	for _, p := range r.c.phones {
		n, _ := d.note(r.c.deviceName(p))
		endNow(n.pid)
		r.must(os.Remove(filepath.Join(r.state, "android", emulatorSerial(n.port))))
	}
	r.again(func(c *Config) { c.Android.MemoryMB = 2048 }) // and a new version wants more memory
	r.must(d.gone(ctx, r.c.deviceName(second)))
	r.must(r.Up(ctx, r.c.phones, false))
	kept("after a crash and a change of the setup")
	if n := strings.Count(r.out.String(), "Making the light Android master"); n != 1 {
		t.Errorf("made the master %d times, although no phone needed a new disk", n)
	}
	k, _, _ := d.disk(r.c.deviceName(first))
	if config, _ := os.ReadFile(filepath.Join(k.dir, "config.ini")); !strings.Contains(string(config), "hw.ramSize=2048\n") || !strings.Contains(string(config), "AvdId=phonecrew.demo.a-1\n") {
		t.Errorf("the phone's settings don't follow the setup:\n%s", config)
	}

	// Another name keeps the phone, on or off.
	r.must(r.Rename(ctx, first, &Phone{Name: "new-1", Engine: "emulator"}))
	if got := r.apps(&Phone{Name: "new-1", Engine: "emulator"}); !strings.Contains(got, "of-the-first") {
		t.Errorf("after another name the phone has %q", got)
	}
	if err := r.Rename(ctx, second, &Phone{Name: "new-1", Engine: "emulator"}); err == nil {
		t.Error("a new name replaced another phone")
	}
	r.must(r.Rename(ctx, &Phone{Name: "new-1", Engine: "emulator"}, first))
	kept("after a name and back")

	// Clean starts leave the disks alone.
	r.must(r.Down(ctx, r.c.phones, false))
	r.again(func(c *Config) { c.Android.Fresh = true })
	r.must(r.Up(ctx, r.c.phones, false))
	r.must(r.Down(ctx, r.c.phones, false))
	kept("after clean starts")

	// Deleting the masters is no reason to lose a phone, deleting a phone is.
	r.again(func(*Config) {})
	r.must(r.EraseMasters(ctx))
	kept("without a master")
	r.must(r.Down(ctx, r.c.phones[:1], true))
	if got := r.apps(first); got != "no disk" {
		t.Errorf("a deleted phone still has %q", got)
	}
	r.must(r.Down(ctx, r.c.phones, true))
	if left, _ := os.ReadDir(d.avdHome()); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestPhonesWithDisksTryOtherWays(t *testing.T) {
	r, d := androids(t, "")
	ctx := context.Background()
	freeze := func(args string) {
		r.must(os.WriteFile(filepath.Join(r.state, "freezes"), []byte(args), 0o600))
	}
	r.must(r.Up(ctx, r.c.phones[:1], false))
	r.must(r.Down(ctx, r.c.phones, false))
	freeze("-gpu auto") // for example after an update of the emulator
	r.must(r.Up(ctx, r.c.phones[:1], false))
	r.must(r.Down(ctx, r.c.phones, false))
	before := r.count("-gpu auto")
	r.must(r.Up(ctx, r.c.phones[:1], false))
	if r.count("-gpu auto") != before {
		t.Error("the phone did not remember which way works")
	}
	r.must(r.Down(ctx, r.c.phones, false))

	freeze("-avd phonecrew.demo")
	var closed *closedError
	if err := d.Up(ctx, r.c.phones[0]); !errors.As(err, &closed) {
		t.Errorf("error = %v", err)
	}
	if r.apps(r.c.phones[0]) == "no disk" {
		t.Error("a phone that was in use lost its disk because it did not start")
	}
	if err := d.Up(ctx, r.c.phones[1]); !errors.As(err, &closed) {
		t.Errorf("error = %v", err)
	}
	if r.apps(r.c.phones[1]) != "no disk" {
		t.Error("a new phone that never started keeps a disk that may be bad")
	}
}

func TestOwnIDsAreMadeOnce(t *testing.T) {
	r, _ := androids(t, ", own_ids: true")
	ctx := context.Background()
	for range 2 {
		r.must(r.Up(ctx, r.c.phones, false))
		r.must(r.Down(ctx, r.c.phones, false))
	}
	if n := r.count("settings_ssaid.xml"); n != 2 {
		t.Errorf("made %d ids for 2 phones", n)
	}
}

// A real disk image, as QEMU makes it, must work after a copy and after a move.
func TestDiskImagesMove(t *testing.T) {
	if _, err := exec.LookPath("qemu-img"); err != nil {
		t.Skip("qemu-img is not installed")
	}
	qemu := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("qemu-img", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("qemu-img %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	home := t.TempDir()
	master, copied := filepath.Join(home, "m"), filepath.Join(home, "a-copy-with-a-much-longer-name-than-the-master")
	if err := os.Mkdir(master, 0o755); err != nil {
		t.Fatal(err)
	}
	system := filepath.Join(home, "system.img")
	for _, f := range []string{system, filepath.Join(master, "userdata-qemu.img")} {
		if err := os.WriteFile(f, []byte(strings.Repeat(filepath.Base(f)+" ", 9000)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	image := func(dir, name string) string { return filepath.Join(dir, name+".qcow2") }
	qemu("create", "-q", "-f", "qcow2", "-F", "raw", "-b", filepath.Join(master, "userdata-qemu.img"), image(master, "userdata-qemu.img"))
	qemu("create", "-q", "-f", "qcow2", "-F", "raw", "-b", system, image(master, "system.img"))
	if err := copyFolder(context.Background(), master, copied); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"userdata-qemu.img", "system.img"} {
		if err := settleImage(image(copied, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(master); err != nil { // the copy must not need it
		t.Fatal(err)
	}
	for name, base := range map[string]string{"userdata-qemu.img": filepath.Join(copied, "userdata-qemu.img"), "system.img": system} {
		if out := qemu("info", image(copied, name)); !strings.Contains(out, "backing file: "+base+"\n") || !strings.Contains(out, "backing file format: raw") {
			t.Errorf("%s:\n%s", name, out)
		}
		qemu("check", image(copied, name))
		raw := filepath.Join(home, "raw")
		qemu("convert", "-O", "raw", image(copied, name), raw)
		if data, _ := os.ReadFile(raw); !strings.HasPrefix(string(data), name+" "+name) {
			t.Errorf("%s reads %.40q", name, data)
		}
	}
	if err := settleImage(filepath.Join(copied, "userdata-qemu.img")); err != nil {
		t.Errorf("a plain file: %v", err)
	}
}

func TestSetClockTimeoutAndRetry(t *testing.T) {
	setupFakeADB := func(t *testing.T, script string) (string, *emulatorDevice, string) {
		t.Helper()
		bin := t.TempDir()
		adbPath := filepath.Join(bin, "adb")
		if err := os.WriteFile(adbPath, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		dir := t.TempDir()
		d := newEmulator(&Config{dir: dir, Fleet: "test"}, func(string) {})
		name := "phonecrew.test.p1"
		if err := os.MkdirAll(d.runDir(), 0o700); err != nil {
			t.Fatal(err)
		}
		// Keep a dummy process alive whose argv contains -port 5554 so d.note succeeds.
		cmd := exec.Command("sh", "-c", "sleep 30", "sh", "-port", "5554")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cmd.Process.Kill()
			cmd.Wait()
		})
		if err := d.write(name, note{pid: cmd.Process.Pid, port: 5554, status: noteReady}); err != nil {
			t.Fatal(err)
		}
		return bin, d, name
	}

	t.Run("retries on adbLostRE", func(t *testing.T) {
		bin, d, name := setupFakeADB(t, `
countFile="$0.count"
if [ "$3" = "shell" ] && [ "$4" = "getprop" ] && [ "$5" = "sys.boot_completed" ]; then
  echo "1"
  exit 0
fi
if [ "$3" = "shell" ] && [ "$4" = "date" ]; then
  n=$(cat "$countFile" 2>/dev/null || echo 0)
  n=$((n + 1))
  echo "$n" > "$countFile"
  if [ "$n" -eq 1 ]; then
    echo "error: device 'emulator-5554' not found" >&2
    exit 1
  fi
  date +%s
  exit 0
fi
exit 0
`)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := d.setClock(ctx, name, "emulator-5554"); err != nil {
			t.Fatalf("setClock failed instead of retrying after adbLostRE: %v", err)
		}
		raw, err := os.ReadFile(filepath.Join(bin, "adb.count"))
		if err != nil {
			t.Fatal(err)
		}
		got, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
		if got < 2 {
			t.Fatalf("expected date check retry, got %d attempt(s)", got)
		}
	})

	t.Run("per-call timeout", func(t *testing.T) {
		_, d, name := setupFakeADB(t, `
exec sleep 5
`)
		d.clockCallTimeout = 200 * time.Millisecond
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		began := time.Now()
		err := d.setClock(ctx, name, "emulator-5554")
		if err == nil {
			t.Fatal("expected timeout error from stalled adb call")
		}
		if elapsed := time.Since(began); elapsed > 1500*time.Millisecond {
			t.Fatalf("setClock took %s, expected per-call timeout around 200ms", elapsed)
		}
	})
}

func TestEmulatorStartupCleansUpOnCancelAndError(t *testing.T) {
	waitGone := func(t *testing.T, pid int, noteFile string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			_, err := os.Stat(noteFile)
			if errors.Is(err, os.ErrNotExist) && commandLine(pid) == "" {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		_, err := os.Stat(noteFile)
		t.Fatalf("orphan left behind: noteErr=%v cmdline=%q pid=%d", err, commandLine(pid), pid)
	}

	waitNote := func(t *testing.T, d *emulatorDevice, name string) note {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if n, ok := d.note(name); ok {
				return n
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("note file for %s did not appear", name)
		return note{}
	}

	writeFakeBin := func(t *testing.T, adbScript string) string {
		t.Helper()
		bin := t.TempDir()
		emu := "#!/bin/sh\nexec python3 -c \"import time; time.sleep(30)\" \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "emulator"), []byte(emu), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bin, "adb"), []byte("#!/bin/sh\n"+adbScript+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return bin
	}

	setupDisk := func(t *testing.T, ownIDs, fresh bool) (*emulatorDevice, *Phone, string) {
		t.Helper()
		r, d := androids(t, "")
		d.c.Android.OwnIDs = ownIDs
		d.c.Android.Fresh = fresh
		p := r.c.phones[0]
		name := d.c.deviceName(p)
		kDir := filepath.Join(d.avdHome(), name+".avd")
		if err := os.MkdirAll(kDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(d.iniFile(name), []byte("path="+kDir+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kDir, "config.ini"), []byte("AvdId="+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kDir, startedFile), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		// Build a real fake master using testdata/bin so openCopy skips making one.
		r.must(d.master(context.Background(), p.Slot, func(way) error { return nil }))
		t.Cleanup(func() {
			if n, ok := d.note(name); ok {
				endNow(n.pid)
				os.Remove(d.noteFile(name))
			}
		})
		return d, p, name
	}

	t.Run("openCopy cancelled during booted", func(t *testing.T) {
		d, p, name := setupDisk(t, false, false)
		bin := writeFakeBin(t, `exit 1`)
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		var err error
		go func() {
			defer close(done)
			_, err = d.openCopy(ctx, p)
		}()
		defer func() {
			cancel()
			<-done
		}()
		n := waitNote(t, d, name)
		cancel()
		<-done
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("openCopy err = %v, want context.Canceled", err)
		}
		waitGone(t, n.pid, d.noteFile(name))
	})

	t.Run("openOwn cancelled during booted keeps existing disk", func(t *testing.T) {
		d, p, name := setupDisk(t, false, false)
		bin := writeFakeBin(t, `exit 1`)
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		var err error
		go func() {
			defer close(done)
			_, err = d.openOwn(ctx, p)
		}()
		defer func() {
			cancel()
			<-done
		}()
		n := waitNote(t, d, name)
		cancel()
		<-done
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("openOwn err = %v, want context.Canceled", err)
		}
		waitGone(t, n.pid, d.noteFile(name))
		if _, ok, err := d.disk(name); err != nil || !ok {
			t.Fatalf("existing disk should be preserved on cancel: ok=%v err=%v", ok, err)
		}
	})

	t.Run("openCopy fails in first when ownID fails", func(t *testing.T) {
		d, p, name := setupDisk(t, true, false)
		bin := writeFakeBin(t, `
if [ "$3" = "shell" ] && [ "$4" = "getprop" ] && [ "$5" = "sys.boot_completed" ]; then
  echo "1"
  exit 0
fi
if [ "$3" = "root" ]; then
  echo "error: root failed" >&2
  exit 1
fi
exit 0
`)
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		_, err := d.openCopy(context.Background(), p)
		if err == nil {
			t.Fatal("expected openCopy to fail when ownID fails")
		}
		if n, ok := d.note(name); ok {
			t.Fatalf("note still present after openCopy failure: %+v", n)
		}
	})

	t.Run("Up fails in setClock after openCopy starts", func(t *testing.T) {
		d, p, name := setupDisk(t, false, true)
		bin := writeFakeBin(t, `
if [ "$3" = "shell" ] && [ "$4" = "getprop" ] && [ "$5" = "sys.boot_completed" ]; then
  echo "1"
  exit 0
fi
if [ "$3" = "shell" ] && [ "$4" = "date" ]; then
  echo "bad date" >&2
  exit 1
fi
exit 0
`)
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		err := d.Up(context.Background(), p)
		if err == nil {
			t.Fatal("expected Up to fail when setClock fails")
		}
		if n, ok := d.note(name); ok {
			t.Fatalf("note still present after Up post-start failure: %+v", n)
		}
	})
}

func TestEmulatorUpSerializedAndWakeExclusive(t *testing.T) {
	t.Run("Up serialized per phone", func(t *testing.T) {
		r, d := androids(t, "")
		d.c.Android.Fresh = true
		p := r.c.phones[0]
		name := d.c.deviceName(p)
		r.must(d.master(context.Background(), p.Slot, func(way) error { return nil }))

		bin := t.TempDir()
		startsLog := filepath.Join(bin, "starts.log")
		emu := "#!/bin/sh\necho start >> \"" + startsLog + "\"\nexec python3 -c \"import time; time.sleep(30)\" \"$@\"\n"
		adbScript := `#!/bin/sh
if [ "$3" = "shell" ] && [ "$4" = "getprop" ] && [ "$5" = "sys.boot_completed" ]; then
  sleep 0.2
  echo "1"
  exit 0
fi
if [ "$3" = "shell" ] && [ "$4" = "date" ]; then
  date +%s
  exit 0
fi
exit 0
`
		if err := os.WriteFile(filepath.Join(bin, "emulator"), []byte(emu), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(adbScript), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Cleanup(func() {
			if n, ok := d.note(name); ok {
				endNow(n.pid)
				os.Remove(d.noteFile(name))
			}
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = d.Up(ctx, p)
			}()
		}
		wg.Wait()
		if errs[0] != nil || errs[1] != nil {
			t.Fatalf("concurrent Up errors: %v", errs)
		}
		data, err := os.ReadFile(startsLog)
		if err != nil {
			t.Fatal(err)
		}
		if lines := strings.Count(string(data), "start\n"); lines != 1 {
			t.Fatalf("emulator started %d times for concurrent Up on same phone, want 1", lines)
		}
	})

	t.Run("wake exclusive across concurrent Use", func(t *testing.T) {
		r, d := androids(t, "")
		p := r.c.phones[0]
		name := d.c.deviceName(p)
		if err := os.MkdirAll(d.runDir(), 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("python3", "-c", "import time; time.sleep(30)", "-port", "5568")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cmd.Process.Kill()
			cmd.Wait()
			os.Remove(d.noteFile(name))
		})
		if err := d.write(name, note{pid: cmd.Process.Pid, port: 5568, status: noteAsleep}); err != nil {
			t.Fatal(err)
		}

		bin := t.TempDir()
		resumeLog := filepath.Join(bin, "resume.log")
		adbScript := `#!/bin/sh
if [ "$3" = "emu" ] && [ "$4" = "avd" ] && [ "$5" = "resume" ]; then
  echo resume >> "` + resumeLog + `"
  sleep 0.2
  echo "OK"
  exit 0
fi
if [ "$3" = "shell" ] && [ "$4" = "getprop" ] && [ "$5" = "sys.boot_completed" ]; then
  echo "1"
  exit 0
fi
if [ "$3" = "shell" ] && [ "$4" = "date" ]; then
  date +%s
  exit 0
fi
exit 0
`
		if err := os.WriteFile(filepath.Join(bin, "adb"), []byte(adbScript), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var wg sync.WaitGroup
		errs := make([]error, 5)
		for i := range 5 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				done, err := d.Use(ctx, p)
				if done != nil {
					done()
				}
				errs[i] = err
			}()
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("Use[%d] err = %v", i, err)
			}
		}
		data, err := os.ReadFile(resumeLog)
		if err != nil {
			t.Fatal(err)
		}
		if lines := strings.Count(string(data), "resume\n"); lines != 1 {
			t.Fatalf("avd resume called %d times across 5 concurrent Use calls, want 1", lines)
		}
	})
}

func TestAndroidLadderBootTimeoutAndPlainRestore(t *testing.T) {
	origBoot, origClose := bootLimit, closeLimit
	bootLimit, closeLimit = 200*time.Millisecond, 500*time.Millisecond
	t.Cleanup(func() { bootLimit, closeLimit = origBoot, origClose })

	gpuChip := "auto"
	if runtime.GOOS == "darwin" {
		gpuChip = "host"
	}
	ctx := context.Background()

	t.Run("remake advances on boot timeout and persists strategy name", func(t *testing.T) {
		r, d := androids(t, "")
		r.must(os.WriteFile(filepath.Join(r.state, "hangs"), []byte("-gpu "+gpuChip+"\n"), 0o600))
		r.must(r.Up(ctx, r.c.phones[:1], false))
		if out := r.out.String(); !strings.Contains(out, "timed out while starting") {
			t.Errorf("expected timeout fallback message in output, got:\n%s", out)
		}
		ready, err := os.ReadFile(filepath.Join(d.avdHome(), masterAVD+".avd", "ready"))
		r.must(err)
		fields := strings.Fields(string(ready))
		if len(fields) != 2 || fields[1] != "software-gpu" {
			t.Fatalf("master ready = %q, want '<stamp> software-gpu'", strings.TrimSpace(string(ready)))
		}
		k, ok, err := d.disk(r.c.deviceName(r.c.phones[0]))
		r.must(err)
		if !ok {
			t.Fatal("expected phone disk")
		}
		rawWay, err := os.ReadFile(filepath.Join(k.dir, wayFile))
		r.must(err)
		if got := strings.TrimSpace(string(rawWay)); got != "software-gpu" {
			t.Fatalf("wayFile = %q, want %q", got, "software-gpu")
		}
	})

	t.Run("startOwn advances on boot timeout and uses originalConfig on plain", func(t *testing.T) {
		r, d := androids(t, "")
		p := r.c.phones[0]
		name := d.c.deviceName(p)
		r.must(r.Up(ctx, r.c.phones[:1], false))
		r.must(r.Down(ctx, r.c.phones[:1], false))

		r.must(os.WriteFile(filepath.Join(r.state, "hangs"), []byte("-no-window\n"), 0o600))
		r.must(r.Up(ctx, r.c.phones[:1], false))
		k, ok, err := d.disk(name)
		r.must(err)
		if !ok {
			t.Fatal("expected phone disk")
		}
		rawWay, err := os.ReadFile(filepath.Join(k.dir, wayFile))
		r.must(err)
		if got := strings.TrimSpace(string(rawWay)); got != "plain" {
			t.Fatalf("wayFile = %q, want %q", got, "plain")
		}
		cfg, err := os.ReadFile(filepath.Join(k.dir, "config.ini"))
		r.must(err)
		if strings.Contains(string(cfg), "hw.lcd.vsync=30") {
			t.Errorf("plain config kept light hw.lcd.vsync=30:\n%s", cfg)
		}
		if !strings.Contains(string(cfg), "AvdId="+name+"\n") || !strings.Contains(string(cfg), "hw.ramSize=4096\n") {
			t.Errorf("plain config missing originalConfigFor values:\n%s", cfg)
		}

		// Leaving plain restores the saved light config.ini.
		r.must(r.Down(ctx, r.c.phones[:1], false))
		lightCfg := "AvdId=" + name + "\nhw.lcd.vsync=30\nhw.cpu.ncore=2\nhw.ramSize=1152\n"
		r.must(os.WriteFile(filepath.Join(k.dir, "config.ini"), []byte(lightCfg), 0o644))
		r.must(os.WriteFile(filepath.Join(r.state, "hangs"), []byte("-memory 2560\n"), 0o600))
		r.must(r.Up(ctx, r.c.phones[:1], false))
		restored, err := os.ReadFile(filepath.Join(k.dir, "config.ini"))
		r.must(err)
		if !strings.Contains(string(restored), "hw.lcd.vsync=30\n") {
			t.Errorf("config.ini was not restored after falling back from plain:\n%s", restored)
		}
	})

	t.Run("wayFile keeps backwards compatibility with legacy integer index", func(t *testing.T) {
		r, d := androids(t, "")
		p := r.c.phones[0]
		name := d.c.deviceName(p)
		r.must(r.Up(ctx, r.c.phones[:1], false))
		r.must(r.Down(ctx, r.c.phones[:1], false))

		k, ok, err := d.disk(name)
		r.must(err)
		if !ok {
			t.Fatal("expected phone disk")
		}
		r.must(os.WriteFile(filepath.Join(k.dir, wayFile), []byte("4"), 0o644))
		r.must(os.WriteFile(filepath.Join(r.state, "hangs"), []byte("-gpu "+gpuChip+"\n"), 0o600))
		before := r.count("-gpu " + gpuChip)
		r.must(r.Up(ctx, r.c.phones[:1], false))
		if r.count("-gpu "+gpuChip) != before {
			t.Errorf("legacy index 4 did not start at software-gpu:\n%s", r.calls())
		}
		rawWay, err := os.ReadFile(filepath.Join(k.dir, wayFile))
		r.must(err)
		if got := strings.TrimSpace(string(rawWay)); got != "software-gpu" {
			t.Fatalf("wayFile after boot = %q, want %q", got, "software-gpu")
		}
	})
}
