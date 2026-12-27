package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// SpeedRow is how the computer and the phones did with so many phones on.
type SpeedRow struct {
	Phones     int    `json:"phones"`
	All        bool   `json:"all"` // every phone was used at once, not only one
	FreeMemory int    `json:"free_memory"`
	SwapMB     int    `json:"swap_mb"` // moved to disk since the test began
	CPU        int    `json:"cpu"`     // percent of the whole processor
	DiskMB     int    `json:"disk_mb"` // used since the test began
	ResponseMS int    `json:"response_ms"`
	FPS        int    `json:"fps"`
	Verdict    string `json:"verdict"`
}

// SpeedResult sums up the speed test in words.
type SpeedResult struct {
	Headline string `json:"headline"`
	Note     string `json:"note"` // why the test ended, and which phones it left out
}

// A tap that answers within about 150 ms feels immediate, and from about 24
// pictures a second on, movement looks smooth.
func verdict(response time.Duration, fps int) string {
	switch {
	case response <= 150*time.Millisecond && fps >= 24:
		return "smooth"
	case response <= 350*time.Millisecond && fps >= 12:
		return "usable"
	}
	return "slow"
}

// How long phones get to calm down before they are measured, how long the
// processor is watched, and how long the picture must stand still before a
// finger touches it.
var settle, watchCPU, restHome = 15 * time.Second, 2 * time.Second, time.Second

// SpeedTest adds phones one at a time and measures after each: how much room
// is left, and how fast one phone answers a finger. It stops before the
// computer runs out of memory, or when the phone in use gets slow. At the end
// it uses all phones at once.
func (s *Server) SpeedTest(ctx context.Context, f *Fleet, phones []*Phone) error {
	ctx = batch(ctx)
	s.mu.Lock()
	s.speed, s.speedNote = nil, ""
	s.mu.Unlock()
	start, err := f.memory(ctx)
	if err != nil {
		return err
	}
	diskStart, err := freeDiskMB(f.c.dir)
	if err != nil {
		return err
	}
	measure := func(on []*Phone, all bool) (SpeedRow, error) {
		used := on[:1]
		if all {
			used = on
			for _, p := range on { // all awake before the processor is watched
				done, err := f.device(p).Use(ctx, p)
				if err != nil {
					return SpeedRow{}, fmt.Errorf("%s: %w", p.Name, err)
				}
				defer done()
			}
		} else if *f.c.Android.SleepAfterMinutes > 0 { // as they would be after a while
			if _, err := f.Sleep(ctx, on[1:], 0); err != nil {
				return SpeedRow{}, err
			}
		}
		cpu, err := cpuPercent(ctx, watchCPU)
		if err != nil {
			return SpeedRow{}, err
		}
		response, fps, err := s.feelAll(ctx, used)
		if err != nil {
			return SpeedRow{}, err
		}
		m, err := f.memory(ctx)
		if err != nil {
			return SpeedRow{}, err
		}
		disk, err := freeDiskMB(f.c.dir)
		if err != nil {
			return SpeedRow{}, err
		}
		free := m.FreePercent
		for _, h := range f.others.list() { // it is the fullest computer that sets the limit
			if g := h.gauge(); slices.ContainsFunc(on, func(p *Phone) bool { return f.home(p) == h.id }) && g.MemoryMB > 0 {
				free, cpu = min(free, g.Free), max(cpu, g.CPU)
			}
		}
		row := SpeedRow{Phones: len(on), All: all, FreeMemory: free, SwapMB: max(0, m.SwapMB-start.SwapMB), CPU: cpu,
			DiskMB: max(0, diskStart-disk), ResponseMS: int(response.Milliseconds()), FPS: fps, Verdict: verdict(response, fps)}
		s.mu.Lock()
		s.speed = append(s.speed, row)
		s.mu.Unlock()
		f.say(nil, "%s", row)
		return row, nil
	}

	var on []*Phone
	var missing []string
	var problem error
	why := ""
	// Phones that are on already use the computer from the start, so they are
	// measured together and not as if they came one by one.
	s.refresh()
	_, running := s.phonesIn(On, Asleep)
	for _, p := range phones {
		if !slices.ContainsFunc(running, func(r *Phone) bool { return r.Name == p.Name }) {
			continue
		}
		if err := f.bring(ctx, p); err != nil {
			return err
		}
		on = append(on, p)
	}
	if len(on) > 1 {
		f.say(nil, "%s are on already, so the test begins with them. To see every number, switch them off first.", countOf(len(on)))
	}
	if len(on) > 0 {
		if _, err := measure(on, false); err != nil {
			return err
		}
	}
	for _, p := range phones {
		if slices.Contains(on, p) {
			continue
		}
		f.say(p, "adding it as phone %d", len(on)+1)
		err := f.settle(ctx, []*Phone{p})[p]
		if err == nil {
			err = f.bring(ctx, p)
		}
		if errors.Is(err, errLowMemory) {
			why = "Stopped: another phone would not fit in memory."
			break
		} else if err == nil && !p.App.none() {
			err = f.launch(ctx, p)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil { // the others can still be measured
			f.say(p, "FAILED: %v", err)
			missing, problem = append(missing, p.Name), err
			continue
		}
		on = append(on, p)
		s.refresh()
		if err := pause(ctx, settle); err != nil {
			return err
		}
		row, err := measure(on, false)
		if err != nil {
			return err
		}
		if row.SwapMB > maxSwapGrowthMB {
			why = "Stopped: the computer began to move memory to its slow disk."
			break
		}
		if row.Verdict == "slow" {
			why = "Stopped: the phone in use became slow."
			break
		}
	}
	if len(on) > 1 {
		if _, err := measure(on, true); err != nil {
			return err
		}
	}
	switch {
	case len(on) == 0 && problem != nil:
		return fmt.Errorf("no phone could be measured: %w", problem)
	case why == "" && missing == nil:
		why = "All phones in the setup fit. Add more phones to find the limit."
	case why == "":
		why = "The limit is still open: " + strings.Join(missing, ", ") + " did not start, so this computer was not tested with more phones."
	case missing != nil:
		why += " " + strings.Join(missing, ", ") + " did not start and were not measured."
	}
	if !f.others.none() {
		why += " The phones are on several computers, and processor and memory are those of the busiest one."
	}
	s.mu.Lock()
	s.speedNote = why
	s.mu.Unlock()
	result := s.speedResult()
	f.say(nil, "Result: %s. %s", result.Headline, result.Note)
	return nil
}

// maxSwapGrowthMB allows for other programs being moved to disk, which is
// harmless, before the phones themselves are.
const maxSwapGrowthMB = 2048

func (r SpeedRow) String() string {
	who := "one in use"
	if r.All {
		who = "all in use"
	}
	return fmt.Sprintf("%d on, %s: %s, answers in %d ms, %d pictures a second, processor %d%%, %d%% memory free, disk +%d MB, swap +%d MB",
		r.Phones, who, r.Verdict, r.ResponseMS, r.FPS, r.CPU, r.FreeMemory, r.DiskMB, r.SwapMB)
}

func (s *Server) speedResult() SpeedResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	return SpeedResult{speedHeadline(s.speed), s.speedNote}
}

// speedHeadline never takes the number of phones that happened to be tested for
// the most that the computer can do.
func speedHeadline(rows []SpeedRow) string {
	smooth, limit, together := 0, false, ""
	for _, r := range rows {
		switch {
		case r.All:
			together = fmt.Sprintf(", and %s with all of them used at the same moment", r.Verdict)
		case r.Verdict == "smooth" && r.SwapMB <= maxSwapGrowthMB:
			smooth = max(smooth, r.Phones)
		default:
			limit = true
		}
	}
	switch {
	case len(rows) == 0:
		return ""
	case smooth == 0:
		return "Not smooth yet"
	case limit:
		return fmt.Sprintf("Smooth with up to %s%s", countOf(smooth), together)
	}
	return fmt.Sprintf("Smooth with %s%s", countOf(smooth), together)
}

func countOf(phones int) string {
	if phones == 1 {
		return "1 phone"
	}
	return fmt.Sprintf("%d phones", phones)
}

// feelAll uses phones at the same moment and reports the slowest.
func (s *Server) feelAll(ctx context.Context, phones []*Phone) (response time.Duration, fps int, err error) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	fps = -1
	for _, p := range phones {
		wg.Go(func() {
			r, n, ferr := s.feel(ctx, p)
			mu.Lock()
			defer mu.Unlock()
			if ferr != nil {
				err = errors.Join(err, fmt.Errorf("%s: %w", p.Name, ferr))
				return
			}
			response = max(response, r)
			if fps < 0 || n < fps {
				fps = n
			}
		})
	}
	wg.Wait()
	return response, fps, err
}

// feel goes to the home screen and drags a finger over it for a second. It
// measures how long the picture takes to follow, as seen from this computer,
// and how many pictures arrive while the finger moves.
func (s *Server) feel(ctx context.Context, p *Phone) (time.Duration, int, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	sess, release, err := s.live.open(ctx, p.Name)
	if err != nil {
		return 0, 0, err
	}
	defer release()
	if err := sess.Press(ctx, device.Home); err != nil {
		return 0, 0, err
	}
	stream, err := sess.OpenStream(ctx, device.StreamOptions{Bitrate: 2_000_000, Scale: 0.45, KeyInterval: 10 * time.Second})
	if err != nil {
		return 0, 0, err
	}
	defer stream.Close()
	var mu sync.Mutex
	var frames []device.Frame
	go func() {
		for f := range stream.Frames() {
			mu.Lock()
			frames = append(frames, f)
			mu.Unlock()
		}
	}()
	still, err := rest(ctx, func() []device.Frame {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(frames)
	})
	if err != nil {
		return 0, 0, err
	}

	// iPhones move their home screen sideways, Android opens its list of apps
	// upwards. Both follow the finger.
	at := func(part float64) device.Touch { return device.Touch{X: 0.8 - 0.6*part, Y: 0.5} }
	if p.Platform == "android" {
		at = func(part float64) device.Touch { return device.Touch{X: 0.5, Y: 0.8 - 0.6*part} }
	}
	began := time.Now()
	touch := func(phase device.Phase, part float64) error {
		t := at(part)
		t.Phase = phase
		return sess.Touch(ctx, t)
	}
	if err := touch(device.Down, 0); err != nil {
		return 0, 0, err
	}
	const long = time.Second
	for ctx.Err() == nil && time.Since(began) < long {
		part := float64(time.Since(began)) / float64(long)
		if err := touch(device.Move, 1-abs(1-2*part)); err != nil { // there and back
			return 0, 0, err
		}
		time.Sleep(8 * time.Millisecond)
	}
	if err := touch(device.Up, 0); err != nil {
		return 0, 0, err
	}
	pause(ctx, 500*time.Millisecond) // slow frames may still be on their way
	if err := stream.Err(); err != nil {
		return 0, 0, err
	}
	mu.Lock()
	defer mu.Unlock()
	response, fps := followed(frames, still, began, long)
	sess.Press(ctx, device.Home) // the finger may have opened another page
	if fps == 0 {
		return 0, 0, errors.New("the picture did not follow the finger")
	}
	return response, fps, nil
}

// rest waits until the picture stands still. Phones send a new picture only when
// something changes. If something on the screen keeps moving, rest gives up
// waiting and tells how large those small changes are.
func rest(ctx context.Context, seen func() []device.Frame) (still int, err error) {
	for opened := time.Now(); ; {
		if err := pause(ctx, restHome/10); err != nil {
			return 0, err
		}
		frames, late := seen(), time.Since(opened) > 10*restHome
		switch {
		case len(frames) == 0 && late:
			return 0, errors.New("no picture came from the phone")
		case len(frames) == 0:
		case time.Since(frames[len(frames)-1].At) >= restHome:
			return 0, nil
		case late:
			return stillSize(frames, time.Now().Add(-restHome)), nil
		}
	}
}

func abs[T int | int32 | float64](n T) T { return max(n, -n) }

// stillSize is the size of the largest frame that arrived after a moment, when
// nothing moved.
func stillSize(frames []device.Frame, after time.Time) int {
	size := 0
	for _, f := range frames {
		if !f.Key && f.At.After(after) {
			size = max(size, len(f.Data))
		}
	}
	return size
}

// followed finds the first frame that shows movement after the finger came
// down, and counts such frames per second from there on.
func followed(frames []device.Frame, still int, began time.Time, long time.Duration) (response time.Duration, fps int) {
	moving := slices.DeleteFunc(slices.Clone(frames), func(f device.Frame) bool {
		return f.Key || f.At.Before(began) || f.At.After(began.Add(long)) || len(f.Data) <= still*3/2
	})
	if len(moving) == 0 {
		return 0, 0
	}
	response = moving[0].At.Sub(began)
	rest := long - response
	if rest < 100*time.Millisecond {
		return response, 1
	}
	return response, int(float64(len(moving)) / rest.Seconds())
}
