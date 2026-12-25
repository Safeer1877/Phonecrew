package main

import (
	"context"
	"errors"
	"os"
	"regexp"
	"runtime"
	"strconv"
)

// Memory is how much room this computer has left.
type Memory struct {
	FreePercent int
	// SwapMB is memory the computer has moved to its much slower disk. When it
	// grows, the phones no longer really fit.
	SwapMB int
}

var (
	macFreeRE   = regexp.MustCompile(`free percentage:\s*(\d+)%`)
	macSwapRE   = regexp.MustCompile(`used = (\d+)(?:[.,]\d+)?M`)
	linuxMemRE  = regexp.MustCompile(`(?m)^(\w+):\s+(\d+) kB`)
	errNoMemory = errors.New("could not read this computer's memory")
)

func readMemory(ctx context.Context) (Memory, error) {
	if runtime.GOOS == "darwin" {
		pressure, err := output(ctx, nil, "memory_pressure", "-Q")
		if err != nil {
			return Memory{}, err
		}
		swap, err := output(ctx, nil, "sysctl", "-n", "vm.swapusage")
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
	return Memory{FreePercent: percent, SwapMB: mb}, nil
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
