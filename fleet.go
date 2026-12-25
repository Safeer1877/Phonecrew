package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Fleet runs commands on many phones at once.
type Fleet struct {
	c   *Config
	mu  sync.Mutex
	out io.Writer

	memory func(context.Context) (Memory, error)
	settle time.Duration // how long capacity waits before measuring
}

func NewFleet(c *Config, out io.Writer) *Fleet {
	return &Fleet{c: c, out: out, memory: readMemory, settle: 10 * time.Second}
}

func (f *Fleet) say(p *Phone, format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fmt.Fprintf(f.out, "%-20s %s\n", p.Name, fmt.Sprintf(format, args...))
}

// each runs do on every phone, at most limit at a time (0 = all at once). One
// phone failing doesn't stop the others.
func (f *Fleet) each(ctx context.Context, phones []*Phone, limit int, do func(*Phone) error) error {
	if limit < 1 || limit > len(phones) {
		limit = len(phones)
	}
	slots := make(chan struct{}, limit)
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := 0
	for _, p := range phones {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			if err := do(p); err != nil {
				f.say(p, "FAILED: %v", err)
				mu.Lock()
				failed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d phones failed", failed, len(phones))
	}
	return nil
}

var errLowMemory = errors.New("not started, this computer is low on memory")

func (f *Fleet) checkMemory(ctx context.Context) error {
	limit := *f.c.Limits.MinFreePercent
	if limit == 0 {
		return nil
	}
	m, err := f.memory(ctx)
	if err != nil {
		return fmt.Errorf("%w (set limits.min_free_percent: 0 to skip this check)", err)
	}
	if m.FreePercent < limit {
		return fmt.Errorf("%w (%d%% free, limit %d%%)", errLowMemory, m.FreePercent, limit)
	}
	return nil
}

// bringLimit covers creating, starting and installing. Without it, one stuck
// phone would hold up the whole fleet forever.
const bringLimit = 15 * time.Minute

// bring starts one phone and installs its app.
func (f *Fleet) bring(ctx context.Context, p *Phone) error {
	ctx, cancel := context.WithTimeout(ctx, bringLimit)
	defer cancel()
	d := f.c.device(p)
	if _, err := d.ID(ctx, p); errors.Is(err, errNotRunning) {
		if err := f.checkMemory(ctx); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if err := d.Up(ctx, p); err != nil {
		return err
	}
	if p.App.Path == "" {
		return nil
	}
	return d.Install(ctx, p)
}

func (f *Fleet) Up(ctx context.Context, phones []*Phone) error {
	return f.each(ctx, phones, f.c.Limits.BootTogether, func(p *Phone) error {
		start := time.Now()
		if err := f.bring(ctx, p); err != nil {
			return err
		}
		f.say(p, "ready in %s", time.Since(start).Round(time.Second))
		return nil
	})
}

func (f *Fleet) Down(ctx context.Context, phones []*Phone, erase bool) error {
	return f.each(ctx, phones, 4, func(p *Phone) error {
		if err := f.c.device(p).Down(ctx, p, erase); err != nil {
			return err
		}
		if erase {
			f.say(p, "off and erased")
		} else {
			f.say(p, "off")
		}
		return nil
	})
}

func (f *Fleet) Status(ctx context.Context, phones []*Phone) error {
	for _, p := range phones {
		if !p.IP.IsValid() {
			f.say(p, "%-8s no longer in the fleet file, `phonecrew down --erase` removes it", p.Platform)
			continue
		}
		state := "running"
		if _, err := f.c.device(p).ID(ctx, p); errors.Is(err, errNotRunning) {
			state = "off"
		} else if err != nil {
			state = err.Error()
		}
		f.say(p, "%-8s %-15s %-22s %s", p.Platform, p.IP, p.BackendURL(), state)
	}
	return ctx.Err()
}

// maxSwapGrowthMB allows for other programs being moved to disk, which is
// harmless, before the phones themselves are.
const maxSwapGrowthMB = 2048

// Capacity adds phones one at a time, with the app open on each, until memory
// runs low. It answers "how many fit on this computer?".
func (f *Fleet) Capacity(ctx context.Context, phones []*Phone) error {
	start, err := f.memory(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(f.out, "%d%% of memory is free before the first phone\n", start.FreePercent)
	fit := 0
	for _, p := range phones {
		err := f.bring(ctx, p)
		if errors.Is(err, errLowMemory) {
			break
		}
		if err != nil {
			return fmt.Errorf("%s: %w", p.Name, err)
		}
		if err := f.c.device(p).Launch(ctx, p); err != nil {
			return fmt.Errorf("%s: %w", p.Name, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(f.settle):
		}
		now, err := f.memory(ctx)
		if err != nil {
			return err
		}
		if now.FreePercent < *f.c.Limits.MinFreePercent {
			f.say(p, "running, but only %d%% of memory is left", now.FreePercent)
			break
		}
		if grown := now.SwapMB - start.SwapMB; grown > maxSwapGrowthMB {
			f.say(p, "running, but the computer moved %d MB to disk to make room", grown)
			break
		}
		fit++
		f.say(p, "running, %d%% of memory free", now.FreePercent)
	}
	if fit == len(phones) {
		fmt.Fprintf(f.out, "All %d phones fit. Raise the counts in the fleet file to find the limit.\n", fit)
	} else {
		fmt.Fprintf(f.out, "%d phones fit with the app open.\n", fit)
	}
	fmt.Fprintln(f.out, "They are still running. Close them with: phonecrew down")
	return nil
}

// job is one phone running one script.
type job struct {
	phone *Phone
	flow  string
}

// plan works out the steps to run: a named scenario, one flow for everyone, or
// each group's own flow.
func (f *Fleet) plan(phones []*Phone, scenario, flow string) ([][]job, error) {
	if scenario == "" {
		var step []job
		for _, p := range phones {
			file := flow
			if file == "" {
				file = p.Flow
			}
			if file == "" {
				return nil, fmt.Errorf("group %s has no flow, add one or use --flow", p.Group)
			}
			step = append(step, job{p, file})
		}
		return [][]job{step}, checkFlows(step)
	}
	steps, ok := f.c.Scenarios[scenario]
	if !ok {
		var names []string
		for n := range f.c.Scenarios {
			names = append(names, n)
		}
		sort.Strings(names)
		return nil, fmt.Errorf("no scenario is called %q (known: %s)", scenario, strings.Join(names, ", "))
	}
	if flow != "" {
		return nil, errors.New("use a scenario or --flow, not both")
	}
	var out [][]job
	for i, s := range steps {
		var step []job
		for _, p := range phones {
			if file := s[p.Group]; file != "" {
				step = append(step, job{p, f.c.path(file)})
			}
		}
		if len(step) == 0 {
			fmt.Fprintf(f.out, "Leaving out step %d of %s: none of the chosen phones take part\n", i+1, scenario)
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

func checkFlows(step []job) error {
	for _, j := range step {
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
	err = f.each(ctx, active, 4, func(p *Phone) error { return f.c.device(p).Connect(ctx, p) })
	if err != nil {
		return err
	}
	relay, err := StartRelay(f.c, active)
	if err != nil {
		return err
	}
	defer relay.Close()

	reports := filepath.Join(f.c.dir, ".phonecrew", "reports", time.Now().Format("2006-01-02_15-04-05"))
	for i, step := range steps {
		if len(steps) > 1 {
			fmt.Fprintf(f.out, "Step %d of %d\n", i+1, len(steps))
		}
		flows := map[string]string{}
		var who []*Phone
		for _, j := range step {
			flows[j.phone.Name] = j.flow
			who = append(who, j.phone)
		}
		err := f.each(ctx, who, f.c.Limits.RunTogether, func(p *Phone) error {
			return f.play(ctx, p, flows[p.Name], filepath.Join(reports, fmt.Sprintf("step-%d", i+1), p.Name))
		})
		if err != nil {
			fmt.Fprintf(f.out, "Reports: %s\n", reports)
			if i+1 < len(steps) {
				return fmt.Errorf("step %d: %w, so the later steps were skipped", i+1, err)
			}
			return err
		}
	}
	for _, p := range active {
		if relay.Count(p.Name) == 0 {
			f.say(p, "WARNING: the app never used %s, so the backend did not see this phone's own IP", p.BackendURL())
		}
	}
	fmt.Fprintf(f.out, "Reports: %s\n", reports)
	return nil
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
	id, err := f.c.device(p).ID(ctx, p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	logFile := filepath.Join(dir, "log.txt")
	logf, err := os.Create(logFile)
	if err != nil {
		return err
	}
	defer logf.Close()

	args := []string{"--platform", p.Platform, "--device", id, "--no-ansi", "test", "--output", dir, "--flatten"}
	cmd := exec.CommandContext(ctx, "maestro-runner")
	cmd.Env = append(os.Environ(), "MAESTRO_RUNNER_NO_UPDATE_CHECK=1")
	// Pass names on the command line and values through the environment, so
	// passwords don't show up in the computer's process list.
	for k, v := range flowEnv(p) {
		cmd.Env = append(cmd.Env, k+"="+v)
		args = append(args, "-e", k)
	}
	cmd.Args = append(cmd.Args, append(args, flow)...)
	cmd.Stdout, cmd.Stderr = logf, logf
	// In its own process group, so Ctrl-C reaches it once, through Cancel. Two
	// interrupts would make it quit without cleaning up the phone.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGINT) }
	cmd.WaitDelay = 15 * time.Second

	start := time.Now()
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("%s ran longer than %s and was stopped, see %s", filepath.Base(flow), limit, logFile)
		}
		if ctx.Err() != nil {
			return errors.New("stopped")
		}
		if errors.Is(err, exec.ErrNotFound) {
			return errors.New("maestro-runner is not installed: see README.md")
		}
		return fmt.Errorf("%s: %w, see %s", filepath.Base(flow), err, logFile)
	}
	f.say(p, "passed %s in %s", filepath.Base(flow), time.Since(start).Round(time.Second))
	return nil
}
