package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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

// keepAwake keeps a laptop from falling asleep in the middle of a job, on the
// many Linux systems where systemd decides about that.
func keepAwake(ctx context.Context) {
	cmd := exec.CommandContext(ctx, "systemd-inhibit", "--what=sleep:idle", "--who=Phonecrew", "--why=Phones are busy", "tail", "-f", "/dev/null", fmt.Sprintf("--pid=%d", os.Getpid()))
	cmd.SysProcAttr = ownGroup()
	cmd.Cancel = func() error { return endNow(cmd.Process.Pid) }
	cmd.WaitDelay = time.Second
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

func totalMemoryMB() int {
	data, _ := os.ReadFile("/proc/meminfo")
	m := linuxMemRE.FindStringSubmatch(string(data)) // MemTotal is the first line
	if m == nil {
		return 0
	}
	kb, _ := strconv.Atoi(m[2])
	return kb >> 10
}

// chooseFile opens the desktop's own window for files, where there is one.
func chooseFile(ctx context.Context, platform string) (string, error) {
	if platform != "android" {
		return "", errors.New("iPhone apps run on a Mac only")
	}
	const title = "Choose your Android app"
	tools := [][]string{{"zenity", "--file-selection", "--title=" + title, "--file-filter=Android apps | *.apk"}, {"kdialog", "--title", title, "--getopenfilename", ".", "Android apps (*.apk)"}}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool[0]); err != nil {
			continue
		}
		out, err := output(ctx, nil, tool[0], tool[1:]...)
		var ended *exec.ExitError
		if errors.As(err, &ended) && ended.ExitCode() == 1 { // Cancel
			return "", nil
		}
		return out, err
	}
	return "", errors.New("this computer has no window for choosing files: drop the file on the page, or type where it is")
}

// noVirtual explains why virtual machines are not possible here.
func noVirtual() (why string, fixable bool) {
	f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err == nil {
		f.Close()
		return "", false
	}
	if errors.Is(err, os.ErrPermission) {
		return "Your user may not use virtual machines yet, which Android needs. In a terminal, run: sudo gpasswd -a $USER kvm — then sign out and in again.", false
	}
	return "Android needs the processor's support for virtual machines (KVM), and this computer doesn't offer it. On your own computer, switch on virtualization in its settings (BIOS or UEFI). In the cloud, choose a machine that allows nested virtualization, or a whole server.", false
}

func switchOnVirtual() error { return errors.New("this has to be done by hand on Linux") }
