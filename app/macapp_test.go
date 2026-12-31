package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestAppBundle(t *testing.T) {
	notOnWindows(t, "Mac app bundles have slash paths; Windows has none")
	for exe, want := range map[string]string{
		"/Applications/Phonecrew.app/Contents/MacOS/phonecrew": "/Applications/Phonecrew.app/Contents",
		"/Users/a/phone-simulators/.phonecrew/tools/phonecrew": "",
	} {
		if got := appBundle(exe); got != want {
			t.Errorf("%s: got %q", exe, got)
		}
	}
}

func writeTools(t *testing.T, bundle, id string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(bundle, "Resources")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "tools.id"), []byte(id+"\n"), 0o644)
	f, err := os.Create(filepath.Join(dir, "tools.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(f)
	w := tar.NewWriter(z)
	for name, text := range files {
		if strings.HasSuffix(name, "/") {
			w.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o755})
			continue
		}
		w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(text))})
		w.Write([]byte(text))
	}
	w.Close()
	z.Close()
	f.Close()
}

func TestUnpackTools(t *testing.T) {
	notOnWindows(t, "this is about programs for a Mac")
	home, bundle := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	writeTools(t, bundle, "one", map[string]string{"simslim": "v1"})
	first, err := toolsInApp(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(first, "simslim")); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("the tool can't be started: %v %v", info, err)
	}
	os.WriteFile(filepath.Join(bundle, "Resources", "tools.tar.gz"), nil, 0o644) // must not be needed again
	if again, err := toolsInApp(bundle); again != first || err != nil {
		t.Errorf("second start: %s, %v", again, err)
	}

	// A damaged update leaves the working tools alone, a good one replaces them.
	os.WriteFile(filepath.Join(bundle, "Resources", "tools.id"), []byte("two"), 0o644)
	if _, err := toolsInApp(bundle); err == nil {
		t.Error("an empty archive was accepted")
	}
	writeTools(t, bundle, "bad", map[string]string{"../../escaped": "x"})
	if _, err := toolsInApp(bundle); err == nil {
		t.Error("a file was written outside the tools folder")
	}
	writeTools(t, bundle, "two", map[string]string{"simslim": "v2"})
	second, err := toolsInApp(bundle)
	if err != nil {
		t.Fatal(err)
	}
	left, _ := os.ReadDir(filepath.Dir(second))
	if len(left) != 1 || left[0].Name() != "two" {
		t.Errorf("left behind: %v", left)
	}
}

func TestAppNotYetInApplications(t *testing.T) {
	for _, exe := range []string{"/Volumes/Phonecrew/Phonecrew.app/Contents/MacOS/phonecrew",
		"/private/var/folders/x/AppTranslocation/1/d/Phonecrew.app/Contents/MacOS/phonecrew"} {
		if err := showPage(context.Background(), exe, "", 0); err == nil || !strings.Contains(err.Error(), "Applications folder") {
			t.Errorf("%s: %v", exe, err)
		}
	}
}

// After an update, the page of the older version makes room for the new one.
func TestCloseOther(t *testing.T) {
	r := newRig(t, crewOfThree) // for its fast polling
	file := filepath.Join(r.c.dir, "fleet.yaml")
	answer, quits := `{"app":"phonecrew","version":"`+version+`"}`, 0
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/quit" && req.Method == "POST" {
			quits++
			answer = ""
		}
		if answer == "" {
			w.WriteHeader(http.StatusNotFound)
		}
		w.Write([]byte(answer))
	}))
	defer web.Close()
	port, _ := strconv.Atoi(web.URL[strings.LastIndex(web.URL, ":")+1:])
	r.must(closeOther(context.Background(), file, port))
	if quits != 0 {
		t.Error("closed the page of this same version")
	}
	answer = `{"app":"phonecrew"}` // what version 0.2 said
	r.must(closeOther(context.Background(), file, port))
	if quits != 1 {
		t.Errorf("asked the older page to close %d times", quits)
	}
}

func TestDefaultFleetFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	homeFleet := filepath.Join(home, "Phonecrew", "fleet.yaml")

	t.Run("empty cwd falls back to home", func(t *testing.T) {
		t.Chdir(t.TempDir())
		if got := defaultFleetFile(false); got != homeFleet {
			t.Errorf("defaultFleetFile(false) = %q, want %q", got, homeFleet)
		}
	})

	t.Run("cwd with fleet.yaml uses local file for CLI", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "fleet.yaml"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		if got := defaultFleetFile(false); got != "fleet.yaml" {
			t.Errorf("defaultFleetFile(false) = %q, want %q", got, "fleet.yaml")
		}
		if got := defaultFleetFile(true); got != homeFleet {
			t.Errorf("defaultFleetFile(true) = %q, want %q", got, homeFleet)
		}
	})

	t.Run("cwd with .phonecrew uses local file for CLI", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, ".phonecrew"), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		if got := defaultFleetFile(false); got != "fleet.yaml" {
			t.Errorf("defaultFleetFile(false) = %q, want %q", got, "fleet.yaml")
		}
	})
}
