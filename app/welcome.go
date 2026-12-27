package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Ready tells a first-time user whether this computer can run one kind of phone, and
// if not, the one thing to do about it.
type Ready struct {
	OK     bool     `json:"ok"`
	Device string   `json:"device"` // the model that phones will be
	Models []string `json:"models"` // the models they could be, for iPhones
	Do     string   `json:"do"`     // what is missing, as an instruction
	Link   string   `json:"link"`   // where to get it, if that is on the web
	Get    string   `json:"get"`    // what Phonecrew can fetch about it by itself, see Offer
	Fix    bool     `json:"fix"`    // Phonecrew can switch on what is missing, see switchOnVirtual
	Studio bool     `json:"studio"` // the model is one from Android Studio
}

// Welcome is what the page needs for a first start.
type Welcome struct {
	IPhone  Ready `json:"ios"`
	Android Ready `json:"android"`
	Web     Ready `json:"web"`
}

func readiness(ctx context.Context) Welcome {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return Welcome{IPhone: iPhoneReady(ctx), Android: androidReady(ctx), Web: webReady()}
}

func iPhoneReady(ctx context.Context) Ready {
	const store = "https://apps.apple.com/app/xcode/id497799835"
	if _, err := exec.LookPath("xcrun"); err != nil {
		if runtime.GOOS != "darwin" {
			return Ready{Do: "They run on a Mac only. If you have one, join it under Computers."}
		}
		return Ready{Do: "Install Xcode from the App Store and open it once.", Link: store}
	}
	out, err := output(ctx, nil, "xcrun", "simctl", "list", "runtimes", "available", "-j")
	switch {
	case err != nil && strings.Contains(strings.ToLower(err.Error()), "license"):
		return Ready{Do: "Open Xcode once and accept its terms."}
	case err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
		return Ready{Do: "Xcode did not answer. Open it once, wait until it is ready, then check again."}
	case err != nil:
		return Ready{Do: "Install Xcode from the App Store and open it once.", Link: store}
	}
	device, models, do := bestIPhone(out)
	return Ready{OK: do == "", Device: device, Models: models, Do: do}
}

var plainIPhoneRE = regexp.MustCompile(`^iPhone (\d+)$`)

// bestIPhone picks the newest ordinary iPhone that the newest installed iOS can
// be, lists the others, or tells what to do about it. It reads the answer of "simctl list runtimes".
func bestIPhone(list string) (device string, models []string, do string) {
	var parsed struct {
		Runtimes []struct {
			Platform string `json:"platform"`
			Version  string `json:"version"`
			Devices  []struct {
				Name string `json:"name"`
			} `json:"supportedDeviceTypes"`
		} `json:"runtimes"`
	}
	if err := json.Unmarshal([]byte(list), &parsed); err != nil {
		return "", nil, "Update Xcode in the App Store, then check again."
	}
	number, newest := 0, 0.0
	for _, r := range parsed.Runtimes {
		major, minor, _ := strings.Cut(r.Version, ".")
		version, _ := strconv.ParseFloat(major+"."+strings.ReplaceAll(minor, ".", ""), 64)
		if r.Platform != "iOS" || version < newest {
			continue
		}
		newest, device, models, number = version, "", nil, 0
		for _, d := range r.Devices {
			if strings.HasPrefix(d.Name, "iPhone") {
				models = append(models, d.Name)
			}
			if m := plainIPhoneRE.FindStringSubmatch(d.Name); m != nil {
				if n, _ := strconv.Atoi(m[1]); n > number {
					device, number = d.Name, n
				}
			}
		}
	}
	if device == "" {
		return "", nil, "In Xcode, open Settings, Components, and get an iOS version."
	}
	return device, models, ""
}

func webReady() Ready {
	program := findBrowser()
	if why, link := noBrowserHere(program); why != "" {
		return Ready{Do: why, Link: link}
	}
	if program == "" {
		return Ready{Do: "Browser phones need a browser. Phonecrew can get one for testing, apart from your own.", Get: "browser"}
	}
	names := map[string]string{"chrome": "Google Chrome", "google-chrome": "Google Chrome", "google-chrome-stable": "Google Chrome", "chromium": "Chromium", "chromium-browser": "Chromium",
		"msedge": "Microsoft Edge", "microsoft-edge": "Microsoft Edge", "microsoft-edge-stable": "Microsoft Edge", "brave": "Brave", "brave-browser": "Brave"}
	name := strings.TrimSuffix(filepath.Base(program), ".exe")
	return Ready{OK: true, Device: cmp.Or(names[name], name)}
}

func androidReady(ctx context.Context) Ready {
	if why := noEmulator(); why != "" {
		return Ready{Do: why}
	}
	if missing := lacking(); len(missing) > 0 {
		if len(missing) == 1 && missing[0] == "emulator" && emulatorInstalled() != "" {
			return Ready{Do: "The Android Emulator on this computer is version " + emulatorInstalled() + ", which can freeze while it starts. Phonecrew can get the newest one.", Get: "android"}
		}
		return Ready{Do: "Phonecrew can get what Android phones need from Google. You don't need Android Studio.", Get: "android"}
	}
	if why, fixable := cantSpeedUp(ctx); why != "" {
		return Ready{Do: why, Fix: fixable}
	}
	source, err := sourceAVD("")
	if err != nil {
		return Ready{Do: err.Error()}
	}
	return Ready{OK: true, Device: strings.TrimSuffix(filepath.Base(source), ".avd"), Studio: source != ownPhone()}
}
