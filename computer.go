package main

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"time"
)

// Memory is how much room this computer has left.
type Memory struct {
	FreePercent int
	// SwapMB is memory the computer has moved to its much slower disk. When it
	// grows, the phones no longer really fit.
	SwapMB   int
	Pressure Pressure
}

// Pressure is how the Mac itself judges its memory, the colour in Activity
// Monitor.
type Pressure int

const (
	calm   Pressure = 1 // green
	filled Pressure = 2 // yellow: usual on a Mac with many apps open, and it still copes
	urgent Pressure = 4 // red: about to run out
)

var (
	errLocked   = errors.New("somebody else has this file")
	errNoCPU    = errors.New("could not read how busy the processor is")
	errNoMemory = errors.New("could not read this computer's memory")

	macFreeRE  = regexp.MustCompile(`free percentage:\s*(\d+)%`)
	macSwapRE  = regexp.MustCompile(`used = (\d+)(?:[.,]\d+)?M`)
	macLevelRE = regexp.MustCompile(`pressure_level: (\d+)`)
	macIdleRE  = regexp.MustCompile(`([\d.]+)% idle`)
)

// parseMacMemory reads what memory_pressure and sysctl print.
func parseMacMemory(pressure, swap string) (Memory, error) {
	free, used := macFreeRE.FindStringSubmatch(pressure), macSwapRE.FindStringSubmatch(swap)
	if free == nil || used == nil {
		return Memory{}, errNoMemory
	}
	percent, perr := strconv.Atoi(free[1])
	mb, serr := strconv.Atoi(used[1])
	if perr != nil || serr != nil {
		return Memory{}, errNoMemory
	}
	m := Memory{FreePercent: percent, SwapMB: mb}
	if level := macLevelRE.FindStringSubmatch(swap); level != nil {
		n, _ := strconv.Atoi(level[1])
		m.Pressure = Pressure(n)
	}
	return m, nil
}

// parseMacCPU reads the last sample that top printed.
func parseMacCPU(out string) (int, error) {
	samples := macIdleRE.FindAllStringSubmatch(out, -1)
	if len(samples) < 2 {
		return 0, errNoCPU
	}
	idle, err := strconv.ParseFloat(samples[len(samples)-1][1], 64)
	return int(100 - idle + 0.5), err
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
