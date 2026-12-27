package main

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// readMemory asks the Mac directly, because it is read every few seconds. If a
// new macOS stops answering that way, Apple's own programs still do.
func readMemory(ctx context.Context) (Memory, error) {
	if m, err := askKernel(); err == nil {
		return m, nil
	}
	pressure, err := output(ctx, nil, "memory_pressure", "-Q")
	if err != nil {
		return Memory{}, err
	}
	swap, err := output(ctx, nil, "sysctl", "vm.swapusage", "kern.memorystatus_vm_pressure_level")
	if err != nil {
		return Memory{}, err
	}
	return parseMacMemory(pressure, swap)
}

func askKernel() (Memory, error) {
	free, err := unix.SysctlUint32("kern.memorystatus_level")
	if err != nil {
		return Memory{}, err
	}
	swap, err := unix.SysctlRaw("vm.swapusage") // struct xsw_usage: total, free and used bytes, 64 bits each
	if err != nil {
		return Memory{}, err
	}
	level, err := unix.SysctlUint32("kern.memorystatus_vm_pressure_level")
	if err != nil {
		return Memory{}, err
	}
	if free == 0 || free > 100 || len(swap) < 24 {
		return Memory{}, errNoMemory
	}
	return Memory{FreePercent: int(free), SwapMB: int(binary.LittleEndian.Uint64(swap[16:]) >> 20), Pressure: Pressure(level)}, nil
}

// cpuPercent measures for a while how busy the whole processor is.
func cpuPercent(ctx context.Context, during time.Duration) (int, error) {
	// The first sample of top covers the time since the Mac was switched on.
	out, err := output(ctx, nil, "top", "-l", "2", "-n", "0", "-s", strconv.Itoa(int(during.Seconds())))
	if err != nil {
		return 0, err
	}
	return parseMacCPU(out)
}

// commandLine is what a process was started with, each word followed by a zero
// byte. It is empty when there is no such process.
func commandLine(pid int) string {
	if raw, err := unix.SysctlRaw("kern.procargs2", pid); err == nil && len(raw) > 0 {
		return string(raw)
	}
	if syscall.Kill(pid, 0) == syscall.ESRCH {
		return ""
	}
	out, _ := exec.Command("ps", "-ww", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	return strings.Join(strings.Fields(string(out)), "\x00") + "\x00"
}

// keepAwake keeps the Mac from falling asleep in the middle of a job.
func keepAwake(ctx context.Context) {
	cmd := exec.CommandContext(ctx, "caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

func totalMemoryMB() int {
	size, _ := unix.SysctlUint64("hw.memsize")
	return int(size >> 20)
}

// chooseFile opens the Mac's own window for files.
func chooseFile(ctx context.Context, platform string) (string, error) {
	script := `POSIX path of (choose file with prompt "Choose the simulator build of your iPhone app (.app)" of type {"com.apple.application-bundle"})`
	if platform == "android" {
		script = `POSIX path of (choose file with prompt "Choose your Android app (.apk)" of type {"apk"})`
	}
	out, err := output(ctx, nil, "osascript", "-e", "activate", "-e", script)
	if err != nil && strings.Contains(err.Error(), "-128") { // Cancel
		return "", nil
	}
	return out, err
}

// noVirtual has nothing to add: every Mac that Phonecrew runs on can do it.
func noVirtual() (why string, fixable bool) { return "", false }

func switchOnVirtual() error { return errors.New("there is nothing to switch on, on a Mac") }
