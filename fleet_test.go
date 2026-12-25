package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// These tests replace Apple's, Google's and Docker's tools with the small
// scripts in testdata/bin. They prove phonecrew's own logic, not that real
// phones start.

type visit struct{ path, query, ip, user, pass string }

type rig struct {
	*Fleet
	t      *testing.T
	state  string
	out    *bytes.Buffer
	mu     sync.Mutex
	visits []visit
}

func newRig(t *testing.T, rest string) *rig {
	t.Helper()
	r := &rig{t: t, state: t.TempDir(), out: &bytes.Buffer{}}
	bin, _ := filepath.Abs("testdata/bin")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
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

	dir := t.TempDir()
	for _, f := range []string{"Crew.app", "crew.apk", "clock-in.yaml", "approve.yaml", "fail.yaml", "idle.yaml", "hang.yaml"} {
		os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	text := strings.Replace(base, "https://staging.example.com", backend.URL, 1)
	text = strings.Replace(text, "android: {avd: lite}", "", 1) + fmt.Sprintf("relay: {first_port: %d}\n", freePort(t)) + rest
	file := filepath.Join(dir, "fleet.yaml")
	os.WriteFile(file, []byte(text), 0o600)
	c, err := LoadConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	r.Fleet = NewFleet(c, r.out)
	r.memory = func(context.Context) (Memory, error) { return Memory{FreePercent: 80}, nil }
	r.settle = 0
	pollEvery = 10 * time.Millisecond
	return r
}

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
	r.must(r.Up(ctx, r.c.phones))
	r.must(r.Up(ctx, r.c.phones)) // starting twice must not create more phones
	calls := r.calls()
	if n := strings.Count(calls, "simctl create"); n != 3 {
		t.Errorf("created %d simulators, want 3", n)
	}
	if n := strings.Count(calls, "emulator -avd lite"); n != 2 {
		t.Errorf("started %d emulators, want 2", n)
	}
	if !strings.Contains(calls, "simslim on UDID-phonecrew.demo.guards-1 --except web,store") {
		t.Error("the simulator was not slimmed with the kept services")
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
	r.must(r.Up(ctx, r.c.phones))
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
	r.must(r.Up(context.Background(), r.c.phones))
	r.must(r.Run(context.Background(), r.c.phones, "", ""))
	if !strings.Contains(r.out.String(), "WARNING: the app never used http://localhost:") {
		t.Errorf("no warning:\n%s", r.out)
	}
}

func TestEmulatorProblems(t *testing.T) {
	r := newRig(t, "android: {avd: broken, first_port: 5576}\ngroups: [{name: a, platform: android, count: 1, app: crew}]")
	start := time.Now()
	if err := r.Up(context.Background(), r.c.phones); err == nil || !strings.Contains(r.out.String(), "closed while starting: Unknown AVD name [broken] (") {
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
	if err := r.Up(context.Background(), r.c.phones); err == nil || !strings.Contains(r.out.String(), "already used by another emulator") {
		t.Errorf("used a port that belongs to another emulator: %v\n%s", err, r.out)
	}
}

func TestContainers(t *testing.T) {
	r := newRig(t, "android: {engine: redroid}\ngroups: [{name: a, platform: android, count: 2, app: crew, flow: clock-in.yaml}]")
	ctx := context.Background()
	r.must(r.Up(ctx, r.c.phones))
	r.must(r.Run(ctx, r.c.phones, "", ""))
	if len(r.visits) != 2 {
		t.Errorf("backend saw %d visits, want 2", len(r.visits))
	}
	r.must(r.Down(ctx, r.c.phones, false))
	r.must(r.Up(ctx, r.c.phones))
	calls := r.calls()
	if strings.Count(calls, "docker run") != 2 || strings.Count(calls, "docker start") != 2 {
		t.Errorf("containers were not reused:\n%s", calls)
	}
	r.must(r.Down(ctx, r.c.phones, true))
}

func TestStuckScriptIsStopped(t *testing.T) {
	r := newRig(t, "groups: [{name: a, platform: ios, count: 1, app: crew, flow: hang.yaml}]")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r.must(r.Up(ctx, r.c.phones))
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
	for name, tc := range map[string]struct{ android, tool string }{
		"emulators":  {"android: {avd: lite, first_port: 5562}", "emulator -avd"},
		"containers": {"android: {engine: redroid}", "docker run"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, tc.android+`
groups: [{name: a, platform: android, count: 2, app: crew}, {name: b, platform: android, count: 1, app: crew}, {name: i, platform: ios, count: 2, app: crew}]`)
			ctx := context.Background()
			t.Cleanup(func() { r.Down(ctx, r.c.phones, true) })
			r.must(r.Up(ctx, r.c.phones))
			before := r.c.phones

			// The same fleet with a-2 and i-2 gone, so b-1 moves to another slot.
			file := filepath.Join(r.c.dir, "fleet.yaml")
			text, _ := os.ReadFile(file)
			os.WriteFile(file, bytes.ReplaceAll(text, []byte("count: 2"), []byte("count: 1")), 0o600)
			c, err := LoadConfig(file)
			r.must(err)
			r.Fleet.c = c

			r.must(r.Up(ctx, c.phones))
			if n := strings.Count(r.calls(), tc.tool); n != 3 {
				t.Errorf("Android phones were started %d times, want 3", n)
			}
			old, err := c.leftovers(ctx)
			r.must(err)
			if len(old) != 2 || old[0].Name != "i-2" || old[1].Name != "a-2" {
				t.Fatalf("leftovers = %v", old)
			}
			r.must(r.Down(ctx, append(old, c.phones...), true))
			for _, p := range before {
				if _, err := c.device(p).ID(ctx, p); !errors.Is(err, errNotRunning) {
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
	r.must(r.Up(ctx, r.c.phones))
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

func TestCapacityStopsBeforeMemoryRunsOut(t *testing.T) {
	r := newRig(t, "groups: [{name: a, platform: ios, count: 6, app: crew}]")
	perPhone := Memory{FreePercent: -15}
	r.memory = func(context.Context) (Memory, error) {
		sims, _ := os.ReadDir(filepath.Join(r.state, "ios"))
		return Memory{60 + perPhone.FreePercent*len(sims), 100 + perPhone.SwapMB*len(sims)}, nil
	}
	r.must(r.Capacity(context.Background(), r.c.phones))
	if !strings.Contains(r.out.String(), "\n3 phones fit") {
		t.Errorf("got:\n%s", r.out)
	}
	if err := r.bring(context.Background(), r.c.phones[5]); !errors.Is(err, errLowMemory) {
		t.Errorf("started another phone with low memory: %v", err)
	}

	// Macs keep memory "free" by moving it to disk, so that counts too.
	r.must(r.Down(context.Background(), r.c.phones, true))
	perPhone = Memory{SwapMB: 900}
	r.out.Reset()
	r.must(r.Capacity(context.Background(), r.c.phones))
	if !strings.Contains(r.out.String(), "\n2 phones fit") {
		t.Errorf("got:\n%s", r.out)
	}
}
