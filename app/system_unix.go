//go:build unix

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

// What a Mac and Linux do in the same way, and Windows in another. The other
// half is in system_windows.go.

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
	if pid <= 1 {
		return nil
	}
	target := pid
	pgid, err := syscall.Getpgid(pid)
	if ((err == nil && pgid == pid) || errors.Is(err, syscall.ESRCH)) && pid != syscall.Getpgrp() {
		target = -pid
	}
	if err := syscall.Kill(target, s); err != nil && !errors.Is(err, syscall.ESRCH) {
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

// interrupt asks a program that Phonecrew started to stop, and to clean up first.
func interrupt(p *os.Process) error {
	if p == nil {
		return nil
	}
	return send(p.Pid, syscall.SIGINT)
}

// portTaken tells whether another program has the port.
func portTaken(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }

// The mode of a file says all there is to say about who may read it.
func onlyMine(string) error { return nil }

// useTerminal, movesLate and hideWindows are needed on Windows only.
func useTerminal()              {}
func movesLate(error) bool      { return false }
func hideWindows(cmd *exec.Cmd) { cmd.SysProcAttr = outliving() }

// copyFolder copies a folder without using space for it where the file system
// can do that, as every Mac's can.
func copyFolder(ctx context.Context, from, to string) error {
	light := []string{"-R", "--reflink=auto", from, to}
	if runtime.GOOS == "darwin" {
		light = []string{"-c", "-R", from, to}
	}
	if _, err := output(ctx, nil, "cp", light...); err == nil || ctx.Err() != nil {
		return ctx.Err()
	}
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	_, err := output(ctx, nil, "cp", "-R", from, to)
	return err
}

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
