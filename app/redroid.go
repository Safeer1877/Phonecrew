package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// redroidDevice runs phones as containers, the lightest kind of Android. It
// needs Docker on a Linux kernel with binder (see docs/android-containers.md).
type redroidDevice struct {
	androidDevice
	c          *Config
	containers *remembered[map[string]container]
}

type container struct{ state, serial string }

// serialLabel records a container's adb address on the container itself,
// because the fleet file may change after the container was created.
const serialLabel = "phonecrew.serial"

func newRedroid(c *Config) *redroidDevice {
	d := &redroidDevice{c: c}
	d.containers = &remembered[map[string]container]{ask: listContainers, max: 5 * time.Second}
	d.androidDevice = androidDevice{serial: d.running, reach: d.reconnect}
	return d
}

func listContainers(ctx context.Context) (map[string]container, error) {
	out, err := output(ctx, nil, "docker", "ps", "-a", "--filter", "label="+serialLabel,
		"--format", `{{.Names}} {{.State}} {{.Label "`+serialLabel+`"}}`)
	all := map[string]container{}
	for line := range strings.Lines(out) {
		if f := strings.Fields(line); len(f) == 3 {
			all[f[0]] = container{f[1], f[2]}
		}
	}
	return all, err
}

// container is empty when this phone's container doesn't exist.
func (d *redroidDevice) container(ctx context.Context, p *Phone) (container, error) {
	all, err := d.containers.get(ctx)
	return all[d.c.deviceName(p)], err
}

// docker runs a command that changes containers.
func (d *redroidDevice) docker(ctx context.Context, args ...string) error {
	defer d.containers.forget()
	return run(ctx, "docker", args...)
}

// Names asks Docker only in a fleet that uses it.
func (d *redroidDevice) Names(ctx context.Context) ([]string, error) {
	if d.c.Android.Engine != "redroid" && !slices.ContainsFunc(d.c.phones, func(p *Phone) bool { return p.Engine == "redroid" }) {
		return nil, nil
	}
	all, err := d.containers.get(ctx)
	return sortedKeys(all), err
}

func (d *redroidDevice) State(ctx context.Context, p *Phone) (State, error) {
	c, err := d.container(ctx, p)
	if err != nil || c.state != "running" {
		return Off, err
	}
	return On, nil
}

// Use has nothing to do: containers stay awake.
func (d *redroidDevice) Use(context.Context, *Phone) (func(), error) { return func() {}, nil }

func (d *redroidDevice) Up(ctx context.Context, p *Phone) error {
	d.containers.forget()
	c, err := d.container(ctx, p)
	if err != nil {
		return err
	}
	name := d.c.deviceName(p)
	switch c.state {
	case "running":
	case "":
		c.serial = fmt.Sprintf("127.0.0.1:%d", d.c.Android.ContainerPort+p.Slot)
		mem := fmt.Sprintf("%dm", d.c.Android.ContainerMemoryMB)
		args := []string{"run", "-d", "--privileged", "--name", name, "--label", serialLabel + "=" + c.serial, "--memory", mem,
			"-v", name + ":/data", "-p", c.serial + ":5555", d.c.Android.Image,
			"androidboot.redroid_width=720", "androidboot.redroid_height=1280",
			"androidboot.redroid_dpi=320", "androidboot.redroid_fps=15"}
		err = d.docker(ctx, append(args, d.c.Android.ExtraArgs...)...)
	default:
		err = d.docker(ctx, "start", name)
	}
	if err != nil {
		return err
	}
	restarted := false
	err = waitFor(ctx, "starting Android", bootLimit, func() (bool, error) {
		out, err := output(ctx, nil, "docker", "inspect", "--format", "{{.State.Status}} exit code {{.State.ExitCode}}, out of memory: {{.State.OOMKilled}}", name)
		if err != nil {
			return false, err
		}
		status, why, _ := strings.Cut(strings.TrimSpace(out), " ")
		if status != "running" && !restarted {
			// Now and then a container stops during its very first start.
			restarted = true
			return false, d.docker(ctx, "start", name)
		}
		if status != "running" {
			return false, fmt.Errorf("the Android container stopped while starting (%s), see `docker logs %s`", why, name)
		}
		output(ctx, nil, "adb", "connect", c.serial) // refused until Android listens
		return adbReady(ctx, c.serial), nil
	})
	if err != nil {
		return err
	}
	return d.Connect(ctx, p)
}

func (d *redroidDevice) running(ctx context.Context, p *Phone) (string, error) {
	c, err := d.container(ctx, p)
	if err == nil && c.state != "running" {
		err = errNotRunning
	}
	return c.serial, err
}

// reconnect helps adb, which forgets containers when it starts again.
func (d *redroidDevice) reconnect(ctx context.Context, _ *Phone, serial string) error {
	if adbReady(ctx, serial) {
		return nil
	}
	output(ctx, nil, "adb", "connect", serial)
	if adbReady(ctx, serial) {
		return nil
	}
	return errNotRunning
}

func (d *redroidDevice) Down(ctx context.Context, p *Phone, erase bool) error {
	d.containers.forget()
	c, err := d.container(ctx, p)
	if err != nil {
		return err
	}
	name := d.c.deviceName(p)
	if c.state == "running" {
		output(ctx, nil, "adb", "disconnect", c.serial)
		if err := d.docker(ctx, "stop", name); err != nil {
			return err
		}
	}
	if !erase || c.state == "" {
		return nil
	}
	if err := d.docker(ctx, "rm", name); err != nil {
		return err
	}
	return d.docker(ctx, "volume", "rm", "-f", name)
}
