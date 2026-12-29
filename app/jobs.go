package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// request asks for work on some phones. Only is empty for all of them.
type request struct {
	Action  string   `json:"action"` // start, stop, erase, clear, run, steps, launch, install, close, open or speed
	Only    []string `json:"only"`
	Routine string   `json:"routine"`
	Script  string   `json:"script"`
	Link    string   `json:"link"`
	Steps   []Step   `json:"steps"`
	Anyway  bool     `json:"anyway"` // start also when memory is low
	// Of runs:
	Pictures string `json:"pictures,omitempty"` // "end" for only one of how it ended, otherwise one before every step
	Start    bool   `json:"start,omitempty"`    // switch on the phones that are off first
	Stop     bool   `json:"stop,omitempty"`     // and switch those off again afterwards
	By       string `json:"by,omitempty"`       // you, ai or clock
	file     string // a script from elsewhere, only for the terminal
	// Of locate:
	Place string `json:"place,omitempty"`
}

// job is one piece of work, such as starting phones or running scripts. Several
// can go on at once, on different phones.
type job struct {
	ID     int
	Name   string
	phones []*Phone
	alone  bool // needs all phones and the masters for itself
	work   func(context.Context, *Fleet) error
	cancel context.CancelFunc
	began  int // where its part of the log begins
	since  time.Time
	run    string // the result it writes, if any
	done   chan struct{}
	err    error // set when done is closed
}

var errBusy = errors.New("wait until that is done, or stop it first")

// clash explains why a new job has to wait for this one, if it has to.
func (j *job) clash(with *job) error {
	if j.alone || with.alone {
		return fmt.Errorf("%q is still going on: %w", j.Name, errBusy)
	}
	for _, p := range with.phones {
		if slices.ContainsFunc(j.phones, func(q *Phone) bool { return q.Name == p.Name }) {
			return fmt.Errorf("%s is busy with %q: %w", p.Name, j.Name, errBusy)
		}
	}
	return nil
}

// start begins the work and returns at once.
func (s *Server) start(in request) (*job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.c == nil {
		return nil, errNoSetup
	}
	if s.changing {
		return nil, errChanging
	}
	phones, err := s.c.Select(joined(in.Only))
	if err != nil {
		return nil, err
	}
	j, err := s.plan(in, phones)
	if err != nil {
		return nil, err
	}
	for _, other := range s.jobs {
		if err := other.clash(j); err != nil {
			return nil, err
		}
	}
	s.begin(j)
	return j, nil
}

// begin runs a job in the background. Call it with the lock held.
func (s *Server) begin(j *job) {
	ctx, cancel := context.WithCancel(s.base)
	s.lastID++
	j.ID, j.cancel, j.done, j.began = s.lastID, cancel, make(chan struct{}), s.log.count()
	j.since = time.Now()
	s.jobs = append(s.jobs, j)
	go s.do(ctx, j, s.fleet)
}

func (s *Server) do(ctx context.Context, j *job, f *Fleet) {
	say := s.log.report(j.ID)
	say(nil, "— "+j.Name)
	keepAwake(ctx)
	j.err = j.work(ctx, f.reportingTo(func(p *Phone, text string) {
		say(p, text)
		if p != nil {
			s.screens.moved(p.Name)
		}
	}))
	j.cancel()
	result := "done"
	switch {
	case errors.Is(j.err, context.Canceled):
		result = "stopped"
		say(nil, "Stopped: "+j.Name)
	case j.err != nil:
		result = "failed"
		say(nil, "Problem: "+j.err.Error())
	default:
		say(nil, "Done: "+j.Name)
	}
	s.refresh()
	s.mu.Lock()
	s.jobs = slices.DeleteFunc(s.jobs, func(other *job) bool { return other == j })
	s.last = j
	s.past = slices.Insert(s.past, 0, pastJob{s.describeJob(j), time.Now(), result})
	s.past = s.past[:min(len(s.past), 50)]
	s.mu.Unlock()
	close(j.done)
	s.news.happened()
}

func (s *Server) describeJob(j *job) jobState {
	out := jobState{ID: j.ID, Name: j.Name, Run: j.run, News: s.log.latest(j.ID), Phones: []string{}, Began: j.since}
	for _, p := range j.phones {
		out.Phones = append(out.Phones, p.Name)
	}
	return out
}

// cancel stops one job, or all of them for 0.
func (s *Server) cancel(id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if id == 0 || j.ID == id {
			j.cancel()
		}
	}
}

// plan turns a request into a job. It only thinks: commands run in the job.
func (s *Server) plan(in request, phones []*Phone) (*job, error) {
	who := "all phones"
	if n := len(in.Only); n > 3 {
		who = countOf(n)
	} else if n > 0 {
		who = strings.Join(in.Only, ", ")
	}
	j := &job{phones: phones}
	play := func(name, routine, flow string) func(context.Context, *Fleet) error {
		return func(ctx context.Context, f *Fleet) error { return s.play(ctx, f, j, in, name, phones, routine, flow) }
	}
	switch in.Action {
	case "start":
		j.Name = "Starting " + who
		j.work = func(ctx context.Context, f *Fleet) error {
			f.anyway = in.Anyway // f is this job's own copy
			return f.Up(ctx, phones, true)
		}
	case "stop", "erase":
		erase, all := in.Action == "erase", len(in.Only) == 0
		j.Name = map[bool]string{false: "Switching off ", true: "Deleting "}[erase] + who
		j.alone = erase && all
		j.work = func(ctx context.Context, f *Fleet) error { return s.stop(ctx, f, phones, erase, all) }
	case "clear":
		j.Name, j.phones = "Deleting the phones that are no longer in the setup", nil
		j.work = func(ctx context.Context, f *Fleet) error { return s.stopRemoved(ctx, f, true) }
	case "run":
		switch {
		case in.Routine != "":
			if s.c.Scenarios[in.Routine] == nil {
				return nil, fmt.Errorf("there is no routine called %s", in.Routine)
			}
			j.Name, j.work = "Running "+in.Routine+" on "+who, play(in.Routine, in.Routine, "")
		case checkCalled(in.Script) != nil:
			c := checkCalled(in.Script)
			j.Name, j.work = c.Name+" on "+who, play(c.Name, "", c.ID)
		case strings.HasPrefix(in.Script, checkPrefix):
			return nil, fmt.Errorf("there is no check called %s", in.Script)
		case in.file != "":
			j.Name, j.work = "Running "+scriptTitle(in.file)+" on "+who, play(scriptTitle(in.file), "", in.file)
		case in.Script != "":
			if _, err := s.scripts.Read(in.Script); err != nil {
				return nil, err
			}
			flow, err := s.scripts.path(in.Script)
			if err != nil {
				return nil, err
			}
			j.Name, j.work = "Running "+scriptTitle(flow)+" on "+who, play(scriptTitle(flow), "", flow)
		default:
			j.Name, j.work = "Running the scripts of "+who, play("Each group's own script", "", "")
		}
	case "steps":
		text, err := StepsToScript(in.Steps)
		if err != nil {
			return nil, err
		}
		file := filepath.Join(s.c.dir, ".phonecrew", fmt.Sprintf("try-%s.yaml", phones[0].Name))
		j.Name = "Trying steps on " + who
		j.work = func(ctx context.Context, f *Fleet) error {
			if err := writeFile(file, []byte(text), 0o600); err != nil {
				return err
			}
			return s.play(ctx, f, j, in, "Steps tried out", phones, "", file)
		}
	case "locate":
		at, err := readPlace(in.Place)
		if err != nil {
			return nil, err
		}
		j.Name = "Moving " + who + " to " + at.String()
		j.work = func(ctx context.Context, f *Fleet) error { return f.Locate(ctx, phones, at) }
	case "speed":
		j.Name, j.alone = "Speed test", true
		j.work = func(ctx context.Context, f *Fleet) error { return s.SpeedTest(ctx, f, phones) }
	case "launch", "install", "open", "close":
		words := []string{in.Action}
		if in.Action == "close" { // the app, not the phone
			words[0] = "stop"
		}
		if in.Action == "open" {
			link, err := fullLink(in.Link) // so a mistake shows at once, and not under every phone
			if err != nil {
				return nil, err
			}
			if err := forbidsServerPort(link, s.port); err != nil {
				return nil, err
			}
			words = append(words, link)
		}
		j.Name = map[string]string{"launch": "Opening the app on ", "install": "Installing the app on ", "open": "Opening a link on ", "close": "Closing the app on "}[in.Action] + who
		j.work = func(ctx context.Context, f *Fleet) error {
			err := do(ctx, f, phones, words)
			if in.Action == "launch" || in.Action == "open" {
				is := Step{Do: "open"}
				if in.Action == "open" {
					is = Step{Do: "link", Text: words[1]}
				}
				s.live.fresh(phones, j.Name, is, func(ctx context.Context, phone string) error {
					if c := s.config(); c != nil {
						if p := c.phone(phone); p != nil {
							return do(ctx, f, []*Phone{p}, words)
						}
					}
					return errNotRunning
				})
			}
			return err
		}
	default:
		return nil, fmt.Errorf("unknown action %q", in.Action)
	}
	return j, nil
}

// stop switches phones off. When it is about all of them, that includes phones
// that are no longer in the setup, and with erase also the masters.
func (s *Server) stop(ctx context.Context, f *Fleet, phones []*Phone, erase, all bool) error {
	if all {
		extra, err := f.leftovers(ctx)
		if err != nil {
			return err
		}
		phones = slices.Concat(phones, extra)
	}
	s.live.forget(phones)
	if err := f.Down(ctx, phones, erase); err != nil || !erase || !all {
		return err
	}
	return f.EraseMasters(ctx)
}

// stopRemoved switches off the phones that are no longer in the setup. Nobody
// would see them on the page, but they would go on using memory.
func (s *Server) stopRemoved(ctx context.Context, f *Fleet, erase bool) error {
	phones, err := f.leftovers(ctx)
	if err != nil {
		return err
	}
	s.live.forget(phones)
	return f.Down(ctx, phones, erase)
}

// play runs scripts and writes down what came of it.
func (s *Server) play(ctx context.Context, f *Fleet, j *job, in request, name string, phones []*Phone, routine, flow string) error {
	steps, err := f.plan(phones, routine, flow)
	if err != nil {
		return err
	}
	phones = slices.DeleteFunc(slices.Clone(phones), func(p *Phone) bool { // a routine can be for some groups only
		return !slices.ContainsFunc(steps, func(step []part) bool {
			return slices.ContainsFunc(step, func(j part) bool { return j.phone == p })
		})
	})
	if in.Steps != nil {
		in.Action, in.Script = "steps", ""
	}
	f.rec, err = s.runs.begin(name, in.By, in, phones)
	if err != nil {
		return err
	}
	f.live = s.live
	s.mu.Lock()
	j.run = f.rec.run.ID
	s.mu.Unlock()
	var woken []*Phone
	err = func() (err error) {
		if in.Start {
			if woken, err = s.wakeUp(ctx, f, phones); err != nil {
				return err
			}
		}
		done := s.live.scripting(phones)
		defer done()
		return f.Run(ctx, phones, routine, flow)
	}()
	err = errors.Join(err, s.runs.end(f.rec, err))
	if in.Stop && len(woken) > 0 {
		s.live.forget(woken)
		downCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cmp.Or(s.stopWokenLimit, 30*time.Second))
		defer cancel()
		err = errors.Join(err, f.Down(downCtx, woken, false))
	}
	return err
}

// wakeUp starts the phones that are off, for a run that nobody watches.
func (s *Server) wakeUp(ctx context.Context, f *Fleet, phones []*Phone) (off []*Phone, err error) {
	for _, p := range phones {
		if state, err := f.device(p).State(ctx, p); err != nil {
			return nil, err
		} else if state == Off {
			off = append(off, p)
		}
	}
	if len(off) == 0 {
		return nil, nil
	}
	err = f.Up(ctx, off, false)
	s.refresh() // the live connections go only to phones that are known to be on
	return off, err
}
