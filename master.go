package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// All Android phones with Google services are copies of one master. The master
// is made once from a virtual device of Android Studio: smaller, and with the
// apps nobody tests switched off. It is saved while it is on, like a laptop that
// sleeps, so a copy continues from there within seconds. The emulator opens it
// read-only for every copy: copies share its files and keep only their own
// changes, which are gone when they close.

const (
	masterAVD = "phonecrew"
	// masterVersion goes up when the recipe below changes, so that old masters
	// are made again.
	masterVersion = 2
)

// lightSettings replace the settings of the same name in the original.
var lightSettings = []string{
	"disk.dataPartition.size=2G",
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

// master makes sure the master exists and fits the current settings. It returns
// the way to start its copies.
func (d *emulatorDevice) master(ctx context.Context, slot int) (w way, err error) {
	select {
	case making <- struct{}{}:
		defer func() { <-making }()
	case <-ctx.Done():
		return way{}, ctx.Err()
	}
	if failed, ok := ctx.Value(batchKey{}).(*error); ok {
		if *failed != nil {
			return way{}, *failed
		}
		defer func() { *failed = err }()
	}
	source, err := sourceAVD(d.c.Android.AVD)
	if err != nil {
		return way{}, err
	}
	settings, err := d.lightConfig(source)
	if err != nil {
		return way{}, err
	}
	ways := d.ways()
	dir := filepath.Join(d.avdHome(), masterAVD+".avd")
	ready := filepath.Join(dir, "ready")
	stamp := fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%d\n%s\n%q", masterVersion, settings, d.c.Android.ExtraArgs)))
	var madeOf string
	var works int
	if old, err := os.ReadFile(ready); err == nil {
		fmt.Sscan(string(old), &madeOf, &works)
	}
	if madeOf == stamp && works < len(ways) {
		return ways[works], d.writeINI(dir) // the folder may have been moved
	}

	names, err := d.Names(ctx)
	if err != nil {
		return way{}, err
	}
	for _, name := range names {
		_, running := d.note(name)
		if name == masterAVD { // an attempt that was interrupted
			if err := d.stop(ctx, name); err != nil {
				return way{}, err
			}
		} else if running {
			return way{}, errors.New("the Android settings changed: switch off all Android phones first, so their master can be made again")
		}
	}
	d.tell("Making the light Android master from " + strings.TrimSuffix(filepath.Base(source), ".avd") + ". This happens once and takes a few minutes.")
	var first error
	for i, w := range ways {
		err := d.make(ctx, dir, settings, slot, w)
		if err == nil {
			if i > 0 {
				d.tell("This works. The difference: " + w.costs + ".")
			}
			return w, os.WriteFile(ready, fmt.Appendf(nil, "%s %d\n", stamp, i), 0o644)
		}
		err = errors.Join(err, d.stop(context.WithoutCancel(ctx), masterAVD))
		var closed *closedError
		if !errors.As(err, &closed) {
			return way{}, fmt.Errorf("making the Android master: %w", err)
		}
		// Keep this log: the next start writes over it.
		kept := strings.TrimSuffix(closed.log, ".log") + fmt.Sprintf("-try-%d.log", i+1)
		if os.Rename(closed.log, kept) == nil {
			closed.log = kept
		}
		if first == nil {
			first = err
		}
		if i+1 < len(ways) {
			d.tell(fmt.Sprintf("%s closed while starting: %s. Trying another way: %s.", emulatorVersion(closed.log), closed.problem, ways[i+1].costs))
		}
	}
	return way{}, fmt.Errorf("making the Android master: %w. None of the %d ways to start it worked. Update the Android Emulator in Android Studio (Settings, Android SDK, SDK Tools), then start again", first, len(ways))
}

// make makes the master in one of the ways, and tries a copy of it.
func (d *emulatorDevice) make(ctx context.Context, dir, settings string, slot int, w way) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := d.writeINI(dir); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "config.ini"), []byte(settings), 0o644); err != nil {
		return err
	}
	if err := d.prepare(ctx, slot, w); err != nil {
		return err
	}
	n, exited, err := d.start(masterAVD, slot, w, "-read-only")
	if err != nil {
		return err
	}
	if err := d.booted(ctx, masterAVD, n.port, exited); err != nil {
		return err
	}
	return d.stop(ctx, masterAVD)
}

func (d *emulatorDevice) writeINI(dir string) error {
	return os.WriteFile(filepath.Join(d.avdHome(), masterAVD+".ini"), []byte("avd.ini.encoding=UTF-8\npath="+dir+"\n"), 0o644)
}

// prepare starts the master for the first time and slims it.
func (d *emulatorDevice) prepare(ctx context.Context, slot int, w way) error {
	n, exited, err := d.start(masterAVD, slot, w)
	if err != nil {
		return err
	}
	if err := d.booted(ctx, masterAVD, n.port, exited); err != nil {
		return err
	}
	serial := emulatorSerial(n.port)
	installed, err := adb(ctx, serial, "shell", "pm", "list", "packages", "-e")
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
		if _, err := adb(ctx, serial, "shell", "settings", "put", "global", name, "0"); err != nil {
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
		if err := waitFor(ctx, "making the master anonymous", adbPatience, func() (bool, error) {
			_, err := adb(ctx, serial, "shell", "pm", "clear", name) // fails while Android is still busy starting
			return err == nil, nil
		}); err != nil {
			return err
		}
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

// lightConfig is the master's config.ini: the original's, made smaller.
func (d *emulatorDevice) lightConfig(source string) (string, error) {
	data, err := os.ReadFile(filepath.Join(source, "config.ini"))
	if err != nil {
		return "", err
	}
	light := append([]string{
		"AvdId=" + masterAVD, "avd.ini.displayname=" + masterAVD,
		fmt.Sprintf("hw.cpu.ncore=%d", d.c.Android.Cores), fmt.Sprintf("hw.ramSize=%d", d.c.Android.MemoryMB),
	}, lightSettings...)
	replaced := map[string]bool{"skin.name": true, "skin.path": true, "skin.dynamic": true, "sdcard.size": true, "sdcard.path": true, "hw.initialOrientation": true}
	for _, line := range light {
		key, _, _ := strings.Cut(line, "=")
		replaced[key] = true
	}
	var out []string
	lines := bufio.NewScanner(strings.NewReader(string(data)))
	for lines.Scan() {
		key, value, ok := strings.Cut(lines.Text(), "=")
		if key = strings.TrimSpace(key); ok && !replaced[key] {
			out = append(out, key+"="+strings.TrimSpace(value))
		}
	}
	out = append(out, light...)
	slices.Sort(out)
	return strings.Join(out, "\n") + "\n", nil
}

var (
	iniPathRE = regexp.MustCompile(`(?m)^path\s*=\s*(.+?)\s*$`)
	imageRE   = regexp.MustCompile(`(?m)^image\.sysdir\.1\s*=\s*(.+?)\s*$`)
)

// sourceAVD finds the folder of a virtual device made in Android Studio. With
// no name it picks one with Google services, best an image that isn't locked.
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
		return "", errors.New("make one phone in Android Studio first: Device Manager, Add a new device, any phone, and an image with \"Google APIs\" or \"Google Play\"")
	}
	return best, nil
}

// EraseMasters gives back the master's disk space. The next start makes a new one.
func (d *emulatorDevice) EraseMasters(ctx context.Context) error {
	if err := d.stop(ctx, masterAVD); err != nil {
		return err
	}
	return os.RemoveAll(d.avdHome())
}
