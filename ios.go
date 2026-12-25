package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

// iosDevice runs phones on Apple's simulator, slimmed down with SimSlim.
type iosDevice struct{ c *Config }

type simulator struct {
	UDID  string `json:"udid"`
	Name  string `json:"name"`
	State string `json:"state"`
}

func (d *iosDevice) list(ctx context.Context) ([]simulator, error) {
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

func (d *iosDevice) names(ctx context.Context) ([]string, error) {
	sims, err := d.list(ctx)
	var names []string
	for _, s := range sims {
		names = append(names, s.Name)
	}
	return names, err
}

// find returns nil when this phone has not been created yet.
func (d *iosDevice) find(ctx context.Context, p *Phone) (*simulator, error) {
	sims, err := d.list(ctx)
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

// Up starts the phone. A new phone is a copy of a master: a simulator that was
// slimmed and started once. macOS shares the files of a copy with the master,
// so a copy takes little disk space, and it skips the slow first start.
func (d *iosDevice) Up(ctx context.Context, p *Phone) error {
	sim, err := d.find(ctx, p)
	if err != nil {
		return err
	}
	if sim == nil {
		master, err := d.master(ctx, p)
		if err != nil {
			return err
		}
		out, err := output(ctx, nil, "xcrun", "simctl", "clone", master, d.c.deviceName(p))
		if err != nil {
			return err
		}
		sim = &simulator{UDID: strings.TrimSpace(out), State: "Shutdown"}
	}
	return d.start(ctx, p, sim.UDID)
}

// start slims a simulator, starts it if it is off, and waits until it is ready.
func (d *iosDevice) start(ctx context.Context, p *Phone, udid string) error {
	if *d.c.IOS.Slim {
		if _, err := exec.LookPath("simslim"); err != nil {
			return errors.New("simslim is not installed: install Phonecrew again, or set ios.slim: false for full-size simulators")
		}
		args := []string{"on", udid} // quick when the phone is already slim
		if keep := d.keep(p); len(keep) > 0 {
			args = append(args, "--except", strings.Join(keep, ","))
		}
		if err := run(ctx, "simslim", args...); err != nil {
			return err
		}
	}
	return run(ctx, "xcrun", "simctl", "bootstatus", udid, "-b")
}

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
	kind := []string{d.c.IOS.Device, d.c.IOS.Runtime, "full"}
	if *d.c.IOS.Slim {
		kind[2] = "slim " + strings.Join(d.keep(p), ",")
	}
	name := masterPrefix + strings.Join(kind, "/")
	sims, err := d.list(ctx)
	if err != nil {
		return "", err
	}
	for _, s := range sims {
		switch s.Name {
		case name:
			return s.UDID, nil
		case masterDraft: // left behind by an attempt that was interrupted
			if err := d.remove(ctx, s); err != nil {
				return "", err
			}
		}
	}
	d.c.say("Making the light iPhone master. This happens once and takes a minute or two.")
	args := []string{"simctl", "create", masterDraft, d.c.IOS.Device}
	if d.c.IOS.Runtime != "" {
		args = append(args, d.c.IOS.Runtime)
	}
	out, err := output(ctx, nil, "xcrun", args...)
	if err != nil {
		return "", err
	}
	udid := strings.TrimSpace(out)
	if err := d.start(ctx, p, udid); err != nil {
		return "", err
	}
	// The first start goes on working for a while, for example building caches.
	if err := pause(ctx, masterRest); err != nil {
		return "", err
	}
	if err := run(ctx, "xcrun", "simctl", "shutdown", udid); err != nil {
		return "", err
	}
	return udid, run(ctx, "xcrun", "simctl", "rename", udid, name)
}

var masterRest = 20 * time.Second

func (d *iosDevice) remove(ctx context.Context, s simulator) error {
	if s.State != "Shutdown" {
		if err := run(ctx, "xcrun", "simctl", "shutdown", s.UDID); err != nil {
			return err
		}
	}
	return run(ctx, "xcrun", "simctl", "delete", s.UDID)
}

// eraseMasters gives back the space of the masters. The next start makes a new one.
func (d *iosDevice) eraseMasters(ctx context.Context) error {
	sims, err := d.list(ctx)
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
	return d.simctl(ctx, p, "install", p.App.Path)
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

func (d *iosDevice) OpenURL(ctx context.Context, p *Phone, url string) error {
	return d.simctl(ctx, p, "openurl", url)
}

func (d *iosDevice) Screenshot(ctx context.Context, p *Phone, file string) error {
	return d.simctl(ctx, p, "io", "screenshot", file)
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
	return run(ctx, "xcrun", "simctl", "shutdown", sim.UDID)
}
