package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// runInTerminal plays scripts for somebody at a terminal, or for a build server.
// It writes down the same results as the page does. When the page is open, it
// does the work, because it has the phones in its hands.
func runInTerminal(ctx context.Context, file string, port int, only, routine, flow string, out io.Writer) error {
	in := request{Action: "run", Routine: routine}
	if only != "" {
		in.Only = strings.Split(only, ",")
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	if routine != "" && flow != "" {
		return errors.New("use a scenario or --flow, not both")
	}
	scripts := Scripts{filepath.Join(filepath.Dir(abs), scriptsDir)}
	if in.Script = flow; flow != "" && checkCalled(flow) == nil {
		if in.Script = filepath.Base(flow); !sameFile(flow, filepath.Join(scripts.dir, in.Script)) {
			in.file = flow
		}
	}
	key, err := loadKey(filepath.Join(filepath.Dir(abs), ".phonecrew", "key"))
	if err != nil {
		return err
	}
	var run *Run
	if base := fmt.Sprintf("http://localhost:%d", port); pageAt(ctx, base, key) {
		run, err = runOnPage(ctx, page{base, key}, in, out)
	} else {
		run, err = runHere(ctx, abs, in, out)
	}
	if run != nil {
		tellRun(out, run, filepath.Join(filepath.Dir(abs), ".phonecrew", "runs", run.ID))
	}
	return err
}

func sameFile(a, b string) bool {
	one, err := os.Stat(a)
	if err != nil {
		return false
	}
	other, err := os.Stat(b)
	return err == nil && os.SameFile(one, other)
}

// runHere does the work without a page.
func runHere(ctx context.Context, file string, in request, out io.Writer) (*Run, error) {
	s, err := NewServer(ctx, file, 0)
	if err != nil {
		return nil, err
	}
	s.reload()
	defer s.close()
	if s.problem != "" {
		return nil, errors.New(s.problem)
	}
	s.log.echo = out
	s.reach(ctx)
	s.refresh()
	j, err := s.start(in)
	if err != nil {
		return nil, err
	}
	<-j.done // also when it was stopped, once the phones are left in peace
	if j.run == "" {
		return nil, j.err
	}
	run, err := s.runs.get(j.run)
	return run, errors.Join(j.err, err)
}

// page is a Phonecrew page that is open on this computer.
type page struct{ base, key string }

func (p page) ask(ctx context.Context, method, path string, in, out any) error {
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	if data, err = p.send(ctx, method, path, data); err != nil || out == nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func (p page) fetch(ctx context.Context, path string) ([]byte, error) {
	return p.send(ctx, "GET", path, nil)
}

func (p page) send(ctx context.Context, method, path string, data []byte) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, method, p.base+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	resp, err := withKey(p.key).RoundTrip(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if data, err = io.ReadAll(resp.Body); err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		var problem struct{ Error string }
		if json.Unmarshal(data, &problem) != nil || problem.Error == "" {
			problem.Error = strings.TrimSpace(string(data))
		}
		return nil, errors.New(problem.Error)
	}
	return data, nil
}

// runOnPage lets the open page do the work, and tells what it says meanwhile.
func runOnPage(ctx context.Context, p page, in request, out io.Writer) (*Run, error) {
	if in.file != "" { // the page plays only its own scripts
		text, err := os.ReadFile(in.file)
		if err != nil {
			return nil, err
		}
		steps, simple := ScriptToSteps(string(text))
		if !simple {
			return nil, fmt.Errorf("the Phonecrew page is open, and it plays only scripts from its own folder: put %s into %s, or close the page first", filepath.Base(in.file), scriptsDir)
		}
		in = request{Action: "steps", Only: in.Only, Steps: steps}
	}
	done, err := p.do(ctx, in, out)
	if err != nil {
		return nil, err
	}
	if done.Run == "" {
		return nil, errors.New(done.News)
	}
	run := &Run{}
	if err := p.ask(ctx, "GET", "/api/runs/"+done.Run, nil, run); err != nil {
		return nil, err
	}
	if run.Result != passed {
		return run, fmt.Errorf("the run %s", map[string]string{failed: "failed", stopped: "was stopped"}[run.Result])
	}
	return run, nil
}

// do has the page do something, and waits until it is done.
func (p page) do(ctx context.Context, in request, out io.Writer) (pastJob, error) {
	fmt.Fprintln(out, "The Phonecrew page is open, so it does the work. You can watch it there.")
	var begun struct{ Job int }
	if err := p.ask(ctx, "POST", "/api/do", in, &begun); err != nil {
		return pastJob{}, err
	}
	said := ""
	for {
		var now stateReply
		if err := p.ask(ctx, "GET", "/api/state", nil, &now); err != nil && ctx.Err() == nil {
			return pastJob{}, err
		}
		at := slices.IndexFunc(now.Jobs, func(j jobState) bool { return j.ID == begun.Job })
		over := slices.IndexFunc(now.Past, func(j pastJob) bool { return j.ID == begun.Job })
		switch {
		case at >= 0:
			if j := now.Jobs[at]; j.News != said {
				said = j.News
				fmt.Fprintln(out, said)
			}
		case over >= 0:
			return now.Past[over], nil
		}
		if pause(ctx, 500*time.Millisecond) != nil {
			p.ask(context.WithoutCancel(ctx), "POST", "/api/cancel", map[string]int{"id": begun.Job}, nil)
			return pastJob{}, errors.New("stopped")
		}
	}
}

// tellRun sums up a run, a line for each phone.
func tellRun(out io.Writer, run *Run, dir string) {
	fmt.Fprintln(out)
	for _, p := range run.Phones {
		fmt.Fprintf(out, "%-8s %-20s %4.0f s  %s\n", p.Result, p.Name, p.Seconds, p.Why)
	}
	fmt.Fprintf(out, "%s. Pictures of every step are on the page under Results, and in %s\n", strings.ToUpper(run.Result[:1])+run.Result[1:], dir)
}

/* ---------- Phones on several computers ---------- */

// Commands that touch phones go through the page while it is open: it has the
// phones in its hands, and the other computers are connected to it.

// phonesInTerminal does up, do, status and down.
func phonesInTerminal(ctx context.Context, file string, port int, command, only string, words []string, erase bool, out io.Writer) error {
	abs, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	key, err := loadKey(filepath.Join(filepath.Dir(abs), ".phonecrew", "key"))
	if err != nil {
		return err
	}
	if p := (page{fmt.Sprintf("http://localhost:%d", port), key}); pageAt(ctx, p.base, p.key) {
		return p.phones(ctx, command, only, words, erase, out)
	}
	c, err := LoadConfig(abs)
	if err != nil {
		return err
	}
	phones, err := c.Select(only)
	if err != nil {
		return err
	}
	s, err := NewServer(ctx, abs, 0)
	if err != nil {
		return err
	}
	defer s.close()
	s.log.echo = out
	f := NewFleet(c, printTo(out))
	f.homes, f.others = s.homes, s.others
	s.mu.Lock()
	s.c, s.fleet = c, f
	s.mu.Unlock()
	s.reach(ctx)
	if only == "" && (command == "status" || command == "down") {
		extra, err := f.leftovers(ctx)
		if err != nil {
			return err
		}
		phones = append(phones[:len(phones):len(phones)], extra...)
	}
	opened := false
	if command == "up" || command == "do" { // an app may ask the backend, or be a page of it
		relay, err := StartRelay(c, phones)
		switch {
		case err == nil:
			defer relay.Close()
			opened = len(relay.servers) > 0
		case !errors.Is(err, errPortTaken) || !relayRuns(phones):
			return err
		}
	}
	switch command {
	case "up":
		if err := f.Up(ctx, phones, false); err != nil || !opened {
			return err
		}
		fmt.Fprintln(out, "While you use the phones by hand, keep their way to the backend open with: phonecrew relay")
		return nil
	case "do":
		return do(ctx, f, phones, words)
	case "status":
		return f.Status(ctx, phones)
	}
	if err := f.Down(ctx, phones, erase); err != nil || !erase || only != "" {
		return err
	}
	return f.EraseMasters(ctx)
}

// relayRuns tells whether the way of each phone is open already, by "phonecrew
// relay" in another terminal. Another Phonecrew has hardly the same ports.
func relayRuns(phones []*Phone) bool {
	return !slices.ContainsFunc(phones, func(p *Phone) bool {
		if p.Port == 0 {
			return false
		}
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", p.Port), time.Second)
		if err != nil {
			return true
		}
		conn.Close()
		return false
	})
}

func (p page) phones(ctx context.Context, command, only string, words []string, erase bool, out io.Writer) error {
	var now stateReply
	if err := p.ask(ctx, "GET", "/api/state", nil, &now); err != nil {
		return err
	}
	in := request{}
	if only != "" {
		in.Only = strings.Split(only, ",")
	}
	chosen := slices.DeleteFunc(now.Phones, func(one phoneState) bool {
		return only != "" && !slices.Contains(in.Only, one.Name) && !slices.Contains(in.Only, one.Group)
	})
	switch command {
	case "status":
		for _, one := range chosen {
			where := ""
			if len(now.Computers) > 1 {
				where = ", " + cmp.Or(one.Computer, now.Computers[0].Name)
			}
			fmt.Fprintln(out, reportLine(&Phone{Name: one.Name}, fmt.Sprintf("%-8s %-15s %-22s %s%s", one.Platform, one.IP, one.Address, cmp.Or(one.State, "?"), where)))
		}
		return nil
	case "up":
		in.Action = "start"
	case "down":
		if in.Action = "stop"; erase {
			in.Action = "erase"
		}
	case "do":
		if err := checkWords(words); err != nil {
			return err
		}
		switch in.Action = words[0]; in.Action {
		case "stop":
			in.Action = "close"
		case "open":
			in.Link = words[1]
		case "shot":
			return p.shots(ctx, chosen, words[1], out)
		}
	}
	j, err := p.do(ctx, in, out)
	switch {
	case err != nil:
		return err
	case j.Result != "done":
		return errors.New(j.News)
	}
	fmt.Fprintln(out, "Done.")
	return nil
}

// shots saves a picture of every phone that is on.
func (p page) shots(ctx context.Context, phones []phoneState, dir string, out io.Writer) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	bad := 0
	for _, one := range phones {
		picture, err := p.fetch(ctx, "/api/shot/"+one.Name)
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, one.Name+".png"), picture, 0o644)
		}
		text := "shot done"
		if err != nil {
			bad++
			text = "FAILED: " + err.Error()
		}
		fmt.Fprintln(out, reportLine(&Phone{Name: one.Name}, text))
	}
	if bad > 0 {
		return fmt.Errorf("%d of %d phones failed", bad, len(phones))
	}
	return nil
}
