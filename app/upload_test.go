package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type entry struct{ name, text, link string }

func zipOf(t *testing.T, files ...entry) []byte {
	t.Helper()
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, f := range files {
		w, err := z.Create(f.name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(f.text))
	}
	z.Close()
	return out.Bytes()
}

func tarOf(t *testing.T, files ...entry) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	w := tar.NewWriter(gz)
	for _, f := range files {
		h := &tar.Header{Name: f.name, Mode: 0o644, Size: int64(len(f.text)), Linkname: f.link}
		if f.link != "" {
			h.Typeflag = tar.TypeSymlink
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(f.text))
	}
	w.Close()
	gz.Close()
	return out.Bytes()
}

func TestUnpackApp(t *testing.T) {
	program := "\xcf\xfa\xed\xfe rest"
	for name, tc := range map[string]struct {
		data []byte
		app  string // or the words of the error
	}{
		"a zip from a Mac": {zipOf(t, entry{name: "__MACOSX/build/Crew.app/Info.plist"}, entry{name: "build/Crew.app/Watch/W.app/Info.plist"},
			entry{name: "build/Crew.app/Info.plist", text: "plist"}, entry{name: "build/Crew.app/Crew", text: program}, entry{name: "build/notes.txt"}), "Crew.app"},
		"a tar from a build service": {tarOf(t, entry{name: "./Crew.app/Info.plist", text: "plist"}, entry{name: "./Crew.app/Crew", text: program},
			entry{name: "./Crew.app/Current", link: "Crew"}), "Crew.app"},
		"without an app":        {zipOf(t, entry{name: "readme.txt"}), "no .app folder"},
		"a link that leads out": {tarOf(t, entry{name: "Crew.app/Info.plist"}, entry{name: "Crew.app/up", link: "../../../etc"}), "points out of the app"},
		"through a link":        {tarOf(t, entry{name: "Crew.app/Info.plist"}, entry{name: "Crew.app/a", link: "."}, entry{name: "Crew.app/a/../../../../evil", text: "x"}), "Crew.app"},
		"no archive at all":     {[]byte("hello, this is just a text"), "can't be unpacked"},
	} {
		dir := t.TempDir()
		at := filepath.Join(dir, "sent")
		os.WriteFile(at, tc.data, 0o600)
		file, err := os.Open(at)
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(dir, "in", "box")
		os.MkdirAll(to, 0o700)
		app, err := unpackApp(file, to)
		file.Close()
		if err != nil {
			app = err.Error()
		}
		if err == nil && app != tc.app || err != nil && !strings.Contains(app, tc.app) {
			t.Errorf("%s: %q", name, app)
		}
		if strings.HasPrefix(name, "a zip") || strings.HasPrefix(name, "a tar") {
			info, err := os.Stat(filepath.Join(to, "Crew.app", "Crew"))
			if err != nil || info.Mode()&0o100 == 0 && runtime.GOOS != "windows" {
				t.Errorf("%s: the program can't run: %v %v", name, info, err)
			}
			if _, err := os.Stat(filepath.Join(to, "Crew.app", "notes.txt")); err == nil {
				t.Errorf("%s: took what is not the app", name)
			}
		}
		if found, _ := filepath.Glob(filepath.Join(dir, "*vil")); len(found) > 0 {
			t.Errorf("%s: wrote %v", name, found)
		}
	}
}

func TestSentApps(t *testing.T) {
	d := newDesk(t, crewOfThree)
	send := func(platform, name string, data []byte) (*AppFile, error) {
		return d.s.takeApp(context.Background(), platform, name, bytes.NewReader(data))
	}
	for name, want := range map[string]string{"crew.aab": "Play Store", "crew.zip": "install .apk", "": "install .apk"} {
		if _, err := send("android", name, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := send("ios", "../../Crew.zip", zipOf(t, entry{name: "x.txt"})); err == nil || !strings.Contains(err.Error(), "no .app") {
		t.Errorf("got %v", err)
	}
	if left, _ := os.ReadDir(d.s.sentApps()); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if got := safeName(`C:\my apps\Crew v1.2 (test).apk`); got != "Crew v1.2 (test).apk" {
		t.Errorf("name %q", got)
	}
}
