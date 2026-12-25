package main

import (
	"context"
	"errors"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Memory is how much room this computer has left.
type Memory struct {
	FreePercent int
	// SwapMB is memory the computer has moved to its much slower disk. When it
	// grows, the phones no longer really fit.
	SwapMB int
	// Tight means the Mac itself says that memory is running out.
	Tight bool
}

var (
	macFreeRE   = regexp.MustCompile(`free percentage:\s*(\d+)%`)
	macSwapRE   = regexp.MustCompile(`used = (\d+)(?:[.,]\d+)?M`)
	macLevelRE  = regexp.MustCompile(`pressure_level: (\d+)`)
	linuxMemRE  = regexp.MustCompile(`(?m)^(\w+):\s+(\d+) kB`)
	errNoMemory = errors.New("could not read this computer's memory")
)

func readMemory(ctx context.Context) (Memory, error) {
	if runtime.GOOS == "darwin" {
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
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return Memory{}, err
	}
	return parseLinuxMemory(string(data))
}

func parseMacMemory(pressure, swap string) (Memory, error) {
	free, used := macFreeRE.FindStringSubmatch(pressure), macSwapRE.FindStringSubmatch(swap)
	if free == nil || used == nil {
		return Memory{}, errNoMemory
	}
	percent, err := strconv.Atoi(free[1])
	if err != nil {
		return Memory{}, errNoMemory
	}
	mb, err := strconv.Atoi(used[1])
	if err != nil {
		return Memory{}, errNoMemory
	}
	level := macLevelRE.FindStringSubmatch(swap) // 1 is normal, 2 a warning, 4 critical
	return Memory{FreePercent: percent, SwapMB: mb, Tight: level != nil && level[1] != "1"}, nil
}

func parseLinuxMemory(info string) (Memory, error) {
	kb := map[string]int{}
	for _, m := range linuxMemRE.FindAllStringSubmatch(info, -1) {
		kb[m[1]], _ = strconv.Atoi(m[2])
	}
	if kb["MemTotal"] == 0 {
		return Memory{}, errNoMemory
	}
	return Memory{
		FreePercent: kb["MemAvailable"] * 100 / kb["MemTotal"],
		SwapMB:      (kb["SwapTotal"] - kb["SwapFree"]) / 1024,
	}, nil
}

var (
	macIdleRE  = regexp.MustCompile(`([\d.]+)% idle`)
	linuxCPURE = regexp.MustCompile(`(?m)^cpu +(.*)$`)
	errNoCPU   = errors.New("could not read how busy the processor is")
)

// cpuPercent measures for a while how busy the whole processor is.
func cpuPercent(ctx context.Context, during time.Duration) (int, error) {
	if runtime.GOOS == "darwin" {
		// The first sample of top covers the time since the Mac was switched on.
		out, err := output(ctx, nil, "top", "-l", "2", "-n", "0", "-s", strconv.Itoa(int(during.Seconds())))
		if err != nil {
			return 0, err
		}
		return parseMacCPU(out)
	}
	busy, total, err := linuxCPU()
	if err != nil {
		return 0, err
	}
	if err := pause(ctx, during); err != nil {
		return 0, err
	}
	busy2, total2, err := linuxCPU()
	if err != nil || total2 <= total {
		return 0, errNoCPU
	}
	return (busy2 - busy) * 100 / (total2 - total), nil
}

func parseMacCPU(out string) (int, error) {
	samples := macIdleRE.FindAllStringSubmatch(out, -1)
	if len(samples) < 2 {
		return 0, errNoCPU
	}
	idle, err := strconv.ParseFloat(samples[len(samples)-1][1], 64)
	return int(100 - idle + 0.5), err
}

func linuxCPU() (busy, total int, err error) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, err
	}
	line := linuxCPURE.FindStringSubmatch(string(data))
	if line == nil {
		return 0, 0, errNoCPU
	}
	for i, field := range strings.Fields(line[1]) {
		n, _ := strconv.Atoi(field)
		if i >= 8 { // guest time is already part of user time
			break
		}
		total += n
		if i != 3 && i != 4 { // idle, and waiting for the disk
			busy += n
		}
	}
	return busy, total, nil
}
