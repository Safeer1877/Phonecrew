package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Settings is the part of the fleet file that the page can edit. Everything
// else in the file is kept as it is.
type Settings struct {
	Backend  string           `json:"backend"`
	Device   string           `json:"device"`
	AVD      string           `json:"avd"`
	OwnIDs   bool             `json:"ownIds"`            // Android: each phone gets its own ANDROID_ID
	Sleep    int              `json:"sleepAfterMinutes"` // Android: 0 for never
	Fresh    bool             `json:"fresh"`             // Android: start clean every time
	Apps     []AppSetting     `json:"apps"`
	Groups   []GroupSetting   `json:"groups"`
	Routines []RoutineSetting `json:"routines"`
}

type AppSetting struct {
	Name        string `json:"name"`
	IOSID       string `json:"iosId"`
	IOSPath     string `json:"iosPath"`
	AndroidID   string `json:"androidId"`
	AndroidPath string `json:"androidPath"`
	Web         string `json:"web"` // the address for browser phones
}

type GroupSetting struct {
	Name         string         `json:"name"`
	Was          string         `json:"was"` // the name before this edit
	Platform     string         `json:"platform"`
	Google       bool           `json:"google"`   // Android: Google services needed
	Push         bool           `json:"push"`     // iPhone: keep push on
	Complete     bool           `json:"complete"` // iPhone: with all of Apple's services
	Count        int            `json:"count"`
	App          string         `json:"app"`
	Script       string         `json:"script"`
	Accounts     []LoginSetting `json:"accounts"`
	ShareAccount bool           `json:"shareAccount"`
	AccountsFile string         `json:"accountsFile"` // set in the file by hand, shown only
	Proxies      []string       `json:"proxies"`      // one for each phone, or none
	Computer     string         `json:"computer"`     // that runs the phones: a name, "this", or "" for whichever has room
}

type LoginSetting struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// RoutineSetting is a scenario: steps in order, each a script per group.
type RoutineSetting struct {
	Name  string              `json:"name"`
	Steps []map[string]string `json:"steps"`
}

const (
	defaultFleet = "main"
	scriptsDir   = "flows"
	fileNote     = "# Written by the phonecrew page. Notes you add here are lost when you save there.\n"
)

// settingsOf shows a fleet file to the page.
func settingsOf(raw *Config) Settings {
	s := Settings{Backend: raw.Backend, Device: raw.IOS.Device, AVD: raw.Android.AVD, OwnIDs: raw.Android.OwnIDs, Fresh: raw.Android.Fresh,
		Apps: []AppSetting{}, Groups: []GroupSetting{}, Routines: []RoutineSetting{}}
	s.Sleep = defaultSleep
	if m := raw.Android.SleepAfterMinutes; m != nil {
		s.Sleep = *m
	}
	for _, name := range sortedKeys(raw.Apps) {
		a, app := raw.Apps[name], AppSetting{Name: name, Web: raw.Apps[name].Web}
		if a.IOS != nil {
			app.IOSID, app.IOSPath = a.IOS.ID, a.IOS.Path
		}
		if a.Android != nil {
			app.AndroidID, app.AndroidPath = a.Android.ID, a.Android.Path
		}
		s.Apps = append(s.Apps, app)
	}
	for _, g := range raw.Groups {
		engine := g.Engine
		setDefault(&engine, raw.Android.Engine)
		out := GroupSetting{Name: g.Name, Was: g.Name, Platform: g.Platform, Push: g.Push, Complete: g.Complete,
			Google: g.Platform == "android" && engine != "redroid", Count: g.Count, App: g.App,
			Computer: g.Computer, Script: scriptName(g.Flow), ShareAccount: g.ShareAccount, AccountsFile: g.AccountsFile, Accounts: []LoginSetting{}, Proxies: append([]string{}, g.Proxies...)}
		for _, a := range g.Accounts {
			out.Accounts = append(out.Accounts, LoginSetting(a))
		}
		s.Groups = append(s.Groups, out)
	}
	for _, name := range sortedKeys(raw.Scenarios) {
		r := RoutineSetting{Name: name}
		for _, step := range raw.Scenarios[name] {
			shown := map[string]string{}
			for g, flow := range step {
				shown[g] = scriptName(flow)
			}
			r.Steps = append(r.Steps, shown)
		}
		s.Routines = append(s.Routines, r)
	}
	return s
}

// scriptName shortens flows/x.yaml to x.yaml. Scripts kept elsewhere keep their path.
func scriptName(flow string) string { return strings.TrimPrefix(flow, scriptsDir+"/") }

func scriptPath(name string) string {
	if name == "" || strings.Contains(name, "/") || strings.HasPrefix(name, checkPrefix) {
		return name
	}
	return scriptsDir + "/" + name
}

// apply puts the page's settings into a fleet file.
func (s Settings) apply(raw *Config) error {
	setDefault(&raw.Fleet, defaultFleet)
	raw.Backend = strings.TrimSpace(s.Backend)
	raw.IOS.Device = strings.TrimSpace(s.Device)
	raw.Android.AVD, raw.Android.OwnIDs = strings.TrimSpace(s.AVD), s.OwnIDs
	raw.Android.SleepAfterMinutes, raw.Android.Fresh = &s.Sleep, s.Fresh

	raw.Apps = map[string]App{}
	for _, a := range s.Apps {
		if a == (AppSetting{}) { // a row that was left empty
			continue
		}
		if a.Name == "" {
			return errors.New("give every app a name")
		}
		if _, twice := raw.Apps[a.Name]; twice {
			return fmt.Errorf("two apps are called %s", a.Name)
		}
		app := App{Web: strings.TrimSpace(a.Web)}
		if a.IOSID != "" || a.IOSPath != "" {
			app.IOS = &Build{ID: a.IOSID, Path: a.IOSPath}
		}
		if a.AndroidID != "" || a.AndroidPath != "" {
			app.Android = &Build{ID: a.AndroidID, Path: a.AndroidPath}
		}
		raw.Apps[a.Name] = app
	}

	old := map[string]Group{}
	for _, g := range raw.Groups {
		old[g.Name] = g
	}
	raw.Groups = nil
	for _, in := range s.Groups {
		g := old[in.Was] // keeps settings the page doesn't show
		g.Name, g.Platform, g.Count, g.App = in.Name, in.Platform, in.Count, in.App
		g.Flow, g.ShareAccount, g.Computer = scriptPath(in.Script), in.ShareAccount, in.Computer
		g.Engine, g.Push, g.Complete = "", in.Platform == "ios" && in.Push, in.Platform == "ios" && in.Complete
		if in.Platform == "android" {
			g.Engine = "redroid"
			if in.Google {
				g.Engine = "emulator"
			}
		}
		g.Proxies = nil
		for _, p := range in.Proxies {
			if p = strings.TrimSpace(p); p != "" {
				g.Proxies = append(g.Proxies, p)
			}
		}
		g.Accounts = nil
		if g.AccountsFile == "" {
			for _, a := range in.Accounts {
				g.Accounts = append(g.Accounts, Account(a))
			}
		}
		raw.Groups = append(raw.Groups, g)
	}

	raw.Scenarios = nil
	for _, r := range s.Routines {
		if r.Name == "" {
			return errors.New("give every routine a name")
		}
		if _, twice := raw.Scenarios[r.Name]; twice {
			return fmt.Errorf("two routines are called %s", r.Name)
		}
		steps := []map[string]string{}
		for _, step := range r.Steps {
			out := map[string]string{}
			for g, script := range step {
				if script != "" {
					out[g] = scriptPath(script)
				}
			}
			steps = append(steps, out)
		}
		if raw.Scenarios == nil {
			raw.Scenarios = map[string][]map[string]string{}
		}
		raw.Scenarios[r.Name] = steps
	}
	return nil
}

// writeAddresses writes down the first IP of every group that has none. Without
// that it comes from the group's place in the list, so a group more or less
// would give phones that are signed in the addresses of others.
func writeAddresses(groups []Group) {
	taken := map[string]bool{}
	for _, g := range groups {
		taken[g.FirstIP] = true
	}
	for i := range groups {
		for place := i + 1; groups[i].FirstIP == "" && place < 255; place++ {
			if ip := groupIP(place).String(); !taken[ip] {
				groups[i].FirstIP, taken[ip] = ip, true
			}
		}
	}
}

// saveSettings checks the new settings and writes them to the fleet file. The
// file stays as it was when anything is wrong.
func saveSettings(path string, s Settings) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	raw, err := parseRaw(data)
	if err != nil {
		return nil, fmt.Errorf("the fleet file has a mistake, fix or remove it first: %w", err)
	}
	writeAddresses(raw.Groups) // before groups change their places
	if err := s.apply(raw); err != nil {
		return nil, err
	}
	writeAddresses(raw.Groups)
	names := map[string]string{}
	for _, g := range s.Groups {
		names[g.Was] = g.Name
	}
	if old, err := ParseConfig(data, path); err == nil {
		if err := movePorts(old.dir, names, old.phones); err != nil {
			return nil, err
		}
	}
	out, err := yaml.Marshal(raw)
	if err != nil {
		return nil, err
	}
	c, err := ParseConfig(out, path)
	if err != nil {
		return nil, errors.New(strings.TrimPrefix(err.Error(), path+": "))
	}
	if err := keepVersion(filepath.Dir(path), path); err != nil {
		return nil, err
	}
	// Only the owner may read it: it holds the test logins.
	return c, writeFile(path, append([]byte(fileNote), out...), 0o600)
}
