package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// StepsToPlay reads a script for the phones that test a website, which
// maestro-runner can't play on. It understands more than the builder shows:
// also how people and AI apps write the usual commands by hand.
func StepsToPlay(text string) ([]Step, error) {
	dec := yaml.NewDecoder(strings.NewReader(text))
	var head map[string]any
	var body []any
	if err := errors.Join(dec.Decode(&head), dec.Decode(&body)); err != nil {
		return nil, fmt.Errorf("the script can't be read: %w", err)
	}
	var steps []Step
	for i, item := range body {
		s, err := stepToPlay(item)
		if err != nil {
			return nil, fmt.Errorf("step %d %w", i+1, err)
		}
		steps = append(steps, s)
	}
	if len(steps) == 0 {
		return nil, errors.New("the script has no steps")
	}
	return steps, nil
}

// plainCommands are the commands of Maestro that a website can follow, with the
// word that the player here has for each. Settings that only say how patiently
// to try are left out, since every step here waits by itself.
var plainCommands = map[string]string{
	"launchApp": "open", "tapOn": "tap", "inputText": "type", "eraseText": "clear", "pressKey": "enter",
	"assertVisible": "see", "assertNotVisible": "not-see", "extendedWaitUntil": "see", "scrollUntilVisible": "find", "scroll": "scroll",
	"back": "back", "hideKeyboard": "hide-keys", "takeScreenshot": "photo", "openLink": "link", "waitForAnimationToEnd": "rest",
}

var patience = map[string]bool{"timeout": true, "retryTapIfNoChange": true, "waitToSettleTimeoutMs": true, "waitUntilVisible": true, "label": true,
	"direction": true, "speed": true, "visibilityPercentage": true, "centerElement": true, "arguments": true, "stopApp": true, "permissions": true}

func stepToPlay(item any) (Step, error) {
	command, with := "", any(nil)
	switch item := item.(type) {
	case string:
		command = item
	case map[string]any:
		if len(item) != 1 {
			return Step{}, errors.New("has more than one command")
		}
		for command, with = range item {
		}
	default:
		return Step{}, errors.New("is not a command")
	}
	do, known := plainCommands[command]
	if !known {
		return Step{}, fmt.Errorf("uses %s, which works only on phones that have your app, not on a website", command)
	}
	s := Step{Do: do}
	settings, detailed := with.(map[string]any)
	if !detailed {
		if with != nil {
			s.Text = fmt.Sprint(with)
		}
		settings = nil
	}
	for _, key := range slices.Sorted(maps.Keys(settings)) {
		value := settings[key]
		inner, nested := value.(map[string]any)
		switch {
		case patience[key]:
		case nested && (key == "visible" || key == "notVisible" || key == "element"):
			name := inner["text"]
			if name == nil {
				name = inner["id"]
			}
			if name == nil || len(inner) != 1 {
				return Step{}, fmt.Errorf("finds a thing in a way that works only on phones that have your app. Use its text: %s", command)
			}
			s.Text = fmt.Sprint(name)
		case key == "text" || key == "id" || key == "link" || key == "path" || key == "element" || key == "visible" || key == "notVisible":
			s.Text = fmt.Sprint(value)
		case key == "point" && command == "tapOn":
			s = Step{Do: "spot", Text: fmt.Sprint(value)}
		case key == "clearState" && command == "launchApp":
			if value == true {
				s.Do = "open-fresh"
			}
		case key == "appId" && value == "${APP_ID}":
		default:
			return Step{}, fmt.Errorf("uses %s with %q, which works only on phones that have your app, not on a website", command, key)
		}
		if key == "notVisible" {
			s.Do = "not-see"
		}
	}
	if command == "pressKey" {
		key := strings.ToLower(s.Text)
		s = Step{Do: map[string]string{"enter": "enter", "back": "back"}[key]}
		if s.Do == "" {
			return Step{}, fmt.Errorf("presses %q. On a website, only Enter and Back can be pressed", key)
		}
	}
	switch s.Do {
	case "tap", "see", "not-see", "find", "link", "type":
		if strings.TrimSpace(s.Text) == "" {
			return Step{}, fmt.Errorf("does not say what to %s", map[string]string{"tap": "tap", "see": "look for", "not-see": "look for", "find": "scroll to", "link": "open", "type": "type"}[s.Do])
		}
	case "spot", "photo":
	default:
		s.Text = ""
	}
	if s.Do == "type" {
		switch s.Text {
		case "${PASSWORD}":
			s = Step{Do: "password"}
		case "${USERNAME}":
			s = Step{Do: "username"}
		}
	}
	return s, nil
}
