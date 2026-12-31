package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Device drives one kind of simulated phone. One Device serves all phones of
// its kind, and remembers what it learned about them.
type Device interface {
	// State is on, off or asleep. It is cheap enough to ask every few seconds.
	State(ctx context.Context, p *Phone) (State, error)
	// Use wakes a phone if it sleeps, and keeps it awake until done is called.
	Use(ctx context.Context, p *Phone) (done func(), err error)
	// Up creates the phone if needed, starts it and waits until it is ready.
	Up(ctx context.Context, p *Phone) error
	// ID is what other tools call this phone. It fails if the phone is off.
	ID(ctx context.Context, p *Phone) (string, error)
	// Connect lets the phone reach its relay port.
	Connect(ctx context.Context, p *Phone) error
	Install(ctx context.Context, p *Phone) error
	Launch(ctx context.Context, p *Phone) error
	Stop(ctx context.Context, p *Phone) error
	OpenURL(ctx context.Context, p *Phone, url string) error
	// Screenshot saves the screen as a PNG file, exactly as it is.
	Screenshot(ctx context.Context, p *Phone, file string) error
	// Capture is the quickest way to a picture of the screen, for decodeScreen.
	Capture(ctx context.Context, p *Phone) ([]byte, error)
	// Down switches the phone off. With erase, the phone and its data are removed.
	Down(ctx context.Context, p *Phone, erase bool) error
	// Names lists the devices that phonecrew made, in Apple's or Docker's words.
	Names(ctx context.Context) ([]string, error)
}

type State string

const (
	On     State = "on"
	Off    State = "off"
	Asleep State = "asleep"
	Away   State = "away" // its computer can't be reached
)

var errClosed = errors.New("the app is not running any more. It crashed, or closed itself")

var errNotRunning = errors.New("this phone is off, start it first")

// devicePrefix starts the name of every phone of this fleet in Apple's and
// Docker's own lists. It keeps phonecrew away from devices it did not create.
// Fleet names can't contain dots, so two fleets never share a prefix.
func (c *Config) devicePrefix() string { return "phonecrew." + c.Fleet + "." }

func (c *Config) deviceName(p *Phone) string { return c.devicePrefix() + p.Name }

// decodeScreen reads what Capture returned: a picture file, or the plain pixels
// that Android's screencap writes.
func decodeScreen(data []byte) (image.Image, error) {
	if img := plainPixels(data); img != nil {
		return img, nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// output runs a tool and returns what it printed. Errors include its message.
func output(ctx context.Context, extraEnv []string, name string, args ...string) (string, error) {
	what := name
	if len(args) > 0 {
		what += " " + args[0]
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = ownGroup()
	cmd.Cancel = func() error { return askToEnd(cmd.Process.Pid) }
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
	all := ctx // of which this is a part
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		ok, err := check()
		if ok || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			switch {
			case all.Err() == nil:
				return fmt.Errorf("%s took longer than %s", what, limit)
			case all.Err() == context.DeadlineExceeded:
				return fmt.Errorf("%s took too long", what)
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
