//go:build unix

package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// readers says who else can read a file, or nothing when nobody can.
func readers(t *testing.T, file string) string {
	t.Helper()
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 == 0 {
		return ""
	}
	return info.Mode().String()
}

func waitPIDFile(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(path); err == nil {
			if pid, _ := strconv.Atoi(strings.TrimSpace(string(raw))); pid > 1 {
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("child pid file %s did not appear", path)
	return 0
}

func waitDeadPID(t *testing.T, pid int, label string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if commandLine(pid) == "" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s process %d still running: %q", label, pid, commandLine(pid))
}

func TestProcessGroupKillOnUnix(t *testing.T) {
	openDoor := func(t *testing.T) net.Listener {
		t.Helper()
		door, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { door.Close() })
		return door
	}

	acceptChild := func(t *testing.T, door net.Listener) net.Conn {
		t.Helper()
		door.(*net.TCPListener).SetDeadline(time.Now().Add(5 * time.Second))
		conn, err := door.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, err := conn.Read(make([]byte, 5)); err != nil {
			t.Fatal(err)
		}
		return conn
	}

	assertChildClosed := func(t *testing.T, conn net.Conn) {
		t.Helper()
		conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("child process stayed alive after signaling group: %v", err)
		}
	}

	spawnTree := func(t *testing.T) (*exec.Cmd, net.Conn) {
		t.Helper()
		door := openDoor(t)
		cmd := exec.Command(os.Args[0], door.Addr().String())
		cmd.Env = append(os.Environ(), partVar+"=parent")
		cmd.SysProcAttr = ownGroup()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			_, _ = cmd.Process.Wait()
		})
		return cmd, acceptChild(t, door)
	}

	t.Run("askToEnd kills child tree", func(t *testing.T) {
		cmd, conn := spawnTree(t)
		if err := askToEnd(cmd.Process.Pid); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Wait()
		assertChildClosed(t, conn)
	})

	t.Run("endNow kills child tree", func(t *testing.T) {
		cmd, conn := spawnTree(t)
		if err := endNow(cmd.Process.Pid); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Wait()
		assertChildClosed(t, conn)
	})

	t.Run("interrupt kills child tree", func(t *testing.T) {
		cmd, conn := spawnTree(t)
		if err := interrupt(cmd.Process); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Wait()
		assertChildClosed(t, conn)
	})

	t.Run("output cancel kills child tree", func(t *testing.T) {
		door := openDoor(t)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = output(ctx, []string{partVar + "=parent"}, os.Args[0], door.Addr().String())
		}()
		conn := acceptChild(t, door)
		cancel()
		<-done
		assertChildClosed(t, conn)
	})

	t.Run("send ignores non-positive and init pids", func(t *testing.T) {
		for _, pid := range []int{-100, -1, 0, 1} {
			if err := send(pid, syscall.SIGTERM); err != nil {
				t.Fatalf("send(%d) returned error: %v", pid, err)
			}
		}
	})
}

func TestLinuxKeepAwakeKillsChildTree(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux only")
	}
	bin := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	parentFile := filepath.Join(t.TempDir(), "parent.pid")
	script := `#!/bin/sh
echo $$ > "` + parentFile + `"
sleep 30 &
echo $! > "` + pidFile + `"
wait
`
	if err := os.WriteFile(filepath.Join(bin, "systemd-inhibit"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	ctx, cancel := context.WithCancel(context.Background())
	keepAwake(ctx)
	parent := waitPIDFile(t, parentFile)
	child := waitPIDFile(t, pidFile)
	t.Cleanup(func() {
		_ = syscall.Kill(child, syscall.SIGKILL)
		_ = syscall.Kill(parent, syscall.SIGKILL)
	})

	cancel()
	waitDeadPID(t, parent, "parent")
	waitDeadPID(t, child, "child")
}
