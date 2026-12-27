package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Step is one action in a script made with the builder.
type Step struct {
	Do   string `json:"do"`
	Text string `json:"text,omitempty"`
}

// actions maps the builder's words to Maestro commands. Actions without a
// Maestro name are written out by hand in stepNode.
var actions = map[string]struct {
	command  string
	needText bool
}{
	"open":       {"launchApp", false},
	"open-fresh": {"launchApp", false},
	"tap":        {"tapOn", true},
	"type":       {"inputText", true},
	"username":   {"inputText", false},
	"password":   {"inputText", false},
	"see":        {"assertVisible", true},
	"not-see":    {"assertNotVisible", true},
	"find":       {"scrollUntilVisible", true},
	"clear":      {"eraseText", false},
	"back":       {"back", false},
	"hide-keys":  {"hideKeyboard", false},
	"photo":      {"takeScreenshot", true},
	"link":       {"openLink", true},
	"enter":      {"pressKey", false},
	"spot":       {"tapOn", true},
}

const scriptHead = "appId: ${APP_ID}\n---\n"

// StepsToScript writes a Maestro script.
func StepsToScript(steps []Step) (string, error) {
	if len(steps) == 0 {
		return "", errors.New("add at least one step")
	}
	list := &yaml.Node{Kind: yaml.SequenceNode}
	for i, s := range steps {
		n, err := stepNode(s)
		if err != nil {
			return "", fmt.Errorf("step %d: %w", i+1, err)
		}
		list.Content = append(list.Content, n)
	}
	var out bytes.Buffer
	out.WriteString(scriptHead)
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(list); err != nil {
		return "", err
	}
	return out.String(), nil
}

func stepNode(s Step) (*yaml.Node, error) {
	a, ok := actions[s.Do]
	if !ok {
		return nil, fmt.Errorf("unknown action %q", s.Do)
	}
	if a.needText && strings.TrimSpace(s.Text) == "" {
		return nil, fmt.Errorf("%s needs a text", s.Do)
	}
	var value any
	switch s.Do {
	case "back", "hide-keys", "clear":
		n := &yaml.Node{}
		return n, n.Encode(a.command)
	case "open", "open-fresh":
		launch := struct {
			ClearState bool              `yaml:"clearState,omitempty"`
			Arguments  map[string]string `yaml:"arguments"`
		}{s.Do == "open-fresh", map[string]string{"BACKEND_URL": "${BACKEND_URL}"}}
		value = launch
	case "username":
		value = "${USERNAME}"
	case "password":
		value = "${PASSWORD}"
	case "enter":
		value = "Enter"
	case "spot":
		x, y, ok := readSpot(s.Text)
		if !ok {
			return nil, errors.New("write the spot as 50%,30%: how far from the left and from the top")
		}
		value = map[string]string{"point": spotText(x, y)}
	case "find":
		value = map[string]string{"element": s.Text}
	case "link":
		link, err := fullLink(s.Text)
		if err != nil {
			return nil, err
		}
		value = link
	default:
		value = s.Text
	}
	n := &yaml.Node{}
	return n, n.Encode(map[string]any{a.command: value})
}

// ScriptToSteps reads a script back into builder steps. It returns false when
// the script uses anything the builder can't show, so nothing is lost by
// editing it there.
func ScriptToSteps(text string) ([]Step, bool) {
	dec := yaml.NewDecoder(strings.NewReader(text))
	var head map[string]any
	var body []any
	if dec.Decode(&head) != nil || len(head) != 1 || head["appId"] != "${APP_ID}" || dec.Decode(&body) != nil {
		return nil, false
	}
	if strings.Contains(text, "#") { // comments would be lost
		return nil, false
	}
	var steps []Step
	for _, item := range body {
		s, ok := readStep(item)
		if !ok {
			return nil, false
		}
		steps = append(steps, s)
	}
	return steps, len(steps) > 0
}

func readStep(item any) (Step, bool) {
	if word, ok := item.(string); ok {
		for _, do := range []string{"back", "hide-keys", "clear"} {
			if actions[do].command == word {
				return Step{Do: do}, true
			}
		}
		return Step{}, false
	}
	m, ok := item.(map[string]any)
	if !ok || len(m) != 1 {
		return Step{}, false
	}
	// Compare against what the builder itself would write.
	var candidates []Step
	for command, value := range m {
		text, _ := value.(string)
		if inner, ok := value.(map[string]any); ok && command == "scrollUntilVisible" {
			text, _ = inner["element"].(string)
		} else if ok && command == "tapOn" {
			text, _ = inner["point"].(string)
		}
		for do, a := range actions {
			if a.command != command {
				continue
			}
			s := Step{Do: do}
			if a.needText {
				s.Text = text
			}
			candidates = append(candidates, s)
		}
	}
	// "${USERNAME}" fits both "username" and "type": prefer the one without text.
	sort.Slice(candidates, func(i, j int) bool { return len(candidates[i].Text) < len(candidates[j].Text) })
	want, err := yaml.Marshal(item)
	if err != nil {
		return Step{}, false
	}
	for _, s := range candidates {
		n, err := stepNode(s)
		if err != nil {
			continue
		}
		var back any
		if n.Decode(&back) != nil {
			continue
		}
		if got, err := yaml.Marshal(back); err == nil && bytes.Equal(got, want) {
			return s, true
		}
	}
	return Step{}, false
}

var scriptRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _-]{0,60}\.yaml$`)

// Scripts is the folder that holds the scripts, next to the fleet file.
type Scripts struct{ dir string }

func (s Scripts) List() ([]string, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	names := []string{}
	for _, e := range entries {
		if !e.IsDir() && scriptRE.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names, err
}

// path finds a script, with or without .yaml at the end of its name.
func (s Scripts) path(name string) (string, error) {
	name = strings.TrimSuffix(name, ".yaml") + ".yaml"
	if !scriptRE.MatchString(name) {
		return "", errors.New("a script name can have letters, numbers, spaces and dashes")
	}
	return filepath.Join(s.dir, name), nil
}

func (s Scripts) Read(name string) (string, error) {
	path, err := s.path(name)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("there is no script called %s", name)
	}
	return string(data), err
}

func (s Scripts) Save(name, text string) error {
	path, err := s.path(name)
	if err != nil {
		return err
	}
	if err := checkScript(text); err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	if err := keepVersion(filepath.Dir(s.dir), path); err != nil {
		return err
	}
	return writeFile(path, []byte(text), 0o644)
}

func (s Scripts) Delete(name string) error {
	path, err := s.path(name)
	if err != nil {
		return err
	}
	if err := keepVersion(filepath.Dir(s.dir), path); err != nil {
		return err
	}
	return os.Remove(path)
}

// checkScript catches broken files early. maestro-runner checks each command
// itself when the script runs.
func checkScript(text string) error {
	dec := yaml.NewDecoder(strings.NewReader(text))
	var head map[string]any
	if err := dec.Decode(&head); err != nil {
		return fmt.Errorf("the script must start with appId: %w", err)
	}
	if head["appId"] == nil {
		return errors.New("the script must start with a line such as appId: ${APP_ID}")
	}
	var body []any
	if err := dec.Decode(&body); err != nil {
		return fmt.Errorf("the steps after --- can't be read: %w", err)
	}
	return nil
}

// writeFile replaces a file in one go, so a crash never leaves half of it.
func writeFile(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".phonecrew-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if err == nil && mode&0o077 == 0 {
		err = onlyMine(tmp.Name())
	}
	if err == nil {
		err = tmp.Sync() // else a power cut could leave an empty file under the good name
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return moveFile(tmp.Name(), path)
}

// moveFile gives a file its final name, over an older one. Windows refuses that
// for as long as somebody reads the older one, which is a moment only.
func moveFile(from, to string) error {
	for began := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if err := os.Rename(from, to); err == nil || !movesLate(err) || time.Since(began) > 2*time.Second {
			return err
		}
	}
}
