package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// All Android phones with Google services are copies of one master. The master
// is made once from a virtual device of Android Studio: smaller, and with the
// apps nobody tests switched off. Each phone then gets a copy of its disk (see
// disk.go).
//
// With android.fresh the master is instead saved while it is on, like a laptop
// that sleeps, so a copy continues from there within seconds. The emulator opens
// it read-only for every copy: copies share its files and keep only their own
// changes, which are gone when they close.

const (
	masterAVD = "phonecrew"
	// masterVersion goes up when the recipe below changes, so that old masters
	// are made again.
	masterVersion = 4
)

// lightSettings replace the settings of the same name in the original.
var lightSettings = []string{
	"fastboot.forceColdBoot=no",
	"hw.audioInput=no",
	"hw.audioOutput=no",
	"hw.camera.back=none",
	"hw.camera.front=none",
	"hw.lcd.density=320",
	"hw.lcd.height=1280",
	"hw.lcd.vsync=30", // draw at most 30 pictures a second
	"hw.lcd.width=720",
	"hw.sdCard=no",
	"showDeviceFrame=no",
	"vm.heapSize=256",
}

// unneeded are apps and services that cost memory or processor time and that
// business apps don't rely on. Google Play services, sign-in, push, maps, the
// store, the browser engine and the keyboard stay.
var unneeded = strings.Fields(`
	com.android.bips com.android.camera2 com.android.cellbroadcastreceiver com.android.dreams.basic com.android.egg
	com.android.emulator.multidisplay com.android.printspooler com.android.stk com.android.traceur
	com.google.android.apps.customization.pixel com.google.android.apps.docs com.google.android.apps.maps
	com.google.android.apps.messaging com.google.android.apps.photos com.google.android.apps.restore
	com.google.android.apps.tachyon com.google.android.apps.wallpaper com.google.android.apps.wellbeing
	com.google.android.apps.pixelmigrate com.google.android.apps.youtube.music com.google.android.as
	com.google.android.adservices.api com.google.android.calendar com.google.android.cellbroadcastreceiver
	com.google.android.contacts com.google.android.deskclock com.google.android.devicelockcontroller
	com.google.android.dialer com.google.android.federatedcompute com.google.android.feedback com.google.android.gm
	com.google.android.googlequicksearchbox com.google.android.healthconnect.controller com.google.android.markup
	com.google.android.ondevicepersonalization.services com.google.android.onetimeinitializer
	com.google.android.partnersetup com.google.android.printservice.recommendation
	com.google.android.projection.gearhead com.google.android.settings.intelligence com.google.android.tts
	com.google.android.videos com.google.android.youtube`)

// avdHome keeps the master out of Android Studio's own list.
func (d *emulatorDevice) avdHome() string { return filepath.Join(d.c.dir, ".phonecrew", "android") }

// making lets one phone make the master while the others wait for it.
var making = make(chan struct{}, 1)

// batchKey finds, in a context, how making the master failed.
type batchKey struct{}

// batch marks phones that start together. When making the master fails for one
// of them, the others fail at once instead of trying the same again.
func batch(ctx context.Context) context.Context {
	return context.WithValue(ctx, batchKey{}, new(error))
}

// master makes sure the master exists and fits the current settings. Then it
// calls use with the way to start it, and lets nobody change it meanwhile.
func (d *emulatorDevice) master(ctx context.Context, slot int, use func(way) error) error {
	select {
	case making <- struct{}{}:
		defer func() { <-making }()
	case <-ctx.Done():
		return ctx.Err()
	}
	source, err := sourceAVD(d.c.Android.AVD)
	if err != nil {
		return err
	}
	settings, err := d.lightConfig(source)
	if err != nil {
		return err
	}
	dir := filepath.Join(d.avdHome(), masterAVD+".avd")
	ready := filepath.Join(dir, "ready")
	stamp := fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%d\n%s\n%q", masterVersion, settings, d.c.Android.ExtraArgs)))
	var madeOf, wayToken string
	if old, err := os.ReadFile(ready); err == nil {
		fmt.Sscan(string(old), &madeOf, &wayToken)
	}
	ways := d.ways()
	if idx, ok := resolveWay(ways, wayToken); madeOf == stamp && ok {
		if err := d.writeINI(masterAVD, dir); err != nil { // the folder may have been moved
			return err
		}
		return use(ways[idx])
	}

	failed, together := ctx.Value(batchKey{}).(*error)
	if together && *failed != nil {
		return *failed
	}
	works, err := d.remake(ctx, source, dir, settings, slot)
	if err == nil {
		err = os.WriteFile(ready, fmt.Appendf(nil, "%s %s\n", stamp, works.name), 0o644)
	}
	if err != nil {
		if together {
			*failed = err
		}
		return err
	}
	return use(works)
}

// remake makes the master again, and returns the first way that works.
func (d *emulatorDevice) remake(ctx context.Context, source, dir, settings string, slot int) (works way, err error) {
	names, err := d.Names(ctx)
	if err != nil {
		return way{}, err
	}
	for _, name := range names {
		n, running := d.note(name)
		if name == masterAVD { // an attempt that was interrupted
			if err := d.stop(ctx, name); err != nil {
				return way{}, err
			}
		} else if running && copiesMaster(n) {
			return way{}, errors.New("the Android settings changed: switch off all Android phones first, so their master can be made again")
		}
	}
	d.tell("Making the light Android master from " + strings.TrimSuffix(filepath.Base(source), ".avd") + ". This happens once and takes a few minutes.")
	ways := d.ways()
	var first error
	advice := "Update the Android Emulator in Settings, at \"What phones need\", then start again"
	for i, w := range ways {
		cfg := settings
		if w.plain {
			if cfg, err = originalConfig(source); err != nil {
				return way{}, err
			}
		}
		err := d.make(ctx, dir, cfg, slot, w)
		if err == nil {
			if i > 0 {
				d.tell("This works. The difference: " + w.costs + ".")
			}
			return w, nil
		}
		err = errors.Join(err, d.stop(context.WithoutCancel(ctx), masterAVD))
		var closed *closedError
		var timedOut *bootTimeoutError
		if !errors.As(err, &closed) && !(errors.As(err, &timedOut) && ctx.Err() == nil) {
			return way{}, fmt.Errorf("making the Android master: %w", err)
		}
		// Keep this log: the next start writes over it.
		var logPath, detail, reason string
		if closed != nil {
			kept := strings.TrimSuffix(closed.log, ".log") + fmt.Sprintf("-try-%d.log", i+1)
			if os.Rename(closed.log, kept) == nil {
				closed.log = kept
			}
			logPath, detail, reason = closed.log, closed.problem, "closed while starting"
		} else {
			kept := strings.TrimSuffix(timedOut.log, ".log") + fmt.Sprintf("-try-%d.log", i+1)
			if os.Rename(timedOut.log, kept) == nil {
				timedOut.log = kept
			}
			logPath, detail, reason = timedOut.log, timedOut.Error(), "timed out while starting"
		}
		version := emulatorVersion(logPath)
		if first == nil {
			first = err
			if older(version, freezeFixed) {
				d.tell("Google fixed freezes at the start in Android Emulator " + freezeFixed + ", and yours is older. " + advice + ". Meanwhile Phonecrew tries other ways.")
			}
		}
		if i+1 < len(ways) {
			d.tell(fmt.Sprintf("Android Emulator %s %s: %s. Trying another way, %d of %d: %s.", cmp.Or(version, "(unknown version)"), reason, detail, i+2, len(ways), ways[i+1].costs))
		}
	}
	return way{}, fmt.Errorf("making the Android master: %w. None of the %d ways to start it worked. %s", first, len(ways), advice)
}

// freezeFixed is the version of the emulator whose release notes say that it no
// longer hangs at the start.
const freezeFixed = "37.3.10"

// older compares versions such as 37.1.11.0. An unknown one is not older.
func older(version, than string) bool {
	numbers := func(v string) (out []int) {
		for part := range strings.SplitSeq(v, ".") {
			n, _ := strconv.Atoi(part)
			out = append(out, n)
		}
		return out
	}
	return version != "" && slices.Compare(numbers(version), numbers(than)) < 0
}

// make makes the master in one of the ways. Where phones are to continue from
// the running master, it also tries one, because that can fail on its own.
func (d *emulatorDevice) make(ctx context.Context, dir, settings string, slot int, w way) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := d.writeINI(masterAVD, dir); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "config.ini"), []byte(settings), 0o644); err != nil {
		return err
	}
	if err := d.prepare(ctx, slot, w); err != nil || d.keeps() {
		return err
	}
	n, exited, err := d.start(masterAVD, masterAVD, slot, w, "-read-only")
	if err != nil {
		return err
	}
	if err := d.booted(ctx, masterAVD, n.port, exited); err != nil {
		var timedOut *bootTimeoutError
		if errors.As(err, &timedOut) {
			d.abortStart(masterAVD, n, exited)
		}
		return err
	}
	return d.stop(ctx, masterAVD)
}

// prepare starts the master for the first time and slims it.
func (d *emulatorDevice) prepare(ctx context.Context, slot int, w way) error {
	var more []string
	if d.keeps() {
		more = cold
	}
	n, exited, err := d.start(masterAVD, masterAVD, slot, w, more...)
	if err != nil {
		return err
	}
	hung := d.hangWatch(ctx, masterAVD, n)
	err = d.booted(ctx, masterAVD, n.port, exited)
	if where := hung(); err != nil {
		if where != "" {
			d.tell("The emulator hangs in " + where)
		}
		var timedOut *bootTimeoutError
		if errors.As(err, &timedOut) {
			d.abortStart(masterAVD, n, exited)
		}
		return err
	}
	serial := emulatorSerial(n.port)
	installed, err := patiently(ctx, serial, "pm", "list", "packages", "-e")
	if err != nil {
		return err
	}
	for _, line := range strings.Fields(installed) {
		if name := strings.TrimPrefix(line, "package:"); slices.Contains(unneeded, name) {
			// Some versions protect a few of these; the rest still helps.
			adb(ctx, serial, "shell", "pm", "disable-user", "--user", "0", name)
		}
	}
	// No animations: they cost drawing time and make scripts wait.
	for _, name := range []string{"window_animation_scale", "transition_animation_scale", "animator_duration_scale"} {
		if _, err := patiently(ctx, serial, "settings", "put", "global", name, "0"); err != nil {
			return err
		}
	}
	// The first start goes on working for a while, for example compiling apps.
	if err := pause(ctx, masterRest); err != nil {
		return err
	}
	// Google's id for a phone, which push and sign-in use, must not be the same
	// on every copy. Without one, each copy asks for its own.
	for _, name := range []string{"com.google.android.gsf", "com.google.android.gms"} {
		if _, err := patiently(ctx, serial, "pm", "clear", name); err != nil {
			return err
		}
	}
	if d.keeps() {
		d.powerOff(ctx, masterAVD, n)
		return d.stop(ctx, masterAVD)
	}
	if _, err := adb(ctx, serial, "shell", "sync"); err != nil {
		return err
	}
	// Closing it saves the running phone, which can take a while.
	if _, err := adb(ctx, serial, "emu", "kill"); err != nil {
		return err
	}
	return waitFor(ctx, "saving the master", bootLimit, func() (bool, error) {
		_, running := d.note(masterAVD)
		return !running, nil
	})
}

// firstPatience is how long Android may take from saying that it is ready until
// all of its services are. On a slow computer its upper half may even start once
// more meanwhile.
const firstPatience = 2 * time.Minute

// patiently runs a command on a phone that started for the first time.
func patiently(ctx context.Context, serial string, command ...string) (out string, err error) {
	for until := time.Now().Add(firstPatience); ; {
		if out, err = adb(ctx, serial, append([]string{"shell"}, command...)...); err == nil || time.Now().After(until) {
			return out, err
		}
		if gone := pause(ctx, pollEvery); gone != nil {
			return "", err
		}
	}
}

// ownID gives a copy its own ANDROID_ID, the id that apps see. Android makes a
// new one when it starts without the file that keeps it, so this starts
// Android's upper half again.
func (d *emulatorDevice) ownID(ctx context.Context, serial string) error {
	if out, err := adb(ctx, serial, "root"); err != nil {
		return err
	} else if strings.Contains(out, "cannot run as root") {
		return errors.New("own_ids needs an Android Studio phone with a \"Google APIs\" system image; the ones with Google Play are locked")
	}
	if err := waitFor(ctx, "getting access to the phone", bootLimit, func() (bool, error) { return adbReady(ctx, serial), nil }); err != nil {
		return err
	}
	_, err := adb(ctx, serial, "shell", "stop; sleep 2; rm -f /data/system/users/0/settings_ssaid.xml*; setprop sys.boot_completed 0; start")
	return err
}

// hardware is what the setup says about each phone's processor and memory.
func (d *emulatorDevice) hardware() []string {
	return []string{fmt.Sprintf("hw.cpu.ncore=%d", d.c.Android.Cores), fmt.Sprintf("hw.ramSize=%d", d.c.Android.MemoryMB)}
}

// unwanted are settings of the original that the master must not have.
var unwanted = regexp.MustCompile(`(?m)^\s*(skin\.(name|path|dynamic)|sdcard\.(size|path)|hw\.initialOrientation)\s*=.*\n?`)

// masterRoom is the most a phone with its own disk can keep. It uses space only
// for what is there. These phones also collect the updates of Google's services.
const masterRoom = "disk.dataPartition.size=6G"

// originalConfig is the original's config.ini for a master that changes nothing
// but its name, its room and what belongs to the original alone.
func originalConfig(source string) (string, error) {
	return originalConfigFor(source, masterAVD)
}

// originalConfigFor is the original's config.ini for the named AVD, changing
// nothing but its name, its room and what belongs to the original alone.
func originalConfigFor(source, name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(source, "config.ini"))
	if err != nil {
		return "", err
	}
	return setLines(unwanted.ReplaceAllString(string(data), ""), []string{"AvdId=" + name, "avd.ini.displayname=" + name, masterRoom}), nil
}

// lightConfig is the master's config.ini: the original's, made smaller.
func (d *emulatorDevice) lightConfig(source string) (string, error) {
	data, err := os.ReadFile(filepath.Join(source, "config.ini"))
	if err != nil {
		return "", err
	}
	room := "disk.dataPartition.size=2G"
	if d.keeps() {
		room = masterRoom
	}
	light := slices.Concat([]string{"AvdId=" + masterAVD, "avd.ini.displayname=" + masterAVD, room}, d.hardware(), lightSettings)
	return setLines(unwanted.ReplaceAllString(string(data), ""), light), nil
}

var (
	iniPathRE = regexp.MustCompile(`(?m)^path\s*=\s*(.+?)\s*$`)
	imageRE   = regexp.MustCompile(`(?m)^image\.sysdir\.1\s*=\s*(.+?)\s*$`)
)

// sourceAVD finds the folder of a virtual device made in Android Studio. With
// no name it picks one with Google services, best an image that isn't locked, or
// else the one that Phonecrew made itself (see androidtools.go).
func sourceAVD(name string) (string, error) {
	home, _ := os.UserHomeDir()
	where := os.Getenv("ANDROID_AVD_HOME")
	if where == "" {
		user := os.Getenv("ANDROID_USER_HOME")
		if user == "" {
			user = filepath.Join(home, ".android")
		}
		where = filepath.Join(user, "avd")
	}
	found, err := filepath.Glob(filepath.Join(where, "*.ini"))
	if err != nil {
		return "", err
	}
	best, points := "", -1
	var names []string
	for _, ini := range found {
		data, err := os.ReadFile(ini)
		path := iniPathRE.FindSubmatch(data)
		if err != nil || path == nil {
			continue
		}
		dir, own := string(path[1]), strings.TrimSuffix(filepath.Base(ini), ".ini")
		config, err := os.ReadFile(filepath.Join(dir, "config.ini"))
		if err != nil {
			continue
		}
		names = append(names, own)
		if own == name {
			return dir, nil
		}
		image := imageRE.FindSubmatch(config)
		if image == nil {
			continue
		}
		p := -1
		switch kind := string(image[1]); {
		case strings.Contains(kind, "google_apis_playstore"):
			p = 1
		case strings.Contains(kind, "google_apis"):
			p = 2
		}
		if p > points {
			best, points = dir, p
		}
	}
	switch {
	case name != "":
		return "", fmt.Errorf("Android Studio has no virtual device called %q (it has: %s)", name, listOr(names, "none"))
	case best == "":
		if _, err := os.Stat(filepath.Join(ownPhone(), "config.ini")); err == nil {
			return ownPhone(), nil
		}
		return "", errors.New("Android is not on this computer yet: Phonecrew can get it for you in Settings, at \"What phones need\"")
	}
	return best, nil
}

// EraseMasters gives back the master's disk space. The next new phone needs
// another one. Phones have their own disks and stay.
func (d *emulatorDevice) EraseMasters(ctx context.Context) error {
	if err := d.stop(ctx, masterAVD); err != nil {
		return err
	}
	err := errors.Join(os.RemoveAll(filepath.Join(d.avdHome(), masterAVD+".avd")), os.RemoveAll(d.iniFile(masterAVD)))
	os.Remove(d.avdHome()) // works only when no phone is left in there
	return err
}
