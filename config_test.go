package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const base = `
fleet: demo
backend: https://staging.example.com
apps:
  crew:
    ios: {id: com.example.crew, path: Crew.app}
    android: {id: com.example.crew, path: crew.apk}
android: {avd: lite}
`

func load(t *testing.T, text string) (*Config, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "fleet.yaml")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return LoadConfig(file)
}

func TestEveryPhoneIsDifferent(t *testing.T) {
	t.Setenv("GUARD_PASS", "12345: #x")
	c, err := load(t, base+`
groups:
  - {name: guards, platform: ios, count: 2, app: crew, accounts: [{username: g1, password: "${GUARD_PASS}"}, {username: g2, password: b}]}
  - {name: managers, role: boss, platform: android, count: 2, app: crew, first_ip: 192.168.5.255}
`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range c.phones {
		got = append(got, strings.Join([]string{p.Name, p.Role, p.IP.String(), p.BackendURL(), p.Account.Username, p.Account.Password}, " "))
	}
	want := []string{
		"guards-1 guards 10.77.1.1 http://localhost:8801 g1 12345: #x",
		"guards-2 guards 10.77.1.2 http://localhost:8802 g2 b",
		"managers-1 boss 192.168.5.255 http://localhost:8803  ",
		"managers-2 boss 192.168.6.0 http://localhost:8804  ",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestNumericPasswordFromEnvironment(t *testing.T) {
	t.Setenv("PIN", "0042")
	c, err := load(t, base+`
groups:
  - name: a
    platform: ios
    count: 1
    app: crew
    accounts:
      - username: u
        password: ${PIN}
`)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.phones[0].Account.Password; got != "0042" {
		t.Errorf("password = %q", got)
	}
}

func TestMistakesAreExplained(t *testing.T) {
	group := func(s string) string {
		return base + "\ngroups: [{name: a, platform: ios, count: 2, app: crew" + s + "}]"
	}
	for name, tc := range map[string]struct{ text, want string }{
		"typo":            {group(", acounts: []"), "acounts"},
		"unset variable":  {group(", accounts: [{username: u, password: \"${NOPE_X}\"}]"), "NOPE_X is not set"},
		"few accounts":    {group(", accounts: [{username: u, password: p}]"), "1 accounts for 2 phones"},
		"bad ip":          {group(", first_ip: 300.1.1.1"), "not an IP address"},
		"few proxies":     {group(", proxies: [\"http://p:1\"]"), "one per phone"},
		"unsafe env":      {group(", env: {PATH: /tmp}"), "can't be used"},
		"no groups":       {base, "0 phones in total"},
		"empty file":      {"", "fleet:"},
		"slip of a zero":  {group("") + "0", "yaml"},
		"built-in env":    {group(", env: {PASSWORD: x}"), "can't be used"},
		"bad app id":      {strings.Replace(group(""), "ios: {id: com.example.crew", "ios: {id: --help", 1), "needs an ios id"},
		"aab":             {base[:strings.Index(base, "android:")] + "android: {id: com.x.y, path: a.aab}\nandroid: {avd: l}\ngroups: [{name: a, platform: android, count: 1, app: crew}]", "install .apk"},
		"ports overlap":   {strings.Replace(base, "avd: lite", "engine: redroid, container_port: 8802", 1) + "\ngroups: [{name: a, platform: android, count: 3, app: crew}]", "overlap"},
		"ipa":             {strings.Replace(group(""), "Crew.app", "Crew.ipa", 1), "can't install .ipa"},
		"unknown group":   {group("") + "\nscenarios: {s: [{b: x.yaml}]}", "unknown group"},
		"too many":        {base + "\ngroups: [{name: a, platform: android, count: 17, app: crew}]", "allow 16"},
		"same ip":         {base + "\ngroups: [{name: a, platform: ios, count: 2, app: crew}, {name: b, platform: ios, count: 1, app: crew, first_ip: 10.77.1.2}]", "a-2 and b-1"},
		"unknown app":     {base + "\ngroups: [{name: a, platform: ios, count: 2, app: other}]", "not listed under apps"},
		"backend no http": {strings.Replace(group(""), "https://", "", 1), "full address"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load(t, tc.text); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestAppAndBackendCanComeLater(t *testing.T) {
	c, err := load(t, "fleet: main\ngroups: [{name: a, platform: ios, count: 2}]")
	if err != nil {
		t.Fatal(err)
	}
	if p := c.phones[0]; p.App != (Build{}) || p.BackendURL() != "" {
		t.Errorf("got app %+v, address %q", p.App, p.BackendURL())
	}
}

func TestSelect(t *testing.T) {
	c, err := load(t, base+"\ngroups: [{name: a, platform: ios, count: 2, app: crew}, {name: b, platform: ios, count: 2, app: crew}]")
	if err != nil {
		t.Fatal(err)
	}
	phones, err := c.Select("b, a-2")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range phones {
		names = append(names, p.Name)
	}
	if got := strings.Join(names, " "); got != "a-2 b-1 b-2" {
		t.Errorf("selected %s", got)
	}
	if _, err := c.Select("a,zzz"); err == nil {
		t.Error("an unknown name was accepted")
	}
}

func TestAccountsFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a.csv")
	os.WriteFile(file, []byte("username,password\nann,\"p,1\"\n"), 0o600)
	got, err := readAccounts(file)
	if err != nil || len(got) != 1 || got[0] != (Account{"ann", "p,1"}) {
		t.Errorf("got %v, %v", got, err)
	}
	os.WriteFile(file, []byte("ann,secret\n"), 0o600)
	if _, err := readAccounts(file); err == nil {
		t.Error("a file without a first line of names was accepted")
	}
}

func TestMemoryReadings(t *testing.T) {
	pressure := "The system has 34359738368 (2097152 pages with a page size of 16384).\nSystem-wide memory free percentage: 63%\n"
	swap := "vm.swapusage: total = 2048.00M  used = 1037.25M  free = 1010.75M  (encrypted)\nkern.memorystatus_vm_pressure_level: 1\n"
	if got, err := parseMacMemory(pressure, swap); got != (Memory{63, 1037, false}) || err != nil {
		t.Errorf("mac: %v, %v", got, err)
	}
	if got, err := parseLinuxMemory("MemTotal:       1000 kB\nMemFree: 1 kB\nMemAvailable:    250 kB\nSwapTotal: 4096 kB\nSwapFree: 2048 kB\n"); got != (Memory{25, 2, false}) || err != nil {
		t.Errorf("linux: %v, %v", got, err)
	}
	if _, err := parseMacMemory("nothing", swap); err == nil {
		t.Error("unreadable text was accepted")
	}
	if got, _ := parseMacMemory(pressure, strings.Replace(swap, "level: 1", "level: 2", 1)); !got.Tight {
		t.Error("the Mac's own warning was missed")
	}
	top := "CPU usage: 90.0% user, 5.0% sys, 5.0% idle\nCPU usage: 7.31% user, 12.19% sys, 80.48% idle\n"
	if got, err := parseMacCPU(top); got != 20 || err != nil {
		t.Errorf("processor: %d, %v", got, err)
	}
}
