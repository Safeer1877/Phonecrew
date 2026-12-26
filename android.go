package main

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// androidDevice holds what both kinds of Android phone share. Each kind has its
// own way to find a phone and to get back in touch with it.
type androidDevice struct {
	// serial is adb's name for a phone that is on. It doesn't ask the phone.
	serial func(ctx context.Context, p *Phone) (string, error)
	// reach waits until the phone answers.
	reach func(ctx context.Context, p *Phone, serial string) error
}

func adb(ctx context.Context, serial string, args ...string) (string, error) {
	return output(ctx, nil, "adb", append([]string{"-s", serial}, args...)...)
}

// quote makes text safe for the phone's own shell.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func adbReady(ctx context.Context, serial string) bool {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second) // adb can wait forever for a stuck phone
	defer cancel()
	out, err := adb(ctx, serial, "shell", "getprop", "sys.boot_completed")
	return err == nil && strings.TrimSpace(out) == "1"
}

// adbLostRE matches adb's words for a phone it has lost sight of, which happens
// to busy phones and whenever adb itself starts again.
var adbLostRE = regexp.MustCompile(`device '.*' not found|device offline|no devices/emulators found|error: closed`)

// adb runs a command on a phone. It asks whether the phone is ready only after
// a failure, because that question takes as long as the command itself.
func (d androidDevice) adb(ctx context.Context, p *Phone, args ...string) (string, error) {
	serial, err := d.serial(ctx, p)
	if err != nil {
		return "", err
	}
	out, err := adb(ctx, serial, args...)
	if err == nil || !adbLostRE.MatchString(err.Error()) {
		return out, err
	}
	if err := d.reach(ctx, p, serial); err != nil {
		return "", err
	}
	return adb(ctx, serial, args...)
}

func (d androidDevice) ID(ctx context.Context, p *Phone) (string, error) {
	serial, err := d.serial(ctx, p)
	if err != nil {
		return "", err
	}
	return serial, d.reach(ctx, p, serial)
}

func (d androidDevice) Connect(ctx context.Context, p *Phone) error {
	if p.Port == 0 {
		return nil
	}
	return d.lead(ctx, p, p.Port)
}

// lead takes a port that the phone calls to this computer.
func (d androidDevice) lead(ctx context.Context, p *Phone, port int) error {
	_, err := d.adb(ctx, p, "reverse", fmt.Sprintf("tcp:%d", port), fmt.Sprintf("tcp:%d", p.hostPort(port)))
	return err
}

func (d androidDevice) Install(ctx context.Context, p *Phone) error {
	_, err := d.adb(ctx, p, "install", "-r", "-g", p.App.Path)
	return err
}

func (d androidDevice) Launch(ctx context.Context, p *Phone) error {
	if err := d.Connect(ctx, p); err != nil { // the relay port may have changed since Up
		return err
	}
	out, err := d.adb(ctx, p, "shell", "cmd", "package", "resolve-activity", "--brief",
		"-a", "android.intent.action.MAIN", "-c", "android.intent.category.LAUNCHER", quote(p.App.ID))
	if err != nil {
		return err
	}
	lines := strings.Fields(out)
	if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], "/") {
		return fmt.Errorf("%s is not installed on this phone", p.App.ID)
	}
	args := []string{"shell", "am", "start", "-S", "-n", quote(lines[len(lines)-1])}
	if address := p.BackendURL(); address != "" {
		args = append(args, "--es", "BACKEND_URL", quote(address))
	}
	return amResult(d.adb(ctx, p, args...))
}

func (d androidDevice) Stop(ctx context.Context, p *Phone) error {
	_, err := d.adb(ctx, p, "shell", "am", "force-stop", quote(p.App.ID))
	return err
}

// Healthy makes sure that the app is still running.
func (d androidDevice) Healthy(ctx context.Context, p *Phone) error {
	if p.App.website() {
		return nil // which browser it opens in is up to the phone
	}
	out, err := d.adb(ctx, p, "shell", "pidof", quote(p.App.ID), "||", "echo", "gone")
	if err == nil && strings.TrimSpace(out) == "gone" {
		return errClosed
	}
	return ctx.Err() // when it can't be told, that is no fault of the app
}

func (d androidDevice) OpenURL(ctx context.Context, p *Phone, link string) error {
	if u, err := url.Parse(link); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		if host := u.Hostname(); host == "localhost" || host == "127.0.0.1" { // on the phone, that would be the phone itself
			d.lead(ctx, p, portOf(u))
		}
		// Chrome asks new people a few questions before it opens anything. This is
		// how Google's own test tools switch that off.
		d.adb(ctx, p, "shell", `echo "_ --disable-fre --no-first-run --no-default-browser-check" > /data/local/tmp/chrome-command-line && am set-debug-app --persistent com.android.chrome`)
	}
	err := amResult(d.adb(ctx, p, "shell", "am", "start", "-a", "android.intent.action.VIEW", "-d", quote(link)))
	if err != nil && strings.Contains(err.Error(), "unable to resolve Intent") {
		return errNoAppFor(link)
	}
	return err
}

// portOf is the port of a web address, also when it isn't written there.
func portOf(u *url.URL) int {
	port, _ := strconv.Atoi(cmp.Or(u.Port(), map[string]string{"http": "80", "https": "443"}[u.Scheme]))
	return port
}

func (d androidDevice) Screenshot(ctx context.Context, p *Phone, file string) error {
	png, err := d.adb(ctx, p, "exec-out", "screencap", "-p")
	if err != nil {
		return err
	}
	return os.WriteFile(file, []byte(png), 0o644)
}

// Capture leaves out -p: packing a PNG is slow work for the phone, and only
// this computer sees the picture.
func (d androidDevice) Capture(ctx context.Context, p *Phone) ([]byte, error) {
	out, err := d.adb(ctx, p, "exec-out", "screencap")
	return []byte(out), err
}

// plainPixels reads what screencap writes: width, height and pixel format, since
// Android 9 also a colour space, 32 bits each, and then the pixels. It returns
// nil for anything else.
func plainPixels(data []byte) image.Image {
	if len(data) < 16 {
		return nil
	}
	number := func(at int) int { return int(binary.LittleEndian.Uint32(data[at:])) }
	w, h, format := number(0), number(4), number(8)
	if w < 1 || h < 1 || w > 1<<14 || h > 1<<14 || format != 1 && format != 2 { // RGBA or RGBX, 8 bits each
		return nil
	}
	header := len(data) - w*h*4
	if header != 12 && header != 16 {
		return nil
	}
	return &image.RGBA{Pix: data[header:], Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
}

// amResult catches the errors Android prints while still reporting success.
func amResult(out string, err error) error {
	if i := strings.Index(out, "Error:"); err == nil && i >= 0 {
		return errors.New(strings.TrimSpace(out[i:]))
	}
	return err
}

// adbPatience is how long a busy phone may take to answer.
const adbPatience = 45 * time.Second
