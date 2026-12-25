package main

import (
	"context"
	"encoding/binary"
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
