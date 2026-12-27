package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// Browser phones need a browser. Nearly every computer has one; for the others,
// such as a server in the cloud, Phonecrew fetches the Chrome that Google makes
// for testing. It is kept apart from any browser of the person.

var chromeList = "https://googlechromelabs.github.io/chrome-for-testing/last-known-good-versions-with-downloads.json"

var chromeKind = map[string]string{"linux/amd64": "linux64", "linux/arm64": "linux-arm64", "darwin/arm64": "mac-arm64", "darwin/amd64": "mac-x64", "windows/amd64": "win64"}[runtime.GOOS+"/"+runtime.GOARCH]

// ownBrowser is the program inside it.
func ownBrowser() string {
	home, err := ownHome()
	if err != nil {
		return ""
	}
	program := "chrome"
	switch runtime.GOOS {
	case "windows":
		program = "chrome.exe"
	case "darwin":
		program = "Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"
	}
	return filepath.Join(home, "browser", program)
}

// findChrome looks up the newest stable one.
func findChrome(ctx context.Context) (parcel, error) {
	data, err := fetchText(ctx, chromeList)
	if err != nil {
		return parcel{}, fmt.Errorf("could not read Google's list of browsers: %w", err)
	}
	var list struct {
		Channels struct {
			Stable struct {
				Downloads struct {
					Chrome []struct{ Platform, URL string }
				}
			}
		}
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return parcel{}, err
	}
	for _, c := range list.Channels.Stable.Downloads.Chrome {
		if c.Platform != chromeKind {
			continue
		}
		p := parcel{link: c.URL}
		r, err := http.NewRequestWithContext(ctx, "HEAD", c.URL, nil)
		if err != nil {
			return parcel{}, err
		}
		if resp, err := http.DefaultClient.Do(r); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				p.size = max(0, resp.ContentLength)
			}
		}
		return p, nil
	}
	return parcel{}, errors.New("Google makes no browser for this kind of computer")
}

func getBrowser(ctx context.Context, say func(Progress)) error {
	p, err := findChrome(ctx)
	if err != nil {
		return err
	}
	home, err := ownHome()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	if err := enoughRoom(home, p.size*androidRoom); err != nil {
		return err
	}
	link, err := url.Parse(p.link)
	if err != nil {
		return err
	}
	name := path.Base(link.Path) // everything is in a folder of the same name
	file := filepath.Join(home, "downloads", name)
	g := Progress{What: "Getting Google Chrome for Testing", Total: p.size, Step: 1, Steps: 1}
	say(g)
	if err := fetchFile(ctx, p, file, func(n int64) { g.Done = n; say(g) }); err != nil {
		return err
	}
	g.What, g.Done, g.Total = "Unpacking Google Chrome for Testing", 0, 0
	say(g)
	if err := unpackInto(ctx, file, strings.TrimSuffix(name, ".zip"), filepath.Join(home, "browser"), func(int64) {}); err != nil {
		return err
	}
	return os.Remove(file)
}

func browserOffer(ctx context.Context) *Offer {
	switch ready := webReady(); {
	case ready.OK:
		return &Offer{Has: ready.Device}
	case ready.Get == "": // another one wouldn't start here either
		return &Offer{Lacks: true, Problem: ready.Do}
	}
	o := &Offer{Lacks: true}
	p, err := findChrome(ctx)
	if err != nil {
		o.Problem = err.Error()
	}
	o.Size = p.size
	return o
}
