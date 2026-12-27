package main

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Files that go to a computer that runs phones for this one: apps, each only
// once, and scripts with what belongs to them. Results come back.

/* ---------- Folders in one stream ---------- */

// packFolder writes a folder as a tar, always the same bytes for the same
// content. top is the name of the folder inside.
func packFolder(w io.Writer, dir, top string) error {
	pack := tar.NewWriter(w)
	err := filepath.WalkDir(dir, func(file string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rest, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		return packFile(pack, file, path.Join(top, filepath.ToSlash(rest)))
	})
	return errors.Join(err, pack.Close())
}

func packFile(pack *tar.Writer, file, name string) error {
	info, err := os.Lstat(file)
	if err != nil {
		return err
	}
	h := &tar.Header{Name: name, Mode: 0o644, Format: tar.FormatPAX}
	switch {
	case info.IsDir():
		if name == "." || name == "" {
			return nil
		}
		h.Typeflag, h.Name, h.Mode = tar.TypeDir, name+"/", 0o755
	case info.Mode()&fs.ModeSymlink != 0:
		h.Typeflag = tar.TypeSymlink
		if h.Linkname, err = os.Readlink(file); err != nil {
			return err
		}
	case info.Mode().IsRegular():
		if h.Typeflag, h.Size = tar.TypeReg, info.Size(); info.Mode()&0o111 != 0 {
			h.Mode = 0o755
		}
	default:
		return nil // sockets and the like
	}
	if err := pack.WriteHeader(h); err != nil || h.Typeflag != tar.TypeReg {
		return err
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.CopyN(pack, f, h.Size) // a file that grows meanwhile would break the rest
	return err
}

// unpackFolder writes such a stream into a folder. Whatever it says, nothing
// gets out of there. Links are left out.
func unpackFolder(r io.Reader, dir string, limit int64) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	box, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer box.Close()
	pack := tar.NewReader(r)
	for {
		h, err := pack.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.FromSlash(path.Clean(h.Name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := box.MkdirAll(name, 0o700); err != nil {
				return err
			}
		case tar.TypeReg:
			if limit -= h.Size; limit < 0 {
				return errors.New("that is too much")
			}
			if err := box.MkdirAll(filepath.Dir(name), 0o700); err != nil {
				return err
			}
			f, err := box.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, pack)
			if err := errors.Join(err, f.Close()); err != nil {
				return err
			}
		}
	}
}

/* ---------- Apps ---------- */

var sumRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (w *workshop) apps() string { return filepath.Join(w.dir, ".phonecrew", "apps") }

// sentApp finds an app that the main computer sent.
func (w *workshop) sentApp(id string) (string, error) {
	if !sumRE.MatchString(id) {
		return "", errors.New("no app was sent for this phone")
	}
	return sentFile(filepath.Join(w.apps(), id))
}

// sentFile is what is in the folder of a sent app.
func sentFile(folder string) (string, error) {
	files, _ := filepath.Glob(filepath.Join(folder, "*"))
	if len(files) != 1 {
		return "", errors.New("the app has not arrived here")
	}
	now := time.Now()
	os.Chtimes(folder, now, now) // it is still in use, see tidySent
	return files[0], nil
}

func (w *workshop) hasApp(rw http.ResponseWriter, r *http.Request) {
	_, err := w.sentApp(r.PathValue("id"))
	reply(rw, map[string]bool{"has": err == nil}, nil)
}

func (w *workshop) keepApp(rw http.ResponseWriter, r *http.Request) {
	w.keeping.Lock()
	defer w.keeping.Unlock()
	id, q := r.PathValue("id"), r.URL.Query()
	err := func() error {
		file, err := keepApp(w.apps(), q.Get("platform"), q.Get("name"), http.MaxBytesReader(rw, r.Body, unpackLimit), func(string) error { return nil }) // the main computer looked at it
		if err != nil {
			return err
		}
		if filepath.Base(filepath.Dir(file)) != id {
			os.RemoveAll(filepath.Dir(file))
			return errors.New("the app changed on its way: was it being built? Try again")
		}
		tidySent(w.apps(), map[string]bool{filepath.Dir(file): true})
		return nil
	}()
	reply(rw, nil, err)
}

// appSum is what an app is called on other computers: the hash of what is sent.
func appSum(file string) (string, error) {
	h := sha256.New()
	err := streamApp(h, file)
	return hex.EncodeToString(h.Sum(nil)), err
}

func streamApp(w io.Writer, file string) error {
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return packFolder(w, file, filepath.Base(file))
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

// sendApp makes sure that the other computer has a phone's app, and returns
// what it is called there.
func (h *helper) sendApp(ctx context.Context, p *Phone, say func(string)) (string, error) {
	h.sending.Lock() // so ten phones send it once
	defer h.sending.Unlock()
	build, err := buildOf(p.App.Path)
	if err != nil {
		return "", err
	}
	id := h.sums[build]
	if id == "" {
		if id, err = appSum(p.App.Path); err != nil {
			return "", err
		}
		h.sums[build] = id
	}
	var there struct{ Has bool }
	if err := h.get(ctx, "/lend/app/"+id, &there); err != nil || there.Has {
		return id, err
	}
	name := filepath.Base(p.App.Path)
	if p.Platform == "ios" {
		name += ".tar"
	}
	say("sending the app to " + h.label)
	from, to := io.Pipe()
	defer from.Close()
	go func() { to.CloseWithError(streamApp(to, p.App.Path)) }()
	resp, err := h.ask(ctx, "PUT", "/lend/app/"+id+"?"+url.Values{"platform": {p.Platform}, "name": {name}}.Encode(), from)
	if err != nil {
		return "", err
	}
	return id, resp.Body.Close()
}

/* ---------- Scripts ---------- */

// scriptFiles finds the files that a script needs: itself, and whatever it names
// that is there, such as other scripts and pictures.
func scriptFiles(flow string) ([]string, error) {
	flow, err := filepath.Abs(flow)
	if err != nil {
		return nil, err
	}
	files := []string{flow}
	for i := 0; i < len(files); i++ {
		if ext := strings.ToLower(filepath.Ext(files[i])); i > 0 && ext != ".yaml" && ext != ".yml" {
			continue
		}
		data, err := os.ReadFile(files[i])
		if err != nil {
			return nil, err
		}
		for dec := yaml.NewDecoder(strings.NewReader(string(data))); ; {
			var doc yaml.Node
			if dec.Decode(&doc) != nil { // the player explains what is wrong with it
				break
			}
			for _, name := range fileNames(&doc) {
				file := filepath.Join(filepath.Dir(files[i]), filepath.FromSlash(name))
				if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() && !slices.Contains(files, file) && len(files) < 1000 {
					files = append(files, file)
				}
			}
		}
	}
	return files, nil
}

// fileNames are the texts in a script that could be the names of files.
func fileNames(n *yaml.Node) (out []string) {
	if n.Kind == yaml.ScalarNode && len(n.Value) < 300 && filepath.Ext(n.Value) != "" && !filepath.IsAbs(n.Value) && !strings.ContainsAny(n.Value, "\n$") {
		out = append(out, n.Value)
	}
	for _, c := range n.Content {
		out = append(out, fileNames(c)...)
	}
	return out
}

// folderOf is the lowest folder that all files are in.
func folderOf(files []string) string {
	dir := filepath.Dir(files[0])
	for _, f := range files {
		for {
			if rest, err := filepath.Rel(dir, f); err == nil && filepath.IsLocal(rest) {
				break
			}
			up := filepath.Dir(dir)
			if up == dir {
				return dir
			}
			dir = up
		}
	}
	return dir
}

// playAsk goes ahead of the script's files.
type playAsk struct {
	callAsk
	Flow     string            `json:"flow"` // its name in the files that follow
	Env      map[string]string `json:"env"`
	Pictures bool              `json:"pictures"`
	Seconds  int               `json:"seconds"` // it may take
}

const askFile, resultFile = "ask.json", "result.json"

// playFar plays a script on a phone of another computer, and brings back what
// the player wrote down.
func (h *helper) playFar(ctx context.Context, f *Fleet, p *Phone, flow, dir string, limit time.Duration) error {
	files, err := scriptFiles(flow)
	if err != nil {
		return err
	}
	top := folderOf(files)
	name := func(file string) string {
		rest, _ := filepath.Rel(top, file)
		return "files/" + filepath.ToSlash(rest)
	}
	setup := lendable(f.c)
	in := playAsk{callAsk: callAsk{Setup: &setup, Phone: onTheWire(p)}, Flow: name(files[0]), Env: flowEnv(p), Pictures: f.rec != nil && f.rec.pictures, Seconds: int(limit.Seconds())}
	head, err := json.Marshal(in)
	if err != nil {
		return err
	}
	from, to := io.Pipe()
	defer from.Close()
	go func() {
		pack := tar.NewWriter(to)
		err := pack.WriteHeader(&tar.Header{Name: askFile, Size: int64(len(head)), Mode: 0o600, Typeflag: tar.TypeReg})
		if err == nil {
			_, err = pack.Write(head)
		}
		for _, file := range files {
			if err == nil {
				err = packFile(pack, file, name(file))
			}
		}
		to.CloseWithError(errors.Join(err, pack.Close()))
	}()
	resp, err := h.ask(ctx, "POST", "/lend/play", from)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := unpackFolder(resp.Body, dir, 4<<30); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return h.away()
	}
	var out failure
	if err := readJSON(filepath.Join(dir, resultFile), &out); err != nil {
		return err
	}
	os.Remove(filepath.Join(dir, resultFile))
	return out.err()
}

func (w *workshop) play(rw http.ResponseWriter, r *http.Request) {
	work, err := os.MkdirTemp("", "phonecrew-play-")
	if err != nil {
		fail(rw, err)
		return
	}
	defer os.RemoveAll(work)
	var in playAsk
	var f *Fleet
	var p *Phone
	id, out := "", filepath.Join(work, "out")
	err = func() error {
		if err := unpackFolder(r.Body, filepath.Join(work, "in"), 2<<30); err != nil {
			return fmt.Errorf("the script did not arrive whole: %w", err)
		}
		if err := readJSON(filepath.Join(work, "in", askFile), &in); err != nil {
			return err
		}
		if !filepath.IsLocal(filepath.FromSlash(in.Flow)) {
			return errors.New("there is no such script")
		}
		for k := range in.Env {
			if !envAllowed(k) && !ownEnv[k] {
				return fmt.Errorf("env name %q can't be used", k)
			}
		}
		if f, err = w.fleet(in.Setup); err != nil {
			return err
		}
		if p, err = w.known(in.Phone); err != nil {
			return err
		}
		if id, err = f.device(p).ID(r.Context(), p); err != nil {
			return err
		}
		return os.MkdirAll(out, 0o700)
	}()
	if err != nil {
		fail(rw, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(max(1, in.Seconds))*time.Second)
	defer cancel()
	err = runPlayer(ctx, p, id, filepath.Join(work, "in", filepath.FromSlash(in.Flow)), out, in.Env, in.Pictures)
	if r.Context().Err() != nil {
		return // nobody waits for it any more
	}
	result, _ := json.Marshal(failureOf(err))
	if err := os.WriteFile(filepath.Join(out, resultFile), result, 0o600); err != nil {
		fail(rw, err)
		return
	}
	rw.Header().Set("Content-Type", "application/x-tar")
	packFolder(rw, out, "")
}
