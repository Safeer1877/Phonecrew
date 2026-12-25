package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the fleet file: which phones exist, who is signed in on each one,
// and which scripts they run.
type Config struct {
	Fleet     string                         `yaml:"fleet"`
	Backend   string                         `yaml:"backend"`
	Relay     RelayConfig                    `yaml:"relay"`
	Limits    Limits                         `yaml:"limits"`
	IOS       IOSConfig                      `yaml:"ios"`
	Android   AndroidConfig                  `yaml:"android"`
	Apps      map[string]App                 `yaml:"apps"`
	Groups    []Group                        `yaml:"groups"`
	Scenarios map[string][]map[string]string `yaml:"scenarios"`

	dir     string // folder of the fleet file; relative paths start here
	backend *url.URL
	phones  []*Phone
}

type RelayConfig struct {
	FirstPort int               `yaml:"first_port"`
	Headers   map[string]string `yaml:"headers"`
}

type Limits struct {
	BootTogether   int  `yaml:"boot_together"`
	RunTogether    int  `yaml:"run_together"` // 0 = every phone at once
	ScriptMinutes  int  `yaml:"script_minutes"`
	MinFreePercent *int `yaml:"min_free_percent"` // 0 turns the check off
}

type IOSConfig struct {
	Device  string   `yaml:"device"`
	Runtime string   `yaml:"runtime"`
	Slim    *bool    `yaml:"slim"`
	Keep    []string `yaml:"keep"`
}

type AndroidConfig struct {
	Engine    string   `yaml:"engine"` // emulator or redroid
	AVD       string   `yaml:"avd"`
	Image     string   `yaml:"image"`
	MemoryMB  int      `yaml:"memory_mb"`
	Cores     int      `yaml:"cores"`
	Show      bool     `yaml:"show"`
	FirstPort int      `yaml:"first_port"`
	ExtraArgs []string `yaml:"extra_args"`
}

type App struct {
	IOS     *Build `yaml:"ios"`
	Android *Build `yaml:"android"`
}

type Build struct {
	ID   string `yaml:"id"`
	Path string `yaml:"path"`
}

type Account struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

type Group struct {
	Name         string            `yaml:"name"`
	Role         string            `yaml:"role"`
	Platform     string            `yaml:"platform"`
	Count        int               `yaml:"count"`
	App          string            `yaml:"app"`
	Flow         string            `yaml:"flow"`
	Accounts     []Account         `yaml:"accounts"`
	AccountsFile string            `yaml:"accounts_file"`
	ShareAccount bool              `yaml:"share_account"`
	FirstIP      string            `yaml:"first_ip"`
	Proxies      []string          `yaml:"proxies"`
	Env          map[string]string `yaml:"env"`
}

// Phone is one simulated phone, worked out from its group.
type Phone struct {
	Name     string
	Group    string
	Role     string
	Platform string
	Index    int // 1-based, inside the group
	Slot     int // 0-based, among all phones of the same platform
	App      Build
	Flow     string
	Account  Account
	IP       netip.Addr
	Port     int // relay port on this computer
	Proxy    *url.URL
	Env      map[string]string
}

// BackendURL is the address the app on this phone must talk to.
func (p *Phone) BackendURL() string { return fmt.Sprintf("http://localhost:%d", p.Port) }

var (
	nameRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
	appRE  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*(\.[A-Za-z0-9_-]+)+$`)
	envRE  = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	varRE  = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
)

// reservedEnv lists names a group's env may not use: some would break the tools
// phonecrew starts, the others are filled in by phonecrew (see flowEnv).
var reservedEnv = map[string]bool{
	"PATH": true, "HOME": true, "TMPDIR": true, "DEVELOPER_DIR": true, "ANDROID_HOME": true, "ANDROID_SDK_ROOT": true,
	"BACKEND_URL": true, "PHONE": true, "PHONE_INDEX": true, "PHONE_IP": true, "GROUP": true, "ROLE": true,
	"APP_ID": true, "USERNAME": true, "PASSWORD": true,
}

// maxPhones is far above what one computer can hold. It catches slips such as
// an extra zero.
const maxPhones = 200

func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no fleet file at %s: copy fleet.example.yaml to fleet.yaml and edit it", path)
	}
	if err != nil {
		return nil, err
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// The first pass only rejects unknown keys, which are usually typos. It reads
	// the original text so that line numbers in errors match the file.
	strict := yaml.NewDecoder(bytes.NewReader(data))
	strict.KnownFields(true)
	if err := strict.Decode(&Config{}); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := expandVars(&root); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c := &Config{}
	if root.Kind != 0 { // 0 means the file is empty
		if err := root.Decode(c); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	c.dir = filepath.Dir(abs)
	c.setDefaults()
	if err := c.build(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// expandVars replaces ${NAME} in values with environment variables, so
// passwords can stay out of the file.
func expandVars(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode && strings.Contains(n.Value, "${") {
		var missing []string
		n.Value = varRE.ReplaceAllStringFunc(n.Value, func(m string) string {
			v, ok := os.LookupEnv(m[2 : len(m)-1])
			if !ok {
				missing = append(missing, m[2:len(m)-1])
			}
			return v
		})
		if len(missing) > 0 {
			return fmt.Errorf("line %d: environment variable %s is not set", n.Line, strings.Join(missing, ", "))
		}
	}
	for _, child := range n.Content {
		if err := expandVars(child); err != nil {
			return err
		}
	}
	return nil
}

func setDefault[T comparable](v *T, def T) {
	var zero T
	if *v == zero {
		*v = def
	}
}

func ptr[T any](v T) *T { return &v }

func (c *Config) setDefaults() {
	setDefault(&c.Relay.FirstPort, 8801)
	setDefault(&c.Limits.BootTogether, 2)
	setDefault(&c.Limits.ScriptMinutes, 15)
	if c.Limits.MinFreePercent == nil {
		c.Limits.MinFreePercent = ptr(12)
	}
	setDefault(&c.IOS.Device, "iPhone 17")
	if c.IOS.Slim == nil {
		c.IOS.Slim = ptr(true)
	}
	setDefault(&c.Android.Engine, "emulator")
	setDefault(&c.Android.Image, "redroid/redroid:15.0.0_64only-latest")
	setDefault(&c.Android.MemoryMB, 1536)
	setDefault(&c.Android.Cores, 2)
	if c.Android.Engine == "redroid" {
		setDefault(&c.Android.FirstPort, 5701)
	} else {
		setDefault(&c.Android.FirstPort, 5554)
	}
}

func (c *Config) path(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(c.dir, p)
}

func (c *Config) build() error {
	if !nameRE.MatchString(c.Fleet) {
		return errors.New("fleet: give a short name in lowercase letters, numbers and dashes")
	}
	u, err := url.Parse(c.Backend)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("backend: must be a full address such as https://staging.example.com")
	}
	c.backend = u
	if e := c.Android.Engine; e != "emulator" && e != "redroid" {
		return fmt.Errorf("android.engine: %q is not known, use emulator or redroid", e)
	}
	if l := c.Limits; l.BootTogether < 1 || l.RunTogether < 0 || l.ScriptMinutes < 1 || *l.MinFreePercent < 0 || *l.MinFreePercent > 90 {
		return errors.New("limits: boot_together and script_minutes must be 1 or more, run_together 0 or more, min_free_percent 0 to 90")
	}
	total := 0
	for _, g := range c.Groups {
		if g.Count < 1 {
			return fmt.Errorf("group %s: count must be 1 or more", g.Name)
		}
		total += g.Count
	}
	if total < 1 || total > maxPhones {
		return fmt.Errorf("groups: %d phones in total, it must be 1 to %d", total, maxPhones)
	}

	groups := map[string]bool{}
	ips := map[netip.Addr]string{}
	slots := map[string]int{}
	for gi, g := range c.Groups {
		if err := c.checkGroup(g, groups); err != nil {
			return err
		}
		groups[g.Name] = true
		accounts, err := c.accounts(g)
		if err != nil {
			return fmt.Errorf("group %s: %w", g.Name, err)
		}
		ip := netip.AddrFrom4([4]byte{10, 77, byte(gi + 1), 1})
		if g.FirstIP != "" {
			if ip, err = netip.ParseAddr(g.FirstIP); err != nil {
				return fmt.Errorf("group %s: first_ip %q is not an IP address", g.Name, g.FirstIP)
			}
		}
		app := c.Apps[g.App].IOS
		if g.Platform == "android" {
			app = c.Apps[g.App].Android
		}
		for i := 1; i <= g.Count; i++ {
			p := &Phone{
				Name: fmt.Sprintf("%s-%d", g.Name, i), Group: g.Name, Role: g.Role, Platform: g.Platform,
				Index: i, Slot: slots[g.Platform], App: Build{ID: app.ID, Path: c.path(app.Path)},
				Flow: c.path(g.Flow), IP: ip, Port: c.Relay.FirstPort + len(c.phones), Env: g.Env,
			}
			setDefault(&p.Role, g.Name)
			if !ip.IsValid() {
				return fmt.Errorf("group %s: first_ip leaves no room for %d phones", g.Name, g.Count)
			}
			if other, taken := ips[ip]; taken {
				return fmt.Errorf("%s and %s would both have the IP %s", other, p.Name, ip)
			}
			ips[ip] = p.Name
			if len(accounts) > 0 {
				p.Account = accounts[(i-1)%len(accounts)]
			}
			if len(g.Proxies) > 0 {
				p.Proxy, err = url.Parse(g.Proxies[i-1])
				if err != nil || p.Proxy.Host == "" {
					return fmt.Errorf("group %s: proxy %d is not a full address such as http://user:pass@host:port", g.Name, i)
				}
			}
			slots[g.Platform]++
			ip = ip.Next()
			c.phones = append(c.phones, p)
		}
	}
	if c.Relay.FirstPort < 1024 || c.Relay.FirstPort > 65000 {
		return errors.New("relay.first_port: choose a port from 1024 to 65000")
	}
	if err := c.checkAndroidPorts(slots["android"]); err != nil {
		return err
	}
	return c.checkScenarios(groups)
}

func (c *Config) checkGroup(g Group, seen map[string]bool) error {
	switch {
	case !nameRE.MatchString(g.Name):
		return fmt.Errorf("groups: %q is not a usable name, use lowercase letters, numbers and dashes", g.Name)
	case seen[g.Name]:
		return fmt.Errorf("groups: %s is listed twice", g.Name)
	case g.Platform != "ios" && g.Platform != "android":
		return fmt.Errorf("group %s: platform must be ios or android", g.Name)
	case len(g.Proxies) > 0 && len(g.Proxies) < g.Count:
		return fmt.Errorf("group %s: %d proxies for %d phones, list one per phone", g.Name, len(g.Proxies), g.Count)
	}
	for k := range g.Env {
		if !envRE.MatchString(k) || reservedEnv[k] {
			return fmt.Errorf("group %s: env name %q can't be used, choose another one in CAPITALS", g.Name, k)
		}
	}
	app, ok := c.Apps[g.App]
	if !ok {
		return fmt.Errorf("group %s: app %q is not listed under apps", g.Name, g.App)
	}
	b := app.IOS
	if g.Platform == "android" {
		b = app.Android
	}
	if b == nil || !appRE.MatchString(b.ID) {
		return fmt.Errorf("group %s: app %s needs an %s id such as com.example.app", g.Name, g.App, g.Platform)
	}
	ext := strings.ToLower(filepath.Ext(b.Path))
	if g.Platform == "ios" && b.Path != "" && ext != ".app" {
		return fmt.Errorf("app %s: iPhone simulators can't install %s files, build the app for the simulator and use its .app folder", g.App, ext)
	}
	if g.Platform == "android" && b.Path != "" && ext != ".apk" {
		return fmt.Errorf("app %s: Android phones install .apk files, not %s", g.App, ext)
	}
	return nil
}

func (c *Config) checkAndroidPorts(n int) error {
	if n == 0 {
		return nil
	}
	if c.Android.Engine == "redroid" {
		first, relay := c.Android.FirstPort, c.Relay.FirstPort
		if first < 1024 || first > 65000 {
			return errors.New("android.first_port: choose a port from 1024 to 65000")
		}
		if first < relay+len(c.phones) && relay < first+n {
			return errors.New("android.first_port and relay.first_port overlap, move them further apart")
		}
		return nil
	}
	if c.Android.AVD == "" {
		return errors.New("android.avd: name the Android Studio virtual device to copy")
	}
	// adb only notices emulators on even ports from 5554 to 5584.
	first := c.Android.FirstPort
	if first < 5554 || first%2 != 0 || first+2*(n-1) > 5584 {
		return fmt.Errorf("android: %d emulators starting at port %d don't fit, Android's tools allow 16 (even ports 5554 to 5584)", n, first)
	}
	return nil
}

func (c *Config) checkScenarios(groups map[string]bool) error {
	for name, steps := range c.Scenarios {
		for i, step := range steps {
			if len(step) == 0 {
				return fmt.Errorf("scenario %s: step %d is empty", name, i+1)
			}
			for g, flow := range step {
				if !groups[g] {
					return fmt.Errorf("scenario %s: step %d names an unknown group %q", name, i+1, g)
				}
				if flow == "" {
					return fmt.Errorf("scenario %s: step %d has no flow for %s", name, i+1, g)
				}
			}
		}
	}
	return nil
}

func (c *Config) accounts(g Group) ([]Account, error) {
	list := g.Accounts
	if g.AccountsFile != "" {
		if len(list) > 0 {
			return nil, errors.New("use accounts or accounts_file, not both")
		}
		var err error
		if list, err = readAccounts(c.path(g.AccountsFile)); err != nil {
			return nil, err
		}
	}
	if n := len(list); (n > 0 || g.AccountsFile != "") && n < g.Count && !(g.ShareAccount && n > 0) {
		return nil, fmt.Errorf("%d accounts for %d phones, add more or set share_account: true", n, g.Count)
	}
	return list, nil
}

// readAccounts reads a CSV file whose first line is "username,password".
func readAccounts(path string) ([]Account, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.TrimLeadingSpace = true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(rows) == 0 || len(rows[0]) != 2 || strings.TrimPrefix(rows[0][0], "\ufeff") != "username" || rows[0][1] != "password" {
		return nil, fmt.Errorf("%s: the first line must be username,password", path)
	}
	var out []Account
	for _, row := range rows[1:] {
		out = append(out, Account{Username: row[0], Password: row[1]})
	}
	return out, nil
}

// Select returns the phones named by a comma-separated list of groups and
// phone names. An empty list means every phone.
func (c *Config) Select(only string) ([]*Phone, error) {
	if only == "" {
		return c.phones, nil
	}
	want := map[string]bool{}
	for _, s := range strings.Split(only, ",") {
		want[strings.TrimSpace(s)] = false
	}
	var out []*Phone
	for _, p := range c.phones {
		_, byGroup := want[p.Group]
		_, byName := want[p.Name]
		if byGroup {
			want[p.Group] = true
		}
		if byName {
			want[p.Name] = true
		}
		if byGroup || byName {
			out = append(out, p)
		}
	}
	for name, found := range want {
		if !found {
			return nil, fmt.Errorf("no group or phone is called %q", name)
		}
	}
	return out, nil
}
