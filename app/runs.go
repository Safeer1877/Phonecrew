package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"image"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
)

// A Run is one time that phones played something by themselves, with what came
// of it on every phone. Runs are kept in .phonecrew/runs, a folder for each.
type Run struct {
	ID     string      `json:"id"`
	Name   string      `json:"name"`
	By     string      `json:"by"` // you, ai or clock
	Began  time.Time   `json:"began"`
	Ended  time.Time   `json:"ended,omitzero"`
	Result string      `json:"result"` // running, passed, failed or stopped
	Why    string      `json:"why,omitempty"`
	Again  request     `json:"again"` // to play the same once more
	Phones []*RunPhone `json:"phones"`
	PID    int         `json:"pid,omitempty"` // of the Phonecrew that does it
}

type RunPhone struct {
	Name     string    `json:"name"`
	Group    string    `json:"group"`
	Role     string    `json:"role"`
	Platform string    `json:"platform"`
	Login    string    `json:"login"`
	Result   string    `json:"result"` // waiting, running, passed, failed, stopped or skipped
	Why      string    `json:"why,omitempty"`
	Seconds  float64   `json:"seconds"`
	Steps    []RunStep `json:"steps"`
	Last     string    `json:"last,omitempty"`   // picture of how it ended
	Screen   int       `json:"screen,omitempty"` // which one that is
}

// RunStep is one step, with the screen just before it.
type RunStep struct {
	Script  string   `json:"script"`
	What    string   `json:"what"`
	Result  string   `json:"result"` // passed, failed or skipped
	Why     string   `json:"why,omitempty"`
	Seconds float64  `json:"seconds"`
	Picture string   `json:"picture,omitempty"`
	Screen  int      `json:"screen,omitempty"` // the same number for the same screen, on every phone of the run
	X       *float64 `json:"x,omitempty"`      // where it was pressed, as a part of the screen
	Y       *float64 `json:"y,omitempty"`
}

const (
	running, waiting, passed, failed, stopped, skipped = "running", "waiting", "passed", "failed", "stopped", "skipped"
	// keptRuns is how many runs stay. Each picture takes about 25 kB.
	keptRuns = 100
	runWidth = 420 // of the pictures
)

// recorder writes down a run while it happens.
type recorder struct {
	dir      string
	pictures bool // of every step, not only of the end
	changed  func()

	mu      sync.Mutex
	run     *Run
	number  int       // of pictures
	screens []*look   // the different ones
	saved   time.Time // when it was last written down
}

// runs keeps the runs of one setup.
type runs struct {
	dir     string
	changed func()

	mu   sync.Mutex
	open map[string]*recorder
	last *RunLine
}

func (r *runs) begin(name, by string, again request, phones []*Phone) (*recorder, error) {
	run := &Run{Name: name, By: cmp.Or(by, "you"), Began: time.Now(), Result: running, PID: os.Getpid(), Again: again, Phones: []*RunPhone{}}
	for _, p := range phones {
		run.Phones = append(run.Phones, &RunPhone{Name: p.Name, Group: p.Group, Role: p.Role, Platform: p.Platform, Login: p.Account.Username, Result: waiting, Steps: []RunStep{}})
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return nil, err
	}
	for i := 0; ; i++ {
		run.ID = run.Began.Add(time.Duration(i) * time.Second).Format("2006-01-02-150405")
		err := os.Mkdir(filepath.Join(r.dir, run.ID), 0o700)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	rec := &recorder{dir: filepath.Join(r.dir, run.ID), pictures: again.Pictures != "end", changed: r.changed, run: run}
	rec.save()
	r.open[run.ID] = rec
	return rec, nil
}

// end closes a run and saves it.
func (r *runs) end(rec *recorder, err error) error {
	rec.mu.Lock()
	run := rec.run
	run.close(time.Now())
	switch {
	case errors.Is(err, context.Canceled):
		run.Result = stopped
	case err != nil:
		run.Result, run.Why = failed, err.Error()
	}
	data, merr := json.Marshal(run)
	id, line := run.ID, run.line()
	rec.mu.Unlock()
	if merr != nil {
		return merr
	}
	err = writeFile(filepath.Join(rec.dir, "run.json"), data, 0o600)
	r.mu.Lock()
	delete(r.open, id)
	r.last = line
	r.mu.Unlock()
	r.tidy()
	r.changed()
	return err
}

// close gives everything that was still going on its result.
func (run *Run) close(at time.Time) {
	run.Ended, run.Result = at, passed
	for _, p := range run.Phones {
		switch p.Result {
		case waiting:
			p.Result = skipped
		case running:
			p.Result = stopped
		}
		if p.Result == failed {
			run.Result = failed
		}
	}
}

func (r *runs) ids() []string {
	entries, _ := os.ReadDir(r.dir)
	var ids []string
	for _, e := range entries {
		if e.IsDir() && runRE.MatchString(e.Name()) {
			ids = append(ids, e.Name())
		}
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	return ids
}

// tidy deletes the oldest runs.
func (r *runs) tidy() {
	ids := r.ids()
	for _, id := range ids[min(len(ids), keptRuns):] {
		os.RemoveAll(filepath.Join(r.dir, id))
	}
}

var runRE = regexp.MustCompile(`^\d{4}-\d\d-\d\d-\d{6}$`)

// get reads a run, also one that is still going on. It returns a copy.
func (r *runs) get(id string) (*Run, error) {
	r.mu.Lock()
	rec := r.open[id]
	r.mu.Unlock()
	var data []byte
	var err error
	if rec != nil {
		rec.mu.Lock()
		data, err = json.Marshal(rec.run)
		rec.mu.Unlock()
	} else if !runRE.MatchString(id) {
		return nil, errors.New("there is no such result")
	} else if data, err = os.ReadFile(filepath.Join(r.dir, id, "run.json")); errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("this result is gone")
	}
	if err != nil {
		return nil, err
	}
	run := &Run{}
	if err := json.Unmarshal(data, run); err != nil {
		return nil, err
	}
	if rec == nil && run.Result == running && !run.elsewhere() { // Phonecrew ended in the middle of it
		at := run.Began
		if info, err := os.Stat(filepath.Join(r.dir, id, "run.json")); err == nil {
			at = info.ModTime()
		}
		run.close(at)
		run.Result, run.Why = stopped, "Phonecrew was closed before this was done"
	}
	return run, nil
}

// elsewhere tells whether another Phonecrew is doing it, one in a terminal.
func (run *Run) elsewhere() bool {
	return run.PID > 0 && run.PID != os.Getpid() && strings.Contains(strings.ToLower(commandLine(run.PID)), "phonecrew")
}

// RunLine is a run in the list.
type RunLine struct {
	ID     string         `json:"id"`
	Name   string         `json:"name"`
	By     string         `json:"by"`
	Began  time.Time      `json:"began"`
	Ended  time.Time      `json:"ended,omitzero"`
	Result string         `json:"result"`
	Why    string         `json:"why,omitempty"`
	Count  map[string]int `json:"count"` // phones by result
}

func (r *runs) list() []RunLine {
	out := []RunLine{}
	for _, id := range r.ids() {
		run, err := r.get(id)
		if err != nil {
			continue // it can't be read
		}
		out = append(out, *run.line())
	}
	return out
}

func (run *Run) line() *RunLine {
	line := &RunLine{ID: run.ID, Name: run.Name, By: run.By, Began: run.Began, Ended: run.Ended, Result: run.Result, Why: run.Why, Count: map[string]int{}}
	for _, p := range run.Phones {
		line.Count[p.Result]++
	}
	return line
}

// newest is the result that came last, for the page to show at a glance. It is
// remembered, because the page asks often.
func (r *runs) newest() *RunLine {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

func (r *runs) delete(id string) error {
	r.mu.Lock()
	_, open := r.open[id]
	r.mu.Unlock()
	if open {
		return errors.New("this is still going on, stop it first")
	}
	if !runRE.MatchString(id) {
		return errors.New("there is no such result")
	}
	if run, err := r.get(id); err == nil && run.Result == running {
		return errors.New("this is still going on in a terminal, stop it there first")
	}
	return os.RemoveAll(filepath.Join(r.dir, id))
}

/* Writing it down. */

// on changes what is known about a phone. All of these do nothing for a run that
// nobody writes down, as from the command line.
func (r *recorder) on(phone string, change func(*RunPhone)) {
	if r == nil {
		return
	}
	r.mu.Lock()
	if i := slices.IndexFunc(r.run.Phones, func(p *RunPhone) bool { return p.Name == phone }); i >= 0 {
		change(r.run.Phones[i])
	}
	if time.Since(r.saved) > 2*time.Second {
		r.save()
	}
	r.mu.Unlock()
	r.changed()
}

// save writes down what there is so far, so that it is not lost if Phonecrew or
// the Mac goes off. The end is written for sure, see runs.end.
func (r *recorder) save() {
	r.saved = time.Now()
	if data, err := json.Marshal(r.run); err == nil {
		writeFile(filepath.Join(r.dir, "run.json"), data, 0o600)
	}
}

func (r *recorder) begins(phone string) { r.on(phone, func(p *RunPhone) { p.Result = running }) }

func (r *recorder) step(phone string, s RunStep) {
	r.on(phone, func(p *RunPhone) { p.Steps = append(p.Steps, s) })
}

func (r *recorder) ends(phone string, took time.Duration, err error) {
	r.on(phone, func(p *RunPhone) {
		p.Seconds += took.Seconds()
		switch {
		case err == nil:
			p.Result = passed
		case errors.Is(err, context.Canceled) || errors.Is(err, errStopped):
			p.Result = stopped
		default:
			p.Result, p.Why = failed, err.Error()
			// What the failed step says is clearer than what the program that played it says.
			for _, s := range slices.Backward(p.Steps) {
				if s.Result == failed && s.Why != "" {
					p.Why = s.What + ": " + s.Why
					break
				}
			}
		}
	})
}

var errStopped = errors.New("stopped")

// picture saves a screen in the run's folder. It returns the file's name, and
// which screen it shows. On a browser phone the page's address helps to tell that.
func (r *recorder) picture(phone string, screen []byte, page string) (name string, number int) {
	if r == nil || len(screen) == 0 {
		return "", 0
	}
	full, err := decodeScreen(screen)
	if err != nil {
		return "", 0
	}
	b := full.Bounds()
	width := min(runWidth, b.Dx())
	small := image.NewRGBA(image.Rect(0, 0, width, b.Dy()*width/b.Dx()))
	draw.ApproxBiLinear.Scale(small, small.Bounds(), full, b, draw.Src, nil)
	seen := newLook(small)
	r.mu.Lock()
	seen.page = page
	number = r.screenOf(phone, seen)
	r.number++
	name = fmt.Sprintf("%s-%03d.jpg", phone, r.number)
	r.mu.Unlock()
	f, err := os.OpenFile(filepath.Join(r.dir, name), os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return "", 0
	}
	err = jpeg.Encode(f, small, &jpeg.Options{Quality: 72})
	if errors.Join(err, f.Close()) != nil {
		return "", 0
	}
	return name, number
}

// look is what tells one screen of an app from another: its outlines, which are
// where it gets darker or lighter, and roughly its colours. A changed word or
// number hardly matters to either.
type look struct {
	page    string // the path of a web page, without what is different for everyone
	outline [outlineW * outlineH]bool
	colours [6 * 12 * 4]uint8
}

const outlineW, outlineH = 48, 104

func newLook(img image.Image) *look {
	l := &look{}
	g := image.NewGray(image.Rect(0, 0, outlineW, outlineH))
	draw.BiLinear.Scale(g, g.Bounds(), img, img.Bounds(), draw.Src, nil)
	const statusBar = 5 // the clock is always different
	for y := statusBar; y < outlineH-1; y++ {
		for x := range outlineW - 1 {
			at := int(g.Pix[y*outlineW+x])
			l.outline[y*outlineW+x] = abs(float64(at-int(g.Pix[y*outlineW+x+1]))) > 10 || abs(float64(at-int(g.Pix[(y+1)*outlineW+x]))) > 10
		}
	}
	c := image.NewRGBA(image.Rect(0, 0, 6, 12))
	draw.BiLinear.Scale(c, c.Bounds(), img, img.Bounds(), draw.Src, nil)
	copy(l.colours[:], c.Pix)
	return l
}

// Numbers and long codes in an address say whose page it is, not which one.
var ownPartRE = regexp.MustCompile(`^(\d+|[0-9a-fA-F-]{16,}|.*\d.{0,40}\d.*)$`)

func plainPath(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i, p := range parts {
		if ownPartRE.MatchString(p) {
			parts[i] = "*"
		}
	}
	return "/" + strings.Join(parts, "/")
}

// like tells how much of the outlines of two pictures is the same, in percent.
func (l *look) like(other *look) int {
	both, either := 0, 0
	for i, a := range l.outline {
		b := other.outline[i]
		if a && b {
			both++
		}
		if a || b {
			either++
		}
	}
	if either == 0 {
		return 100
	}
	return both * 100 / either
}

// same tells whether two pictures show the same screen, and how alike they are.
// Pages of one app are often laid out alike, up to 75% in the apps this was tried
// with, and the same page for another person is alike to 95% or more.
func (l *look) same(other *look) (int, bool) {
	if l.page != other.page {
		return 0, false
	}
	like, apart := l.like(other), 0
	for i, c := range l.colours {
		apart = max(apart, int(c)-int(other.colours[i]), int(other.colours[i])-int(c))
	}
	return like, like >= 90 || like >= 80 && apart < 40
}

// typingRE finds the steps that fill in a screen and don't leave it.
var typingRE = regexp.MustCompile(`^(Type |Clear the field|Hide the keyboard|inputText|eraseText|hideKeyboard)`)

// screenOf gives a picture the number of the screen it shows, maybe with other
// words on it. A form that was just filled in is still the same screen, although
// there may be a keyboard over it now.
func (r *recorder) screenOf(phone string, seen *look) int {
	if i := slices.IndexFunc(r.run.Phones, func(p *RunPhone) bool { return p.Name == phone }); i >= 0 {
		steps := r.run.Phones[i].Steps
		if n := len(steps); n > 0 && steps[n-1].Screen > 0 && typingRE.MatchString(steps[n-1].What) && seen.page == r.screens[steps[n-1].Screen-1].page && seen.like(r.screens[steps[n-1].Screen-1]) >= 20 {
			return steps[n-1].Screen
		}
	}
	best, number := 0, 0
	for i, other := range r.screens {
		if like, same := seen.same(other); same && (number == 0 || like > best) {
			best, number = like, i+1
		}
	}
	if number == 0 {
		r.screens = append(r.screens, seen)
		number = len(r.screens)
	}
	return number
}

func (r *recorder) last(phone string, screen []byte, page string) {
	if r == nil {
		return
	}
	if name, number := r.picture(phone, screen, page); name != "" {
		r.on(phone, func(p *RunPhone) { p.Last, p.Screen = name, number })
	}
}

/* What maestro-runner tells about a script it played. */

type playerReport struct {
	Flows []struct{ DataFile string }
}

type playerFlow struct {
	Commands []struct {
		Type     string
		YAML     string
		Status   string
		Duration int64
		Params   *struct {
			Selector *struct{ Value string }
		}
		Element *struct {
			Bounds *struct{ X, Y, Width, Height float64 }
		}
		Error     *struct{ Message string }
		Artifacts struct{ ScreenshotBefore, ScreenshotAfter string }
	}
}

// player adds what a script did on a phone, from the player's report.
func (r *recorder) player(p *Phone, flow, dir string) {
	if r == nil {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	var index playerReport
	var report playerFlow
	read := func(name string, to any) bool {
		data, err := root.ReadFile(filepath.FromSlash(name))
		return err == nil && json.Unmarshal(data, to) == nil
	}
	if !read("report.json", &index) || len(index.Flows) == 0 || !read(index.Flows[0].DataFile, &report) {
		return
	}
	text, _ := os.ReadFile(flow)
	named, simple := ScriptToSteps(string(text))
	screen := func(name string) []byte {
		if name == "" {
			return nil
		}
		data, _ := root.ReadFile(filepath.FromSlash(name))
		return data
	}
	script := strings.TrimSuffix(filepath.Base(flow), ".yaml")
	var after []byte
	for i, c := range report.Commands {
		s := RunStep{Script: script, What: c.YAML, Result: c.Status, Seconds: float64(c.Duration) / 1000}
		if simple && len(named) == len(report.Commands) {
			s.What = named[i].words()
		}
		if s.What == "" {
			s.What = c.Type
		}
		if s.Result != passed && s.Result != failed {
			s.Result = skipped
		}
		if c.Error != nil {
			s.Why = p.hide(c.Error.Message)
		}
		s.What = p.hide(s.What)
		before := screen(c.Artifacts.ScreenshotBefore)
		if c.Element != nil && c.Element.Bounds != nil && strings.HasPrefix(c.Type, "tap") {
			if size, _, err := image.DecodeConfig(strings.NewReader(string(before))); err == nil {
				b := c.Element.Bounds
				at := func(v, whole float64) *float64 {
					// iPhones measure in points, of which a picture has two or three pixels each.
					for v/whole > 1 {
						v /= 2
					}
					return ptr(v / whole)
				}
				s.X, s.Y = at(b.X+b.Width/2, p.points(float64(size.Width))), at(b.Y+b.Height/2, p.points(float64(size.Height)))
			}
		}
		if before == nil { // then what the step before left is what it began with
			before = after
		}
		s.Picture, s.Screen = r.picture(p.Name, before, "")
		after = screen(c.Artifacts.ScreenshotAfter)
		r.step(p.Name, s)
	}
	r.last(p.Name, after, "")
	// The originals take a hundred times the space.
	os.RemoveAll(filepath.Join(dir, "assets"))
	os.RemoveAll(filepath.Join(dir, "allure-results"))
}

// points turns a picture's size into the units that places on the screen have.
func (p *Phone) points(pixels float64) float64 {
	if p.Platform == "ios" {
		return pixels / 3 // all current iPhones but the SE, whose places are only roughly right
	}
	return pixels
}

// hide leaves a phone's password out of a text that is kept or shown.
func (p *Phone) hide(text string) string {
	if p.Account.Password == "" {
		return text
	}
	return strings.ReplaceAll(text, p.Account.Password, "••••")
}

/* Showing it to others. */

// serve gives a picture of a run, or the whole run as a page to keep.
func (r *runs) serve(w http.ResponseWriter, q *http.Request) {
	id, file := q.PathValue("id"), q.PathValue("file")
	switch {
	case !runRE.MatchString(id):
		http.NotFound(w, q)
	case file == "report":
		if err := r.report(w, id); err != nil {
			reply(w, nil, err)
		}
	case pictureRE.MatchString(file):
		w.Header().Set("Cache-Control", "private, max-age=86400") // they never change
		http.ServeFile(w, q, filepath.Join(r.dir, id, file))
	default:
		http.NotFound(w, q)
	}
}

var pictureRE = regexp.MustCompile(`^[a-z0-9-]+\.jpg$`)

// report writes a run as one web page that works anywhere, with its pictures.
func (r *runs) report(w http.ResponseWriter, id string) error {
	run, err := r.get(id)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="phonecrew-`+run.ID+`.html"`)
	return reportPage.Execute(w, struct {
		*Run
		Picture func(string) template.URL
	}{run, func(name string) template.URL {
		data, err := os.ReadFile(filepath.Join(r.dir, run.ID, filepath.Base(name)))
		if err != nil {
			return ""
		}
		return template.URL("data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data))
	}})
}

var reportPage = template.Must(template.New("").Funcs(template.FuncMap{
	"percent": func(v *float64) template.CSS { return template.CSS(fmt.Sprintf("%.1f%%", *v*100)) },
}).Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>{{.Name}}</title>
<style>body{font:15px/1.5 -apple-system,"Avenir Next",sans-serif;margin:32px;color:#000;background:#fff}h1{margin:0 0 4px}h2{margin:36px 0 4px;font-size:18px}p{margin:0 0 12px;color:#555}
.passed{color:#0a7a3d}.failed{color:#c41e14}.stopped,.skipped,.waiting,.running{color:#666}.row{display:flex;gap:18px;overflow-x:auto;padding:8px 0 18px}figure{margin:0;flex:0 0 170px}
.shot{position:relative;border:5px solid #000;border-radius:22px;overflow:hidden;background:#000;min-height:120px}.shot img{display:block;width:100%}.shot i{position:absolute;width:26px;height:26px;margin:-13px;border-radius:50%;background:#ffcf00aa;border:2px solid #000}
figcaption{margin-top:6px;font-size:13px}figure.failed .shot{border-color:#c41e14}@media(prefers-color-scheme:dark){body{background:#000;color:#fff}p{color:#aaa}.shot{border-color:#333}.passed{color:#3ddc84}.failed{color:#ff6b5e}}</style>
<h1>{{.Name}}</h1><p><b class="{{.Result}}">{{.Result}}</b>, {{.Began.Format "2 January 2006, 15:04"}}. Made with Phonecrew.</p>
{{range .Phones}}<h2>{{.Name}} <span class="{{.Result}}">{{.Result}}</span></h2><p>{{.Role}}{{if .Login}}, signed in as {{.Login}}{{end}}, {{printf "%.0f" .Seconds}} s{{if .Why}}<br><b class="failed">{{.Why}}</b>{{end}}</p>
<div class="row">{{range .Steps}}<figure class="{{.Result}}">{{if .Picture}}<div class="shot"><img alt="" src="{{call $.Picture .Picture}}">{{if .X}}<i style="left:{{percent .X}};top:{{percent .Y}}"></i>{{end}}</div>{{end}}<figcaption>{{.What}}{{if .Why}}<br><span class="failed">{{.Why}}</span>{{end}}</figcaption></figure>{{end}}
{{if .Last}}<figure><div class="shot"><img alt="" src="{{call $.Picture .Last}}"></div><figcaption>The end</figcaption></figure>{{end}}</div>{{end}}</html>`))
