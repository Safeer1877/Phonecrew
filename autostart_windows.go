package main

import (
	"errors"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

// Windows opens what stands under this key when somebody signs in.
const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func startsWithWindows() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	line, _, _ := k.GetStringValue("Phonecrew")
	return line
}

func startWithWindows(on bool, words []string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		if err := k.DeleteValue("Phonecrew"); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	line := ""
	for i, w := range words {
		if i > 0 {
			line += " "
		}
		line += syscall.EscapeArg(w)
	}
	return k.SetStringValue("Phonecrew", line)
}
