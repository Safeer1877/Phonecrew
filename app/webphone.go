package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// webDevice runs browser phones: a website on a phone-sized screen, in a browser
// without a window. That is no real phone. There are no apps, no push and no
// iOS or Android around it, and the engine is Chrome's, also where a real
// iPhone would use Safari's. In return it starts in about a second and needs a
// small part of the memory. Each one is its own browser with its own folder, so
// sign-ins never mix, stay when it closes, and one crash takes nobody along.
type webDevice struct {
	webHand
}

// webHand does what needs no more than a connection to the browser, wherever
// that runs.
type webHand struct {
	c    *Config
	key  func(p *Phone) string // names the connection, see tabs
	open func(ctx context.Context, p *Phone) (*tab, error)
}

func newWeb(c *Config) *webDevice {
	d := &webDevice{}
	d.webHand = webHand{c, func(p *Phone) string { return d.dir(c.deviceName(p)) }, d.tab}
	tabs.Lock()
	defer tabs.Unlock()
	for _, p := range c.phones {
		if p.Engine == "web" && p.Proxy != nil && p.Proxy.User != nil {
			tabs.logins[d.dir(c.deviceName(p))] = p.Proxy.User
		}
	}
	return d
}

func (d *webDevice) home() string           { return filepath.Join(d.c.dir, ".phonecrew", "web") }
func (d *webDevice) dir(name string) string { return filepath.Join(d.home(), name) }

// browsers are the ones that can do this, in the order they are tried.
var browsers = []string{
	"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
	"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	"/Applications/Chromium.app/Contents/MacOS/Chromium",
	`Google\Chrome\Application\chrome.exe`,
	`Microsoft\Edge\Application\msedge.exe`,
	`BraveSoftware\Brave-Browser\Application\brave.exe`,
	"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable", "brave-browser",
}

var errNoBrowser = errors.New("browser phones need a browser such as Google Chrome or Microsoft Edge: Phonecrew can get one for you in Settings, at \"What phones need\"")

// findBrowser returns the program for browser phones, or "".
func findBrowser() string {
	home, _ := os.UserHomeDir()
	names := []string{os.Getenv("PHONECREW_BROWSER")}
	for _, b := range browsers {
		switch {
		case strings.HasSuffix(b, ".exe"): // for everybody on this computer, or for one person
			for _, folder := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
				if folder = os.Getenv(folder); folder != "" {
					names = append(names, filepath.Join(folder, b))
				}
			}
		case strings.HasPrefix(b, "/"):
			names = append(names, b, filepath.Join(home, b))
		default:
			names = append(names, b)
		}
	}
	names = append(names, ownBrowser())
	for _, name := range names {
		if name == "" {
			continue
		}
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

// pid finds the browser of a phone. ok is false when it isn't running.
func (d *webDevice) pid(name string) (pid int, ok bool) {
	data, err := os.ReadFile(filepath.Join(d.dir(name), "phonecrew.pid"))
	if err != nil {
		return 0, false
	}
	pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
	// Computers reuse process numbers, so check that this one is still our browser.
	return pid, pid > 1 && strings.Contains(commandLine(pid), "--user-data-dir="+d.dir(name)+"\x00")
}

func (d *webDevice) State(_ context.Context, p *Phone) (State, error) {
	if _, ok := d.pid(d.c.deviceName(p)); ok {
		return On, nil
	}
	return Off, nil
}

func (d *webHand) Use(context.Context, *Phone) (func(), error) { return func() {}, nil }

func (d *webDevice) tab(ctx context.Context, p *Phone) (*tab, error) {
	name := d.c.deviceName(p)
	if _, ok := d.pid(name); !ok {
		return nil, errNotRunning
	}
	return webTab(ctx, d.dir(name), d.start(p))
}

// start is the page a phone begins with: that of its app, or else the backend.
// The backend's own address becomes the phone's relay address, so that the
// backend sees the phone's IP.
func (d *webHand) start(p *Phone) string {
	switch {
	case p.App.ID != "":
		return d.c.own(p, p.App.ID)
	case p.Port != 0:
		return p.BackendURL() + "/"
	}
	return "about:blank"
}

func (d *webDevice) Up(ctx context.Context, p *Phone) error {
	name := d.c.deviceName(p)
	if _, ok := d.pid(name); ok {
		_, err := d.tab(ctx, p)
		return err
	}
	program := findBrowser()
	if program == "" {
		return errNoBrowser
	}
	dir := d.dir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := keepSessions(dir); err != nil {
		return err
	}
	os.Remove(filepath.Join(dir, "DevToolsActivePort"))
	args := []string{"--headless=new", "--remote-debugging-port=0", "--user-data-dir=" + dir, "--no-first-run", "--no-default-browser-check",
		"--disable-extensions", "--disable-sync", "--disable-background-networking", "--disable-component-update", "--disable-default-apps", "--disable-site-isolation-trials", "--disable-features=IsolateOrigins,site-per-process,Translate,MediaRouter,OptimizationHints,OptimizationGuideModelDownloading,CertificateTransparencyComponentUpdater,InterestFeedContentSuggestions", "--disable-domain-reliability", "--disable-client-side-phishing-detection", "--metrics-recording-only", "--no-pings",
		"--password-store=basic", "--use-mock-keychain", "--mute-audio", "--disable-backgrounding-occluded-windows", "--disable-renderer-backgrounding", "--disable-background-timer-throttling", "--hide-scrollbars", "--hide-crash-restore-bubble",
		// The same as keepSessions, for browsers that reset a changed startup
		// setting: Chrome on Windows and macOS guards it.
		"--restore-last-session", fmt.Sprintf("--window-size=%d,%d", webWidth, webHeight)}
	// The browser's own sharpness has to be that of the phone. Otherwise a picture
	// that is taken while a page loads can leave it with the wrong one, and from
	// then on every tap lands at half its place.
	args = append(args, fmt.Sprintf("--force-device-scale-factor=%d", webSharp))
	var rules []string
	for port, at := range p.doors {
		rules = append(rules, fmt.Sprintf("MAP localhost:%d 127.0.0.1:%d", port, at))
	}
	if len(rules) > 0 {
		args = append(args, "--host-resolver-rules="+strings.Join(rules, ","))
	}
	if p.Proxy != nil {
		if p.Proxy.User != nil && strings.HasPrefix(p.Proxy.Scheme, "socks") {
			return errors.New("browsers can't sign in to a SOCKS proxy. Use the provider's http:// address, most have one")
		}
		without := *p.Proxy // Chrome wants the name and password later, see tab.signIn
		without.User = nil
		args = append(args, "--proxy-server="+strings.TrimSuffix(without.String(), "/"))
	}
	logFile := filepath.Join(d.c.dir, ".phonecrew", "logs", name+".log")
	if err := os.MkdirAll(filepath.Dir(logFile), 0o700); err != nil {
		return err
	}
	logf, err := os.Create(logFile)
	if err != nil {
		return err
	}
	defer logf.Close()
	cmd := exec.Command(program, append(args, "about:blank")...)
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = outliving() // keeps running after phonecrew ends
	if err := cmd.Start(); err != nil {
		return err
	}
	gone := make(chan struct{})
	go func() {
		cmd.Wait()
		close(gone)
	}()
	var t *tab
	ok := false
	pidFile := filepath.Join(dir, "phonecrew.pid")
	defer func() {
		if !ok {
			_ = endNow(cmd.Process.Pid)
			select {
			case <-gone:
			case <-time.After(2 * time.Second):
			}
			if t != nil {
				closeTab(dir)
			}
			_ = os.Remove(pidFile)
		}
	}()
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		return err
	}
	err = waitFor(ctx, "starting the browser", 40*time.Second, func() (bool, error) {
		select {
		case <-gone:
			return false, &closedError{"the browser", browserProblem(logFile), logFile}
		default:
		}
		t, err = webTab(ctx, dir, d.start(p))
		return err == nil, nil
	})
	if err != nil {
		return err
	}
	// What a tester would say yes to on a real phone.
	t.browser(ctx, "Browser.grantPermissions", fields{"permissions": []string{"geolocation", "notifications"}}, nil)
	t.browser(ctx, "Browser.setDownloadBehavior", fields{"behavior": "deny"}, nil)
	if err := t.single(ctx); err != nil {
		return err
	}
	if link := d.start(p); link != "about:blank" {
		if err := t.open(ctx, link); err != nil {
			return err
		}
	}
	if err := t.single(ctx); err != nil { // a page of last time may have come late
		return err
	}
	ok = true
	return nil
}

const (
	notForRoot   = "browsers refuse to run for the user root. Start Phonecrew as an ordinary user"
	onlyPackages = "this Linux keeps programs outside its own packages from protecting themselves. Install Google Chrome as a package, then try again"
)

// appArmorRule says 1 where that is so, as in Ubuntu since 23.10.
var appArmorRule = "/proc/sys/kernel/apparmor_restrict_unprivileged_userns"

// noBrowserHere tells why a browser would refuse to start, before phones are
// sent to this computer. The program is "" where there is none yet.
func noBrowserHere(program string) (why, link string) {
	if runtime.GOOS != "linux" {
		return "", ""
	}
	if own, err := exec.LookPath(os.Getenv("PHONECREW_BROWSER")); err == nil && own == program {
		return "", "" // whoever chose one knows
	}
	if os.Geteuid() == 0 {
		return sentence(notForRoot), ""
	}
	if rule, _ := os.ReadFile(appArmorRule); strings.TrimSpace(string(rule)) == "1" && (program == "" || program == ownBrowser()) {
		return sentence(onlyPackages), "https://www.google.com/chrome/"
	}
	return "", ""
}

func sentence(s string) string { return strings.ToUpper(s[:1]) + s[1:] + "." }

// browserProblem says why a browser closed, and what to do about what happens on
// servers and fresh Linux computers.
func browserProblem(logFile string) string {
	data, _ := os.ReadFile(logFile)
	said := string(data)
	switch {
	case strings.Contains(said, "no-sandbox is not supported"), strings.Contains(said, "--no-sandbox") && os.Geteuid() == 0:
		return notForRoot
	case strings.Contains(said, "No usable sandbox"):
		return onlyPackages
	case strings.Contains(said, "error while loading shared libraries"):
		_, lib, _ := strings.Cut(said, "error while loading shared libraries: ")
		lib, _, _ = strings.Cut(lib, ":")
		return "the browser needs " + lib + ", which this computer lacks. Installing Google Chrome or Chromium as a package brings everything it needs"
	}
	return emulatorProblem(logFile)
}

// keepSessions tells the browser to go on where it was. Without that it forgets
// the sign-ins that end "when the browser closes" each time it does.
func keepSessions(dir string) error {
	file := filepath.Join(dir, "Default", "Preferences")
	prefs := map[string]any{}
	if data, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(data, &prefs); err != nil {
			prefs = map[string]any{} // the browser would start over as well
		}
	}
	session, _ := prefs["session"].(map[string]any)
	if session == nil {
		session = map[string]any{}
	}
	if session["restore_on_startup"] == 1.0 {
		return nil
	}
	session["restore_on_startup"] = 1
	prefs["session"] = session
	data, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	return writeFile(file, data, 0o600)
}

// ID is the phone's folder: what is needed to reach its browser is in there.
func (d *webHand) ID(ctx context.Context, p *Phone) (string, error) {
	if _, err := d.open(ctx, p); err != nil {
		return "", err
	}
	return d.key(p), nil
}

func (d *webHand) Connect(context.Context, *Phone) error { return nil }

func (d *webHand) Install(context.Context, *Phone) error {
	return errors.New("browser phones show websites, they can't install apps")
}

func (d *webHand) Launch(ctx context.Context, p *Phone) error { return d.OpenURL(ctx, p, d.start(p)) }

func (d *webHand) Stop(ctx context.Context, p *Phone) error {
	return d.OpenURL(ctx, p, "about:blank")
}

func (d *webHand) OpenURL(ctx context.Context, p *Phone, link string) error {
	target := d.c.own(p, link)
	if err := webLinkAllowed(target); err != nil {
		return err
	}
	t, err := d.open(ctx, p)
	if err != nil {
		return err
	}
	return t.open(ctx, target)
}

// Forget signs the phone out of everything.
func (d *webHand) Forget(ctx context.Context, p *Phone) error {
	t, err := d.open(ctx, p)
	if err != nil {
		return err
	}
	var origin string
	if err := t.run(ctx, "location.origin", &origin); err != nil {
		return err
	}
	if origin != "null" {
		if err := t.page(ctx, "Storage.clearDataForOrigin", fields{"origin": origin, "storageTypes": "all"}, nil); err != nil {
			return err
		}
	}
	return t.browser(ctx, "Storage.clearCookies", nil, nil)
}

// Healthy makes sure that the website did not answer with an error.
func (d *webHand) Healthy(ctx context.Context, p *Phone) error {
	t, err := d.open(ctx, p)
	if err != nil {
		return err
	}
	var status int
	if err := t.run(ctx, "performance.getEntriesByType('navigation')[0]?.responseStatus || 0", &status); err == nil && status >= 400 {
		var text string
		if status == http.StatusBadGateway && t.run(ctx, "document.body?.innerText.trim() ?? ''", &text) == nil && strings.HasPrefix(text, unreachable) {
			return errors.New("the backend can't be reached. Is it running? " + strings.TrimPrefix(text, unreachable))
		}
		return fmt.Errorf("the website answered with error %d", status)
	}
	return nil
}

func (d *webHand) Screenshot(ctx context.Context, p *Phone, file string) error {
	t, err := d.open(ctx, p)
	if err != nil {
		return err
	}
	png, err := t.picture(ctx, "png")
	if err != nil {
		return err
	}
	return os.WriteFile(file, png, 0o644)
}

func (d *webHand) Capture(ctx context.Context, p *Phone) ([]byte, error) {
	t, err := d.open(ctx, p)
	if err != nil {
		return nil, err
	}
	return t.picture(ctx, "jpeg")
}

func (d *webDevice) Down(ctx context.Context, p *Phone, erase bool) error {
	name := d.c.deviceName(p)
	if pid, ok := d.pid(name); ok {
		if t, err := webTab(ctx, d.dir(name), ""); err == nil {
			t.browser(ctx, "Browser.close", nil, nil) // writes everything to its folder first
		}
		closed := func() (bool, error) { _, on := d.pid(name); return !on, nil }
		if waitFor(ctx, "closing the browser", 8*time.Second, closed) != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := askToEnd(pid); err != nil {
				return err
			}
			if err := waitFor(ctx, "closing the browser", 8*time.Second, closed); err != nil {
				endNow(pid)
			}
		}
	}
	if !erase {
		return nil
	}
	// Its last helpers may still be writing.
	return waitFor(ctx, "deleting the phone", 10*time.Second, func() (bool, error) { return os.RemoveAll(d.dir(name)) == nil, nil })
}

func (d *webDevice) Names(context.Context) ([]string, error) {
	entries, err := os.ReadDir(d.home())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, err
}

// Rename keeps what is on a phone whose group got another name. The browser
// can't have its folder moved while it is open, so it closes for that.
func (d *webDevice) Rename(ctx context.Context, from, to *Phone) error {
	was, is := d.dir(d.c.deviceName(from)), d.dir(d.c.deviceName(to))
	if _, err := os.Stat(was); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if _, err := os.Stat(is); err == nil {
		return errors.New("there is already a phone with that name")
	}
	_, on := d.pid(d.c.deviceName(from))
	if err := d.Down(ctx, from, false); err != nil {
		return err
	}
	if err := waitFor(ctx, "moving the phone", 10*time.Second, func() (bool, error) { return os.Rename(was, is) == nil, nil }); err != nil || !on {
		return err
	}
	moved := *to
	return d.Up(ctx, &moved)
}

func (d *webHand) Locate(ctx context.Context, p *Phone, at Place) error {
	t, err := d.open(ctx, p)
	if err != nil {
		return err
	}
	t.mu.Lock()
	t.place = &at
	t.mu.Unlock()
	return t.page(ctx, "Emulation.setGeolocationOverride", at.args(), nil)
}
