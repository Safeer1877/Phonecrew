package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// AppFile is an app the person picked, with the details read from it.
type AppFile struct {
	Path string `json:"path"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// chooseApp opens the computer's own window for files. A web page can't learn a
// file's full path by itself.
func chooseApp(ctx context.Context, platform string) (*AppFile, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	path, err := chooseFile(ctx, platform)
	if err != nil {
		return nil, err
	}
	if path = strings.TrimSpace(path); path == "" { // the person pressed Cancel
		return &AppFile{}, nil
	}
	return inspectApp(ctx, platform, path)
}

// inspectApp reads an app's id and catches builds that can't run here.
func inspectApp(ctx context.Context, platform, path string) (*AppFile, error) {
	path = strings.TrimSuffix(strings.Trim(strings.TrimSpace(path), `"`), "/") // Windows copies a path with quotes
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		return nil, errors.New("give the full path, from the very first folder")
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("there is nothing at %s", path)
	}
	app := &AppFile{Path: path, Name: appName(path)}
	var err error
	if platform == "android" {
		app.ID, err = apkID(path)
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

func apkID(path string) (string, error) {
	if filepath.Ext(path) != ".apk" {
		return "", errors.New("Android phones install .apk files")
	}
	return readPackage(path)
}

func appName(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(base), "-"), "-")
}

// androidSDK is where Android Studio keeps its tools, or "" without it.
func androidSDK() string {
	home, _ := os.UserHomeDir()
	for _, dir := range []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT"),
		filepath.Join(home, "Library", "Android", "sdk"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Android", "Sdk"), filepath.Join(home, "Android", "Sdk")} {
		if filepath.IsAbs(dir) && dir != ownAndroid() {
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				return dir
			}
		}
	}
	return ""
}

// findTools puts phonecrew's own helpers and Android's tools within reach, so nobody has to edit their PATH.
func findTools() error {
	var dirs []string
	exe, err := program()
	if err != nil {
		return err
	}
	tools := filepath.Dir(exe)
	if bundle := appBundle(exe); bundle != "" {
		tools, err = toolsInApp(bundle)
	} else if len(toolsInside) > 0 {
		tools, err = unpackTools(toolsID, bytes.NewReader(toolsInside))
	}
	if err != nil {
		return fmt.Errorf("unpacking the helper tools: %w", err)
	}
	dirs = append(dirs, tools, filepath.Join(tools, "maestro-runner", "bin"), filepath.Join(tools, "idb"))
	// What the person already has on their PATH wins.
	os.Setenv("PATH", strings.Join(append([]string{os.Getenv("PATH")}, dirs...), string(os.PathListSeparator)))
	useXcode()
	return useAndroid()
}

// useXcode helps when Xcode is installed but the Mac still points to Apple's
// smaller command line tools, which have no simulators. Changing that for the
// whole Mac would need a password; this changes it only for phonecrew.
func useXcode() {
	const xcode = "/Applications/Xcode.app/Contents/Developer"
	if runtime.GOOS != "darwin" || os.Getenv("DEVELOPER_DIR") != "" {
		return
	}
	out, _ := exec.Command("xcode-select", "-p").Output()
	if _, err := os.Stat(xcode); err == nil && !strings.Contains(string(out), ".app/") {
		os.Setenv("DEVELOPER_DIR", xcode)
	}
}

// program is this program's own file.
func program() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// builtApps lists the simulator apps that Xcode built last, newest first. Xcode
// keeps them in a hidden folder, where a person would hardly find them.
func builtApps() []AppFile {
	home, err := os.UserHomeDir()
	if err != nil {
		return []AppFile{}
	}
	paths, _ := filepath.Glob(filepath.Join(home, "Library/Developer/Xcode/DerivedData/*/Build/Products/*-iphonesimulator/*.app"))
	built := map[string]time.Time{}
	for _, p := range paths {
		// Test runners are apps too, but nobody wants to test those.
		if info, err := os.Stat(p); err == nil && !strings.HasSuffix(p, "-Runner.app") {
			built[p] = info.ModTime()
		}
	}
	paths = slices.SortedFunc(maps.Keys(built), func(a, b string) int { return built[b].Compare(built[a]) })
	apps := []AppFile{}
	for _, p := range paths[:min(len(paths), 6)] {
		apps = append(apps, AppFile{Path: p, Name: strings.TrimSuffix(filepath.Base(p), ".app")})
	}
	return apps
}
