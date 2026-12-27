package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// App files can come from the page: dropped on it, or chosen on a laptop that
// controls this computer. Each is kept in a folder named after its content, so
// the same file is there only once, and a file in use never changes.

const (
	appLimit    = 4 << 30 // of one file
	unpackLimit = 12 << 30
	sentKept    = 5 // files that no app uses any more, for going back to an earlier setup
)

func (s *Server) sentApps() string { return filepath.Join(filepath.Dir(s.file), ".phonecrew", "apps") }

func (s *Server) serveSentApp(w http.ResponseWriter, r *http.Request) {
	app, err := s.takeApp(r.Context(), r.URL.Query().Get("platform"), r.URL.Query().Get("name"), http.MaxBytesReader(w, r.Body, appLimit))
	reply(w, app, err)
}

// takeApp keeps an app file that somebody sent, and tells which app it is.
func (s *Server) takeApp(ctx context.Context, platform, name string, body io.Reader) (*AppFile, error) {
	file, err := keepApp(s.sentApps(), platform, name, body, func(file string) error {
		_, err := inspectApp(ctx, platform, file)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.tidyApps()
	return inspectApp(ctx, platform, file)
}

// keepApp puts an app file into a folder for them, and returns where it is.
func keepApp(dir, platform, name string, body io.Reader, check func(file string) error) (string, error) {
	name = safeName(name)
	if err := sendable(platform, name); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	part, err := os.CreateTemp(dir, "sending-*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(part.Name())
	defer part.Close()
	hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(part, hash), body); err != nil {
		if tooBig := (*http.MaxBytesError)(nil); errors.As(err, &tooBig) {
			return "", fmt.Errorf("the file is larger than %d GB", tooBig.Limit>>30)
		}
		return "", fmt.Errorf("the file did not arrive whole: %w", err)
	}
	folder := filepath.Join(dir, hex.EncodeToString(hash.Sum(nil)))
	if kept, err := sentFile(folder); err == nil { // the same file came before
		return kept, nil
	}
	// Under a name of its own until it is complete, so a crash leaves nothing that
	// looks like an app.
	fresh, err := os.MkdirTemp(dir, "unpacking-*.part")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(fresh)
	if platform == "ios" {
		if name, err = unpackApp(part, fresh); err != nil {
			return "", err
		}
	} else if err := errors.Join(part.Close(), os.Rename(part.Name(), filepath.Join(fresh, name))); err != nil {
		return "", err
	}
	if err := check(filepath.Join(fresh, name)); err != nil {
		return "", err
	}
	os.RemoveAll(folder)
	if err := os.Rename(fresh, folder); err != nil {
		return "", err
	}
	return filepath.Join(folder, name), nil
}

func safeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	return strings.TrimLeft(regexp.MustCompile(`[^\pL\pN ._()+-]+`).ReplaceAllString(name, "_"), ".")
}

// sendable says at once what can't work, before a large file is on its way.
func sendable(platform, name string) error {
	name = strings.ToLower(name)
	is := func(ends ...string) bool {
		return slices.ContainsFunc(ends, func(end string) bool { return strings.HasSuffix(name, end) })
	}
	switch {
	case platform == "android" && is(".aab"):
		return errors.New("an .aab is for the Play Store only. Phones install an .apk: in Android Studio, choose Build, then Build APK")
	case platform == "android" && !is(".apk"):
		return errors.New("Android phones install .apk files")
	case platform == "ios" && !is(".zip", ".tar.gz", ".tgz", ".tar", ".ipa"):
		return errors.New("send the .app folder for simulators, or a .zip or .tar.gz with it")
	case platform != "android" && platform != "ios":
		return fmt.Errorf("there are no apps for %q", platform)
	}
	return nil
}

// unpackApp takes the .app folder out of an archive and returns its name.
func unpackApp(file *os.File, to string) (string, error) {
	var names []string
	each := func(do func(name string, info fs.FileInfo, link string, open func() (io.ReadCloser, error)) error) error {
		return eachIn(file, do)
	}
	if err := each(func(name string, _ fs.FileInfo, _ string, _ func() (io.ReadCloser, error)) error {
		names = append(names, name)
		return nil
	}); err != nil {
		return "", err
	}
	root := ""
	for _, name := range names { // the one that lies highest, because an app can hold others
		if at := path.Dir(name); path.Base(name) == "Info.plist" && strings.HasSuffix(at, ".app") && !strings.HasPrefix(name, "__MACOSX/") &&
			(root == "" || strings.Count(at, "/") < strings.Count(root, "/")) {
			root = at
		}
	}
	if root == "" {
		return "", errors.New("there is no .app folder in this file. Send the build for simulators that Xcode or your build service makes")
	}
	app := safeName(path.Base(root))
	// Whatever the archive says, nothing gets out of this folder.
	box, err := os.OpenRoot(to)
	if err != nil {
		return "", err
	}
	defer box.Close()
	left := int64(unpackLimit)
	return app, each(func(name string, info fs.FileInfo, link string, open func() (io.ReadCloser, error)) error {
		rest, inside := strings.CutPrefix(name, root+"/")
		if !inside || rest == "" {
			return nil
		}
		at := filepath.FromSlash(path.Join(app, rest))
		if info.IsDir() {
			return box.MkdirAll(at, 0o755)
		}
		if err := box.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			if path.IsAbs(link) || !fs.ValidPath(path.Join(app, path.Dir(rest), link)) {
				return fmt.Errorf("%s points out of the app", rest)
			}
			return box.Symlink(filepath.FromSlash(link), at)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		from, err := open()
		if err != nil {
			return err
		}
		defer from.Close()
		data := bufio.NewReader(from)
		mode := fs.FileMode(0o644)
		if start, _ := data.Peek(4); info.Mode()&0o111 != 0 || isMachO(start) { // a browser doesn't tell which files are programs
			mode = 0o755
		}
		f, err := box.OpenFile(at, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		n, err := io.Copy(f, io.LimitReader(data, left+1))
		if left -= n; err == nil && left < 0 {
			err = fmt.Errorf("the app is larger than %d GB", int64(unpackLimit)>>30)
		}
		return errors.Join(err, f.Close())
	})
}

// isMachO knows Apple's programs by how they begin.
func isMachO(start []byte) bool {
	return slices.ContainsFunc([]string{"\xcf\xfa\xed\xfe", "\xce\xfa\xed\xfe", "\xca\xfe\xba\xbe", "\xca\xfe\xba\xbf"}, func(m string) bool { return string(start) == m })
}

// eachIn goes through a zip or a tar, also a packed one.
func eachIn(file *os.File, do func(name string, info fs.FileInfo, link string, open func() (io.ReadCloser, error)) error) error {
	size, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	start := make([]byte, 4)
	file.ReadAt(start, 0)
	if bytes.HasPrefix(start, []byte("PK")) {
		pack, err := zip.NewReader(file, size)
		if err != nil {
			return fmt.Errorf("the file can't be unpacked: %w", err)
		}
		for _, f := range pack.File {
			link := ""
			if f.Mode()&fs.ModeSymlink != 0 {
				r, err := f.Open()
				if err != nil {
					return err
				}
				data, err := io.ReadAll(io.LimitReader(r, 4<<10))
				r.Close()
				if err != nil {
					return err
				}
				link = string(data)
			}
			if err := do(path.Clean(strings.ReplaceAll(f.Name, `\`, "/")), f.FileInfo(), link, f.Open); err != nil {
				return err
			}
		}
		return nil
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	var from io.Reader = bufio.NewReader(file)
	if bytes.HasPrefix(start, []byte{0x1f, 0x8b}) {
		if from, err = gzip.NewReader(from); err != nil {
			return fmt.Errorf("the file can't be unpacked: %w", err)
		}
	}
	pack := tar.NewReader(from)
	for {
		h, err := pack.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the file can't be unpacked: %w", err)
		}
		if err := do(path.Clean(h.Name), h.FileInfo(), h.Linkname, func() (io.ReadCloser, error) { return io.NopCloser(pack), nil }); err != nil {
			return err
		}
	}
}

// tidyApps deletes sent files that no app uses, except the last few.
func (s *Server) tidyApps() {
	used := map[string]bool{}
	if c := s.config(); c != nil {
		for _, a := range c.Apps {
			for _, b := range []*Build{a.IOS, a.Android} {
				if b != nil && b.Path != "" {
					used[filepath.Dir(c.path(b.Path))] = true
				}
			}
		}
	}
	tidySent(s.sentApps(), used)
}

func tidySent(dir string, used map[string]bool) {
	type sent struct {
		path string
		at   time.Time
	}
	var spare []sent
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		at := filepath.Join(dir, e.Name())
		info, err := e.Info()
		switch {
		case err != nil || used[at]:
		case strings.HasSuffix(e.Name(), ".part"): // of an upload that a crash cut off, unless it is still going on
			if time.Since(info.ModTime()) > 24*time.Hour {
				os.RemoveAll(at)
			}
		case e.IsDir():
			spare = append(spare, sent{at, info.ModTime()})
		}
	}
	slices.SortFunc(spare, func(a, b sent) int { return b.at.Compare(a.at) })
	for _, old := range spare[min(len(spare), sentKept):] {
		os.RemoveAll(old.path)
	}
}
