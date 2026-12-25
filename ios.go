package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// iosDevice runs phones on Apple's simulator, slimmed down with SimSlim.
type iosDevice struct{ c *Config }

type simulator struct {
	UDID  string `json:"udid"`
	Name  string `json:"name"`
	State string `json:"state"`
}

func (d *iosDevice) list(ctx context.Context) ([]simulator, error) {
	out, err := output(ctx, nil, "xcrun", "simctl", "list", "devices", "-j")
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

func (d *iosDevice) Up(ctx context.Context, p *Phone) error {
	sim, err := d.find(ctx, p)
	if err != nil {
		return err
	}
	if sim == nil {
		args := []string{"simctl", "create", d.c.deviceName(p), d.c.IOS.Device}
		if d.c.IOS.Runtime != "" {
			args = append(args, d.c.IOS.Runtime)
		}
		out, err := output(ctx, nil, "xcrun", args...)
		if err != nil {
			return err
		}
		sim = &simulator{UDID: strings.TrimSpace(out), State: "Shutdown"}
	}
	if *d.c.IOS.Slim {
		if _, err := exec.LookPath("simslim"); err != nil {
			return errors.New("simslim is not installed: run `brew install mobai-app/tap/simslim`, or set ios.slim: false for full-size simulators")
		}
		// Costs almost nothing when the phone is already slim.
		args := []string{"on", sim.UDID}
		if len(d.c.IOS.Keep) > 0 {
			args = append(args, "--except", strings.Join(d.c.IOS.Keep, ","))
		}
		if err := run(ctx, "simslim", args...); err != nil {
			return err
		}
	}
	// -b starts the simulator if it is off, then waits until it is ready.
	return run(ctx, "xcrun", "simctl", "bootstatus", sim.UDID, "-b")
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
	return run(ctx, "xcrun", "simctl", "launch", "--terminate-running-process", id, p.App.ID, "-BACKEND_URL", p.BackendURL())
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
	if sim.State != "Shutdown" {
		if err := run(ctx, "xcrun", "simctl", "shutdown", sim.UDID); err != nil {
			return err
		}
	}
	if erase {
		return run(ctx, "xcrun", "simctl", "delete", sim.UDID)
	}
	return nil
}
