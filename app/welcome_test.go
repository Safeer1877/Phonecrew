package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBestIPhone(t *testing.T) {
	const list = `{"runtimes":[
	{"platform":"iOS","version":"18.5","supportedDeviceTypes":[{"name":"iPhone 16"},{"name":"iPhone 12"}]},
	{"platform":"iOS","version":"26.0.1","supportedDeviceTypes":[{"name":"iPhone 17 Pro"},{"name":"iPhone 17"},{"name":"iPhone 16"},{"name":"iPad Air"}]},
	{"platform":"watchOS","version":"26.0","supportedDeviceTypes":[{"name":"Apple Watch"}]}]}`
	if got, models, do := bestIPhone(list); got != "iPhone 17" || do != "" || strings.Join(models, ",") != "iPhone 17 Pro,iPhone 17,iPhone 16" {
		t.Errorf("got %q, %q, %q", got, models, do)
	}
	for _, none := range []string{`{"runtimes":[]}`, `{"runtimes":[{"platform":"tvOS","version":"26.0"}]}`, "oops"} {
		if got, _, do := bestIPhone(none); do == "" {
			t.Errorf("found %q in %s", got, none)
		}
	}
}

// A new user chooses only how many phones. No app, backend or login yet.
func TestFirstStart(t *testing.T) {
	t.Setenv("ANDROID_HOME", t.TempDir())
	d := newDesk(t, crewOfThree)
	os.Remove(d.s.file)
	d.s.reload()
	var hello Welcome
	_, out := d.call("GET", "/api/welcome", nil, nil)
	d.must(json.Unmarshal([]byte(out), &hello))
	if ios, android := hello.IPhone, hello.Android; !ios.OK || ios.Device != "iPhone 17" || !android.OK || android.Device != "lite" {
		t.Errorf("this Mac has everything, but: %+v", hello)
	}

	in := Settings{Device: "iPhone 17", Apps: []AppSetting{{}}, Groups: []GroupSetting{
		{Name: "iphones", Platform: "ios", Count: 2}, {Name: "androids", Platform: "android", Google: true, Count: 1}}}
	d.ask("/api/settings", in)
	d.s.fleet.memory = d.memory
	d.must(d.finish(request{Action: "start"}))
	st := d.s.state()
	if st.App || len(st.Phones) != 3 {
		t.Errorf("phones: %+v", st)
	}
	for _, p := range st.Phones {
		if p.State != "on" || !strings.HasPrefix(p.Note, "ready in ") || p.Address != "" {
			t.Errorf("not simply on: %+v", p)
		}
	}
	if strings.Contains(d.calls(), " launch ") || strings.Contains(d.calls(), "am start") {
		t.Error("opened an app that nobody chose")
	}

	d.must(d.s.scripts.Save("hello.yaml", "appId: ${APP_ID}\n---\n- launchApp\n"))
	for _, in := range []request{{Action: "launch"}, {Action: "run", Script: "hello.yaml"}} {
		if err := d.finish(in); err == nil {
			t.Errorf("%s worked without an app", in.Action)
		}
	}
	if !strings.Contains(strings.Join(d.s.log.list(0), "\n"), "choose one on the App page") {
		t.Error("nobody said how to add an app")
	}

	// The app comes later, for iPhones only.
	in.Apps = []AppSetting{{Name: "crew", IOSID: "com.example.crew", IOSPath: filepath.Join(d.c.dir, "Crew.app")}}
	in.Groups[0].App, in.Groups[1].App = "crew", "crew"
	d.ask("/api/settings", in)
	d.s.fleet.memory = d.memory
	d.must(d.finish(request{Action: "start"}))
	if !strings.Contains(d.calls(), "--terminate-running-process UDID-phonecrew.main.iphones-1 com.example.crew\n") {
		t.Errorf("the new app was not opened, without a backend address:\n%s", d.calls())
	}
}

func TestBuiltApps(t *testing.T) {
	notOnWindows(t, "this is about programs for a Mac")
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got := builtApps(); got == nil || len(got) != 0 {
		t.Errorf("found %v on an empty Mac", got)
	}
	for i, name := range []string{"Old", "New", "New-Runner"} {
		dir := filepath.Join(home, "Library/Developer/Xcode/DerivedData/x/Build/Products/Debug-iphonesimulator", name+".app")
		os.MkdirAll(dir, 0o755)
		at := time.Now().Add(time.Duration(i-5) * time.Hour)
		os.Chtimes(dir, at, at)
	}
	if got := builtApps(); len(got) != 2 || got[0].Name != "New" || got[1].Name != "Old" {
		t.Errorf("got %v", got)
	}
}
