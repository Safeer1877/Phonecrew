package main

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var linuxMemRE = regexp.MustCompile(`(?m)^(\w+):\s+(\d+) kB`)

func readMemory(context.Context) (Memory, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return Memory{}, err
	}
	kb := map[string]int{}
	for _, m := range linuxMemRE.FindAllStringSubmatch(string(data), -1) {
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

// cpuPercent measures for a while how busy the whole processor is.
func cpuPercent(ctx context.Context, during time.Duration) (int, error) {
	busy, total, err := cpuTimes()
	if err != nil {
		return 0, err
	}
	if err := pause(ctx, during); err != nil {
		return 0, err
	}
	busy2, total2, err := cpuTimes()
	if err != nil || total2 <= total {
		return 0, errNoCPU
	}
	return (busy2 - busy) * 100 / (total2 - total), nil
}

var linuxCPURE = regexp.MustCompile(`(?m)^cpu +(.*)$`)

func cpuTimes() (busy, total int, err error) {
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

// commandLine is what a process was started with, each word followed by a zero
// byte. It is empty when there is no such process.
func commandLine(pid int) string {
	data, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	return string(data)
}

// keepAwake is needed on a Mac only.
func keepAwake(context.Context) {}
