package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is the fleet file: which phones exist, who is signed in on each one,
// and which scripts they run.
type Config struct {
	Fleet     string                         `yaml:"fleet,omitempty"`
	Backend   string                         `yaml:"backend,omitempty"`
	Relay     RelayConfig                    `yaml:"relay,omitempty"`
	Limits    Limits                         `yaml:"limits,omitempty"`
	IOS       IOSConfig                      `yaml:"ios,omitempty"`
	Android   AndroidConfig                  `yaml:"android,omitempty"`
	Apps      map[string]App                 `yaml:"apps,omitempty"`
	Groups    []Group                        `yaml:"groups,omitempty"`
	Scenarios map[string][]map[string]string `yaml:"scenarios,omitempty"`

	dir     string // folder of the fleet file; relative paths start here
	backend *url.URL
	phones  []*Phone
}

type RelayConfig struct {
	FirstPort int               `yaml:"first_port,omitempty"`
	Headers   map[string]string `yaml:"headers,omitempty"`
}

type Limits struct {
	BootTogether   int  `yaml:"boot_together,omitempty"`
	RunTogether    int  `yaml:"run_together,omitempty"` // 0 = every phone at once
	ScriptMinutes  int  `yaml:"script_minutes,omitempty"`
	MinFreePercent *int `yaml:"min_free_percent,omitempty"` // 0 turns the check off
}

type IOSConfig struct {
	Device  string   `yaml:"device,omitempty"`
	Runtime string   `yaml:"runtime,omitempty"`
	Slim    *bool    `yaml:"slim,omitempty"`
	Keep    []string `yaml:"keep,omitempty"`
}

type AndroidConfig struct {
	Engine   string `yaml:"engine,omitempty"` // emulator or redroid, for groups that don't choose
	AVD      string `yaml:"avd,omitempty"`
	Image    string `yaml:"image,omitempty"`
	MemoryMB int    `yaml:"memory_mb,omitempty"` // of each emulator
	Cores    int    `yaml:"cores,omitempty"`
	Show     bool   `yaml:"show,omitempty"`
	OwnIDs   bool   `yaml:"own_ids,omitempty"` // emulators: give each its own ANDROID_ID
	Fresh    bool   `yaml:"fresh,omitempty"`   // emulators: start clean every time, instead of keeping apps and accounts
	// SleepAfterMinutes is how long an emulator waits unused before it sleeps, 0 for never.
	SleepAfterMinutes *int `yaml:"sleep_after_minutes,omitempty"`
	FirstPort         int  `yaml:"first_port,omitempty"` // emulators
	// For redroid containers: the first port, and the most memory each may use.
	ContainerPort     int      `yaml:"container_port,omitempty"`
	ContainerMemoryMB int      `yaml:"container_memory_mb,omitempty"`
	ExtraArgs         []string `yaml:"extra_args,omitempty"`
}

type App struct {
	IOS     *Build `yaml:"ios,omitempty"`
	Android *Build `yaml:"android,omitempty"`
	Web     string `yaml:"web,omitempty"` // a website, which phones without an app open instead
}

type Build struct {
	ID   string `yaml:"id,omitempty"`
	Path string `yaml:"path,omitempty"`
	Web  string `yaml:"-"` // iPhones and Android phones open this in their own browser
}

func (b Build) website() bool { return b.ID == "" && b.Web != "" }

// none tells that there is nothing to open.
func (b Build) none() bool { return b.ID == "" && b.Web == "" }

// build is the app for one kind of phone, empty if there is none.
func (a App) build(platform string) Build {
	b := a.IOS
	switch platform {
	case "android":
		b = a.Android
	case "web":
		return Build{ID: a.Web}
	}
	if b == nil {
		return Build{Web: a.Web}
	}
	return *b
}

type Account struct {
	Username string `yaml:"username,omitempty"`
	Password string `yaml:"password,omitempty"`
}

type Group struct {
	Name         string            `yaml:"name,omitempty"`
	Role         string            `yaml:"role,omitempty"`
	Platform     string            `yaml:"platform,omitempty"`
	Engine       string            `yaml:"engine,omitempty"`   // Android only
	Push         bool              `yaml:"push,omitempty"`     // iPhone only: keep push notifications on
	Complete     bool              `yaml:"complete,omitempty"` // iPhone only: with every service of a real one, which takes more memory
	Count        int               `yaml:"count,omitempty"`
	App          string            `yaml:"app,omitempty"`
	Flow         string            `yaml:"flow,omitempty"`
	Accounts     []Account         `yaml:"accounts,omitempty"`
	AccountsFile string            `yaml:"accounts_file,omitempty"`
	ShareAccount bool              `yaml:"share_account,omitempty"`
	FirstIP      string            `yaml:"first_ip,omitempty"`
	Proxies      []string          `yaml:"proxies,omitempty"`
	Env          map[string]string `yaml:"env,omitempty"`
	Computer     string            `yaml:"computer,omitempty"` // where its phones run: a joined computer, "this", or empty for the one with the most room
}

// Phone is one simulated phone, worked out from its group.
type Phone struct {
	Name     string
	Group    string
	Role     string
	Platform string
	Engine   string // ios, emulator, redroid or web
	Push     bool
	Complete bool
	Index    int // 1-based, inside the group
	Slot     int // 0-based, among all phones of the same engine
	App      Build
	Flow     string
	Account  Account
	IP       netip.Addr
	Port     int // relay port on this computer, 0 without a backend
	Proxy    *url.URL
	Env      map[string]string
	Computer string      // the wish of its group, see homes
	kept     *string     // the computer that has it, for phones that the setup no longer lists
	doors    map[int]int // ports of this computer that take the place of the phone's own, see workshop
}

// hostPort is the port of this computer behind a port that the phone calls.
func (p *Phone) hostPort(port int) int {
	if at := p.doors[port]; at != 0 {
		return at
	}
	return port
}

// groupIP is the first address of the group at a place in the setup, from 1.
func groupIP(place int) netip.Addr { return netip.AddrFrom4([4]byte{10, 77, byte(place), 1}) }

func phoneName(group string, index int) string { return fmt.Sprintf("%s-%d", group, index) }

// BackendURL is the address the app on this phone must talk to, or "" when the
// setup names no backend.
func (p *Phone) BackendURL() string {
	if p.Port == 0 {
		return ""
	}
	return fmt.Sprintf("http://localhost:%d", p.Port)
}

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

// envAllowed tells whether a group's env may use a name.
func envAllowed(name string) bool {
	return envRE.MatchString(name) && !reservedEnv[name] && !strings.HasPrefix(name, "LD_") && !strings.HasPrefix(name, "DYLD_")
}

// ownEnv are the reserved names that phonecrew fills in.
var ownEnv = map[string]bool{"BACKEND_URL": true, "PHONE": true, "PHONE_INDEX": true, "PHONE_IP": true, "GROUP": true, "ROLE": true, "APP_ID": true, "USERNAME": true, "PASSWORD": true}

// defaultSleep is after how many minutes without use an Android phone sleeps.
const defaultSleep = 3

// maxPhones is far above what one computer can hold. It catches slips such as
// an extra zero.
const maxPhones = 200

func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no fleet file at %s: run phonecrew without a command to set one up in your browser, or copy fleet.example.yaml", path)
	}
	if err != nil {
		return nil, err
	}
	return ParseConfig(data, path)
}

// ParseConfig checks a fleet file and works out its phones. path is where the
// file is, or will be.
func ParseConfig(data []byte, path string) (*Config, error) {
	// The first pass only rejects unknown keys, which are usually typos. It reads
	// the original text so that line numbers in errors match the file.
	if _, err := parseRaw(data); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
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

// parseRaw reads a fleet file as written: no defaults, and ${NAME} left alone.
func parseRaw(data []byte) (*Config, error) {
	c := &Config{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(c); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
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
		c.Limits.MinFreePercent = ptr(20)
	}
	setDefault(&c.IOS.Device, "iPhone 17")
	if c.IOS.Slim == nil {
		c.IOS.Slim = ptr(true)
	}
	setDefault(&c.Android.Engine, "emulator")
	setDefault(&c.Android.Image, "redroid/redroid:15.0.0_64only-latest")
	setDefault(&c.Android.MemoryMB, 1152)
	setDefault(&c.Android.ContainerMemoryMB, 1536)
	setDefault(&c.Android.Cores, 2)
	setDefault(&c.Android.FirstPort, 5554)
	if c.Android.SleepAfterMinutes == nil {
		c.Android.SleepAfterMinutes = ptr(defaultSleep)
	}
	setDefault(&c.Android.ContainerPort, 5701)
}

func (c *Config) path(p string) string {
	if p == "" || filepath.IsAbs(p) || strings.HasPrefix(p, checkPrefix) {
		return p
	}
	return filepath.Join(c.dir, p)
}

func (c *Config) build() error {
	if !nameRE.MatchString(c.Fleet) {
		return errors.New("fleet: give a short name in lowercase letters, numbers and dashes")
	}
	if c.Backend != "" {
		u, err := url.Parse(c.Backend)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("backend: must be a full address such as https://staging.example.com")
		}
		c.backend = u
	}
	if !androidEngine(c.Android.Engine) {
		return fmt.Errorf("android.engine: %q is not known, use emulator or redroid", c.Android.Engine)
	}
	if l := c.Limits; l.BootTogether < 1 || l.RunTogether < 0 || l.ScriptMinutes < 1 || *l.MinFreePercent < 0 || *l.MinFreePercent > 90 {
		return errors.New("limits: boot_together and script_minutes must be 1 or more, run_together 0 or more, min_free_percent 0 to 90")
	}
	if *c.Android.SleepAfterMinutes < 0 {
		return errors.New("android.sleep_after_minutes: give a number of minutes, or 0 for never")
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
		ip := groupIP(gi + 1)
		if g.FirstIP != "" {
			if ip, err = netip.ParseAddr(g.FirstIP); err != nil {
				return fmt.Errorf("group %s: first_ip %q is not an IP address", g.Name, g.FirstIP)
			}
		}
		app, engine := c.Apps[g.App].build(g.Platform), "ios"
		switch g.Platform {
		case "android":
			engine = g.Engine
			setDefault(&engine, c.Android.Engine)
		case "web":
			engine = "web"
			setDefault(&app.ID, c.Backend) // a website without an address of its own is the backend's
		}
		for i := 1; i <= g.Count; i++ {
			p := &Phone{
				Name: phoneName(g.Name, i), Group: g.Name, Role: g.Role, Platform: g.Platform, Engine: engine, Push: g.Push, Complete: g.Complete,
				Index: i, Slot: slots[engine], App: Build{ID: app.ID, Path: c.path(app.Path), Web: app.Web},
				Flow: c.path(g.Flow), IP: ip, Env: g.Env, Computer: g.Computer,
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
			slots[engine]++
			ip = ip.Next()
			c.phones = append(c.phones, p)
		}
	}
	if c.Relay.FirstPort < 1024 || c.Relay.FirstPort > 65000 {
		return errors.New("relay.first_port: choose a port from 1024 to 65000")
	}
	if c.backend != nil {
		c.givePorts()
	}
	if err := c.checkAndroidPorts(slots["emulator"], slots["redroid"]); err != nil {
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
	case g.Platform != "ios" && g.Platform != "android" && g.Platform != "web":
		return fmt.Errorf("group %s: platform must be ios, android or web", g.Name)
	case g.Engine != "" && (g.Platform != "android" || !androidEngine(g.Engine)):
		return fmt.Errorf("group %s: engine is for Android groups and must be emulator or redroid", g.Name)
	case g.Push && g.Platform != "ios":
		return fmt.Errorf("group %s: push is for iPhone groups, Android emulators with Google services always have it", g.Name)
	case g.Complete && g.Platform != "ios":
		return fmt.Errorf("group %s: complete is for iPhone groups", g.Name)
	case len(g.Proxies) > 0 && len(g.Proxies) < g.Count:
		return fmt.Errorf("group %s: %d proxies for %d phones, give one for each phone", g.Name, len(g.Proxies), g.Count)
	}
	if g.Computer != "" && g.Computer != thisComputer && g.Engine == "redroid" {
		return fmt.Errorf("group %s: Android containers run on this computer only", g.Name)
	}
	for k := range g.Env {
		if !envAllowed(k) {
			return fmt.Errorf("group %s: env name %q can't be used, choose another one in CAPITALS", g.Name, k)
		}
	}
	app, ok := c.Apps[g.App]
	if !ok && g.App != "" {
		return fmt.Errorf("group %s: app %q is not listed under apps", g.Name, g.App)
	}
	b := app.build(g.Platform)
	if b == (Build{}) {
		return nil // phones work without an app too
	}
	if address := b.ID + b.Web; g.Platform == "web" || b.website() {
		if u, err := url.Parse(address); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("app %s: the web address must be a full one, such as https://staging.example.com", g.App)
		}
		return nil
	}
	if !appRE.MatchString(b.ID) {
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

func androidEngine(e string) bool { return e == "emulator" || e == "redroid" }

func (c *Config) checkAndroidPorts(emulators, containers int) error {
	if containers > 0 {
		first, relay := c.Android.ContainerPort, c.Relay.FirstPort
		if first < 1024 || first > 65000 {
			return errors.New("android.container_port: choose a port from 1024 to 65000")
		}
		if first <= c.highestPort() && relay < first+containers {
			return errors.New("android.container_port and relay.first_port overlap, move them further apart")
		}
	}
	if emulators == 0 {
		return nil
	}
	// adb only notices emulators on even ports from 5554 to 5584.
	first := c.Android.FirstPort
	if first < 5554 || first%2 != 0 || first+2*(emulators-1) > lastPort {
		return fmt.Errorf("android: %d emulators starting at port %d don't fit, Android's tools allow 16 (even ports 5554 to 5584)", emulators, first)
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
		return nil, fmt.Errorf("there are logins for %d of its %d phones. Add more on the Team page, or let phones share a login", n, g.Count)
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

func (c *Config) phone(name string) *Phone {
	for _, p := range c.phones {
		if p.Name == name {
			return p
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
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
