package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const twoGroups = `fleet: demo
backend: https://staging.example.com
groups:
  - {name: guards, platform: ios, count: 2}
  - {name: bosses, platform: ios, count: 1}
`

func setupFile(t *testing.T, text string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "fleet.yaml")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func addresses(c *Config) string {
	var out []string
	for _, p := range c.phones {
		out = append(out, fmt.Sprintf("%s %s %d", p.Name, p.IP, p.Port))
	}
	return strings.Join(out, ", ")
}

func TestPhonesKeepTheirAddresses(t *testing.T) {
	file := setupFile(t, twoGroups)
	edit := func(change func(*Settings)) *Config {
		t.Helper()
		data, _ := os.ReadFile(file)
		raw, err := parseRaw(data)
		if err != nil {
			t.Fatal(err)
		}
		s := settingsOf(raw)
		change(&s)
		c, err := saveSettings(file, s)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.keepPorts(); err != nil {
			t.Fatal(err)
		}
		return c
	}
	want := func(c *Config, want string) {
		t.Helper()
		if got := addresses(c); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
	want(edit(func(*Settings) {}), "guards-1 10.77.1.1 8801, guards-2 10.77.1.2 8802, bosses-1 10.77.2.1 8803")
	// A group in front, and one more phone before the last.
	want(edit(func(s *Settings) {
		s.Groups[0].Count = 3
		s.Groups = append([]GroupSetting{{Name: "clients", Platform: "ios", Count: 1}}, s.Groups...)
	}), "clients-1 10.77.3.1 8804, guards-1 10.77.1.1 8801, guards-2 10.77.1.2 8802, guards-3 10.77.1.3 8805, bosses-1 10.77.2.1 8803")
	// Another name, and the first group gone.
	want(edit(func(s *Settings) { s.Groups[2].Name = "leads"; s.Groups = s.Groups[1:] }),
		"guards-1 10.77.1.1 8801, guards-2 10.77.1.2 8802, guards-3 10.77.1.3 8805, leads-1 10.77.2.1 8803")
	// Back again: a new phone doesn't take over what another one had.
	want(edit(func(s *Settings) {
		s.Groups = append(s.Groups, GroupSetting{Name: "new", Platform: "ios", Count: 1}, GroupSetting{Name: "clients", Platform: "ios", Count: 1})
	}), "guards-1 10.77.1.1 8801, guards-2 10.77.1.2 8802, guards-3 10.77.1.3 8805, leads-1 10.77.2.1 8803, new-1 10.77.3.1 8806, clients-1 10.77.4.1 8804")
}

func TestEarlierSetupsComeBack(t *testing.T) {
	file := setupFile(t, twoGroups)
	save := func(count int) {
		t.Helper()
		data, _ := os.ReadFile(file)
		raw, _ := parseRaw(data)
		s := settingsOf(raw)
		s.Groups[0].Count = count
		if _, err := saveSettings(file, s); err != nil {
			t.Fatal(err)
		}
	}
	save(5)
	save(5) // no change, no version
	save(7)
	list, err := earlierSetups(file)
	if err != nil || len(list) != 2 || list[0].About != "5 guards, 1 bosses" || list[1].About != "2 guards, 1 bosses" {
		t.Fatalf("earlier setups = %+v, %v", list, err)
	}

	// Somebody breaks the file by hand, or a full disk leaves half of it.
	if err := os.WriteFile(file, []byte("groups: [{name: gua"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := restoreSetup(file, "../../secret"); err == nil {
		t.Error("restored something that is no earlier setup")
	}
	c, err := restoreSetup(file, list[1].ID)
	if err != nil || len(c.phones) != 3 {
		t.Fatalf("restored %v, %v", c, err)
	}
	if c, err := LoadConfig(file); err != nil || len(c.phones) != 3 {
		t.Errorf("the file has %v, %v", c, err)
	}
	if who := readers(t, filepath.Join(historyDir(filepath.Dir(file)), list[0].ID)); who != "" {
		t.Errorf("others can read the logins in the history: %s", who)
	}

	for i := range 40 {
		save(i%20 + 1)
	}
	if all, _ := versions(filepath.Dir(file), "fleet.yaml"); len(all) != keptVersions {
		t.Errorf("%d versions are kept, want %d", len(all), keptVersions)
	}
}

func TestDeletedScriptsStayInTheHistory(t *testing.T) {
	dir := t.TempDir()
	s := Scripts{filepath.Join(dir, scriptsDir)}
	const text = "appId: x\n---\n- back\n"
	if err := s.Save("a", text); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("a"); err != nil {
		t.Fatal(err)
	}
	old, _ := versions(dir, "a.yaml")
	if len(old) != 1 {
		t.Fatalf("versions = %v", old)
	}
	if data, _ := os.ReadFile(filepath.Join(historyDir(dir), old[0])); string(data) != text {
		t.Errorf("kept %q", data)
	}
}

// People type addresses without https://, so the page's settings accept them.
func TestAddressesAreCompleted(t *testing.T) {
	for typed, want := range map[string]string{
		"staging.example.com":           "https://staging.example.com",
		" localhost:3000 ":              "http://localhost:3000",
		"192.168.1.20:8080/login":       "http://192.168.1.20:8080/login",
		"https://staging.example.com/a": "https://staging.example.com/a",
		"":                              "",
	} {
		var raw Config
		s := Settings{Backend: typed, Apps: []AppSetting{{Name: "app", Web: typed}}}
		if err := s.apply(&raw); err != nil {
			t.Fatal(err)
		}
		if raw.Backend != want || raw.Apps["app"].Web != want {
			t.Errorf("%q became the backend %q and the website %q, want %q", typed, raw.Backend, raw.Apps["app"].Web, want)
		}
	}
	path := filepath.Join(t.TempDir(), "fleet.yaml")
	for _, bad := range []string{"my website", "myapp://home"} {
		if _, err := saveSettings(path, Settings{Backend: bad}); err == nil || !strings.Contains(err.Error(), "full address") {
			t.Errorf("the backend %q gave %v, want the advice to write a full address", bad, err)
		}
	}
}
