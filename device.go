package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// Device drives one kind of simulated phone.
type Device interface {
	// Up creates the phone if needed, starts it and waits until it is ready.
	Up(ctx context.Context, p *Phone) error
	// ID is what other tools call this phone. It fails if the phone is not running.
	ID(ctx context.Context, p *Phone) (string, error)
	// Connect lets the phone reach its relay port.
	Connect(ctx context.Context, p *Phone) error
	Install(ctx context.Context, p *Phone) error
	Launch(ctx context.Context, p *Phone) error
	Stop(ctx context.Context, p *Phone) error
	OpenURL(ctx context.Context, p *Phone, url string) error
	Screenshot(ctx context.Context, p *Phone, file string) error
	// Down switches the phone off. With erase, the phone and its data are removed.
	Down(ctx context.Context, p *Phone, erase bool) error
}

func (c *Config) device(p *Phone) Device {
	switch {
	case p.Platform == "ios":
		return &iosDevice{c}
	case c.Android.Engine == "redroid":
		return newRedroid(c)
	default:
		return newEmulator(c)
	}
}

// devicePrefix starts the name of every phone of this fleet in Apple's and
// Docker's own lists. It keeps phonecrew away from devices it did not create.
// Fleet names can't contain dots, so two fleets never share a prefix.
func (c *Config) devicePrefix() string { return "phonecrew." + c.Fleet + "." }

func (c *Config) deviceName(p *Phone) string { return c.devicePrefix() + p.Name }

// leftovers finds phones of this fleet that still exist although the fleet
// file no longer lists them, for example after a count was lowered.
func (c *Config) leftovers(ctx context.Context) ([]*Phone, error) {
	listed := map[string]bool{}
	for _, p := range c.phones {
		listed[p.Platform+p.Name] = true
	}
	var out []*Phone
	add := func(platform string, names []string, err error) error {
		for _, n := range names {
			if name, ours := strings.CutPrefix(n, c.devicePrefix()); ours && !listed[platform+name] {
				out = append(out, &Phone{Name: name, Group: "-", Platform: platform})
			}
		}
		return err
	}
	if _, err := exec.LookPath("xcrun"); err == nil {
		names, err := (&iosDevice{c}).names(ctx)
		if err := add("ios", names, err); err != nil {
			return nil, err
		}
	}
	var names []string
	var err error
	if c.Android.Engine == "redroid" {
		names, err = newRedroid(c).names(ctx)
	} else {
		names, err = newEmulator(c).names()
	}
	return out, add("android", names, err)
}

// output runs a tool and returns what it printed. Errors include its message.
func output(ctx context.Context, extraEnv []string, name string, args ...string) (string, error) {
	what := name
	if len(args) > 0 {
		what += " " + args[0]
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(os.Environ(), extraEnv...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("%s took too long and was stopped", what)
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return "", fmt.Errorf("%s: %w: %s", what, err, msg)
	}
	return stdout.String(), nil
}

func run(ctx context.Context, name string, args ...string) error {
	_, err := output(ctx, nil, name, args...)
	return err
}

// waitFor repeats check until it succeeds, reports a fatal error, or time runs out.
func waitFor(ctx context.Context, what string, limit time.Duration, check func() (bool, error)) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		ok, err := check()
		if ok || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			if ctx.Err() == context.DeadlineExceeded {
				return fmt.Errorf("%s took longer than %s", what, limit)
			}
			return ctx.Err()
		case <-time.After(pollEvery):
		}
	}
}

var (
	pollEvery = time.Second
	bootLimit = 5 * time.Minute
)
