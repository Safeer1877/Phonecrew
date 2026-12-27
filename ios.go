package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// iosDevice runs phones on Apple's simulator, slimmed down with SimSlim.
type iosDevice struct {
	c    *Config
	tell func(string)
	sims *remembered[[]simulator] // Apple's list is slow, and every action needs it

	mu      sync.Mutex
	started map[string]string // simulators that this program started, and how
}

type simulator struct {
	UDID  string `json:"udid"`
	Name  string `json:"name"`
	State string `json:"state"`
	Data  string `json:"dataPath"`
}

func newIOS(c *Config, tell func(string)) *iosDevice {
	return &iosDevice{c: c, tell: tell, started: map[string]string{},
		sims: &remembered[[]simulator]{ask: listSimulators, max: 5 * time.Second}}
}

func listSimulators(ctx context.Context) ([]simulator, error) {
	out, err := output(ctx, nil, "xcrun", "simctl", "list", "devices", "available", "-j")
	if err != nil {
		return nil, err
	}
	var list struct {
		Devices map[string][]simulator `json:"devices"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return nil, fmt.Errorf("could not read the simulator list: %w", err)
	}
	var all []simulator
	for _, sims := range list.Devices {
		all = append(all, sims...)
	}
	return all, nil
}

// change runs a command after which Apple's list is different.
func (d *iosDevice) change(ctx context.Context, args ...string) (string, error) {
	defer d.sims.forget()
	out, err := output(ctx, nil, "xcrun", append([]string{"simctl"}, args...)...)
	return strings.TrimSpace(out), err
}

// noMac tells that this computer can't have iPhones at all.
func noMac() error {
	if _, err := exec.LookPath("xcrun"); err != nil { // every Mac has it
		return errors.New("iPhones run on a Mac only. If you have one, join it under Computers")
	}
	return nil
}

func (d *iosDevice) Names(ctx context.Context) ([]string, error) {
	if noMac() != nil {
		return nil, nil // Android only
	}
	sims, err := d.sims.get(ctx)
	var names []string
	for _, s := range sims {
		names = append(names, s.Name)
	}
	return names, err
}

// find returns nil when this phone has not been created yet.
func (d *iosDevice) find(ctx context.Context, p *Phone) (*simulator, error) {
	if noMac() != nil {
		return nil, nil
	}
	sims, err := d.sims.get(ctx)
	if err != nil {
		return nil, err
	}
	for _, s := range sims {
		if s.Name == d.c.deviceName(p) {
			return &s, nil
		}
	}
	return nil, nil
}

// Rename gives a phone to another name in the setup. It stays on, and keeps its
// apps and logins.
func (d *iosDevice) Rename(ctx context.Context, from, to *Phone) error {
	sim, err := d.find(ctx, from)
	if err != nil || sim == nil {
		return err
	}
	if other, err := d.find(ctx, to); err != nil || other != nil {
		return err
	}
	_, err = d.change(ctx, "rename", sim.UDID, d.c.deviceName(to))
	return err
}

func (d *iosDevice) State(ctx context.Context, p *Phone) (State, error) {
	sim, err := d.find(ctx, p)
	if err != nil || sim == nil || sim.State != "Booted" {
		return Off, err
	}
	return On, nil
}

// Use has nothing to do: a waiting iPhone costs next to nothing.
func (d *iosDevice) Use(context.Context, *Phone) (func(), error) { return func() {}, nil }

// Up starts the phone. A new phone is a copy of a master: a simulator that was
// slimmed and started once. macOS shares the files of a copy with the master,
// so a copy takes little disk space, and it skips the slow first start.
func (d *iosDevice) Up(ctx context.Context, p *Phone) error {
	if err := noMac(); err != nil {
		return err
	}
	sim, err := d.find(ctx, p)
	if err != nil {
		return err
	}
	if sim == nil {
		master, err := d.master(ctx, p)
		if err != nil {
			return err
		}
		udid, err := d.change(ctx, "clone", master, d.c.deviceName(p))
		if err != nil {
			return err
		}
		sim = &simulator{UDID: udid, State: "Shutdown"}
	}
	return d.start(ctx, p, sim)
}

// start slims a simulator, starts it if it is off, and waits until it is ready.
func (d *iosDevice) start(ctx context.Context, p *Phone, sim *simulator) error {
	how := "full"
	if d.slim(p) {
		how = "slim " + strings.Join(d.keep(p), ",")
	}
	d.mu.Lock()
	done := d.started[sim.UDID] == how && sim.State == "Booted"
	d.mu.Unlock()
	if done {
		return nil
	}
	if d.slim(p) {
		if _, err := exec.LookPath("simslim"); err != nil {
			return errors.New("simslim is not installed: install Phonecrew again, or set ios.slim: false for full-size simulators")
		}
		args := []string{"on", sim.UDID} // quick when the phone is already slim
		if keep := d.keep(p); len(keep) > 0 {
			args = append(args, "--except", strings.Join(keep, ","))
		}
		if err := run(ctx, "simslim", args...); err != nil {
			return err
		}
	}
	if sim.State != "Booted" {
		data := sim.Data
		if data == "" { // it was made a moment ago
			if made, err := d.simulator(ctx, sim.UDID); err == nil {
				data = made.Data
			}
		}
		if data != "" {
			quiet(ctx, data)
			if d.slim(p) && !slices.Contains(d.keep(p), "widgets") {
				tidyHome(ctx, data)
			}
		}
	}
	if _, err := d.change(ctx, "bootstatus", sim.UDID, "-b"); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.started[sim.UDID] = how
	return nil
}

func (d *iosDevice) simulator(ctx context.Context, udid string) (simulator, error) {
	sims, err := d.sims.get(ctx)
	for _, s := range sims {
		if s.UDID == udid {
			return s, nil
		}
	}
	return simulator{}, cmp.Or(err, errNotRunning)
}

// quiet stops iOS from interrupting with things of its own: offers to save
// passwords, introductions of the keyboard, and corrections of what is typed. On
// a phone that does the same as others they would only come up here and there.
// The phone has to be off. What can't be written is left as it is.
func quiet(ctx context.Context, data string) {
	set := func(file, key, kind, value string) error {
		return run(ctx, "plutil", "-replace", key, "-"+kind, value, file)
	}
	keyboard := filepath.Join(data, "Library", "Preferences", "com.apple.keyboard.preferences.plist")
	if _, err := os.Stat(keyboard); errors.Is(err, os.ErrNotExist) {
		if os.MkdirAll(filepath.Dir(keyboard), 0o755) != nil || run(ctx, "plutil", "-create", "binary1", keyboard) != nil {
			return
		}
	}
	for key, value := range map[string]string{
		"DidShowContinuousPathIntroduction": "true", "DidShowGestureKeyboardIntroduction": "true", "KeyboardDidShowProductivityTutorial": "true",
		"KeyboardAutocorrection": "false", "HWKeyboardAutocorrection": "false", "KeyboardAutocapitalization": "false", "HWKeyboardAutocapitalization": "false",
		"KeyboardPrediction": "false", "KeyboardShowPredictionBar": "false",
	} {
		set(keyboard, key, "bool", value)
	}
	settings := filepath.Join(data, "Containers", "Shared", "SystemGroup", "systemgroup.com.apple.configurationprofiles", "Library", "ConfigurationProfiles", "UserSettings.plist")
	if _, err := os.Stat(settings); err != nil {
		return // a phone has it from its first start on
	}
	const no = `{"value": false, "ask": false}`
	if set(settings, "restrictedBool.allowPasswordAutoFill", "json", no) != nil {
		set(settings, "restrictedBool", "json", `{"allowPasswordAutoFill": `+no+`}`)
	}
}

// tidyHome takes the widgets off a phone's home screen. Their service is off on
// slim phones, so they would only be white boxes. It changes nothing when the
// file is not as expected.
func tidyHome(ctx context.Context, data string) {
	file := filepath.Join(data, "Library", "SpringBoard", "IconState.plist")
	if _, err := os.Stat(file); err != nil {
		return
	}
	for _, part := range []struct {
		key   string
		spots func([]byte) []string
	}{{"iconLists", widgetSpots}, {"today", todaySpots}} { // the pages, and the screen to the left of them
		out, err := output(ctx, nil, "plutil", "-extract", part.key, "json", "-o", "-", file)
		if err != nil {
			continue
		}
		for _, spot := range part.spots([]byte(out)) {
			if run(ctx, "plutil", "-remove", part.key+"."+spot, file) != nil {
				return
			}
		}
	}
}

// widgetSpots finds the widgets in the pages of a home screen, as "page.place".
// The last one comes first, so that removing it moves no other.
func widgetSpots(pages []byte) (spots []string) {
	var lists [][]any
	if json.Unmarshal(pages, &lists) != nil {
		return nil
	}
	for page, list := range lists {
		for place, item := range list {
			// Apps are plain names and folders have lists of their own.
			if m, ok := item.(map[string]any); ok && m["iconLists"] == nil && (m["iconType"] == "custom" || m["gridSize"] != nil) {
				spots = append(spots, fmt.Sprintf("%d.%d", page, place))
			}
		}
	}
	slices.Reverse(spots)
	return spots
}

// todaySpots finds the widgets on the screen to the left of the first page, the
// last one first.
func todaySpots(list []byte) (spots []string) {
	var items []map[string]any
	if json.Unmarshal(list, &items) != nil {
		return nil
	}
	for i := len(items) - 1; i >= 0; i-- {
		spots = append(spots, fmt.Sprint(i))
	}
	return spots
}

// slim tells whether a phone does without the services that apps rarely need.
func (d *iosDevice) slim(p *Phone) bool { return *d.c.IOS.Slim && !p.Complete }

// keep lists the services that stay on, in SimSlim's words.
func (d *iosDevice) keep(p *Phone) []string {
	keep := slices.Clone(d.c.IOS.Keep)
	if p.Push {
		keep = append(keep, "store") // the group that holds push
	}
	slices.Sort(keep)
	return slices.Compact(keep)
}

// Masters stay outside every fleet's names, so all fleets can share them.
const (
	masterPrefix = "phonecrew-master "
	masterDraft  = "phonecrew-unfinished"
)

// mastering lets one phone make the master while the others wait for it.
var mastering sync.Mutex

func (d *iosDevice) master(ctx context.Context, p *Phone) (string, error) {
	mastering.Lock()
	defer mastering.Unlock()
	kind := "full"
	if d.slim(p) {
		kind = "slim " + strings.Join(d.keep(p), ",")
	}
	name := strings.TrimSpace(masterPrefix + strings.Join([]string{d.c.IOS.Device, d.c.IOS.Runtime, kind}, "/"))
	sims, err := d.sims.get(ctx)
	if err != nil {
		return "", err
	}
	for _, s := range sims {
		switch strings.TrimSpace(s.Name) {
		case name:
			return s.UDID, nil
		case masterDraft: // left behind by an attempt that was interrupted
			if err := d.remove(ctx, s); err != nil {
				return "", err
			}
		}
	}
	d.tell("Making the light iPhone master. This happens once and takes a minute or two.")
	args := []string{"create", masterDraft, d.c.IOS.Device}
	if d.c.IOS.Runtime != "" {
		args = append(args, d.c.IOS.Runtime)
	}
	udid, err := d.change(ctx, args...)
	if err != nil {
		return "", err
	}
	if err := d.start(ctx, p, &simulator{UDID: udid}); err != nil {
		return "", err
	}
	// The first start goes on working for a while, for example building caches.
	if err := pause(ctx, masterRest); err != nil {
		return "", err
	}
	if _, err := d.change(ctx, "shutdown", udid); err != nil {
		return "", err
	}
	_, err = d.change(ctx, "rename", udid, name)
	return udid, err
}

var masterRest = 20 * time.Second

func (d *iosDevice) remove(ctx context.Context, s simulator) error {
	if s.State != "Shutdown" {
		if _, err := d.change(ctx, "shutdown", s.UDID); err != nil {
			return err
		}
	}
	_, err := d.change(ctx, "delete", s.UDID)
	return err
}

// EraseMasters gives back the space of the masters. The next start makes a new one.
func (d *iosDevice) EraseMasters(ctx context.Context) error {
	if _, err := exec.LookPath("xcrun"); err != nil {
		return nil
	}
	sims, err := d.sims.get(ctx)
	for _, s := range sims {
		if strings.HasPrefix(s.Name, masterPrefix) || s.Name == masterDraft {
			err = errors.Join(err, d.remove(ctx, s))
		}
	}
	return err
}

func (d *iosDevice) ID(ctx context.Context, p *Phone) (string, error) {
	sim, err := d.find(ctx, p)
	if err != nil {
		return "", err
	}
	if sim == nil || sim.State != "Booted" {
		return "", errNotRunning
	}
	return sim.UDID, nil
}

// Connect has nothing to do: simulators share the Mac's own network.
func (d *iosDevice) Connect(context.Context, *Phone) error { return nil }

func (d *iosDevice) simctl(ctx context.Context, p *Phone, verb string, args ...string) error {
	id, err := d.ID(ctx, p)
	if err != nil {
		return err
	}
	return run(ctx, "xcrun", append([]string{"simctl", verb, id}, args...)...)
}

func (d *iosDevice) Install(ctx context.Context, p *Phone) error {
	if err := d.simctl(ctx, p, "install", p.App.Path); err != nil {
		return err
	}
	// As on Android, so that no phone stops at a question. Notifications can't be
	// allowed this way, and an app without permissions needs none.
	d.simctl(ctx, p, "privacy", "grant", "all", p.App.ID)
	return nil
}

func (d *iosDevice) Launch(ctx context.Context, p *Phone) error {
	id, err := d.ID(ctx, p)
	if err != nil {
		return err
	}
	// iOS turns "-NAME value" into a UserDefaults setting. Scripts pass the
	// address the same way, so the app needs only one way to read it.
	args := []string{"simctl", "launch", "--terminate-running-process", id, p.App.ID}
	if address := p.BackendURL(); address != "" {
		args = append(args, "-BACKEND_URL", address)
	}
	return run(ctx, "xcrun", args...)
}

func (d *iosDevice) Stop(ctx context.Context, p *Phone) error {
	return d.simctl(ctx, p, "terminate", p.App.ID)
}

// Healthy makes sure that the app is still running.
func (d *iosDevice) Healthy(ctx context.Context, p *Phone) error {
	app := cmp.Or(p.App.ID, "com.apple.mobilesafari")
	id, err := d.ID(ctx, p)
	if err != nil {
		return err
	}
	out, err := output(ctx, nil, "xcrun", "simctl", "spawn", id, "launchctl", "list")
	if err == nil && strings.Contains(out, "UIKitApplication:") && !strings.Contains(out, "UIKitApplication:"+app+"[") {
		return errClosed
	}
	return ctx.Err() // when it can't be told, that is no fault of the app
}

func (d *iosDevice) OpenURL(ctx context.Context, p *Phone, url string) error {
	if err := d.simctl(ctx, p, "openurl", url); err != nil && strings.Contains(err.Error(), "NSOSStatusErrorDomain") {
		return errNoAppFor(url)
	} else {
		return err
	}
}

func (d *iosDevice) Screenshot(ctx context.Context, p *Phone, file string) error {
	return d.simctl(ctx, p, "io", "screenshot", file)
}

// Capture asks for a JPEG, which Apple's tool makes faster than a PNG.
func (d *iosDevice) Capture(ctx context.Context, p *Phone) ([]byte, error) {
	dir, err := os.MkdirTemp("", "phonecrew-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "screen.jpeg")
	if err := d.simctl(ctx, p, "io", "screenshot", "--type=jpeg", file); err != nil {
		return nil, err
	}
	return os.ReadFile(file)
}

func (d *iosDevice) Down(ctx context.Context, p *Phone, erase bool) error {
	sim, err := d.find(ctx, p)
	if err != nil || sim == nil {
		return err
	}
	if erase {
		return d.remove(ctx, *sim)
	}
	if sim.State == "Shutdown" {
		return nil
	}
	_, err = d.change(ctx, "shutdown", sim.UDID)
	return err
}
