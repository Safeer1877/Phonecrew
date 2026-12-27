package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sha1Of(data []byte) string { sum := sha1.Sum(data); return hex.EncodeToString(sum[:]) }

func TestFetchFile(t *testing.T) {
	fetchRest = time.Millisecond
	data := make([]byte, 3<<20)
	rand.NewChaCha8([32]byte{}).Read(data)
	var asked []string
	how := ""
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Header.Get("Range"))
		switch {
		case how == "breaks off" && len(asked) < 4:
			w = &cutOff{w, 700 << 10}
		case how == "no ranges":
			r.Header.Del("Range")
		case how == "gone":
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	}))
	defer shop.Close()

	for _, tc := range []struct {
		name   string
		before []byte // from an earlier try
		asks   int
	}{
		{"whole", nil, 1},
		{"breaks off", nil, 4},
		{"goes on", data[:1<<20], 1},
		{"no ranges", data[:1<<20], 1},
		{"was too long", append(slices.Clone(data), 1), 1},
		{"was all there", data, 0},
	} {
		how, asked = tc.name, nil
		file := filepath.Join(t.TempDir(), "new", "file.zip")
		os.MkdirAll(filepath.Dir(file), 0o755)
		if tc.before != nil {
			os.WriteFile(file, tc.before, 0o600)
		}
		p := parcel{link: shop.URL, size: int64(len(data)), sum: sha1Of(data), check: sha1.New}
		var heard int64
		if err := fetchFile(t.Context(), p, file, func(n int64) { heard = n }); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if got, _ := os.ReadFile(file); !bytes.Equal(got, data) {
			t.Errorf("%s: something else arrived, %d bytes", tc.name, len(got))
		}
		if len(asked) != tc.asks || tc.asks > 0 && heard != p.size {
			t.Errorf("%s: asked %q, heard of %d bytes", tc.name, asked, heard)
		}
	}

	how = "whole"
	file := filepath.Join(t.TempDir(), "file.zip")
	os.WriteFile(file, make([]byte, 1<<20), 0o600) // an earlier part that is wrong
	p := parcel{link: shop.URL, size: int64(len(data)), sum: sha1Of(data), check: sha1.New}
	if err := fetchFile(t.Context(), p, file, func(int64) {}); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("a damaged file: %v", err)
	}
	if err := fetchFile(t.Context(), p, file, func(int64) {}); err != nil {
		t.Errorf("after a damaged one: %v", err)
	}
	p.size = 0 // nobody said
	if err := fetchFile(t.Context(), p, file, func(int64) {}); err != nil {
		t.Errorf("without a size: %v", err)
	}
	how = "gone"
	p.size, p.sum = 5, ""
	if err := fetchFile(t.Context(), p, filepath.Join(t.TempDir(), "x"), nil); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("a file that is gone: %v", err)
	}
}

// cutOff breaks the connection after some bytes.
type cutOff struct {
	http.ResponseWriter
	left int
}

func (c *cutOff) Write(data []byte) (int, error) {
	if len(data) > c.left {
		c.ResponseWriter.Write(data[:c.left])
		c.ResponseWriter.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
	c.left -= len(data)
	return c.ResponseWriter.Write(data)
}

type packed struct {
	name, text string
	mode       fs.FileMode
}

func pack(files ...packed) []byte {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, f := range files {
		h := &zip.FileHeader{Name: f.name, Method: zip.Deflate}
		h.SetMode(f.mode | 0o644)
		w, _ := z.CreateHeader(h)
		w.Write([]byte(f.text))
	}
	z.Close()
	return out.Bytes()
}

func TestUnzip(t *testing.T) {
	notOnWindows(t, "Google's files for Windows have no links in them, which most people may not make there")
	file := filepath.Join(t.TempDir(), "x.zip")
	disk := strings.Repeat("\x00", 3<<20) + "end"
	os.WriteFile(file, pack(packed{"tool/", "", fs.ModeDir | 0o755}, packed{"tool/bin/run", "#!", 0o755}, packed{"tool/lib/a.so.1", "a", 0},
		packed{"tool/lib/a.so", "a.so.1", fs.ModeSymlink}, packed{"tool/disk.img", disk, 0}, packed{"notes.txt", "", 0}, packed{"tools/other", "", 0}), 0o600)
	if size, err := unzipped(file); err != nil || size != int64(2+1+6+len(disk)) {
		t.Errorf("it takes %d bytes, %v", size, err)
	}
	dir := filepath.Join(t.TempDir(), "tool")
	if err := unzip(t.Context(), file, "tool", dir, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "lib", "a.so")); string(got) != "a" {
		t.Errorf("behind the link is %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "disk.img")); string(got) != disk {
		t.Errorf("the disk has %d bytes", len(got))
	}
	if info, err := os.Stat(filepath.Join(dir, "bin", "run")); err != nil || info.Mode()&0o100 == 0 {
		t.Errorf("the program can't be started: %v", err)
	}
	if list, _ := os.ReadDir(dir); len(list) != 3 {
		t.Errorf("unpacked %v", list)
	}

	for name, bad := range map[string][]packed{
		"a name that leads out":     {{"tool/../../out", "x", 0}, {"tool/../../../out", "x", 0}},
		"a link that leads out":     {{"tool/link", "../../..", fs.ModeSymlink}},
		"a link to a fixed place":   {{"tool/link", "/etc/passwd", fs.ModeSymlink}},
		"writing through its link":  {{"tool/link", "/tmp", fs.ModeSymlink}, {"tool/link/out", "x", 0}},
		"the same name a 2nd time":  {{"tool/a", "x", 0}, {"tool/a", "y", 0}},
		"something else than files": {{"tool/pipe", "", fs.ModeNamedPipe}},
	} {
		os.WriteFile(file, pack(bad...), 0o600)
		top := t.TempDir()
		err := unzip(t.Context(), file, "tool", filepath.Join(top, "a", "b"), func(int64) {})
		if _, out := os.Stat(filepath.Join(top, "out")); out == nil || err == nil && name != "a name that leads out" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// google is a small stand-in for the lists and files that Android Studio reads too.
func google(t *testing.T) (served *atomic.Int32) {
	t.Helper()
	served = &atomic.Int32{}
	files := map[string][]byte{
		"tools.zip": pack(packed{"platform-tools/adb", "#!/bin/sh\n", 0o755}, packed{"platform-tools/adb.exe", "", 0o755}),
		"emu.zip": pack(packed{"emulator/emulator", "#!/bin/sh\n", 0o755}, packed{"emulator/emulator.exe", "", 0o755},
			packed{"emulator/source.properties", "Pkg.Revision=37.3.10\n", 0}),
		"sys-img/google_apis/system.zip": pack(packed{androidArch + "/system.img", "system", 0}),
	}
	archive := func(file, rest string) string {
		data := files[file]
		return fmt.Sprintf("<archives><archive><complete><size>%d</size><checksum type='sha1'>%s</checksum><url>%s</url></complete>%s</archive></archives>",
			len(data), sha1Of(data), filepath.Base(file), rest)
	}
	one := func(path, version, channel, license, archives string) string {
		v := strings.Split(version, ".")
		return fmt.Sprintf("<remotePackage path='%s'><revision><major>%s</major><minor>%s</minor><micro>%s</micro></revision><uses-license ref='%s'/><channelRef ref='%s'/>%s</remotePackage>",
			path, v[0], v[1], v[2], license, channel, archives)
	}
	files["repository2-3.xml"] = []byte("<x:sdk-repository xmlns:x='x'><license id='android-sdk-license' type='text'>\n  Google's terms \n</license>" +
		one("emulator", "38.0.1", "channel-3", "android-sdk-license", archive("emu.zip", "")) +
		one("emulator", "37.3.10", "channel-0", "android-sdk-license", archive("emu.zip", "")) +
		one("emulator", "37.1.11", "channel-0", "android-sdk-license", archive("tools.zip", "")) +
		one("platform-tools", "37.0.0", "channel-0", "android-sdk-license", archive("tools.zip", "")+archive("emu.zip", "<host-os>solaris</host-os>")) + "</x:sdk-repository>")
	files["sys-img/google_apis/sys-img2-3.xml"] = []byte("<x:sdk-sys-img xmlns:x='x'><license id='android-sdk-arm-dbt-license'>System terms</license>" +
		one(androidImage(), "14.0.0", "channel-0", "android-sdk-arm-dbt-license", archive("sys-img/google_apis/system.zip", "")) + "</x:sdk-sys-img>")
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, ".zip") {
			served.Add(1)
		}
		w.Write(data)
	}))
	t.Cleanup(shop.Close)
	was := googleList
	googleList = shop.URL + "/"
	forget := func() { lists.Lock(); lists.at = time.Time{}; lists.Unlock() }
	forget()
	t.Cleanup(func() { googleList = was; forget() })
	return served
}

// bareComputer has nothing on it that phones could use.
func bareComputer(t *testing.T) (home string) {
	t.Helper()
	home = t.TempDir()
	for _, name := range []string{"HOME", "LOCALAPPDATA", "USERPROFILE"} {
		t.Setenv(name, home)
	}
	t.Setenv("PATH", t.TempDir())
	for _, name := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT", "ANDROID_AVD_HOME", "XDG_DATA_HOME", "ANDROID_USER_HOME", "ANDROID_SDK_HOME"} {
		t.Setenv(name, "")
	}
	return home
}

func TestGetAndroid(t *testing.T) {
	if noEmulator() != "" {
		t.Skip(noEmulator())
	}
	served := google(t)
	bareComputer(t)
	if got := lacking(); !slices.Equal(got, []string{"platform-tools", "emulator", androidImage()}) {
		t.Fatalf("lacking %q", got)
	}
	offer := androidOffer(t.Context())
	if !offer.Lacks || offer.Problem != "" || len(offer.Terms) != 2 || offer.Terms[0].Text != "Google's terms" || offer.Size == 0 {
		t.Fatalf("offers %+v", offer)
	}
	quiet := func(Progress) {}
	if err := getAndroid(t.Context(), []string{offer.Terms[0].ID}, quiet); err == nil || served.Load() != 0 {
		t.Errorf("fetched %d files without a yes to all terms: %v", served.Load(), err)
	}
	var steps []string
	say := func(p Progress) {
		if line := fmt.Sprintf("%d/%d %s", p.Step, p.Steps, p.What); !slices.Contains(steps, line) {
			steps = append(steps, line)
		}
	}
	// One yes was kept, so only the other one is missing.
	if err := getAndroid(t.Context(), []string{offer.Terms[1].ID}, say); err != nil {
		t.Fatal(err)
	}
	if len(steps) != 6 || steps[0] != "1/3 Getting Android's tools for phones" || steps[5] != "3/3 Unpacking Android 14 with Google's services" {
		t.Errorf("said %q", steps)
	}
	if got := lacking(); len(got) != 0 {
		t.Errorf("still lacking %q", got)
	}
	if v := emulatorInstalled(); v != "37.3.10" {
		t.Errorf("emulator %s: not the newest stable one", v)
	}
	source, err := sourceAVD("")
	if err != nil || source != ownPhone() {
		t.Errorf("phones would come from %s: %v", source, err)
	}
	config, _ := os.ReadFile(filepath.Join(source, "config.ini"))
	_, image, _ := strings.Cut(string(config), "image.sysdir.1=")
	image, _, _ = strings.Cut(image, "\n")
	if data, _ := os.ReadFile(filepath.Join(image, "system.img")); string(data) != "system" {
		t.Errorf("its Android system is at %q", image)
	}
	if left, _ := os.ReadDir(filepath.Join(ownAndroid(), "downloads")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if offer := androidOffer(t.Context()); offer.Lacks || len(offer.Terms) != 0 || !strings.Contains(offer.Has, "Android Emulator 37.3.10") {
		t.Errorf("now offers %+v", offer)
	}

	// An emulator that is known to freeze is replaced. The terms were accepted.
	os.WriteFile(filepath.Join(ownAndroid(), "emulator", "source.properties"), []byte("Pkg.Revision=37.1.11\n"), 0o644)
	if got := lacking(); !slices.Equal(got, []string{"emulator"}) {
		t.Fatalf("lacking %q", got)
	}
	if err := getAndroid(t.Context(), nil, quiet); err != nil || emulatorInstalled() != "37.3.10" {
		t.Errorf("emulator %s: %v", emulatorInstalled(), err)
	}
}

// Android Studio's things are used as they are, but not an old emulator.
func TestBesideAndroidStudio(t *testing.T) {
	if noEmulator() != "" {
		t.Skip(noEmulator())
	}
	google(t)
	bareComputer(t)
	studio, phones := t.TempDir(), t.TempDir()
	t.Setenv("ANDROID_HOME", studio)
	t.Setenv("ANDROID_AVD_HOME", phones)
	put := func(file, text string) {
		os.MkdirAll(filepath.Dir(file), 0o755)
		os.WriteFile(file, []byte(text), 0o755)
	}
	exe := ""
	if os.PathSeparator == '\\' {
		exe = ".exe"
	}
	put(filepath.Join(studio, "platform-tools", "adb"+exe), "")
	put(filepath.Join(studio, "emulator", "emulator"+exe), "")
	put(filepath.Join(studio, "emulator", "source.properties"), "Pkg.Revision=37.1.11\n")
	list, err := readList(t.Context(), "repository2-3.xml")
	if err != nil {
		t.Fatal(err)
	}
	put(filepath.Join(studio, "licenses", "android-sdk-license"), "\n"+sha1Of([]byte(strings.TrimSpace(list.Licenses[0].Text))))
	put(filepath.Join(phones, "Pixel.ini"), "path="+filepath.Join(phones, "Pixel.avd")+"\n")
	put(filepath.Join(phones, "Pixel.avd", "config.ini"), "image.sysdir.1=system-images/android-36/google_apis/x86_64/\n")
	if err := useAndroid(); err != nil {
		t.Fatal(err)
	}
	if got := lacking(); !slices.Equal(got, []string{"emulator"}) {
		t.Fatalf("lacking %q", got)
	}
	if err := getAndroid(t.Context(), nil, func(Progress) {}); err != nil { // accepted in Android Studio
		t.Fatal(err)
	}
	if v := emulatorInstalled(); v != "37.3.10" {
		t.Errorf("uses emulator %s", v)
	}
	if source, err := sourceAVD(""); err != nil || filepath.Base(source) != "Pixel.avd" {
		t.Errorf("phones would come from %s: %v", source, err)
	}
	if os.Getenv("ANDROID_HOME") != studio {
		t.Errorf("ANDROID_HOME is %s", os.Getenv("ANDROID_HOME"))
	}
}

// The page asks for it, shows how far it is, and can stop it.
func TestGetter(t *testing.T) {
	if noEmulator() != "" {
		t.Skip(noEmulator())
	}
	google(t)
	bareComputer(t)
	news := make(chan struct{}, 100)
	g := &getter{base: t.Context(), changed: func() { news <- struct{}{} }}
	if err := g.begin("everything", nil); err == nil {
		t.Error("began with something unknown")
	}
	offer, _ := g.offer(t.Context(), "android")
	if err := g.begin("android", nil); err != nil {
		t.Fatal(err)
	}
	if err := g.begin("browser", nil); err == nil {
		t.Error("began two things at once")
	}
	waitUntil(t, "the refusal", func() bool { return g.state().Now == nil })
	if got := g.state(); !strings.Contains(got.Problem, "terms") || got.Kind != "android" {
		t.Errorf("says %+v", got)
	}
	g.begin("android", []string{offer.Terms[0].ID, offer.Terms[1].ID})
	waitUntil(t, "the end", func() bool { return g.state().Now == nil })
	if got := g.state(); got.Problem != "" || len(lacking()) != 0 {
		t.Errorf("says %+v, and lacks %q", got, lacking())
	}
	if len(news) == 0 {
		t.Error("the page heard nothing")
	}

	ctx, stop := context.WithCancel(t.Context())
	g = &getter{base: ctx, changed: func() {}}
	block := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))
	defer slow.Close()
	defer close(block)
	defer stop()
	chromeList = slow.URL
	g.begin("browser", nil)
	g.cancel()
	waitUntil(t, "the stop", func() bool { return g.state().Now == nil })
	if got := g.state(); got.Problem != "" {
		t.Errorf("stopping it is no problem, but it says %q", got.Problem)
	}
}

func TestNoHelpFromTheProcessor(t *testing.T) {
	r := newRig(t, crewOfThree)
	if why, _ := cantSpeedUp(t.Context()); why != "" {
		t.Errorf("a computer that can: %q", why)
	}
	accelWorks.Clear()
	os.WriteFile(filepath.Join(r.state, "slow"), nil, 0o644)
	if why, _ := cantSpeedUp(t.Context()); why == "" {
		t.Error("nobody said that Android would be slow")
	}
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s did not come", what)
		}
	}
}
