package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"
)

// A Schedule plays something at a time of day, as long as Phonecrew is open and
// the computer is awake (see autostart.go and awakeOnPower). They are kept in a file of their own next to the setup.
type Schedule struct {
	ID       string   `json:"id"`
	Script   string   `json:"script"` // or a check
	Routine  string   `json:"routine"`
	Only     []string `json:"only"` // phones and groups, empty for all
	At       string   `json:"at"`   // 07:30
	Days     []int    `json:"days"` // 0 is Sunday, empty for every day
	On       bool     `json:"on"`
	StopAll  bool     `json:"stop"`               // switch off afterwards what it switched on
	LastDay  string   `json:"last_day,omitempty"` // that it had its turn, or missed it
	LastNote string   `json:"last_note,omitempty"`
}

// latest is how long after its time a run may still begin, for example because
// phones were busy or the Mac slept.
const latest = time.Hour

const aDay = "2006-01-02"

type schedules struct {
	file string
	mu   sync.Mutex
	list []Schedule
	err  error // of reading the file
}

func newSchedules(file string) *schedules {
	s := &schedules{file: file, list: []Schedule{}}
	data, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(data, &s.list)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		s.err = fmt.Errorf("the set times can't be read: %w", err)
		s.list = []Schedule{}
	}
	return s
}

func (s *schedules) all() []Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.list)
}

// change edits the list and writes it down.
func (s *schedules) change(edit func([]Schedule) ([]Schedule, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err // never write over what could not be read
	}
	list, err := edit(slices.Clone(s.list))
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.file), 0o700); err != nil {
		return err
	}
	if err := writeFile(s.file, data, 0o600); err != nil {
		return err
	}
	s.list = list
	return nil
}

var timeRE = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// save adds a schedule, or replaces the one with the same ID.
func (s *schedules) save(in Schedule) error {
	if !timeRE.MatchString(in.At) {
		return errors.New("choose a time, such as 07:30")
	}
	for _, d := range in.Days {
		if d < 0 || d > 6 {
			return errors.New("a day is a number from 0 for Sunday to 6 for Saturday")
		}
	}
	return s.change(func(list []Schedule) ([]Schedule, error) {
		i := slices.IndexFunc(list, func(o Schedule) bool { return o.ID == in.ID && in.ID != "" })
		// A time of today that is over counts from tomorrow on.
		now := time.Now()
		in.LastDay, in.LastNote = "", ""
		if due, _ := in.due(now); now.After(due) {
			in.LastDay = now.Format(aDay)
		}
		if i >= 0 {
			list[i] = in
			return list, nil
		}
		in.ID = strconv.FormatInt(now.UnixMicro(), 36)
		return append(list, in), nil
	})
}

func (s *schedules) delete(id string) error {
	return s.change(func(list []Schedule) ([]Schedule, error) {
		return slices.DeleteFunc(list, func(o Schedule) bool { return o.ID == id }), nil
	})
}

func (s *schedules) mark(id, day, note string) error {
	return s.change(func(list []Schedule) ([]Schedule, error) {
		for i := range list {
			if list[i].ID == id {
				list[i].LastDay, list[i].LastNote = day, note
			}
		}
		return list, nil
	})
}

// due is the time of a schedule on the day of now, and whether that day counts.
func (s Schedule) due(now time.Time) (time.Time, bool) {
	at, err := time.Parse("15:04", s.At)
	if err != nil {
		return time.Time{}, false
	}
	y, m, d := now.Date()
	return time.Date(y, m, d, at.Hour(), at.Minute(), 0, 0, now.Location()),
		len(s.Days) == 0 || slices.Contains(s.Days, int(now.Weekday()))
}

func (s Schedule) request() request {
	return request{Action: "run", Script: s.Script, Routine: s.Routine, Only: s.Only, Start: true, Stop: s.StopAll, By: "clock"}
}

// tick begins what has to begin now.
func (s *Server) tick(now time.Time) {
	for _, one := range s.times.all() {
		due, day := one.due(now)
		today := now.Format(aDay)
		if !one.On || !day || now.Before(due) || one.LastDay == today {
			continue
		}
		note := ""
		if late := now.Sub(due); late > latest {
			note = "Missed at " + one.At + ": Phonecrew was closed, the computer was asleep, or the phones were busy"
			s.log.add(note)
		} else if _, err := s.start(one.request()); errors.Is(err, errBusy) || errors.Is(err, errChanging) {
			continue // in a moment
		} else if err != nil {
			note = "Did not run at " + one.At + ": " + err.Error()
			s.log.add(note)
		}
		if err := s.times.mark(one.ID, today, note); err != nil {
			s.log.add("A set time could not be noted: " + err.Error())
			return
		}
		s.news.happened()
	}
}

// clock looks at the set times as long as Phonecrew is open.
func (s *Server) clock() {
	s.followApp()
	var sleep func() // while the computer is kept awake for them
	for pause(s.base, 10*time.Second) == nil {
		if waits := slices.ContainsFunc(s.times.all(), func(one Schedule) bool { return one.On }); waits && sleep == nil {
			sleep = awakeOnPower(s.base)
		} else if !waits && sleep != nil {
			sleep()
			sleep = nil
		}
		s.repaired()
		s.tick(time.Now())
	}
}

// awakeOnPower keeps the computer from falling asleep while it has power. A Mac
// that runs on its battery may sleep, or it would be empty in the morning.
func awakeOnPower(ctx context.Context) (sleep func()) {
	ctx, sleep = context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, "caffeinate", "-s", "-w", strconv.Itoa(os.Getpid()))
	if cmd.Start() == nil {
		go cmd.Wait()
	} else { // not a Mac
		keepAwake(ctx)
	}
	return sleep
}

func (s *Server) saveTime(in Schedule) error {
	c := s.config()
	if c == nil {
		return errNoSetup
	}
	phones, err := c.Select(joined(in.Only))
	if err != nil {
		return err
	}
	if in.Script != "" && in.Routine != "" {
		return errors.New("choose a script or a routine, not both")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.plan(in.request(), phones); err != nil { // so that a mistake shows now, and not at night
		return err
	}
	return s.times.save(in)
}
