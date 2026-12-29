package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Every Android phone has a disk of its own, so apps and accounts stay on it
// when it is switched off, when Phonecrew closes and when the computer starts
// again. A new disk is a copy of the master's. The file system lets both share
// what is the same, so a copy takes a moment and hardly any space at first.
//
// With android.fresh the phones have no disk: they all read the master's, start
// within seconds, and forget everything when they close (see master.go).

// A disk is a folder that belongs to one phone. The small .ini file that the
// emulator wants beside it says which one, so a phone can change its name while
// its disk stays where it is.
type disk struct {
	dir string
	way string // the way to start it that worked last (see ways)
	new bool   // it never got as far as being used
}

const (
	wayFile     = "way"     // keeps disk.way
	startedFile = "started" // exists once a phone has been ready for use
)

func (d *emulatorDevice) keeps() bool { return !d.c.Android.Fresh }

func (d *emulatorDevice) iniFile(name string) string { return filepath.Join(d.avdHome(), name+".ini") }

func (d *emulatorDevice) writeINI(name, dir string) error {
	return writeFile(d.iniFile(name), []byte("avd.ini.encoding=UTF-8\npath="+dir+"\n"), 0o644)
}

// disk finds a phone's disk. ok is false when it has none yet.
func (d *emulatorDevice) disk(name string) (k disk, ok bool, err error) {
	data, err := os.ReadFile(d.iniFile(name))
	if errors.Is(err, fs.ErrNotExist) {
		return disk{}, false, nil
	}
	if err != nil {
		return disk{}, false, err
	}
	path := iniPathRE.FindSubmatch(data)
	if path == nil {
		return disk{}, false, fmt.Errorf("%s doesn't say where the phone's disk is", d.iniFile(name))
	}
	// Only the folder's name counts: all of Phonecrew may have been moved.
	k.dir = filepath.Join(d.avdHome(), filepath.Base(string(path[1])))
	if _, err := os.Stat(filepath.Join(k.dir, "config.ini")); err != nil {
		return disk{}, false, fmt.Errorf("the phone's disk is damaged or gone, delete this phone to begin with a new one: %w", err)
	}
	way, _ := os.ReadFile(filepath.Join(k.dir, wayFile))
	k.way = strings.TrimSpace(string(way))
	_, err = os.Stat(filepath.Join(k.dir, startedFile))
	k.new = errors.Is(err, fs.ErrNotExist)
	return k, true, nil
}

// newDisk copies the master for one phone. The master must be off and stay off
// meanwhile. The .ini file comes last, so a copy that was interrupted never
// counts as a disk.
func (d *emulatorDevice) newDisk(ctx context.Context, name, wayName string) error {
	master := filepath.Join(d.avdHome(), masterAVD+".avd")
	dir := filepath.Join(d.avdHome(), name+"-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".avd")
	err := copyFolder(ctx, master, dir)
	if err == nil {
		for _, f := range []string{"ready", "hardware-qemu.ini", "hardware-qemu.ini.lock", "multiinstance.lock", "userdata-qemu.img.lock", "read-snapshot.txt", "emu-launch-params.txt", "snapshots"} {
			err = errors.Join(err, os.RemoveAll(filepath.Join(dir, f)))
		}
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, wayFile), []byte(wayName), 0o644)
	}
	if err == nil {
		err = d.writeINI(name, dir)
	}
	if err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("making the phone's own disk: %w", err)
	}
	return nil
}

// ready makes a disk fit the current setup and place before its phone starts.
func (d *emulatorDevice) ready(name string, k disk) error {
	config := filepath.Join(k.dir, "config.ini")
	data, err := os.ReadFile(config)
	if err != nil {
		return err
	}
	fitting := setLines(string(data), append(d.hardware(), "AvdId="+name, "avd.ini.displayname="+name))
	if fitting != string(data) {
		if err := writeFile(config, []byte(fitting), 0o644); err != nil {
			return err
		}
	}
	files, err := filepath.Glob(filepath.Join(k.dir, "*.qcow2"))
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := settleImage(f); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(f), err)
		}
	}
	return d.writeINI(name, k.dir)
}

// setLines replaces the values of these settings in a config.ini, or adds them.
func setLines(config string, settings []string) string {
	var out []string
	replaced := map[string]bool{}
	for _, s := range settings {
		key, _, _ := strings.Cut(s, "=")
		replaced[key] = true
	}
	for line := range strings.Lines(config) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if key = strings.TrimSpace(key); ok && !replaced[key] {
			out = append(out, key+"="+strings.TrimSpace(value))
		}
	}
	out = append(out, settings...)
	slices.Sort(out)
	return strings.Join(out, "\n") + "\n"
}

// settleImage corrects the one place where a disk image names another file. The
// emulator keeps a disk as two files: how it was at first, and in a .qcow2 file
// everything that changed. The second names the first with its whole path. After
// a copy that would still be the master's file, and after a move a file that is
// gone. The format is described in QEMU's docs/interop/qcow2.
func settleImage(file string) error {
	f, err := os.OpenFile(file, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	head := make([]byte, 24)
	if _, err := f.ReadAt(head, 0); err != nil || string(head[:4]) != "QFI\xfb" {
		return nil // not such an image
	}
	at, size, cluster := int64(binary.BigEndian.Uint64(head[8:])), binary.BigEndian.Uint32(head[16:]), int64(1)<<min(binary.BigEndian.Uint32(head[20:]), 30)
	if at == 0 || size == 0 || size > 1023 || at+int64(size) > cluster {
		return nil // it stands alone
	}
	name := make([]byte, size)
	if _, err := f.ReadAt(name, at); err != nil {
		return err
	}
	base := string(name)
	here := filepath.Join(filepath.Dir(file), filepath.Base(base))
	if !filepath.IsAbs(base) || base == here {
		return nil
	}
	if _, err := os.Stat(here); err != nil {
		return nil // it builds on a file elsewhere, such as Android's own system
	}
	if len(here) > 1023 || at+int64(len(here)) > cluster {
		return errors.New("the path to Phonecrew's folder is too long for the emulator")
	}
	// The name is the last thing in the first block, so a longer one fits. The
	// length goes last: until then the old name still counts.
	if _, err := f.WriteAt([]byte(here), at); err != nil {
		return err
	}
	if _, err := f.WriteAt(binary.BigEndian.AppendUint32(nil, uint32(len(here))), 16); err != nil {
		return err
	}
	return f.Sync()
}

// cold makes the emulator start Android from the disk, like a real phone, and
// keep nothing but the disk. Saving the whole running phone instead would start
// faster, but take a gigabyte or more each time, and going back to it after a
// crash would take the disk back too, with every sign-in since.
var cold = []string{"-no-snapshot-load", "-no-snapshot-save"}

// openOwn starts a phone from its own disk, which it makes first if there is
// none. It is ready to be asked things when this returns.
func (d *emulatorDevice) openOwn(ctx context.Context, p *Phone) (note, error) {
	name := d.c.deviceName(p)
	k, ok, err := d.disk(name)
	if err == nil && !ok {
		if err = d.master(ctx, p.Slot, func(w way) error { return d.newDisk(ctx, name, w.name) }); err == nil {
			k, _, err = d.disk(name)
		}
	}
	if err == nil {
		err = d.ready(name, k)
	}
	if err != nil {
		return note{}, err
	}
	n, wayName, err := d.startOwn(ctx, name, p.Slot, k)
	if err != nil {
		if k.new && ctx.Err() == nil { // nothing is on it yet, and the copy may be what is wrong
			cleanCtx, cancel := context.WithTimeout(context.Background(), closeLimit)
			err = errors.Join(err, d.stop(cleanCtx, name), d.eraseDisk(name))
			cancel()
		}
		return note{}, err
	}
	if wayName != k.way {
		if err := os.WriteFile(filepath.Join(k.dir, wayFile), []byte(wayName), 0o644); err != nil {
			d.abortStart(name, n, nil)
			return note{}, err
		}
	}
	if k.new {
		if err := d.first(ctx, name, n); err != nil {
			d.abortStart(name, n, nil)
			if ctx.Err() == nil {
				err = errors.Join(err, d.eraseDisk(name))
			}
			return note{}, err
		}
		if err := os.WriteFile(filepath.Join(k.dir, startedFile), nil, 0o644); err != nil {
			d.abortStart(name, n, nil)
			return note{}, err
		}
	}
	return n, nil
}

// startOwn tries the way that worked last first. Another one may be needed after
// an update of the emulator or of the system.
func (d *emulatorDevice) startOwn(ctx context.Context, name string, slot int, k disk) (n note, wayName string, err error) {
	ways := d.ways()
	start, _ := resolveWay(ways, k.way)
	configPath := filepath.Join(k.dir, "config.ini")
	savedConfig, _ := os.ReadFile(configPath)
	wrotePlain := false
	restoreConfig := func() {
		if wrotePlain && len(savedConfig) > 0 {
			_ = writeFile(configPath, savedConfig, 0o644)
			wrotePlain = false
		}
	}
	var first error
	for i := range ways {
		w := ways[(start+i)%len(ways)]
		if w.plain {
			if source, sErr := sourceAVD(d.c.Android.AVD); sErr == nil {
				if plain, pErr := originalConfigFor(source, name); pErr == nil {
					if wErr := writeFile(configPath, []byte(plain), 0o644); wErr == nil {
						wrotePlain = true
					}
				}
			}
		} else if wrotePlain && len(savedConfig) > 0 {
			restoreConfig()
		}
		var exited <-chan struct{}
		if n, exited, err = d.start(name, name, slot, w, cold...); err != nil {
			restoreConfig()
			return note{}, "", err
		}
		if err = d.booted(ctx, name, n.port, exited); err == nil {
			return n, w.name, nil
		}
		var closed *closedError
		var timedOut *bootTimeoutError
		if (!errors.As(err, &closed) && !errors.As(err, &timedOut)) || ctx.Err() != nil {
			restoreConfig()
			d.abortStart(name, n, exited)
			return note{}, "", err
		}
		if first == nil {
			first = err
		}
		if timedOut != nil {
			d.abortStart(name, n, exited)
		} else if err := d.stop(ctx, name); err != nil {
			restoreConfig()
			d.abortStart(name, n, exited)
			return note{}, "", err
		}
	}
	restoreConfig()
	return note{}, "", first
}

// first does what a new phone needs once.
func (d *emulatorDevice) first(ctx context.Context, name string, n note) error {
	if !d.c.Android.OwnIDs {
		return nil
	}
	if err := d.ownID(ctx, emulatorSerial(n.port)); err != nil {
		return err
	}
	return d.booted(ctx, name, n.port, nil)
}

// eraseDisk deletes a phone's disk, with everything on it.
func (d *emulatorDevice) eraseDisk(name string) error {
	data, err := os.ReadFile(d.iniFile(name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.Remove(d.iniFile(name)); err != nil {
		return err
	}
	if path := iniPathRE.FindSubmatch(data); path != nil {
		return os.RemoveAll(filepath.Join(d.avdHome(), filepath.Base(string(path[1]))))
	}
	return nil
}

// powerOff switches a phone off like a person would, so that Android writes
// everything to its disk. It only asks: stop makes sure.
func (d *emulatorDevice) powerOff(ctx context.Context, name string, n note) {
	ask := func(args ...string) {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		adb(ctx, emulatorSerial(n.port), args...)
	}
	ask("shell", "sync") // in case the phone is too stuck for the rest
	ask("shell", "reboot", "-p")
	d.gone(ctx, name)
}
