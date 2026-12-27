package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Phonecrew fetches what a computer lacks from its makers, and keeps it in a
// folder of its own, shared by all setups of this person. Nothing is installed
// into the system, and deleting the folder removes all of it.

// ownHome is that folder.
func ownHome() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Phonecrew"), nil
	case "windows":
		if local := os.Getenv("LOCALAPPDATA"); local != "" { // stays on this computer
			home = local
		}
		return filepath.Join(home, "Phonecrew"), nil
	}
	if data := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(data) {
		return filepath.Join(data, "phonecrew"), nil
	}
	return filepath.Join(home, ".local", "share", "phonecrew"), nil
}

// Progress is how far getting something has come, for the page.
type Progress struct {
	What  string `json:"what"`
	Step  int    `json:"step"`
	Steps int    `json:"steps"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"` // 0 when it isn't known
}

// Offer is something that Phonecrew can fetch for this computer.
type Offer struct {
	Has     string  `json:"has"`             // what is there already, for people
	Lacks   bool    `json:"lacks"`           // something is missing or too old
	Size    int64   `json:"size,omitempty"`  // of the download
	Terms   []Terms `json:"terms,omitempty"` // to accept first
	Problem string  `json:"problem,omitempty"`
}

// getter fetches one thing at a time for this computer.
type getter struct {
	base    context.Context
	changed func()
	done    func() // after each thing, nil if nobody wants to know

	mu      sync.Mutex
	kind    string // what is being fetched, or was last
	now     *Progress
	stop    context.CancelFunc
	problem string
	told    time.Time
}

// getting is what the page shows of it.
type getting struct {
	Kind     string    `json:"kind,omitempty"`
	Now      *Progress `json:"now,omitempty"`
	Problem  string    `json:"problem,omitempty"`
	Computer string    `json:"computer"`
}

func (g *getter) state() getting {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := getting{Kind: g.kind, Problem: g.problem, Computer: computerName()}
	if g.now != nil {
		now := *g.now
		out.Now = &now
	}
	return out
}

func (g *getter) offer(ctx context.Context, kind string) (*Offer, error) {
	switch kind {
	case "android":
		return androidOffer(ctx), nil
	case "browser":
		return browserOffer(ctx), nil
	}
	return nil, errors.New("there is no such thing to get")
}

// begin fetches something in the background. yes are the terms that the person
// accepted.
func (g *getter) begin(kind string, yes []string) error {
	var work func(context.Context) error
	switch kind {
	case "android":
		work = func(ctx context.Context) error { return getAndroid(ctx, yes, g.say) }
	case "browser":
		work = func(ctx context.Context) error { return getBrowser(ctx, g.say) }
	default:
		return errors.New("there is no such thing to get")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.now != nil {
		return errors.New("Phonecrew is already getting something for this computer, wait until that is done")
	}
	ctx, stop := context.WithCancel(g.base)
	g.kind, g.now, g.stop, g.problem = kind, &Progress{What: "Looking for the newest version"}, stop, ""
	go func() {
		defer stop()
		keepAwake(ctx)
		err := work(ctx)
		g.mu.Lock()
		g.now = nil
		if err != nil && ctx.Err() == nil {
			g.problem = err.Error()
		}
		g.mu.Unlock()
		if g.done != nil {
			g.done()
		}
		g.changed()
	}()
	g.changed()
	return nil
}

// say passes progress on, a few times a second.
func (g *getter) say(p Progress) {
	g.mu.Lock()
	next := g.now == nil || g.now.What != p.What
	g.now = &p
	tell := next || time.Since(g.told) > 500*time.Millisecond
	if tell {
		g.told = time.Now()
	}
	g.mu.Unlock()
	if tell {
		g.changed()
	}
}

func (g *getter) cancel() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.now != nil {
		g.stop()
	}
}

// parcel is one file to fetch.
type parcel struct {
	link  string
	size  int64 // 0 when nobody said
	sum   string
	check func() hash.Hash // of sum, nil without one
}

// fetchTries is how often a download goes on where it broke off, without any
// progress between.
const fetchTries = 6

var fetchRest = 3 * time.Second

// fetchFile downloads a parcel into a file and checks it. got hears how much is
// there. A download that breaks off goes on where it was, also the next time
// that somebody asks for it.
func fetchFile(ctx context.Context, p parcel, file string, got func(int64)) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	at, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if p.size == 0 || at > p.size { // can't be told to be a part of it
		if at, err = 0, f.Truncate(0); err != nil {
			return err
		}
	}
	for tries := 0; p.size == 0 || at < p.size; {
		n, whole, err := fetchPart(ctx, p, f, at, got)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if whole && err == nil {
			break
		}
		if n > at {
			tries = 0
		}
		if tries++; tries >= fetchTries {
			return fmt.Errorf("the download did not work: %w", err)
		}
		if at = n; p.size == 0 { // it can't go on in the middle
			if at, err = 0, f.Truncate(0); err != nil {
				return err
			}
		}
		if err := pause(ctx, fetchRest); err != nil {
			return err
		}
	}
	if p.check == nil {
		return nil
	}
	h := p.check()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, 1<<62)); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != p.sum {
		f.Truncate(0) // begin again next time
		return errors.New("the download arrived damaged, try again")
	}
	return nil
}

// fetchPart goes on with a download from a place, and returns how far it came.
// whole means that nothing is missing.
func fetchPart(ctx context.Context, p parcel, f *os.File, at int64, got func(int64)) (to int64, whole bool, err error) {
	// A connection that brings nothing any more counts as broken.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	quiet := time.AfterFunc(fetchQuiet, cancel)
	defer quiet.Stop()
	r, err := http.NewRequestWithContext(ctx, "GET", p.link, nil)
	if err != nil {
		return at, false, err
	}
	if at > 0 {
		r.Header.Set("Range", fmt.Sprintf("bytes=%d-", at))
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return at, false, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK && at > 0: // it sends everything again
		if at, err = 0, f.Truncate(0); err != nil {
			return 0, false, err
		}
	case resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent:
		return at, false, fmt.Errorf("%s answered %s", r.URL.Host, resp.Status)
	}
	buf := make([]byte, 256<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			quiet.Reset(fetchQuiet)
			if _, err := f.WriteAt(buf[:n], at); err != nil {
				return at, false, err
			}
			at += int64(n)
			got(at)
		}
		if err == io.EOF {
			if p.size > 0 && at != p.size {
				return at, false, io.ErrUnexpectedEOF
			}
			return at, true, nil
		}
		if err != nil {
			return at, false, err
		}
	}
}

var fetchQuiet = time.Minute

// unzip unpacks a .zip into a folder that does not exist yet. inner is the
// folder inside the .zip that everything is in. got hears how much was written.
func unzip(ctx context.Context, file, inner, dir string, got func(int64)) (err error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir) // nothing can land outside it
	if err != nil {
		return err
	}
	defer root.Close()
	var done int64
	for _, entry := range z.File {
		name, inside := cutFolder(path.Clean(entry.Name), inner)
		if !inside || name == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := unzipOne(ctx, root, entry, filepath.FromSlash(name), func(n int64) { done += n; got(done) }); err != nil {
			return fmt.Errorf("unpacking %s: %w", entry.Name, err)
		}
	}
	return nil
}

func cutFolder(name, folder string) (rest string, inside bool) {
	if name == folder {
		return "", true
	}
	if len(name) > len(folder) && name[:len(folder)] == folder && name[len(folder)] == '/' {
		return name[len(folder)+1:], true
	}
	return "", false
}

func unzipOne(ctx context.Context, root *os.Root, entry *zip.File, name string, wrote func(int64)) error {
	mode := entry.Mode()
	if mode.IsDir() {
		return root.MkdirAll(name, 0o755)
	}
	if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	in, err := entry.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	if mode&fs.ModeSymlink != 0 {
		to, err := io.ReadAll(io.LimitReader(in, 4096))
		if err != nil {
			return err
		}
		if !filepath.IsLocal(filepath.Join(filepath.Dir(name), string(to))) || path.IsAbs(string(to)) {
			return errors.New("it points outside")
		}
		return root.Symlink(string(to), name)
	}
	if !mode.IsRegular() {
		return errors.New("unexpected kind of file")
	}
	out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm()|0o600)
	if err != nil {
		return err
	}
	err = copySparse(ctx, out, in, wrote)
	return errors.Join(err, out.Close())
}

// copySparse leaves out what is empty. Android's system is a disk image with a
// lot of nothing in it, which then needs no space on most file systems.
func copySparse(ctx context.Context, out *os.File, in io.Reader, wrote func(int64)) error {
	buf, empty := make([]byte, 64<<10), make([]byte, 64<<10)
	var at int64
	for {
		n, err := io.ReadFull(in, buf)
		if n > 0 && !bytes.Equal(buf[:n], empty[:n]) {
			if _, err := out.WriteAt(buf[:n], at); err != nil {
				return err
			}
		}
		at += int64(n)
		wrote(int64(n))
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			// Reading one byte more would tell a broken file from its end, but
			// the .zip has a checksum for that, which this has just read.
			return out.Truncate(at)
		}
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

// unzipped is how much a .zip needs once it is unpacked.
func unzipped(file string) (size int64, err error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return 0, err
	}
	defer z.Close()
	for _, f := range z.File {
		size += int64(f.UncompressedSize64)
	}
	return size, nil
}
