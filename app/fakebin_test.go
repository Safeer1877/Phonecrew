package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// fakeBinDir holds cross-OS stand-in executables built once without -race from
// app/testdata/fakebin so subprocess invocations stay fast under go test -race.
var fakeBinDir, fakeBinExe string

var fakeTools = []string{"adb", "docker", "emulator", "maestro-runner", "plutil", "simslim", "xcrun"}

func initFakeBinDir() (dir, exe string, err error) {
	dir, err = os.MkdirTemp("", "phonecrew-fakebin-*")
	if err != nil {
		return "", "", err
	}
	exe = filepath.Join(dir, "fakebin")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if runtime.GOOS == "windows" {
		goBin += ".exe"
	}
	if !fakeFileExists(goBin) {
		goBin = "go"
	}
	cmd := exec.Command(goBin, "build", "-o", exe, "./testdata/fakebin")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		os.RemoveAll(dir)
		return "", "", fmt.Errorf("build fakebin: %w\n%s", err, out)
	}
	for _, name := range fakeTools {
		if _, err := linkFakeTool(exe, dir, name); err != nil {
			os.RemoveAll(dir)
			return "", "", err
		}
	}
	return dir, exe, nil
}

func linkFakeTool(src, dir, name string) (string, error) {
	dst := filepath.Join(dir, name)
	if runtime.GOOS != "windows" {
		return dst, os.Symlink(src, dst)
	}
	dst += ".exe"
	if err := os.Link(src, dst); err == nil {
		return dst, nil
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return "", err
	}
	return dst, out.Close()
}

func installFakeTool(t *testing.T, dir, name string) string {
	t.Helper()
	dst, err := linkFakeTool(fakeBinExe, dir, name)
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func fakeFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
