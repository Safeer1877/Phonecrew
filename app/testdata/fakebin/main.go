package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func main() {
	if os.Getenv("PHONECREW_FAKE_SLEEP") == "1" {
		time.Sleep(time.Minute)
		return
	}
	tool := strings.ToLower(strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe"))
	os.Exit(runFakeTool(tool, os.Args[1:]))
}

func appendFakeLine(path, line string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line)
	_ = f.Close()
}

func logFakeCall(tool string, args []string) {
	if fake := os.Getenv("FAKE"); fake != "" {
		appendFakeLine(filepath.Join(fake, "calls"), tool+" "+strings.Join(args, " ")+"\n")
	}
}

func fakeFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func matchesPatternFile(path, text string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		if re, err := regexp.Compile(line); err == nil && re.MatchString(text) {
			return true
		}
	}
	return false
}

func copyFakeDir(src, dst string) {
	_ = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func runFakeTool(tool string, args []string) int {
	switch tool {
	case "adb":
		return fakeAdb(args)
	case "xcrun":
		return fakeXcrun(args)
	case "emulator":
		return fakeEmulator(args)
	case "docker":
		return fakeDocker(args)
	case "maestro-runner":
		return fakeMaestroRunner(args)
	case "plutil":
		return fakePlutil(args)
	case "simslim":
		return fakeSimslim(args)
	case "sample":
		return fakeSample(args)
	case "fake-browser":
		time.Sleep(30 * time.Second)
		return 0
	default:
		return 64
	}
}

func fakeAdb(args []string) int {
	logFakeCall("adb", args)
	switch os.Getenv("PHONECREW_FAKE_ADB_MODE") {
	case "fail":
		return 1
	case "sleep":
		time.Sleep(5 * time.Second)
		return 0
	case "retry-date":
		if len(args) >= 5 && args[2] == "shell" && args[3] == "getprop" && args[4] == "sys.boot_completed" {
			fmt.Println("1")
			return 0
		}
		if len(args) >= 4 && args[2] == "shell" && args[3] == "date" {
			countFile := os.Getenv("PHONECREW_FAKE_ADB_COUNT")
			n := 0
			if raw, err := os.ReadFile(countFile); err == nil {
				n, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
			}
			n++
			_ = os.WriteFile(countFile, []byte(strconv.Itoa(n)+"\n"), 0o644)
			if n == 1 {
				fmt.Fprintln(os.Stderr, "error: device 'emulator-5554' not found")
				return 1
			}
			fmt.Println(time.Now().Unix())
			return 0
		}
		return 0
	case "root-fail":
		if len(args) >= 5 && args[2] == "shell" && args[3] == "getprop" && args[4] == "sys.boot_completed" {
			fmt.Println("1")
			return 0
		}
		if len(args) >= 3 && args[2] == "root" {
			fmt.Fprintln(os.Stderr, "error: root failed")
			return 1
		}
		return 0
	case "date-fail":
		if len(args) >= 5 && args[2] == "shell" && args[3] == "getprop" && args[4] == "sys.boot_completed" {
			fmt.Println("1")
			return 0
		}
		if len(args) >= 4 && args[2] == "shell" && args[3] == "date" {
			fmt.Fprintln(os.Stderr, "bad date")
			return 1
		}
		return 0
	case "slow-boot":
		if len(args) >= 5 && args[2] == "shell" && args[3] == "getprop" && args[4] == "sys.boot_completed" {
			time.Sleep(200 * time.Millisecond)
			fmt.Println("1")
			return 0
		}
		if len(args) >= 4 && args[2] == "shell" && args[3] == "date" {
			fmt.Println(time.Now().Unix())
			return 0
		}
		return 0
	case "slow-resume":
		if len(args) >= 5 && args[2] == "emu" && args[3] == "avd" && args[4] == "resume" {
			if log := os.Getenv("PHONECREW_FAKE_ADB_LOG"); log != "" {
				appendFakeLine(log, "resume\n")
			}
			time.Sleep(200 * time.Millisecond)
			fmt.Println("OK")
			return 0
		}
		if len(args) >= 5 && args[2] == "shell" && args[3] == "getprop" && args[4] == "sys.boot_completed" {
			fmt.Println("1")
			return 0
		}
		if len(args) >= 4 && args[2] == "shell" && args[3] == "date" {
			fmt.Println(time.Now().Unix())
			return 0
		}
		return 0
	}

	if len(args) >= 1 && (args[0] == "connect" || args[0] == "disconnect") {
		return 0
	}
	if len(args) < 2 || args[0] != "-s" {
		return 64
	}
	fake := os.Getenv("FAKE")
	serial := args[1]
	rest := strings.Join(args[2:], " ")
	marker := filepath.Join(fake, "android", serial)
	if !fakeFileExists(marker) {
		fmt.Fprintf(os.Stderr, "device '%s' not found\n", serial)
		return 1
	}
	asleep := filepath.Join(fake, "asleep-"+serial)
	switch rest {
	case "emu avd pause":
		if fakeFileExists(filepath.Join(fake, "no-pause")) {
			fmt.Println("KO: unknown command")
			return 0
		}
		_ = os.WriteFile(asleep, nil, 0o644)
		fmt.Println("OK")
		return 0
	case "emu avd resume":
		_ = os.Remove(asleep)
		fmt.Println("OK")
		return 0
	default:
		if fakeFileExists(asleep) {
			time.Sleep(60 * time.Second)
			return 0
		}
	}

	switch {
	case rest == "shell getprop sys.boot_completed":
		fmt.Println("1")
	case rest == "emu kill" || rest == "shell reboot -p":
		_ = os.Remove(marker)
	case rest == "shell pm list packages -e":
		fmt.Println("package:com.google.android.youtube")
		fmt.Println("package:com.google.android.gms")
	case strings.HasPrefix(rest, "shell settings put"):
		settled := filepath.Join(fake, "settled")
		if !fakeFileExists(settled) {
			_ = os.WriteFile(settled, nil, 0o644)
			fmt.Fprintln(os.Stderr, "cmd: Can't find service: settings")
			return 20
		}
	case rest == "root" || rest == "shell sync" || strings.HasPrefix(rest, "shell pm ") || strings.HasPrefix(rest, "shell stop; "):
	case rest == "shell date +%s":
		if fakeFileExists(filepath.Join(fake, "late")) {
			fmt.Println("1700000000")
		} else {
			fmt.Println(time.Now().Unix())
		}
	case strings.HasPrefix(rest, "shell cmd network_time"):
		if !fakeFileExists(filepath.Join(fake, "offline")) {
			_ = os.Remove(filepath.Join(fake, "late"))
		}
	case strings.HasPrefix(rest, "install"):
		raw, _ := os.ReadFile(marker)
		if disk := strings.TrimSpace(string(raw)); disk != "" {
			appendFakeLine(filepath.Join(disk, "apps"), rest+"\n")
		}
	case strings.HasPrefix(rest, "reverse") || strings.Contains(rest, "force-stop"):
	case strings.Contains(rest, "resolve-activity"):
		fmt.Println("priority=0")
		fmt.Println("com.example.crew/.MainActivity")
	case strings.Contains(rest, "am start") && strings.Contains(rest, "missing"):
		fmt.Println("Error: Activity not started, unable to resolve Intent")
	case strings.Contains(rest, "am start"):
		fmt.Println("Starting: Intent")
	case rest == "exec-out screencap -p":
		data, _ := os.ReadFile(filepath.Join(fake, "screen.png"))
		_, _ = os.Stdout.Write(data)
	case rest == "exec-out screencap":
		data, _ := os.ReadFile(filepath.Join(fake, "screen.raw"))
		_, _ = os.Stdout.Write(data)
	case strings.HasPrefix(rest, "shell su 0 date "):
		fmt.Fprintln(os.Stderr, "su: inaccessible or not found")
		return 127
	case strings.HasPrefix(rest, "shell pidof "):
		if fakeFileExists(filepath.Join(fake, "app-closed-"+serial)) {
			fmt.Println("gone")
		} else {
			fmt.Println("1234")
		}
	case strings.HasPrefix(rest, "emu geo fix "):
		fmt.Println("OK")
	case strings.Contains(rest, "chrome-command-line"):
	default:
		return 64
	}
	return 0
}

func fakeXcrun(args []string) int {
	logFakeCall("xcrun", args)
	if len(args) < 2 || args[0] != "simctl" {
		return 64
	}
	fake := os.Getenv("FAKE")
	if fakeFileExists(filepath.Join(fake, "xcode-broken")) {
		fmt.Fprintln(os.Stderr, "You have not agreed to the Xcode license")
		return 69
	}
	verb := args[1]
	id := ""
	if len(args) >= 3 {
		id = args[2]
	}
	simPath := func(uid string) string {
		return filepath.Join(fake, "ios", uid)
	}
	readSim := func(uid string) (state, name string) {
		raw, err := os.ReadFile(simPath(uid))
		if err != nil {
			return "", ""
		}
		state, name, _ = strings.Cut(strings.TrimSpace(string(raw)), " ")
		return state, name
	}
	booted := func(uid string) bool {
		raw, err := os.ReadFile(simPath(uid))
		if err == nil && strings.HasPrefix(string(raw), "Booted ") {
			return true
		}
		fmt.Fprintln(os.Stderr, "Unable to lookup in current state: Shutdown")
		return false
	}

	switch verb {
	case "list":
		if id == "runtimes" {
			fmt.Println(`{"runtimes":[{"platform":"iOS","version":"26.5","supportedDeviceTypes":[{"name":"iPhone 17 Pro"},{"name":"iPhone 17"}]}]}`)
			return 0
		}
		type simEntry struct {
			UDID     string `json:"udid"`
			Name     string `json:"name"`
			State    string `json:"state"`
			DataPath string `json:"dataPath,omitempty"`
		}
		list := []simEntry{{UDID: "USER-OWN", Name: "iPhone 17", State: "Booted"}}
		entries, _ := os.ReadDir(filepath.Join(fake, "ios"))
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			state, name := readSim(entry.Name())
			list = append(list, simEntry{
				UDID:     entry.Name(),
				Name:     name,
				State:    state,
				DataPath: filepath.Join(fake, "data-"+entry.Name()),
			})
		}
		out, err := json.Marshal(map[string]any{
			"devices": map[string]any{
				"com.apple.CoreSimulator.SimRuntime.iOS-26-5": list,
			},
		})
		if err != nil {
			return 1
		}
		fmt.Println(string(out))
	case "create":
		if len(args) < 3 {
			return 64
		}
		uid := "UDID-" + args[2]
		_ = os.WriteFile(simPath(uid), []byte("Shutdown "+args[2]+"\n"), 0o644)
		fmt.Println(uid)
	case "clone":
		if len(args) < 4 {
			return 64
		}
		uid := "UDID-" + args[3]
		_ = os.WriteFile(simPath(uid), []byte("Shutdown "+args[3]+"\n"), 0o644)
		fmt.Println(uid)
		sb := filepath.Join(fake, "data-"+uid, "Library", "SpringBoard")
		_ = os.MkdirAll(sb, 0o755)
		_ = os.WriteFile(filepath.Join(sb, "IconState.plist"), nil, 0o644)
	case "rename":
		if len(args) < 4 {
			return 64
		}
		state, _ := readSim(id)
		_ = os.WriteFile(simPath(id), []byte(state+" "+args[3]+"\n"), 0o644)
	case "bootstatus":
		if len(args) < 4 || args[3] != "-b" {
			return 64
		}
		_, name := readSim(id)
		_ = os.WriteFile(simPath(id), []byte("Booted "+name+"\n"), 0o644)
	case "install":
		if !booted(id) {
			return 149
		}
		if len(args) < 4 {
			return 2
		}
		if _, err := os.Stat(args[3]); err != nil {
			return 2
		}
		_ = os.WriteFile(filepath.Join(fake, "installed-"+id), []byte(args[3]+"\n"), 0o644)
	case "launch":
		if len(args) < 5 {
			return 64
		}
		uid, appID := args[3], args[4]
		if !booted(uid) {
			return 149
		}
		if !fakeFileExists(filepath.Join(fake, "installed-"+uid)) {
			return 4
		}
		_ = os.WriteFile(filepath.Join(fake, "app-"+uid), []byte(appID+"\n"), 0o644)
		if len(args) >= 7 && args[5] == "-BACKEND_URL" {
			_ = os.WriteFile(filepath.Join(fake, "launched-"+uid), []byte(args[6]+"\n"), 0o644)
		}
	case "terminate", "openurl", "privacy":
		if !booted(id) {
			return 149
		}
	case "io":
		if !booted(id) {
			return 149
		}
		if len(args) < 5 || args[3] != "screenshot" {
			return 64
		}
		outPath := args[4]
		if outPath == "--type=jpeg" {
			if len(args) < 6 {
				return 64
			}
			outPath = args[5]
		}
		data, err := os.ReadFile(filepath.Join(fake, "screen.png"))
		if err != nil {
			return 1
		}
		if err := os.WriteFile(outPath, data, 0o644); err != nil {
			return 1
		}
	case "shutdown":
		if !booted(id) {
			return 149
		}
		_, name := readSim(id)
		_ = os.WriteFile(simPath(id), []byte("Shutdown "+name+"\n"), 0o644)
	case "delete":
		_ = os.Remove(simPath(id))
	case "spawn":
		if len(args) < 5 || args[3] != "launchctl" || args[4] != "list" {
			return 64
		}
		if !booted(id) {
			return 149
		}
		if fakeFileExists(filepath.Join(fake, "app-closed-"+id)) {
			fmt.Println("-\t0\tUIKitApplication:com.apple.springboard[0001]")
		} else if raw, err := os.ReadFile(filepath.Join(fake, "app-"+id)); err == nil && strings.TrimSpace(string(raw)) != "" {
			fmt.Printf("-\t0\tUIKitApplication:%s[0001]\n", strings.TrimSpace(string(raw)))
		} else {
			fmt.Println("-\t0\tcom.apple.cfprefsd")
		}
	case "location":
		if len(args) != 5 || args[3] != "set" {
			return 64
		}
		if !booted(id) {
			return 149
		}
	default:
		return 64
	}
	return 0
}

func fakeEmulator(args []string) int {
	fake := os.Getenv("FAKE")
	joined := strings.Join(args, " ")
	if joined == "-accel-check" {
		if fakeFileExists(filepath.Join(fake, "slow")) {
			fmt.Print("accel:\n8\nno help from the processor\naccel\n")
			return 8
		}
		return 0
	}
	if os.Getenv("PHONECREW_FAKE_EMU_MODE") == "sleep" {
		if log := os.Getenv("PHONECREW_FAKE_EMU_LOG"); log != "" {
			appendFakeLine(log, "start\n")
		}
		time.Sleep(30 * time.Second)
		return 0
	}
	logFakeCall("emulator", args)
	if strings.Contains(joined, "broken") {
		fmt.Println("INFO         | Android emulator version 37")
		fmt.Println("ERROR        | Unknown AVD name [broken]")
		fmt.Println("ERROR        | more")
		return 1
	}
	if matchesPatternFile(filepath.Join(fake, "freezes"), joined) {
		fmt.Println("INFO         | Android emulator version 36.1.9.0 (build_id 1)")
		fmt.Println("ERROR        | detected a hanging thread 'QEMU2 main loop'. No response for 15013 ms")
		return 134
	}
	if matchesPatternFile(filepath.Join(fake, "hangs"), joined) {
		fmt.Println("INFO         | Android emulator version 36.1.9.0 (build_id 1)")
		time.Sleep(30 * time.Second)
		return 0
	}
	var port, avd string
	readOnly := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-port":
			if i+1 < len(args) {
				port = args[i+1]
				i++
			}
		case "-avd":
			if i+1 < len(args) {
				avd = args[i+1]
				i++
			}
		case "-read-only":
			readOnly = true
		}
	}
	disk := ""
	if raw, err := os.ReadFile(filepath.Join(os.Getenv("ANDROID_AVD_HOME"), avd+".ini")); err == nil {
		for line := range strings.SplitSeq(string(raw), "\n") {
			line = strings.TrimRight(line, "\r")
			if p, ok := strings.CutPrefix(line, "path="); ok {
				disk = p
				break
			}
		}
	}
	if disk == "" || !fakeFileExists(filepath.Join(disk, "config.ini")) {
		fmt.Printf("ERROR        | Unknown AVD name [%s]\n", avd)
		return 1
	}
	if readOnly {
		disk = ""
	}
	if disk != "" {
		appendFakeLine(filepath.Join(disk, "hardware-qemu.ini"), "started\n")
	}
	marker := filepath.Join(fake, "android", "emulator-"+port)
	_ = os.WriteFile(marker, []byte(disk+"\n"), 0o644)
	for fakeFileExists(marker) {
		time.Sleep(50 * time.Millisecond)
	}
	return 0
}

func fakeDocker(args []string) int {
	logFakeCall("docker", args)
	if len(args) == 0 {
		return 64
	}
	fake := os.Getenv("FAKE")
	switch args[0] {
	case "ps":
		entries, _ := os.ReadDir(fake)
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasPrefix(entry.Name(), "docker-") {
				continue
			}
			raw, _ := os.ReadFile(filepath.Join(fake, entry.Name()))
			fmt.Printf("%s %s\n", strings.TrimPrefix(entry.Name(), "docker-"), strings.TrimSpace(string(raw)))
		}
	case "inspect":
		if len(args) < 4 {
			return 64
		}
		raw, _ := os.ReadFile(filepath.Join(fake, "docker-"+args[3]))
		state, _, _ := strings.Cut(strings.TrimSpace(string(raw)), " ")
		fmt.Printf("%s exit code 0, out of memory: false\n", state)
	case "run":
		var name, serial string
		for i := 0; i < len(args); i++ {
			switch args[i] {
			case "--name":
				if i+1 < len(args) {
					name = args[i+1]
					i++
				}
			case "-p":
				if i+1 < len(args) {
					serial = strings.TrimSuffix(args[i+1], ":5555")
					i++
				}
			}
		}
		_ = os.WriteFile(filepath.Join(fake, "docker-"+name), []byte("running "+serial+"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(fake, "android", serial), nil, 0o644)
	case "start":
		if len(args) < 2 {
			return 64
		}
		file := filepath.Join(fake, "docker-"+args[1])
		raw, _ := os.ReadFile(file)
		_, serial, _ := strings.Cut(strings.TrimSpace(string(raw)), " ")
		_ = os.WriteFile(file, []byte("running "+serial+"\n"), 0o644)
		_ = os.WriteFile(filepath.Join(fake, "android", serial), nil, 0o644)
	case "stop":
		if len(args) < 2 {
			return 64
		}
		file := filepath.Join(fake, "docker-"+args[1])
		raw, _ := os.ReadFile(file)
		_, serial, _ := strings.Cut(strings.TrimSpace(string(raw)), " ")
		_ = os.WriteFile(file, []byte("exited "+serial+"\n"), 0o644)
		_ = os.Remove(filepath.Join(fake, "android", serial))
	case "rm":
		if len(args) < 2 {
			return 64
		}
		_ = os.Remove(filepath.Join(fake, "docker-"+args[1]))
	case "volume":
	default:
		return 64
	}
	return 0
}

func fakeMaestroRunner(args []string) int {
	logFakeCall("maestro-runner", args)
	flow := ""
	if len(args) > 0 {
		flow = args[len(args)-1]
	}
	fake := os.Getenv("FAKE")
	reportDir := filepath.Join(fake, "report")
	if fake != "" {
		if info, err := os.Stat(reportDir); err == nil && info.IsDir() {
			for i := 0; i < len(args)-1; i++ {
				if args[i] == "--output" {
					copyFakeDir(reportDir, args[i+1])
					break
				}
			}
		}
	}
	switch {
	case strings.Contains(flow, "fail"):
		return 1
	case strings.Contains(flow, "idle"):
		return 0
	case strings.Contains(flow, "hang"):
		time.Sleep(60 * time.Second)
		return 0
	}
	base := strings.TrimSuffix(filepath.Base(flow), ".yaml")
	target := fmt.Sprintf("%s/%s?phone=%s&role=%s&site=%s",
		os.Getenv("BACKEND_URL"),
		base,
		os.Getenv("PHONE"),
		os.Getenv("ROLE"),
		os.Getenv("SITE"),
	)
	req, err := http.NewRequest("GET", target, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	req.SetBasicAuth(os.Getenv("USERNAME"), os.Getenv("PASSWORD"))
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		fmt.Fprintf(os.Stderr, "HTTP %d\n", resp.StatusCode)
		return 1
	}
	_, _ = io.Copy(os.Stdout, resp.Body)
	return 0
}

func fakePlutil(args []string) int {
	logFakeCall("plutil", args)
	if len(args) == 0 {
		return 0
	}
	switch args[0] {
	case "-create":
		if len(args) >= 3 {
			_ = os.WriteFile(args[2], nil, 0o644)
		}
	case "-extract":
		if len(args) >= 2 {
			switch args[1] {
			case "iconLists":
				fmt.Println(`[[{"iconType":"custom"},"com.apple.mobilecal"]]`)
				return 0
			case "today":
				fmt.Println(`[{"iconType":"custom"},{"iconType":"custom"}]`)
				return 0
			}
		}
		return 1
	}
	return 0
}

func fakeSimslim(args []string) int {
	logFakeCall("simslim", args)
	fake := os.Getenv("FAKE")
	if len(args) < 2 || args[0] != "on" || !fakeFileExists(filepath.Join(fake, "ios", args[1])) {
		return 1
	}
	file := filepath.Join(fake, "ios", args[1])
	raw, _ := os.ReadFile(file)
	_, name, _ := strings.Cut(strings.TrimSpace(string(raw)), " ")
	_ = os.WriteFile(file, []byte("Booted "+name+"\n"), 0o644)
	return 0
}

func fakeSample(args []string) int {
	outFile := ""
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-file" {
			outFile = args[i+1]
			break
		}
	}
	if outFile == "" && len(args) >= 5 {
		outFile = args[4]
	}
	if outFile == "" {
		return 64
	}
	if err := os.WriteFile(outFile, []byte(os.Getenv("PHONECREW_FAKE_SAMPLE")), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
