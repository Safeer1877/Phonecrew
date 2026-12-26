//go:build unix

package main

import (
	"context"
	"errors"
	"os"
	"runtime"
	"syscall"
)

// What a Mac and Linux do in the same way, and Windows in another. The other
// half is in system_windows.go.

// runsPhones is false where Phonecrew can only control another computer.
const runsPhones = true

// outliving lets a program go on after Phonecrew, and ownGroup keeps a Ctrl-C
// in the terminal away from it.
func outliving() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
func ownGroup() *syscall.SysProcAttr  { return &syscall.SysProcAttr{Setpgid: true} }

// lockFile takes a file until it is closed: shared with others, or alone. It
// doesn't wait: errLocked means that somebody else has it.
func lockFile(f *os.File, alone bool) error {
	how := syscall.LOCK_SH
	if alone {
		how = syscall.LOCK_EX
	}
	err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB)
	if err == syscall.EWOULDBLOCK {
		return errLocked
	}
	return err
}

// askToEnd lets a process clean up first, endNow does not. A process that is
// already gone is fine.
func askToEnd(pid int) error { return send(pid, syscall.SIGTERM) }
func endNow(pid int) error   { return send(pid, syscall.SIGKILL) }

func send(pid int, s syscall.Signal) error {
	if err := syscall.Kill(pid, s); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

func freeDiskMB(dir string) (int, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int(st.Bavail * uint64(st.Bsize) / (1 << 20)), nil
}

// useTerminal is needed on Windows only.
func useTerminal() {}

// showLink opens an address in the person's browser.
func showLink(ctx context.Context, link string) error {
	if runtime.GOOS == "darwin" {
		return run(ctx, "open", link)
	}
	return run(ctx, "xdg-open", link)
}

// showProblem says what went wrong in a window, to somebody who sees no terminal.
func showProblem(ctx context.Context, problem error) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	const script = `on run words
		display alert "Phonecrew did not open" message (item 1 of words) as critical
	end run`
	return run(ctx, "osascript", "-e", script, problem.Error())
}
