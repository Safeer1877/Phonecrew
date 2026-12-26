package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Phonecrew.app is the same program in the shape Mac users expect. Opening it
// starts the page in the background and shows it in the browser; opening it
// again only shows the page. The helper tools travel inside the app. On Windows
// it opens in the same way, without helpers.

// appBundle is the Contents folder when the program runs from Phonecrew.app,
// or "".
func appBundle(exe string) string {
	dir, ok := strings.CutSuffix(filepath.Dir(exe), ".app/Contents/MacOS")
	if !ok {
		return ""
	}
	return dir + ".app/Contents"
}

// defaultFleetFile is where the setup lives when nobody says otherwise: in the
// person's own Phonecrew folder with an app, or in the current folder.
func defaultFleetFile() string {
	exe, err := program()
	home, homeErr := os.UserHomeDir()
	if err != nil || homeErr != nil || !isApp(exe) {
		return "fleet.yaml"
	}
	return filepath.Join(home, "Phonecrew", "fleet.yaml")
}

// isApp tells whether people open this program with a double-click.
func isApp(exe string) bool { return runtime.GOOS == "windows" || appBundle(exe) != "" }

// openApp is what a double-click does. Nobody sees a terminal, so problems are
// shown in a window.
func openApp(ctx context.Context, exe, file string, port int) error {
	err := showPage(ctx, exe, file, port)
	if err != nil {
		return errors.Join(err, showProblem(ctx, err))
	}
	return nil
}

func showPage(ctx context.Context, exe, file string, port int) error {
	// macOS runs an app that was not moved out of its download from a hidden,
	// temporary place.
	if strings.HasPrefix(exe, "/Volumes/") || strings.Contains(exe, "/AppTranslocation/") {
		return errors.New("Drag Phonecrew into the Applications folder first, then open it there.")
	}
	if err := findTools(); err != nil { // unpacks them the first time
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := closeOther(ctx, file, port); err != nil {
		return err
	}
	base, key, err := findPage(ctx, file, port)
	if err != nil {
		return err
	}
	return showLink(ctx, base+"/?key="+key)
}

// closeOther closes a page that an older version of the app left open. Phones
// that are on stay on.
func closeOther(ctx context.Context, file string, port int) error {
	key, err := loadKey(filepath.Join(filepath.Dir(file), ".phonecrew", "key"))
	if err != nil {
		return err
	}
	base := fmt.Sprintf("http://localhost:%d", port)
	if v := pageVersion(ctx, base, key); v == "" || v == version {
		return nil
	}
	r, err := http.NewRequestWithContext(ctx, "POST", base+"/api/quit", strings.NewReader("{}"))
	if err != nil {
		return err
	}
	resp, err := withKey(key).RoundTrip(r)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return waitFor(ctx, "closing the older Phonecrew", 30*time.Second, func() (bool, error) { return pageVersion(ctx, base, key) == "", nil })
}

// pageVersion asks the page for this fleet file which version it is. It is ""
// when no such page is open.
func pageVersion(ctx context.Context, base, key string) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", base+"/api/hello", nil)
	if err != nil {
		return ""
	}
	resp, err := withKey(key).RoundTrip(r)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	hello := struct{ Version string }{"unknown"}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&hello) != nil {
		return ""
	}
	return hello.Version
}

// unpackTools puts the app's helper tools in the person's Library, once for
// each version, and returns their folder. They can't run from inside the app:
// macOS would ask about each of them.
func unpackTools(bundle string) (string, error) {
	id, err := os.ReadFile(filepath.Join(bundle, "Resources", "tools.id"))
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	all := filepath.Join(home, "Library", "Application Support", "Phonecrew", "tools")
	dir := filepath.Join(all, strings.TrimSpace(string(id)))
	if _, err := os.Stat(dir); err == nil {
		return dir, nil
	}
	old, _ := filepath.Glob(filepath.Join(all, "*"))
	if err := os.MkdirAll(all, 0o700); err != nil {
		return "", err
	}
	fresh, err := os.MkdirTemp(all, "new-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(fresh)
	if err := unpack(filepath.Join(bundle, "Resources", "tools.tar.gz"), fresh); err != nil {
		return "", err
	}
	if err := os.Rename(fresh, dir); err != nil {
		if _, there := os.Stat(dir); there != nil { // else another start was faster
			return "", err
		}
	}
	for _, o := range old {
		if o != dir && !strings.HasPrefix(filepath.Base(o), "new-") {
			os.RemoveAll(o)
		}
	}
	return dir, nil
}

// unpack writes the files of a .tar.gz into a folder.
func unpack(file, dir string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir) // nothing can land outside it
	if err != nil {
		return err
	}
	defer root.Close()
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(h.Name, 0o755)
		case tar.TypeReg:
			var out *os.File
			if out, err = root.OpenFile(h.Name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, h.FileInfo().Mode().Perm()); err == nil {
				_, err = io.Copy(out, t)
				err = errors.Join(err, out.Close())
			}
		default:
			err = errors.New("unexpected kind of file")
		}
		if err != nil {
			return fmt.Errorf("%s: %w", h.Name, err)
		}
	}
}
