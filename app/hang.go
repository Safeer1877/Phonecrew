package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Google's emulator sometimes hangs while it starts, and closes itself after 15
// seconds without saying where it hung. A Mac can tell what a program is doing
// at a moment, so Phonecrew asks that while the emulator hangs.

// hangWatch looks at an emulator until it is told to stop. Then it says in which
// functions it hung, innermost first, or nothing.
func (d *emulatorDevice) hangWatch(ctx context.Context, name string, n note) (stop func() string) {
	if _, err := exec.LookPath("sample"); err != nil { // only Macs have it
		return func() string { return "" }
	}
	ctx, cancel := context.WithCancel(ctx)
	found := make(chan string, 1)
	go func() {
		defer close(found)
		for answered := false; pause(ctx, hangEvery) == nil; {
			if consoleAnswers(ctx, n.port) {
				answered = true
				continue
			}
			if !answered { // it has not come that far yet
				continue
			}
			file := strings.TrimSuffix(d.logFile(name), ".log") + "-hangs.txt"
			if _, err := output(ctx, nil, "sample", strconv.Itoa(n.pid), "1", "-mayDie", "-file", file); err != nil {
				continue
			}
			if data, err := os.ReadFile(file); err == nil {
				if where := hangsIn(string(data)); where != "" {
					found <- fmt.Sprintf("%s (all of it is in %s)", where, file)
					return
				}
			}
		}
	}()
	return func() string {
		cancel()
		return <-found
	}
}

var hangEvery, consolePatience = 2 * time.Second, 3 * time.Second

// consoleAnswers tells whether the emulator's main loop runs, because that is
// what greets those who connect to its console.
func consoleAnswers(ctx context.Context, port int) bool {
	ctx, cancel := context.WithTimeout(ctx, consolePatience)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	conn.SetReadDeadline(deadline)
	_, err = conn.Read(make([]byte, 1))
	return err == nil
}

var (
	sampleThreadRE = regexp.MustCompile(`^\s+\d+ Thread_`)
	sampleCallRE   = regexp.MustCompile(`^([\s+!:|]*)\d+ (.+?)  \(in ([^)]+)\)`)
)

// hangsIn reads what the Mac's "sample" wrote: which functions the main loop and
// the main thread are in.
func hangsIn(sample string) string {
	var out []string
	lines := strings.Split(sample, "\n")
	for _, thread := range []string{"QEMU2 main loop", "com.apple.main-thread"} {
		i := slices.IndexFunc(lines, func(l string) bool { return sampleThreadRE.MatchString(l) && strings.Contains(l, thread) })
		if i < 0 {
			continue
		}
		var calls []string
		for depth := -1; i+1 < len(lines); i++ {
			call := sampleCallRE.FindStringSubmatch(lines[i+1])
			if call == nil || len(call[1]) <= depth { // the end of its first and longest branch
				break
			}
			depth = len(call[1])
			calls = append(calls, call[2]+" ("+call[3]+")")
		}
		if len(calls) == 0 {
			continue
		}
		slices.Reverse(calls)
		out = append(out, thread+": "+strings.Join(calls[:min(8, len(calls))], " < "))
	}
	return strings.Join(out, "; ")
}
