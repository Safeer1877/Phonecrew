package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// AppFile is an app the person picked, with the details read from it.
type AppFile struct {
	Path string `json:"path"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// chooseApp opens the Mac's own file window. A web page can't learn a file's
// full path by itself.
func chooseApp(ctx context.Context, platform string) (*AppFile, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New("the file window works on a Mac only, type the path instead")
	}
	script := `POSIX path of (choose file with prompt "Choose the simulator build of your iPhone app (.app)" of type {"com.apple.application-bundle"})`
	if platform == "android" {
		script = `POSIX path of (choose file with prompt "Choose your Android app (.apk)" of type {"apk"})`
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	out, err := output(ctx, nil, "osascript", "-e", "activate", "-e", script)
	if err != nil {
		if strings.Contains(err.Error(), "-128") { // the person pressed Cancel
			return &AppFile{}, nil
		}
		return nil, err
	}
	return inspectApp(ctx, platform, strings.TrimSpace(out))
}

// inspectApp reads an app's id and catches builds that can't run here.
func inspectApp(ctx context.Context, platform, path string) (*AppFile, error) {
	path = strings.TrimSuffix(strings.TrimSpace(path), "/")
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		return nil, errors.New("give the full path, starting with /")
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("there is nothing at %s", path)
	}
	app := &AppFile{Path: path, Name: appName(path)}
	var err error
	if platform == "android" {
		app.ID, err = apkID(ctx, path)
	} else {
		app.ID, err = bundleID(ctx, path)
	}
	return app, err
}

func bundleID(ctx context.Context, path string) (string, error) {
	if filepath.Ext(path) != ".app" {
		return "", errors.New("iPhone simulators need the .app folder that Xcode builds for a simulator, not an .ipa or a store download")
	}
	plist := filepath.Join(path, "Info.plist")
	made, _ := output(ctx, nil, "plutil", "-extract", "CFBundleSupportedPlatforms.0", "raw", "-o", "-", plist)
	if strings.TrimSpace(made) == "iPhoneOS" {
		return "", errors.New("this build is for real iPhones: in Xcode, choose a simulator as the destination and build again")
	}
	id, err := output(ctx, nil, "plutil", "-extract", "CFBundleIdentifier", "raw", "-o", "-", plist)
	return strings.TrimSpace(id), err
}

func apkID(ctx context.Context, path string) (string, error) {
	if filepath.Ext(path) != ".apk" {
		return "", errors.New("Android phones install .apk files")
	}
	aapt, err := androidBuildTool("aapt2")
	if err != nil {
		return "", err
	}
	id, err := output(ctx, nil, aapt, "dump", "packagename", path)
	return strings.TrimSpace(id), err
}

func appName(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(base), "-"), "-")
}

// androidSDK is where Android Studio keeps its tools, or "" without it.
func androidSDK() string {
	home, _ := os.UserHomeDir()
	for _, dir := range []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT"),
		filepath.Join(home, "Library", "Android", "sdk"), filepath.Join(home, "Android", "Sdk")} {
		if dir != "" {
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				return dir
			}
		}
	}
	return ""
}

func androidBuildTool(name string) (string, error) {
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	found, _ := filepath.Glob(filepath.Join(androidSDK(), "build-tools", "*", name))
	if len(found) == 0 {
		return "", errors.New("in Android Studio, open SDK Manager and install Android SDK Build-Tools")
	}
	sort.Strings(found)
	return found[len(found)-1], nil
}

// findTools puts the helpers installed next to phonecrew, and Android Studio's
// tools, within reach, so nobody has to edit their PATH.
func findTools() {
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		dirs = append(dirs, filepath.Dir(exe), filepath.Join(filepath.Dir(exe), "maestro-runner", "bin"), filepath.Join(filepath.Dir(exe), "idb"))
	}
	if sdk := androidSDK(); sdk != "" {
		dirs = append(dirs, filepath.Join(sdk, "platform-tools"), filepath.Join(sdk, "emulator"))
	}
	// What the person already has on their PATH wins.
	os.Setenv("PATH", strings.Join(append([]string{os.Getenv("PATH")}, dirs...), string(os.PathListSeparator)))
}
