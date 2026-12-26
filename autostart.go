package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Set times need Phonecrew to be open. So it can open by itself, without a
// window, when the person signs in to the computer.

// startFile is what makes a Mac or Linux open Phonecrew, or "" elsewhere.
func startFile() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "LaunchAgents", "io.github.safeer1877.phonecrew.plist"), nil
	case "linux":
		dir := os.Getenv("XDG_CONFIG_HOME")
		if dir == "" {
			dir = filepath.Join(home, ".config")
		}
		return filepath.Join(dir, "autostart", "phonecrew.desktop"), nil
	}
	return "", nil
}

// startText is what stands in that file.
func startText(system string, words []string) (string, error) {
	if system == "darwin" {
		var args strings.Builder
		safe := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
		for _, w := range words {
			fmt.Fprintf(&args, "\t\t<string>%s</string>\n", safe.Replace(w))
		}
		return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>io.github.safeer1877.phonecrew</string>
	<key>ProgramArguments</key>
	<array>
` + args.String() + `	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>AbandonProcessGroup</key>
	<true/>
</dict>
</plist>
`, nil
	}
	quoted := make([]string, len(words))
	for i, w := range words {
		if strings.ContainsAny(w, "\n\r") {
			return "", errors.New("Phonecrew's folder has a name that can't be written down")
		}
		// The desktop entry rules: backslashes for the string, and again for the quotes.
		quoted[i] = `"` + strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`).Replace(w) + `"`
	}
	return "[Desktop Entry]\nType=Application\nName=Phonecrew\nExec=" + strings.Join(quoted, " ") + "\nX-GNOME-Autostart-enabled=true\n", nil
}

// autostart tells whether Phonecrew opens when the person signs in.
func autostart() bool { return startsNow() != "" }

// startsNow is what is written down to be opened, or "".
func startsNow() string {
	if runtime.GOOS == "windows" {
		return startsWithWindows()
	}
	file, err := startFile()
	if err != nil {
		return ""
	}
	text, _ := os.ReadFile(file)
	return string(text)
}

// setAutostart switches that on or off, for this setup.
func (s *Server) setAutostart(on bool) error {
	exe, err := program()
	if err != nil {
		return err
	}
	words := []string{exe, "page", "--no-browser", "-f", s.file, "--port", fmt.Sprint(s.port)}
	if runtime.GOOS == "windows" {
		return startWithWindows(on, words)
	}
	file, err := startFile()
	if err != nil {
		return err
	}
	if !on {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	text, err := startText(runtime.GOOS, words)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return writeFile(file, []byte(text), 0o644)
}

// followApp keeps that right after the app was moved, or replaced by a newer one.
func (s *Server) followApp() {
	if s.port != 0 && strings.Contains(startsNow(), filepath.Base(filepath.Dir(s.file))) { // not that of another setup
		s.setAutostart(true)
	}
}
