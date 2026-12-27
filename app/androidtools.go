package main

import (
	"cmp"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Android phones need three things from Google: the emulator, adb, which talks
// to phones, and an Android system. Android Studio brings them. On a computer
// without it, Phonecrew fetches them by itself from the lists that Android
// Studio reads too, once the person has accepted Google's terms. Nobody may pass
// these files on, so they are never part of Phonecrew's own downloads.

const (
	androidList  = "https://dl.google.com/android/repository/"
	androidLevel = "34" // Android 14: the lightest one that today's apps still run on
	androidName  = "Android 14"
)

// repository is one of Google's lists.
type repository struct {
	Licenses []struct {
		ID   string `xml:"id,attr"`
		Text string `xml:",chardata"`
	} `xml:"license"`
	Packages []struct {
		Path     string `xml:"path,attr"`
		Revision struct {
			Major int `xml:"major"`
			Minor int `xml:"minor"`
			Micro int `xml:"micro"`
		} `xml:"revision"`
		License struct {
			Ref string `xml:"ref,attr"`
		} `xml:"uses-license"`
		Channel struct {
			Ref string `xml:"ref,attr"`
		} `xml:"channelRef"`
		Archives []struct {
			Size int64  `xml:"complete>size"`
			Sum  string `xml:"complete>checksum"`
			File string `xml:"complete>url"`
			OS   string `xml:"host-os"`
			Arch string `xml:"host-arch"`
		} `xml:"archives>archive"`
	} `xml:"remotePackage"`
}

// Terms are what the person has to accept before something is fetched.
type Terms struct {
	ID    string `json:"id"` // of exactly this text
	Title string `json:"title"`
	Text  string `json:"text"`
	name  string // Google's own name for it
}

// androidPart is one of the three.
type androidPart struct {
	parcel
	name    string // for people
	inner   string // the folder that everything in the .zip is in
	dir     string // where it belongs in the folder of tools
	version string
	terms   Terms
}

// ownAndroid is Phonecrew's own folder of Android's tools. It is laid out like
// Android Studio's, because the emulator expects that.
func ownAndroid() string {
	home, err := ownHome()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "android")
}

// androidArch is the processor in Android's words. The emulator runs only phones
// with the processor of the computer.
var androidArch = map[string]string{"amd64": "x86_64", "arm64": "arm64-v8a"}[runtime.GOARCH]

// noEmulator says why Google's emulator can't run on this kind of computer.
func noEmulator() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64", "windows/amd64", "darwin/arm64", "darwin/amd64":
		return ""
	}
	return "Google makes no Android emulator for this kind of processor (" + runtime.GOARCH + " with " + systemName + ")."
}

// lacking lists what is missing for Android phones, in Google's names. An
// emulator that is known to hang counts as missing.
func lacking() (parts []string) {
	if _, err := exec.LookPath("adb"); err != nil {
		parts = append(parts, "platform-tools")
	}
	if v := emulatorInstalled(); v == "" || older(v, freezeFixed) {
		parts = append(parts, "emulator")
	}
	if _, err := sourceAVD(""); err != nil {
		parts = append(parts, androidImage())
	}
	return parts
}

func androidImage() string {
	return "system-images;android-" + androidLevel + ";google_apis;" + androidArch
}

var revisionRE = regexp.MustCompile(`(?m)^Pkg\.Revision\s*=\s*([\d.]+)`)

// emulatorInstalled is the version of the emulator that would be started, or ""
// without one. One that doesn't say its version counts as new.
func emulatorInstalled() string {
	path, err := exec.LookPath("emulator")
	if err != nil {
		return ""
	}
	return cmp.Or(toolVersion(filepath.Dir(path)), "99")
}

func toolVersion(dir string) string {
	data, _ := os.ReadFile(filepath.Join(dir, "source.properties"))
	if m := revisionRE.FindSubmatch(data); m != nil {
		return string(m[1])
	}
	return ""
}

var lists struct {
	sync.Mutex
	read map[string]*repository
	at   time.Time
}

// readList gets one of Google's lists, and remembers it for an hour.
func readList(ctx context.Context, file string) (*repository, error) {
	lists.Lock()
	defer lists.Unlock()
	if time.Since(lists.at) > time.Hour {
		lists.read, lists.at = map[string]*repository{}, time.Now()
	}
	if r := lists.read[file]; r != nil {
		return r, nil
	}
	data, err := fetchText(ctx, googleList+file)
	if err != nil {
		return nil, fmt.Errorf("could not read Google's list of Android tools: %w", err)
	}
	r := &repository{}
	if err := xml.Unmarshal(data, r); err != nil {
		return nil, fmt.Errorf("could not understand Google's list of Android tools: %w", err)
	}
	lists.read[file] = r
	return r, nil
}

var googleList = androidList // replaced in tests

// fetchText gets something small.
func fetchText(ctx context.Context, link string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", link, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", r.URL.Host, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

// findParts looks up what is missing in Google's lists: the newest stable one
// for this computer.
func findParts(ctx context.Context, missing []string) ([]androidPart, error) {
	const images = "sys-img/google_apis/"
	host := [2]string{map[string]string{"darwin": "macosx"}[runtime.GOOS], map[string]string{"amd64": "x64", "arm64": "aarch64"}[runtime.GOARCH]}
	host[0] = cmp.Or(host[0], runtime.GOOS)
	var parts []androidPart
	for _, want := range missing {
		file, folder := "repository2-3.xml", ""
		part := androidPart{name: map[string]string{"emulator": "Android Emulator", "platform-tools": "Android's tools for phones"}[want], inner: want, dir: want}
		if strings.HasPrefix(want, "system-images;") {
			file, folder = images+"sys-img2-3.xml", images
			part.name, part.inner = androidName+" with Google's services", androidArch
			part.dir = filepath.Join(strings.Split(want, ";")...)
		}
		list, err := readList(ctx, file)
		if err != nil {
			return nil, err
		}
		for _, p := range list.Packages {
			version := fmt.Sprintf("%d.%d.%d", p.Revision.Major, p.Revision.Minor, p.Revision.Micro)
			if p.Path != want || p.Channel.Ref != "channel-0" || part.version != "" && !older(part.version, version) {
				continue
			}
			for _, a := range p.Archives {
				if a.OS != "" && a.OS != host[0] || a.Arch != "" && a.Arch != host[1] {
					continue
				}
				part.version = version
				part.parcel = parcel{link: googleList + folder + a.File, size: a.Size, sum: a.Sum, check: sha1.New}
				part.terms = Terms{name: p.License.Ref}
			}
		}
		if part.version == "" {
			return nil, fmt.Errorf("Google's list has no %s for this kind of computer", part.name)
		}
		for _, l := range list.Licenses {
			if l.ID == part.terms.name {
				text := strings.TrimSpace(l.Text)
				sum := sha1.Sum([]byte(text)) // the same number as Android Studio's
				part.terms.ID, part.terms.Text = hex.EncodeToString(sum[:]), text
				part.terms.Title = "Google's terms for Android's tools"
				if strings.Contains(l.ID, "arm-dbt") {
					part.terms.Title = "Google's terms for the Android system"
				}
			}
		}
		if part.terms.ID == "" {
			return nil, errors.New("Google's list doesn't say its terms")
		}
		parts = append(parts, part)
	}
	return parts, nil
}

// accepted tells whether the person said yes to these terms before, here or in
// Android Studio, which writes it down in the same way.
func accepted(t Terms) bool {
	for _, dir := range []string{ownAndroid(), androidSDK()} {
		data, _ := os.ReadFile(filepath.Join(dir, "licenses", t.name))
		if slices.Contains(strings.Fields(string(data)), t.ID) {
			return true
		}
	}
	return false
}

func accept(t Terms) error {
	file := filepath.Join(ownAndroid(), "licenses", t.name)
	old, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return writeFile(file, fmt.Appendf(old, "\n%s", t.ID), 0o644)
}

// androidRoom is how many times the size of its download a part needs while it
// is unpacked.
const androidRoom = 4

// getAndroid fetches what is missing for Android phones. The person must have
// accepted all terms.
func getAndroid(ctx context.Context, yes []string, say func(Progress)) error {
	if why := noEmulator(); why != "" {
		return errors.New(why)
	}
	parts, err := findParts(ctx, lacking())
	if err != nil {
		return err
	}
	var size int64
	for _, p := range parts {
		if !accepted(p.terms) {
			if !slices.Contains(yes, p.terms.ID) {
				return errors.New("accept Google's terms first")
			}
			if err := accept(p.terms); err != nil {
				return err
			}
		}
		size += p.size
	}
	home := ownAndroid()
	if err := os.MkdirAll(filepath.Join(home, "platforms"), 0o755); err != nil { // the emulator looks for this folder
		return err
	}
	if err := enoughRoom(home, size*androidRoom); err != nil {
		return err
	}
	for i, p := range parts {
		if err := getPart(ctx, home, p, func(g Progress) { g.Step, g.Steps = i+1, len(parts); say(g) }); err != nil {
			return fmt.Errorf("%s: %w", p.name, err)
		}
	}
	if err := writeOwnPhone(home); err != nil {
		return err
	}
	return useAndroid()
}

// androidOffer tells what is there and what would be fetched.
func androidOffer(ctx context.Context) *Offer {
	o := &Offer{Has: androidReady(ctx).Device, Problem: noEmulator()}
	missing := lacking()
	o.Lacks = len(missing) > 0
	if v := emulatorInstalled(); v != "" && v != "99" {
		o.Has = strings.TrimPrefix(o.Has+", Android Emulator "+v, ", ")
	}
	if o.Problem != "" || !o.Lacks {
		return o
	}
	parts, err := findParts(ctx, missing)
	if err != nil {
		o.Problem = err.Error()
		return o
	}
	for _, p := range parts {
		o.Size += p.size
		if !accepted(p.terms) && !slices.ContainsFunc(o.Terms, func(t Terms) bool { return t.ID == p.terms.ID }) {
			o.Terms = append(o.Terms, p.terms)
		}
	}
	return o
}

func enoughRoom(dir string, need int64) error {
	if free, err := freeDiskMB(dir); err == nil && int64(free) < need>>20 {
		return fmt.Errorf("this needs about %d GB of free disk space for a while, and %d GB are free", need>>30+1, free>>10)
	}
	return nil
}

// getPart fetches one part and puts it in its place.
func getPart(ctx context.Context, home string, p androidPart, say func(Progress)) error {
	file := filepath.Join(home, "downloads", filepath.Base(p.link))
	g := Progress{What: "Getting " + p.name, Total: p.size}
	say(g)
	if err := fetchFile(ctx, p.parcel, file, func(n int64) { g.Done = n; say(g) }); err != nil {
		return err
	}
	size, err := unzipped(file)
	if err != nil {
		return err
	}
	g = Progress{What: "Unpacking " + p.name, Total: size}
	say(g)
	if err := unpackInto(ctx, file, p.inner, filepath.Join(home, p.dir), func(n int64) { g.Done = n; say(g) }); err != nil {
		return err
	}
	return os.Remove(file)
}

// unpackInto unpacks a .zip beside its place and then moves it there, so that
// half a tool never counts as one.
func unpackInto(ctx context.Context, file, inner, dir string, got func(int64)) error {
	fresh, old := dir+".new", dir+".old"
	for _, d := range []string{fresh, old} {
		if err := os.RemoveAll(d); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	if err := unzip(ctx, file, inner, fresh, got); err != nil {
		return errors.Join(err, os.RemoveAll(fresh))
	}
	if err := os.Rename(dir, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Join(fmt.Errorf("the old one is still in use, switch off all Android phones first: %w", err), os.RemoveAll(fresh))
	}
	if err := os.Rename(fresh, dir); err != nil {
		return errors.Join(err, os.Rename(old, dir))
	}
	return os.RemoveAll(old)
}

// ownPhone is the virtual device that Phonecrew's master is made from when there
// is none from Android Studio.
func ownPhone() string { return filepath.Join(ownAndroid(), "phones", androidName+".avd") }

// writeOwnPhone describes that device. Android Studio writes the same for a new
// phone; what makes phones light comes on top of it later (see lightSettings).
func writeOwnPhone(home string) error {
	image := filepath.Join(home, filepath.Join(strings.Split(androidImage(), ";")...))
	if _, err := os.Stat(filepath.Join(image, "system.img")); err != nil {
		return nil // Android Studio's phones are used
	}
	config := setLines("", []string{
		"AvdId=phonecrew-original", "PlayStore.enabled=no", "abi.type=" + androidArch, "avd.ini.displayname=" + androidName, "avd.ini.encoding=UTF-8",
		"fastboot.chosenSnapshotFile=", "fastboot.forceChosenSnapshotBoot=no", "fastboot.forceColdBoot=no", "fastboot.forceFastBoot=yes",
		"hw.accelerometer=yes", "hw.arc=no", "hw.battery=yes", "hw.cpu.arch=" + map[string]string{"x86_64": "x86_64", "arm64-v8a": "arm64"}[androidArch], "hw.dPad=no",
		"hw.gps=yes", "hw.gpu.enabled=yes", "hw.gpu.mode=auto", "hw.keyboard=yes", "hw.lcd.density=420", "hw.lcd.height=2400", "hw.lcd.width=1080",
		"hw.mainKeys=no", "hw.sensors.orientation=yes", "hw.sensors.proximity=yes", "hw.trackBall=no",
		"image.sysdir.1=" + image + string(filepath.Separator),
		"runtime.network.latency=none", "runtime.network.speed=full", "tag.display=Google APIs", "tag.id=google_apis", "target=android-" + androidLevel,
	})
	if err := os.MkdirAll(ownPhone(), 0o755); err != nil {
		return err
	}
	return writeFile(filepath.Join(ownPhone(), "config.ini"), []byte(config), 0o644)
}

// useAndroid puts Android's tools within reach, Android Studio's or Phonecrew's
// own. It is called again when something new was fetched.
func useAndroid() error {
	own, sdk := ownAndroid(), androidSDK()
	path := os.Getenv("PATH")
	add := func(first bool, dir string) {
		dirs := filepath.SplitList(path)
		if slices.Contains(dirs, dir) {
			if !first || dirs[0] == dir {
				return
			}
			path = strings.Join(slices.DeleteFunc(dirs, func(d string) bool { return d == dir }), string(os.PathListSeparator))
		}
		if first {
			path = dir + string(os.PathListSeparator) + path
		} else {
			path += string(os.PathListSeparator) + dir
		}
	}
	for _, home := range []string{sdk, own} { // Android Studio's come first
		if home != "" {
			add(false, filepath.Join(home, "platform-tools"))
			add(false, filepath.Join(home, "emulator"))
		}
	}
	if err := os.Setenv("PATH", path); err != nil {
		return err
	}
	// Except an emulator that is older than Phonecrew's.
	mine := filepath.Join(own, "emulator")
	if v := toolVersion(mine); v != "" && older(emulatorInstalled(), v) {
		add(true, mine)
		if err := os.Setenv("PATH", path); err != nil {
			return err
		}
	}
	if sdk == "" {
		if _, err := os.Stat(filepath.Join(own, "platforms")); err == nil {
			sdk = own
		}
	}
	if sdk != "" && os.Getenv("ANDROID_HOME") == "" { // the emulator and the scripts' player look here
		return os.Setenv("ANDROID_HOME", sdk)
	}
	return nil
}

var accelRE = regexp.MustCompile(`(?s)accel:\s*(\d+)\s*(.*?)\s*accel\b`)

var accelWorks sync.Map // by the emulator's version

// cantSpeedUp tells why the emulator can't use the processor's help for virtual
// machines. Without it Android would be too slow to use. It is "" when all is
// well. fixable means that switchOnVirtual can help.
func cantSpeedUp(ctx context.Context) (why string, fixable bool) {
	if os.Getenv("ANDROID_I_WANT_MY_TCG") == "yes" { // the emulator's own switch for "I know, do it anyway"
		return "", false
	}
	version := emulatorInstalled()
	if _, ok := accelWorks.Load(version); ok {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := output(ctx, nil, "emulator", "-accel-check")
	if err == nil {
		accelWorks.Store(version, true)
		return "", false
	}
	said := err.Error()
	if m := accelRE.FindStringSubmatch(said); m != nil {
		said = m[2]
	} else if m := accelRE.FindStringSubmatch(out); m != nil {
		said = m[2]
	}
	why, fixable = noVirtual()
	return cmp.Or(why, "This computer can't run Android quickly enough: "+said), fixable
}
