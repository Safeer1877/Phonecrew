package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// part is one phone playing one script.
type part struct {
	phone *Phone
	flow  string
}

// plan works out the steps to run: a named scenario, one flow for everyone, or
// each group's own flow.
func (f *Fleet) plan(phones []*Phone, scenario, flow string) ([][]part, error) {
	if scenario == "" {
		var step []part
		for _, p := range phones {
			file := flow
			if file == "" {
				file = p.Flow
			}
			if file == "" {
				return nil, fmt.Errorf("group %s has no script of its own: choose one for it, or run a script by name", p.Group)
			}
			step = append(step, part{p, file})
		}
		return [][]part{step}, checkFlows(step)
	}
	steps, ok := f.c.Scenarios[scenario]
	if !ok {
		return nil, fmt.Errorf("no scenario is called %q (known: %s)", scenario, strings.Join(sortedKeys(f.c.Scenarios), ", "))
	}
	if flow != "" {
		return nil, errors.New("use a scenario or --flow, not both")
	}
	var out [][]part
	for i, s := range steps {
		var step []part
		for _, p := range phones {
			if file := s[p.Group]; file != "" {
				step = append(step, part{p, f.c.path(file)})
			}
		}
		if len(step) == 0 {
			f.say(nil, "Leaving out step %d of %s: none of the chosen phones take part", i+1, scenario)
			continue
		}
		if err := checkFlows(step); err != nil {
			return nil, err
		}
		out = append(out, step)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("none of the chosen phones take part in %s", scenario)
	}
	return out, nil
}

func checkFlows(step []part) error {
	for _, j := range step {
		if strings.HasPrefix(j.flow, checkPrefix) {
			if checkCalled(j.flow) == nil {
				return fmt.Errorf("there is no check called %s", j.flow)
			}
			continue
		}
		if _, err := os.Stat(j.flow); err != nil {
			return fmt.Errorf("flow for %s: %w", j.phone.Name, err)
		}
	}
	return nil
}

// Run plays the scripts. Phones in one step run together; a step starts only
// after the step before it passed on every phone.
func (f *Fleet) Run(ctx context.Context, phones []*Phone, scenario, flow string) error {
	steps, err := f.plan(phones, scenario, flow)
	if err != nil {
		return err
	}
	used := map[string]*Phone{}
	for _, step := range steps {
		for _, j := range step {
			used[j.phone.Name] = j.phone
		}
	}
	var active []*Phone
	for _, p := range phones {
		if used[p.Name] != nil {
			active = append(active, p)
		}
	}
	// Nobody may fall asleep before the last step is over. A phone that can't
	// play fails when it is its turn, so the others still play.
	var mu sync.Mutex
	unfit := map[string]error{}
	var release []func()
	defer func() {
		for _, done := range release {
			done()
		}
	}()
	err = f.each(ctx, active, f.perComputer(quick), func(p *Phone) error {
		cannot := func(err error) error {
			mu.Lock()
			unfit[p.Name] = err
			mu.Unlock()
			return nil
		}
		if p.App.none() && (p.Platform != "web" || p.Port == 0) {
			return cannot(errNoApp(p))
		}
		done, err := f.device(p).Use(ctx, p)
		if err != nil {
			return cannot(err)
		}
		mu.Lock()
		release = append(release, done)
		mu.Unlock()
		if err := f.device(p).Connect(ctx, p); err != nil {
			return cannot(err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	relay := f.relay
	if relay == nil {
		if relay, err = StartRelay(f.c, active); err != nil {
			return err
		}
		defer relay.Close()
	}
	before := map[string]int64{}
	for _, p := range active {
		before[p.Name] = relay.Count(p.Name)
	}

	reports := filepath.Join(f.c.dir, ".phonecrew", "reports", time.Now().Format("2006-01-02_15-04-05"))
	for i, step := range steps {
		if len(steps) > 1 {
			f.say(nil, "Step %d of %d", i+1, len(steps))
		}
		flows := map[string]string{}
		var who []*Phone
		for _, j := range step {
			flows[j.phone.Name] = j.flow
			who = append(who, j.phone)
		}
		most := f.c.Limits.RunTogether
		if most == 0 {
			most = len(who)
		}
		err := f.each(ctx, who, together(most), func(p *Phone) error {
			began := time.Now()
			f.rec.begins(p.Name)
			err := unfit[p.Name]
			if err == nil {
				err = f.play(ctx, p, flows[p.Name], filepath.Join(reports, fmt.Sprintf("step-%d", i+1), p.Name))
			}
			f.rec.ends(p.Name, time.Since(began), err)
			return err
		})
		if err != nil {
			f.say(nil, "Reports: %s", reports)
			if i+1 < len(steps) {
				return fmt.Errorf("step %d: %w, so the later steps were skipped", i+1, err)
			}
			return err
		}
	}
	for _, p := range active {
		if p.Port != 0 && unfit[p.Name] == nil && relay.Count(p.Name) == before[p.Name] {
			f.say(p, "WARNING: the app never used %s, so the backend did not see this phone's own IP", p.BackendURL())
		}
	}
	f.say(nil, "Reports: %s", reports)
	return nil
}

func errNoApp(p *Phone) error {
	kind := map[string]string{"ios": "iPhone app", "android": "Android app"}[p.Platform]
	if kind == "" {
		return errors.New("there is no website for this phone yet, so give one on the App page")
	}
	return fmt.Errorf("there is no %s for this phone yet, and no website either, so choose one on the App page", kind)
}

// flowEnv is what a script can use on this phone, for example ${USERNAME}.
func flowEnv(p *Phone) map[string]string {
	env := map[string]string{}
	for k, v := range p.Env {
		env[k] = v
	}
	env["BACKEND_URL"] = p.BackendURL()
	env["PHONE"] = p.Name
	env["PHONE_INDEX"] = fmt.Sprint(p.Index)
	env["PHONE_IP"] = p.IP.String()
	env["GROUP"] = p.Group
	env["ROLE"] = p.Role
	env["APP_ID"] = p.App.ID
	env["USERNAME"] = p.Account.Username
	env["PASSWORD"] = p.Account.Password
	return env
}

func (f *Fleet) play(ctx context.Context, p *Phone, flow, dir string) error {
	limit := time.Duration(f.c.Limits.ScriptMinutes) * time.Minute
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	late := fmt.Errorf("%s ran longer than %s and was stopped", scriptTitle(flow), limit)
	if checkCalled(flow) != nil || p.Engine == "web" || p.App.website() {
		text := ""
		if checkCalled(flow) == nil {
			data, err := os.ReadFile(flow)
			if err != nil {
				return err
			}
			text = string(data)
		}
		f.say(p, "playing %s", scriptTitle(flow))
		start := time.Now()
		err := f.byHand(ctx, p, flow, text)
		switch {
		case ctx.Err() == context.DeadlineExceeded:
			return late
		case ctx.Err() != nil:
			return errStopped
		case err != nil:
			return err
		}
		f.say(p, "passed %s in %s", scriptTitle(flow), time.Since(start).Round(time.Second))
		return nil
	}
	if f.live != nil {
		if err := f.live.free(ctx, p); err != nil {
			return err
		}
	}
	d := f.device(p)
	far, isFar := d.(*farDevice)
	id := ""
	if !isFar {
		var err error
		if id, err = d.ID(ctx, p); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f.say(p, "playing %s", filepath.Base(flow))
	start := time.Now()
	var err error
	if isFar {
		err = far.h.playFar(ctx, f, p, flow, dir, limit)
	} else {
		err = runPlayer(ctx, p, id, flow, dir, flowEnv(p), f.rec != nil && f.rec.pictures)
	}
	f.rec.player(p, flow, dir)
	if err != nil {
		logFile := filepath.Join(dir, "log.txt")
		if errors.Is(err, errLate) || ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("%w, see %s", late, logFile)
		}
		if ctx.Err() != nil {
			return errStopped
		}
		if d, ok := d.(interface {
			Healthy(context.Context, *Phone) error
		}); ok && errors.Is(d.Healthy(ctx, p), errClosed) {
			f.say(p, "%v", errClosed)
		}
		if _, played := os.Stat(logFile); played != nil {
			return err // it never came to playing
		}
		return fmt.Errorf("%s: %w, see %s", filepath.Base(flow), err, logFile)
	}
	f.say(p, "passed %s in %s", filepath.Base(flow), time.Since(start).Round(time.Second))
	return nil
}

var errLate = errors.New("the script took too long")

// runPlayer plays a script on a phone of this computer. What came of it lands in
// dir, with a log.
func runPlayer(ctx context.Context, p *Phone, id, flow, dir string, env map[string]string, pictures bool) error {
	if _, err := exec.LookPath("maestro-runner"); err != nil {
		return errors.New("maestro-runner is not installed: see README.md")
	}
	logf, err := os.Create(filepath.Join(dir, "log.txt"))
	if err != nil {
		return err
	}
	defer logf.Close()
	args := []string{"--platform", p.Platform, "--device", id, "--no-ansi", "test", "--output", dir, "--flatten"}
	if pictures {
		args = append(args, "--artifacts", "always")
	}
	cmd := exec.CommandContext(ctx, "maestro-runner")
	// It would tell its maker how it is used. What people test here stays here.
	cmd.Env = append(os.Environ(), "MAESTRO_RUNNER_NO_UPDATE_CHECK=1", "MAESTRO_RUNNER_NO_TELEMETRY=1", "DO_NOT_TRACK=1")
	// Pass names on the command line and values through the environment, so
	// passwords don't show up in the computer's process list.
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
		args = append(args, "-e", k)
	}
	cmd.Args = append(cmd.Args, append(args, flow)...)
	cmd.Stdout, cmd.Stderr = logf, logf
	// In its own process group, so Ctrl-C reaches it once, through Cancel. Two
	// interrupts would make it quit without cleaning up the phone.
	cmd.SysProcAttr = ownGroup()
	cmd.Cancel = func() error { return interrupt(cmd.Process) }
	cmd.WaitDelay = 15 * time.Second
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return errLate
	}
	return err
}

// scriptTitle is what people call a script or a check.
func scriptTitle(flow string) string {
	if c := checkCalled(flow); c != nil {
		return c.Name
	}
	return strings.TrimSuffix(filepath.Base(flow), ".yaml")
}
