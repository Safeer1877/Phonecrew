package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// What Phonecrew asks of the system itself, which every system does in its own
// way. These tests use the real thing, with this test program as the other one.

const partVar = "PHONECREW_TEST_PART"

func TestMain(m *testing.M) {
	switch os.Getenv(partVar) {
	case "parent": // like the emulator, which starts the real one
		os.Setenv(partVar, "child")
		cmd := exec.Command(os.Args[0], os.Args[1:]...)
		cmd.Start()
		cmd.Wait()
		return
	case "child":
		// It lives as long as its connection is open, which shows from outside.
		conn, err := net.Dial("tcp", os.Args[1])
		if err != nil {
			os.Exit(1)
		}
		fmt.Fprintln(conn, "here")
		time.Sleep(time.Minute)
		return
	}
	dir, exe, err := initFakeBinDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fakeBinDir, fakeBinExe = dir, exe
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// notOnWindows leaves out what never happens there.
func notOnWindows(t *testing.T, why string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip(why)
	}
}

func TestOtherPrograms(t *testing.T) {
	door, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer door.Close()
	start := func(part string) (*exec.Cmd, net.Conn) {
		cmd := exec.Command(os.Args[0], door.Addr().String(), "-port", "5554", "two words", `C:\quoted "here"\`)
		cmd.Env = append(os.Environ(), partVar+"="+part)
		cmd.SysProcAttr = outliving()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		conn, err := door.Accept()
		if err != nil {
			t.Fatal(err)
		}
		conn.SetReadDeadline(time.Now().Add(20 * time.Second))
		conn.Read(make([]byte, 5))
		return cmd, conn
	}
	cmd, conn := start("child")
	line := commandLine(cmd.Process.Pid)
	if want := "\x00-port\x005554\x00two words\x00C:\\quoted \"here\"\\\x00"; !strings.HasSuffix(line, want) {
		t.Errorf("it was started with %q, want ...%q", line, want)
	}
	if err := askToEnd(cmd.Process.Pid); err != nil {
		t.Error(err)
	}
	cmd.Wait()
	if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("it goes on: %v", err)
	}
	if line := commandLine(cmd.Process.Pid); line != "" {
		t.Errorf("it has ended, but its words are still %q", line)
	}
	if err := endNow(cmd.Process.Pid); err != nil {
		t.Errorf("ending what is gone: %v", err)
	}

	if runtime.GOOS == "windows" { // elsewhere the real emulator takes the place of the first program
		cmd, conn = start("parent")
		if err := endNow(cmd.Process.Pid); err != nil {
			t.Error(err)
		}
		cmd.Wait()
		if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("the program that it started goes on: %v", err)
		}
	}
}

func TestLocks(t *testing.T) {
	file := filepath.Join(t.TempDir(), "note")
	os.WriteFile(file, []byte("words"), 0o600)
	open := func() *os.File {
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	one, two, three := open(), open(), open()
	if err := errors.Join(lockFile(one, false), lockFile(two, false)); err != nil {
		t.Fatalf("two can't hold it: %v", err)
	}
	if err := lockFile(three, true); err != errLocked {
		t.Errorf("one has it alone while others hold it: %v", err)
	}
	if data, err := os.ReadFile(file); string(data) != "words" {
		t.Errorf("a held file can't be read: %v", err)
	}
	if err := os.WriteFile(file, []byte("other"), 0o600); err != nil {
		t.Errorf("a held file can't be written: %v", err)
	}
	one.Close()
	two.Close()
	if err := lockFile(three, true); err != nil {
		t.Errorf("nobody has it any more: %v", err)
	}
	if err := lockFile(open(), false); err != errLocked {
		t.Errorf("held while one has it alone: %v", err)
	}
}

func TestComputer(t *testing.T) {
	ctx := t.Context()
	if m, err := readMemory(ctx); err != nil || m.FreePercent < 1 || m.FreePercent > 100 {
		t.Errorf("memory: %+v, %v", m, err)
	}
	if mb := totalMemoryMB(); mb < 512 || mb > 64<<20 {
		t.Errorf("%d MB of memory in all", mb)
	}
	if mb, err := freeDiskMB(t.TempDir()); err != nil || mb < 1 {
		t.Errorf("%d MB of disk space, %v", mb, err)
	}
	if percent, err := cpuPercent(ctx, 100*time.Millisecond); err != nil || percent < 0 || percent > 100 {
		t.Errorf("the processor is %d%% busy, %v", percent, err)
	}
	awake, sleep := context.WithCancel(ctx)
	keepAwake(awake) // must not stop anything
	sleep()

	from, to := filepath.Join(t.TempDir(), "phone.avd"), filepath.Join(t.TempDir(), "copy.avd")
	disk := bytes.Repeat([]byte("disk"), 1<<18)
	os.MkdirAll(filepath.Join(from, "snapshots", "ready"), 0o755)
	os.WriteFile(filepath.Join(from, "snapshots", "ready", "ram.bin"), disk, 0o644)
	held, _ := os.Open(filepath.Join(from, "snapshots", "ready", "ram.bin")) // a phone that is on
	defer held.Close()
	if err := copyFolder(ctx, from, to); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(to, "snapshots", "ready", "ram.bin")); !bytes.Equal(got, disk) {
		t.Errorf("the copy has %d bytes", len(got))
	}
}

// Somebody reads a file at the moment that a new one takes its place.
func TestWriteWhileOthersRead(t *testing.T) {
	file := filepath.Join(t.TempDir(), "fleet.yaml")
	if err := writeFile(file, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(100*time.Millisecond, func() { f.Close() })
	if err := writeFile(file, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); string(got) != "two" {
		t.Errorf("it says %q", got)
	}
}
