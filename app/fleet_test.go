package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// These tests replace Apple's, Google's and Docker's tools with the Go
// stand-in binary built from testdata/fakebin. They prove phonecrew's own
// logic, not that real phones start.

type visit struct{ path, query, ip, user, pass string }

type rig struct {
	*Fleet
	t      *testing.T
	state  string
	out    *printed
	mu     sync.Mutex
	visits []visit
}

func newRig(t *testing.T, rest string) *rig {
	t.Helper()
	r := &rig{t: t, state: t.TempDir(), out: &printed{}}
	bin := fakeBinDir
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE", r.state)
	for _, d := range []string{"ios", "android"} {
		os.Mkdir(filepath.Join(r.state, d), 0o755)
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		user, pass, _ := req.BasicAuth()
		r.mu.Lock()
		defer r.mu.Unlock()
		r.visits = append(r.visits, visit{req.URL.Path, req.URL.RawQuery, req.Header.Get("X-Forwarded-For"), user, pass})
	}))
	t.Cleanup(backend.Close)

	// One phone made in Android Studio, with Google services.
	avd := filepath.Join(r.state, "avd")
	os.MkdirAll(filepath.Join(avd, "lite.avd"), 0o755)
	os.WriteFile(filepath.Join(avd, "lite.ini"), []byte("path="+filepath.Join(avd, "lite.avd")+"\n"), 0o644)
	os.WriteFile(filepath.Join(avd, "lite.avd", "config.ini"), []byte("AvdId = lite\nhw.ramSize = 4096\nimage.sysdir.1 = system-images/android-36/google_apis/arm64-v8a/\n"), 0o644)
	t.Setenv("ANDROID_AVD_HOME", avd)
	var screen bytes.Buffer
	png.Encode(&screen, image.NewRGBA(image.Rect(0, 0, 720, 1280)))
	os.WriteFile(filepath.Join(r.state, "screen.png"), screen.Bytes(), 0o644)
	r.show(1)

	dir := t.TempDir()
	for _, f := range []string{"crew.apk", "clock-in.yaml", "approve.yaml", "fail.yaml", "idle.yaml", "hang.yaml"} {
		os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	os.Mkdir(filepath.Join(dir, "Crew.app"), 0o755)
	os.WriteFile(filepath.Join(dir, "Crew.app", "Info.plist"), []byte("plist"), 0o644)
	text := strings.Replace(base, "https://staging.example.com", backend.URL, 1)
	text = strings.Replace(text, "android: {avd: lite}", "", 1) + fmt.Sprintf("relay: {first_port: %d}\n", freePort(t)) + rest
	file := filepath.Join(dir, "fleet.yaml")
	os.WriteFile(file, []byte(text), 0o600)
	c, err := LoadConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	r.Fleet = NewFleet(c, printTo(r.out))
	r.memory = func(context.Context) (Memory, error) { return Memory{FreePercent: 80}, nil }
	r.disk = func(string) (int, error) { return 100 << 10, nil }
	pollEvery, masterRest, settle, watchCPU, restHome = 10*time.Millisecond, 0, 0, 100*time.Millisecond, 100*time.Millisecond
	return r
}

// printed is what a person would read. Phones report at the same time.
type printed struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (p *printed) Write(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.text.Write(data)
}

func (p *printed) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.text.String()
}

func (p *printed) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.text.Reset()
}

// show puts a plain colour on the screen of every Android phone.
func (r *rig) show(colour byte) {
	screen := binary.LittleEndian.AppendUint32(nil, 720)
	for _, n := range []uint32{1280, 1, 0} {
		screen = binary.LittleEndian.AppendUint32(screen, n)
	}
	os.WriteFile(filepath.Join(r.state, "screen.raw"), append(screen, bytes.Repeat([]byte{colour}, 720*1280*4)...), 0o644)
}

// count is how often a tool was called this way.
func (r *rig) count(call string) int { return strings.Count(r.calls(), call) }

func (r *rig) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatalf("%v\n%s", err, r.out)
	}
}

func (r *rig) calls() string {
	data, _ := os.ReadFile(filepath.Join(r.state, "calls"))
	return string(data)
}

const twoRoles = `
ios: {keep: [web, store]}
android: {avd: lite, first_port: 5570}
groups:
  - {name: guards, platform: ios, count: 3, app: crew, flow: clock-in.yaml, env: {SITE: north}, accounts: [{username: g1, password: a}, {username: g2, password: b}, {username: g3, password: secret3}]}
  - {name: managers, platform: android, count: 2, app: crew, flow: approve.yaml, share_account: true, accounts: [{username: boss, password: z}]}
scenarios:
  shift: [{guards: clock-in.yaml}, {managers: approve.yaml}]
  broken: [{guards: fail.yaml}, {managers: approve.yaml}]
`

func TestWholeShift(t *testing.T) {
	r := newRig(t, twoRoles)
	ctx := context.Background()
	t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
	r.must(r.Up(ctx, r.c.phones, false))
	r.must(r.Up(ctx, r.c.phones, false)) // starting twice must not create more phones
	calls := r.calls()
	for call, want := range map[string]int{
		"simctl create": 1, "simctl clone": 3, // one master, three copies
		"emulator -avd phonecrew": 3, "-no-snapshot-load": 3, // one master, two phones with their own disks
	} {
		if n := strings.Count(calls, call); n != want {
			t.Errorf("%s was called %d times, want %d", call, n, want)
		}
	}
	for _, call := range []string{"pm disable-user --user 0 com.google.android.youtube", "pm clear com.google.android.gsf"} {
		if !strings.Contains(calls, call) {
			t.Errorf("the Android master was not prepared with: %s", call)
		}
	}
	if strings.Contains(calls, "disable-user --user 0 com.google.android.gms") {
		t.Error("Google services were switched off")
	}
	if !strings.Contains(calls, "simslim on UDID-phonecrew.demo.guards-1 --except store,web") {
		t.Error("the simulator was not slimmed with the kept services")
	}
	first := filepath.Join(r.state, "data-UDID-phonecrew.demo.guards-1", "Library")
	for _, call := range []string{
		"plutil -replace HWKeyboardAutocorrection -bool false " + filepath.Join(first, "Preferences", "com.apple.keyboard.preferences.plist"),
		"plutil -remove iconLists.0.0 " + filepath.Join(first, "SpringBoard", "IconState.plist"),
		"plutil -remove today.0 " + filepath.Join(first, "SpringBoard", "IconState.plist"),
	} {
		if before, _, ok := strings.Cut(calls, call+"\n"); !ok || strings.Contains(before, "bootstatus UDID-phonecrew.demo.guards-1 ") {
			t.Errorf("not done before the first start of an iPhone: %s", call)
		}
	}

	r.must(r.Run(ctx, r.c.phones, "shift", ""))
	var got []string
	for _, v := range r.visits {
		got = append(got, strings.Join([]string{v.path, v.query, v.ip, v.user, v.pass}, " "))
	}
	if len(got) != 5 {
		t.Fatalf("backend saw %d visits, want 5: %v", len(got), got)
	}
	for _, v := range got[:3] {
		if !strings.HasPrefix(v, "/clock-in") {
			t.Errorf("%s came before every guard had clocked in", v)
		}
	}
	sort.Strings(got)
	want := []string{
		"/approve phone=managers-1&role=managers&site= 10.77.2.1 boss z",
		"/approve phone=managers-2&role=managers&site= 10.77.2.2 boss z",
		"/clock-in phone=guards-1&role=guards&site=north 10.77.1.1 g1 a",
		"/clock-in phone=guards-2&role=guards&site=north 10.77.1.2 g2 b",
		"/clock-in phone=guards-3&role=guards&site=north 10.77.1.3 g3 secret3",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if strings.Contains(r.calls(), "secret3") {
		t.Error("a password was put on a command line")
	}
	if strings.Contains(r.out.String(), "WARNING") {
		t.Errorf("unexpected warning:\n%s", r.out)
	}

	// Each group's own flow, limited to some phones.
	r.visits = nil
	guards, _ := r.c.Select("guards")
	r.must(r.Run(ctx, guards, "shift", "")) // the managers' step is left out
	if len(r.visits) != 3 {
		t.Errorf("backend saw %d visits, want 3", len(r.visits))
	}
	r.visits = nil
	some, _ := r.c.Select("guards-2,managers-1")
	r.must(r.Run(ctx, some, "", ""))
	if len(r.visits) != 2 {
		t.Errorf("backend saw %d visits, want 2", len(r.visits))
	}

	r.must(r.Down(ctx, r.c.phones, false))
	r.out.Reset()
	r.must(r.Status(ctx, r.c.phones))
	if n := strings.Count(r.out.String(), " off\n"); n != 5 {
		t.Errorf("status after down:\n%s", r.out)
	}
	if err := r.Run(ctx, some, "", ""); err == nil {
		t.Error("ran on phones that are off")
	}
	r.must(r.Down(ctx, r.c.phones, true))
	r.must(r.EraseMasters(ctx))
	if _, err := os.Stat(filepath.Join(r.c.dir, ".phonecrew", "android")); err == nil {
		t.Error("the Android master is still there after erase")
	}
	if left, _ := os.ReadDir(filepath.Join(r.state, "ios")); len(left) != 0 {
		t.Errorf("%d simulators left after erase", len(left))
	}
	if strings.Contains(r.calls(), "USER-OWN") {
		t.Error("touched a simulator that belongs to the user")
	}
}

func TestFailureStopsLaterSteps(t *testing.T) {
	r := newRig(t, twoRoles)
	ctx := context.Background()
	t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
	r.must(r.Up(ctx, r.c.phones, false))
	err := r.Run(ctx, r.c.phones, "broken", "")
	if err == nil || !strings.Contains(err.Error(), "step 1: 3 of 3 phones failed") {
		t.Errorf("error = %v", err)
	}
	if len(r.visits) != 0 {
		t.Error("the managers ran although the guards failed")
	}
}

func TestWarnsWhenTheAppSkipsTheRelay(t *testing.T) {
	r := newRig(t, "groups: [{name: a, platform: ios, count: 1, app: crew, flow: idle.yaml}]")
	r.must(r.Up(context.Background(), r.c.phones, false))
	r.must(r.Run(context.Background(), r.c.phones, "", ""))
	if !strings.Contains(r.out.String(), "WARNING: the app never used http://localhost:") {
		t.Errorf("no warning:\n%s", r.out)
	}
}

func TestEmulatorProblems(t *testing.T) {
	r := newRig(t, "android: {first_port: 5576, extra_args: [broken]}\ngroups: [{name: a, platform: android, count: 1, app: crew}]")
	start := time.Now()
	if err := r.Up(context.Background(), r.c.phones, false); err == nil || !strings.Contains(r.out.String(), "closed while starting: Unknown AVD name [broken] (") {
		t.Errorf("error = %v\n%s", err, r.out)
	}
	if time.Since(start) > 10*time.Second {
		t.Error("waited too long for an emulator that had already closed")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:5576")
	if err != nil {
		t.Skip(err)
	}
	defer ln.Close()
	r.out.Reset()
	if err := r.Up(context.Background(), r.c.phones, false); err == nil || !strings.Contains(r.out.String(), "Unknown AVD") {
		t.Errorf("gave up because another emulator has the usual port: %v\n%s", err, r.out)
	}
}

func TestOtherWaysToStart(t *testing.T) {
	freezes := func(t *testing.T, r *rig, args string) {
		r.must(os.WriteFile(filepath.Join(r.state, "freezes"), []byte(args), 0o600))
	}
	const setup = "android: {fresh: true, first_port: 5566%s}\ngroups: [{name: a, platform: android, count: 3, app: crew}]"
	ctx := context.Background()

	t.Run("one works", func(t *testing.T) {
		r := newRig(t, fmt.Sprintf(setup, ""))
		t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
		gpuChip := "auto"
		if runtime.GOOS == "darwin" {
			gpuChip = "host"
		}
		freezes(t, r, "-gpu "+gpuChip+" -feature QuickbootFileBacked")
		r.must(r.Up(ctx, r.c.phones, false))
		if out := r.out.String(); !strings.Contains(out, "Android Emulator 36.1.9.0 closed while starting: detected a hanging thread") ||
			!strings.Contains(out, "This works. The difference: the processor draws") {
			t.Errorf("did not tell what it did:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(r.c.dir, ".phonecrew", "logs", "phonecrew-try-1.log")); err != nil {
			t.Error("the log of the failure is gone")
		}
		// The next start knows which way works.
		r.must(r.Down(ctx, r.c.phones, false))
		before := r.count("-gpu " + gpuChip)
		r.must(NewFleet(r.c, printTo(r.out)).devices["emulator"].Up(ctx, r.c.phones[0]))
		if r.count("-gpu "+gpuChip) != before || r.count("-gpu swiftshader_indirect -feature QuickbootFileBacked -read-only") != 5 {
			t.Errorf("did not remember the way that works:\n%s", r.calls())
		}
	})
	t.Run("only the copies freeze", func(t *testing.T) {
		r := newRig(t, fmt.Sprintf(setup, ""))
		t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
		freezes(t, r, "-feature QuickbootFileBacked -read-only")
		r.must(r.Up(ctx, r.c.phones, false))
		if !strings.Contains(r.out.String(), "This works. The difference: every phone needs its own memory") {
			t.Errorf("a master whose copies freeze was used:\n%s", r.out)
		}
	})
	t.Run("only like Android Studio", func(t *testing.T) {
		r := newRig(t, "android: {first_port: 5566}\ngroups: [{name: a, platform: android, count: 2, app: crew}]")
		t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
		freezes(t, r, "-no-window")
		r.must(r.Up(ctx, r.c.phones, false))
		out, calls := r.out.String(), r.calls()
		for _, want := range []string{"Google fixed freezes at the start in Android Emulator 37.3.10", "Trying another way, 6 of 6: as Android Studio", "This works. The difference: as Android Studio"} {
			if !strings.Contains(out, want) {
				t.Errorf("%q is missing in:\n%s", want, out)
			}
		}
		if n := strings.Count(calls, "emulator -avd"); n != 8 { // six for the master, then each phone once
			t.Errorf("started %d emulators, want 8:\n%s", n, calls)
		}
		config, err := os.ReadFile(filepath.Join(r.c.dir, ".phonecrew", "android", "phonecrew.avd", "config.ini"))
		if err != nil || strings.Contains(string(config), "hw.lcd.vsync") || !strings.Contains(string(config), "AvdId=phonecrew\n") {
			t.Errorf("the master should have the original's settings (%v):\n%s", err, config)
		}
	})
	t.Run("none works", func(t *testing.T) {
		r := newRig(t, fmt.Sprintf(setup, ", extra_args: [-gpu, host]"))
		freezes(t, r, "-avd")
		err := r.Up(ctx, r.c.phones, false)
		if err == nil || !strings.Contains(err.Error(), "3 of 3 phones failed: ") || !strings.Contains(err.Error(), "None of the 2 ways") {
			t.Errorf("error = %v", err)
		}
		if n := r.count("emulator -avd"); n != 2 {
			t.Errorf("three phones tried %d times, want both ways once", n)
		}
	})
}

func TestContainers(t *testing.T) {
	r := newRig(t, "android: {engine: redroid}\ngroups: [{name: a, platform: android, count: 2, app: crew, flow: clock-in.yaml}]")
	ctx := context.Background()
	r.must(r.Up(ctx, r.c.phones, false))
	r.must(r.Run(ctx, r.c.phones, "", ""))
	if len(r.visits) != 2 {
		t.Errorf("backend saw %d visits, want 2", len(r.visits))
	}
	r.must(r.Down(ctx, r.c.phones, false))
	r.must(r.Up(ctx, r.c.phones, false))
	calls := r.calls()
	if strings.Count(calls, "docker run") != 2 || strings.Count(calls, "docker start") != 2 {
		t.Errorf("containers were not reused:\n%s", calls)
	}
	r.must(r.Down(ctx, r.c.phones, true))
}

func TestStuckScriptIsStopped(t *testing.T) {
	r := newRig(t, "groups: [{name: a, platform: ios, count: 1, app: crew, flow: hang.yaml}]")
	r.must(r.Up(t.Context(), r.c.phones, false))
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	start := time.Now()
	if err := r.Run(ctx, r.c.phones, "", ""); err == nil {
		t.Error("a script that never ends passed")
	}
	if time.Since(start) > 10*time.Second {
		t.Error("the stuck script was not stopped")
	}
}

// Changing the fleet file while phones run must not lose track of them.
func TestFleetFileChangesWhilePhonesRun(t *testing.T) {
	for name, tc := range map[string]struct {
		android, tool string
		starts        int
	}{
		"emulators":  {"android: {avd: lite, first_port: 5562}", "emulator -avd phonecrew.demo", 3},
		"copies":     {"android: {avd: lite, first_port: 5562, fresh: true}", "-read-only", 4},
		"containers": {"android: {engine: redroid}", "docker run", 3},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, tc.android+`
groups: [{name: a, platform: android, count: 2, app: crew}, {name: b, platform: android, count: 1, app: crew}, {name: i, platform: ios, count: 2, app: crew}]`)
			ctx := context.Background()
			t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
			r.must(r.Up(ctx, r.c.phones, false))
			before := r.c.phones

			// The same fleet with a-2 and i-2 gone, so b-1 moves to another slot.
			file := filepath.Join(r.c.dir, "fleet.yaml")
			text, _ := os.ReadFile(file)
			os.WriteFile(file, bytes.ReplaceAll(text, []byte("count: 2"), []byte("count: 1")), 0o600)
			c, err := LoadConfig(file)
			r.must(err)
			r.Fleet = NewFleet(c, printTo(r.out))

			r.must(r.Up(ctx, c.phones, false))
			if n := strings.Count(r.calls(), tc.tool); n != tc.starts { // the first copy of an emulator is only a try
				t.Errorf("Android phones were started %d times, want %d", n, tc.starts)
			}
			old, err := r.leftovers(ctx)
			r.must(err)
			if len(old) != 2 || old[0].Name != "i-2" || old[1].Name != "a-2" {
				t.Fatalf("leftovers = %v", old)
			}
			r.must(r.Down(ctx, append(old, c.phones...), true))
			for _, p := range before {
				if _, err := r.device(p).ID(ctx, p); !errors.Is(err, errNotRunning) {
					t.Errorf("%s is still there: %v", p.Name, err)
				}
			}
		})
	}
}

func TestActions(t *testing.T) {
	r := newRig(t, "android: {avd: lite, first_port: 5580}\ngroups: [{name: a, platform: ios, count: 1, app: crew}, {name: b, platform: android, count: 1, app: crew}]")
	ctx := context.Background()
	t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
	r.must(r.Up(ctx, r.c.phones, false))
	shots := filepath.Join(t.TempDir(), "shots")
	for _, words := range [][]string{{"launch"}, {"stop"}, {"install"}, {"open", "https://x.example/?a=1&b='2'"}, {"shot", shots}} {
		r.must(do(ctx, r.Fleet, r.c.phones, words))
	}
	for _, f := range []string{"a-1.png", "b-1.png"} {
		if _, err := os.Stat(filepath.Join(shots, f)); err != nil {
			t.Error(err)
		}
	}
	if err := do(ctx, r.Fleet, r.c.phones, []string{"open", "missing://x"}); err == nil {
		t.Error("Android's hidden error was not noticed")
	}
	for _, bad := range [][]string{{}, {"open"}, {"launch", "x"}, {"dance"}} {
		if do(ctx, r.Fleet, r.c.phones, bad) == nil {
			t.Errorf("do %v was accepted", bad)
		}
	}
}

func TestWidgetSpots(t *testing.T) {
	pages := `[[{"elements":[{"widgetIdentifier":"Maps"}],"iconType":"custom","gridSize":"small"},{"gridSize":"small"},"com.apple.mobilecal",
		{"listType":"folder","displayName":"Tools","iconLists":[["com.apple.Maps"]]}],["com.apple.news",{"iconType":"custom"}]]`
	if got := widgetSpots([]byte(pages)); strings.Join(got, " ") != "1.1 0.1 0.0" {
		t.Errorf("widgets at %v", got)
	}
	if got := widgetSpots([]byte(`{"other":1}`)); got != nil {
		t.Errorf("found widgets in something else: %v", got)
	}
}

func TestClock(t *testing.T) {
	r := newRig(t, "android: {first_port: 5562}\ngroups: [{name: a, platform: android, count: 2, app: crew}]")
	ctx := context.Background()
	t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
	old := clockLimit
	clockLimit = 200 * time.Millisecond
	t.Cleanup(func() { clockLimit = old })
	late, offline := filepath.Join(r.state, "late"), filepath.Join(r.state, "offline")
	r.must(os.WriteFile(late, nil, 0o600))
	r.must(r.Up(ctx, r.c.phones[:1], false))
	if strings.Contains(r.out.String(), "the clock of") {
		t.Errorf("warned about a clock that was set right:\n%s", r.out)
	}
	r.must(errors.Join(os.WriteFile(late, nil, 0o600), os.WriteFile(offline, nil, 0o600)))
	r.must(r.Up(ctx, r.c.phones[1:], false))
	if !strings.Contains(r.out.String(), "the clock of phonecrew.demo.a-2 is wrong") {
		t.Errorf("no warning about a wrong clock:\n%s", r.out)
	}
}

func TestMasterFollowsTheSettings(t *testing.T) {
	r := newRig(t, "android: {first_port: 5580, fresh: true}\ngroups: [{name: a, platform: android, count: 2, app: crew}]")
	ctx := context.Background()
	t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
	r.must(r.Up(ctx, r.c.phones[:1], false))
	config, err := os.ReadFile(filepath.Join(r.c.dir, ".phonecrew", "android", "phonecrew.avd", "config.ini"))
	r.must(err)
	for _, want := range []string{"hw.ramSize=1152\n", "hw.lcd.width=720\n", "AvdId=phonecrew\n", "image.sysdir.1=system-images/android-36/google_apis/arm64-v8a/\n"} {
		if !strings.Contains(string(config), want) {
			t.Errorf("the master's settings lack %s", want)
		}
	}
	if strings.Contains(string(config), "4096") {
		t.Error("the original's memory size was kept")
	}
	r.c.Android.OwnIDs = true
	r.must(r.Up(ctx, r.c.phones[:1], false)) // it is on already, so its id stays
	if strings.Contains(r.calls(), "settings_ssaid.xml") {
		t.Error("changed the id of a phone in use")
	}
	r.c.Android.MemoryMB = 2048
	if err := r.Up(ctx, r.c.phones[1:], false); err == nil || !strings.Contains(r.out.String(), "switch off all Android phones first") {
		t.Errorf("replaced the master under a running copy: %v\n%s", err, r.out)
	}
	r.must(r.Down(ctx, r.c.phones, false))
	r.must(r.Up(ctx, r.c.phones[1:], false))
	if n := strings.Count(r.calls(), "settings_ssaid.xml"); n != 1 {
		t.Errorf("%d phones got their own id, want only the new one", n)
	}
	if n := strings.Count(r.out.String(), "Making the light Android master from lite."); n != 2 {
		t.Errorf("made the master %d times, want 2:\n%s", n, r.out)
	}
}

func TestSourcePhone(t *testing.T) {
	home := bareComputer(t)
	t.Setenv("ANDROID_AVD_HOME", home)
	if _, err := sourceAVD(""); err == nil || !strings.Contains(err.Error(), "What phones need") {
		t.Errorf("without any virtual device: %v", err)
	}
	for name, kind := range map[string]string{"Plain": "default", "Store": "google_apis_playstore", "Apis": "google_apis"} {
		dir := filepath.Join(home, name+".avd")
		os.Mkdir(dir, 0o755)
		os.WriteFile(filepath.Join(home, name+".ini"), []byte("path="+dir+"\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "config.ini"), []byte("image.sysdir.1=system-images/android-36/"+kind+"/arm64-v8a/\n"), 0o644)
	}
	for name, want := range map[string]string{"": "Apis", "Store": "Store", "Plain": "Plain"} {
		if got, err := sourceAVD(name); err != nil || filepath.Base(got) != want+".avd" {
			t.Errorf("sourceAVD(%q) = %s, %v, want %s", name, got, err, want)
		}
	}
	if _, err := sourceAVD("Gone"); err == nil || !strings.Contains(err.Error(), "Apis, Plain, Store") {
		t.Errorf("for a name that doesn't exist: %v", err)
	}
}

func (r *rig) states() string {
	r.t.Helper()
	states, err := r.States(context.Background())
	r.must(err)
	var out []string
	for _, p := range r.c.phones {
		out = append(out, string(states[p.Name]))
	}
	return strings.Join(out, " ")
}

func TestWaitingPhonesSleep(t *testing.T) {
	r := newRig(t, "android: {first_port: 5574}\ngroups: [{name: a, platform: android, count: 2, app: crew, flow: clock-in.yaml}, {name: i, platform: ios, count: 1, app: crew}]")
	ctx := context.Background()
	t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
	r.must(r.Up(ctx, r.c.phones, true))
	sleep := func(unused time.Duration, want string) {
		t.Helper()
		_, err := r.Sleep(ctx, r.c.phones, unused)
		r.must(err)
		if got := r.states(); got != want {
			t.Fatalf("states %q, want %q", got, want)
		}
	}
	first := r.c.phones[0]
	sleep(time.Minute, "on on on") // used a moment ago
	old := time.Now().Add(-time.Hour)
	d := r.device(first).(*emulatorDevice)
	r.must(os.Chtimes(d.noteFile(r.c.deviceName(first)), old, old))
	sleep(time.Minute, "asleep on on")
	reversed := r.count("reverse")

	// Using a phone wakes it, and it stays awake for as long as it is used.
	r.must(r.with(ctx, first, func(d Device) error {
		sleep(0, "on asleep on")
		if r.count("reverse") == reversed {
			t.Error("a phone woke up without its way to the relay")
		}
		return d.Launch(ctx, first)
	}))
	sleep(time.Minute, "on asleep on")
	r.must(r.Run(ctx, r.c.phones[:2], "", ""))
	if len(r.visits) != 2 {
		t.Errorf("%d of 2 phones played their script", len(r.visits))
	}

	// A look at the screen for the page neither wakes a phone nor hangs.
	sleep(0, "asleep asleep on")
	if _, err := d.Capture(ctx, first); !errors.Is(err, errNotRunning) {
		t.Errorf("took a picture of a sleeping phone: %v", err)
	}
	r.must(r.Up(ctx, r.c.phones[:1], true))
	if got := r.states(); got != "on asleep on" {
		t.Errorf("after starting a sleeping phone: %s", got)
	}
	start := time.Now()
	r.must(r.Down(ctx, r.c.phones, false))
	if got := r.states(); got != "off off off" || time.Since(start) > 5*time.Second {
		t.Errorf("after switching off: %s in %s", got, time.Since(start))
	}
}

func TestEmulatorThatCannotSleep(t *testing.T) {
	r := newRig(t, "android: {first_port: 5572}\ngroups: [{name: a, platform: android, count: 1, app: crew}]")
	ctx := context.Background()
	t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
	r.must(r.Up(ctx, r.c.phones, false))
	r.must(os.WriteFile(filepath.Join(r.state, "no-pause"), nil, 0o600))
	if any, err := r.Sleep(ctx, r.c.phones, 0); any || err == nil || !strings.Contains(err.Error(), "KO") {
		t.Errorf("slept: %v, %v", any, err)
	}
	if got := r.states(); got != "on" {
		t.Errorf("the phone is %s", got)
	}
}

// Starting phones that are on already must cost next to nothing.
func TestStartingAgainIsCheap(t *testing.T) {
	r := newRig(t, "groups: [{name: a, platform: ios, count: 4, app: crew}]")
	ctx := context.Background()
	r.must(os.WriteFile(filepath.Join(r.state, "ios", "UDID-old"), []byte("Shutdown phonecrew-master iPhone 17//slim \n"), 0o600))
	r.must(r.Up(ctx, r.c.phones, true))
	if r.count("simctl create") != 0 {
		t.Error("made a new master although an older version had left one")
	}
	installs, slims, lists := r.count("simctl install"), r.count("simslim"), r.count("simctl list")
	r.must(r.Up(ctx, r.c.phones, true))
	if r.count("simctl install") != installs || r.count("simslim") != slims || r.count("simctl list") > lists+1 {
		t.Errorf("did it all again:\n%s", r.calls())
	}
	// A new build reaches every phone, and so does an app that somebody removed.
	r.must(os.WriteFile(filepath.Join(r.c.dir, "Crew.app", "Info.plist"), []byte("new"), 0o644))
	r.must(r.Up(ctx, r.c.phones, true))
	if n := r.count("simctl install") - installs; n != 4 {
		t.Errorf("%d phones got the new build, want 4", n)
	}
	r.must(os.Remove(filepath.Join(r.state, "installed-UDID-phonecrew.demo.a-2")))
	r.must(r.Up(ctx, r.c.phones, true))
	if n := r.count("simctl install") - installs; n != 5 {
		t.Errorf("%d installs, want one more for the removed app", n)
	}
}

func TestAlternate(t *testing.T) {
	var phones []*Phone
	for _, n := range []string{"i1", "i2", "i3", "a1"} {
		phones = append(phones, &Phone{Name: n, Platform: map[byte]string{'i': "ios", 'a': "android"}[n[0]]})
	}
	var got []string
	for _, p := range alternate(phones) {
		got = append(got, p.Name)
	}
	if strings.Join(got, " ") != "i1 a1 i2 i3" {
		t.Errorf("order: %v", got)
	}
}

func TestDecodeScreen(t *testing.T) {
	words := func(n ...uint32) (out []byte) {
		for _, w := range n {
			out = binary.LittleEndian.AppendUint32(out, w)
		}
		return out
	}
	red := []byte{255, 0, 0, 255, 255, 0, 0, 255}
	for name, header := range map[string][]byte{"now": words(1, 2, 1, 0), "before Android 9": words(1, 2, 1)} {
		img, err := decodeScreen(append(header, red...))
		if err != nil || img.Bounds() != image.Rect(0, 0, 1, 2) {
			t.Fatalf("%s: %v", name, err)
		}
		if r, g, _, _ := img.At(0, 1).RGBA(); r != 0xffff || g != 0 {
			t.Errorf("%s: wrong colour", name)
		}
	}
	for _, bad := range [][]byte{nil, words(1, 2, 1, 0), append(words(1, 2, 4, 0), red...), words(1<<31, 1<<31, 1, 0, 0)} {
		if _, err := decodeScreen(bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

func TestOlder(t *testing.T) {
	for version, want := range map[string]bool{"37.1.11.0": true, "36.6.11": true, "37.3.9.1": true, "37.3.10.0": false, "38.0.1": false, "": false} {
		if older(version, freezeFixed) != want {
			t.Errorf("older(%q) = %v", version, !want)
		}
	}
}

// An emulator that answered and then went silent is looked at while it hangs.
func TestHangIsExplained(t *testing.T) {
	const sample = `Analysis of sampling qemu-system-aarch64-headless (pid 1) every 1 millisecond
Call graph:
    801 Thread_11   DispatchQueue_1: com.apple.main-thread  (serial)
    + 801 start  (in dyld) + 6076  [0x19e]
    +   801 main  (in qemu-system-aarch64-headless) + 2044  [0x104]
    +     800 pthread_join  (in libsystem_pthread.dylib) + 8  [0x18]
    +     1 other  (in qemu-system-aarch64-headless) + 8  [0x18]
    801 Thread_12: QEMU2 main loop
    + 801 thread_start  (in libsystem_pthread.dylib) + 8  [0x19e]
    +   801 main_loop_wait(int)  (in qemu-system-aarch64-headless) + 12,44  [0x104]
    +   ! 801 net::Wait::lock()  (in qemu-system-aarch64-headless) + 1  [0x105]
    801 Thread_13
    + 801 something  (in else) + 1
`
	bin := t.TempDir()
	installFakeTool(t, bin, "sample")
	t.Setenv("PHONECREW_FAKE_SAMPLE", sample)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	every, patience := hangEvery, consolePatience
	hangEvery, consolePatience = 20*time.Millisecond, 100*time.Millisecond
	defer func() { hangEvery, consolePatience = every, patience }()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	silent := make(chan struct{})
	go func() {
		for i := 0; ; i++ {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			if i < 2 {
				fmt.Fprint(conn, "Android Console")
			} else if i == 3 {
				close(silent)
			}
		}
	}()
	d := newEmulator(&Config{dir: t.TempDir()}, func(string) {})
	if err := os.MkdirAll(filepath.Dir(d.logFile("x")), 0o700); err != nil {
		t.Fatal(err)
	}
	stop := d.hangWatch(context.Background(), "x", note{pid: 1, port: ln.Addr().(*net.TCPAddr).Port})
	select {
	case <-silent:
	case <-time.After(5 * time.Second):
	}
	time.Sleep(300 * time.Millisecond)
	got := stop()
	const want = "QEMU2 main loop: net::Wait::lock() (qemu-system-aarch64-headless) < main_loop_wait(int) (qemu-system-aarch64-headless) < thread_start (libsystem_pthread.dylib); com.apple.main-thread: pthread_join (libsystem_pthread.dylib) < main"
	if !strings.HasPrefix(got, want) {
		t.Errorf("says %q", got)
	}
}

func TestWaitingEnds(t *testing.T) {
	never := func() (bool, error) { return false, nil }
	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	stopped, stop := context.WithCancel(context.Background())
	stop()
	for _, c := range []struct {
		ctx   context.Context
		limit time.Duration
		want  string
	}{
		{context.Background(), 20 * time.Millisecond, "starting took longer than 20ms"},
		{short, time.Hour, "starting took too long"}, // the hour was not over
		{stopped, time.Hour, "context canceled"},
	} {
		if err := waitFor(c.ctx, "starting", c.limit, never); err == nil || err.Error() != c.want {
			t.Errorf("it says %v, want %q", err, c.want)
		}
	}
}

func TestFleetEachCancellationDoesNotLeakBootSlots(t *testing.T) {
	r := newRig(t, "limits: {boot_together: 1}\ngroups: [{name: guards, platform: ios, count: 2, app: crew}]")
	t.Cleanup(func() { r.Down(context.Background(), r.c.phones, true) })

	for i := range 50 {
		cancelled, stop := context.WithCancel(context.Background())
		stop()
		if err := r.each(cancelled, r.c.phones, r.starting, func(*Phone) error { return nil }); !errors.Is(err, context.Canceled) {
			t.Fatalf("iteration %d: got %v, want context.Canceled", i, err)
		}
		if got := len(r.boots); got != 0 {
			t.Fatalf("iteration %d: leaked %d boot slot(s) on cancelled context", i, got)
		}
	}

	// Concurrent cancellation while a slot is briefly held must also leave r.boots empty.
	for i := range 20 {
		ctx, cancel := context.WithCancel(context.Background())
		entered := make(chan struct{}, 1)
		done := make(chan error, 1)
		go func() {
			done <- r.each(ctx, r.c.phones, r.starting, func(*Phone) error {
				select {
				case entered <- struct{}{}:
				default:
				}
				<-ctx.Done()
				return ctx.Err()
			})
		}()
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			cancel()
			t.Fatalf("iteration %d: worker never started", i)
		}
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("iteration %d: got %v, want context.Canceled", i, err)
		}
		if got := len(r.boots); got != 0 {
			t.Fatalf("iteration %d: leaked %d boot slot(s) after concurrent cancel", i, got)
		}
	}

	upCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r.must(r.Up(upCtx, r.c.phones[:1], false))
}

type gateBootDevice struct {
	noDevice
	entered chan struct{}
	release chan struct{}
	started atomic.Int32
}

func (g *gateBootDevice) State(context.Context, *Phone) (State, error) { return Off, nil }
func (g *gateBootDevice) Use(context.Context, *Phone) (func(), error)  { return func() {}, nil }
func (g *gateBootDevice) Up(ctx context.Context, _ *Phone) error {
	g.started.Add(1)
	g.entered <- struct{}{}
	select {
	case <-g.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (g *gateBootDevice) Connect(context.Context, *Phone) error { return nil }
func (g *gateBootDevice) Install(context.Context, *Phone) error { return nil }

func TestConcurrentBootAdmissionReservations(t *testing.T) {
	runCase := func(t *testing.T, freeMem int, totalMem int, freeDisk int, wantErr error) {
		t.Helper()
		r := newRig(t, "limits: {boot_together: 4, min_free_percent: 15}\ngroups: [{name: guards, platform: ios, count: 3, app: crew}]")
		gate := &gateBootDevice{
			entered: make(chan struct{}, 3),
			release: make(chan struct{}),
		}
		r.devices["ios"] = gate
		r.memory = func(context.Context) (Memory, error) { return Memory{FreePercent: freeMem}, nil }
		r.totalMem = func() int { return totalMem }
		r.disk = func(string) (int, error) { return freeDisk, nil }

		errs := make([]error, 3)
		var wg sync.WaitGroup
		for i, p := range r.c.phones {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = r.bring(context.Background(), p)
			}()
		}

		select {
		case <-gate.entered:
		case <-time.After(2 * time.Second):
			close(gate.release)
			wg.Wait()
			t.Fatal("no boot entered Up")
		}

		// Give concurrent callers time to hit admission.
		time.Sleep(150 * time.Millisecond)
		close(gate.release)
		wg.Wait()

		if got := gate.started.Load(); got != 1 {
			t.Fatalf("concurrent boots admitted = %d, want 1 (errs=%v)", got, errs)
		}
		if wantErr != nil {
			for i, err := range errs {
				if err != nil && !errors.Is(err, wantErr) {
					t.Fatalf("errs[%d] = %v, want %v", i, err, wantErr)
				}
			}
		}
		// Once released, the reservation is freed and another phone can start.
		if err := r.bring(context.Background(), r.c.phones[0]); err != nil {
			t.Fatalf("subsequent boot after release failed: %v", err)
		}
	}

	t.Run("pending disk", func(t *testing.T) {
		runCase(t, 80, 10000, minDiskMB+512, nil)
	})

	t.Run("pending memory", func(t *testing.T) {
		runCase(t, 20, 10000, minDiskMB+10240, errLowMemory)
	})
}

func TestFakeToolsHandleHealthyAndLocate(t *testing.T) {
	r := newRig(t, "android: {first_port: 5570}\ngroups:\n  - {name: i, platform: ios, count: 1, app: crew}\n  - {name: a, platform: android, count: 1, app: crew}\n")
	ctx := context.Background()
	t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })

	r.must(r.Up(ctx, r.c.phones, false))
	var iosPhone, andPhone *Phone
	for _, p := range r.c.phones {
		if p.Platform == "ios" {
			iosPhone = p
		} else if p.Platform == "android" {
			andPhone = p
		}
	}
	iosDev := r.device(iosPhone).(*iosDevice)
	andDev := r.device(andPhone).(*emulatorDevice)

	r.must(r.Locate(ctx, r.c.phones, Place{51.5, -0.12}))
	udid, err := iosDev.ID(ctx, iosPhone)
	r.must(err)
	serial, err := andDev.running(ctx, andPhone)
	r.must(err)

	calls := r.calls()
	if !strings.Contains(calls, "xcrun simctl location "+udid+" set ") {
		t.Errorf("missing simctl location call:\n%s", calls)
	}
	if !strings.Contains(calls, "adb -s "+serial+" emu geo fix ") {
		t.Errorf("missing adb emu geo fix call:\n%s", calls)
	}

	r.must(iosDev.Launch(ctx, iosPhone))
	r.must(andDev.Launch(ctx, andPhone))
	if err := iosDev.Healthy(ctx, iosPhone); err != nil {
		t.Errorf("ios Healthy returned %v, want nil", err)
	}
	if err := andDev.Healthy(ctx, andPhone); err != nil {
		t.Errorf("android Healthy returned %v, want nil", err)
	}

	r.must(os.WriteFile(filepath.Join(r.state, "app-closed-"+udid), nil, 0o644))
	r.must(os.WriteFile(filepath.Join(r.state, "app-closed-"+serial), nil, 0o644))
	if err := iosDev.Healthy(ctx, iosPhone); !errors.Is(err, errClosed) {
		t.Errorf("ios Healthy after app closed = %v, want errClosed", err)
	}
	if err := andDev.Healthy(ctx, andPhone); !errors.Is(err, errClosed) {
		t.Errorf("android Healthy after app closed = %v, want errClosed", err)
	}

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"adb", []string{"-s", serial, "bogus-subcommand"}},
		{"xcrun", []string{"simctl", "bogus-subcommand"}},
	} {
		err := exec.Command(tc.name, tc.args...).Run()
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 64 {
			t.Errorf("%s %v exit = %v, want exit status 64", tc.name, tc.args, err)
		}
	}
}
