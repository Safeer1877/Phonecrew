package main

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// On Windows, Phonecrew controls the phones of another computer. It runs none
// itself yet, so what only phones need answers errNoPhonesHere.
const runsPhones = false

var errNoPhonesHere = errors.New("phones can't run on Windows yet")

func outliving() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
}

func ownGroup() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

func lockFile(*os.File, bool) error                          { return errNoPhonesHere }
func askToEnd(int) error                                     { return errNoPhonesHere }
func endNow(int) error                                       { return errNoPhonesHere }
func freeDiskMB(string) (int, error)                         { return 0, errNoPhonesHere }
func readMemory(context.Context) (Memory, error)             { return Memory{}, errNoPhonesHere }
func cpuPercent(context.Context, time.Duration) (int, error) { return 0, errNoPhonesHere }
func commandLine(int) string                                 { return "" }
func keepAwake(context.Context)                              {}

// useTerminal lets Phonecrew write into the terminal it was started from.
// Windows gives a program without a window of its own no place to write to.
func useTerminal() {
	if _, err := os.Stdout.Stat(); err == nil {
		return // it goes to a file or another program
	}
	const parent = ^uintptr(0)
	if ok, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole").Call(parent); ok == 0 {
		return // opened by hand
	}
	if out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
		os.Stdout, os.Stderr = out, out
	}
}

// showLink opens an address in the person's browser.
func showLink(_ context.Context, link string) error {
	open, _ := windows.UTF16PtrFromString("open")
	what, err := windows.UTF16PtrFromString(link)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, open, what, nil, nil, windows.SW_SHOWNORMAL)
}

// showProblem says what went wrong in a window, to somebody who sees no terminal.
func showProblem(_ context.Context, problem error) error {
	title, _ := windows.UTF16PtrFromString("Phonecrew did not open")
	text, err := windows.UTF16PtrFromString(problem.Error())
	if err != nil {
		return err
	}
	_, err = windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
	return err
}
