package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Before Phonecrew writes over the setup or a script, or deletes a script, it
// puts the old one in .phonecrew/history. So nothing that somebody made is ever
// one wrong click away from being gone.

// keptVersions is how many old versions of each file stay.
const keptVersions = 30

const versionTime = "2006-01-02 15.04.05.000000"

func historyDir(dir string) string { return filepath.Join(dir, ".phonecrew", "history") }

// keepVersion copies a file to the history of the setup in dir. A file that
// doesn't exist, or that is the same as its last version, needs no copy.
func keepVersion(dir, file string) error {
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	name := filepath.Base(file)
	old, err := versions(dir, name)
	if err != nil {
		return err
	}
	if len(old) > 0 {
		if last, err := os.ReadFile(filepath.Join(historyDir(dir), old[0])); err == nil && string(last) == string(data) {
			return nil
		}
	}
	if err := os.MkdirAll(historyDir(dir), 0o700); err != nil {
		return err
	}
	// The setup holds test logins, so only the owner may read it.
	if err := writeFile(filepath.Join(historyDir(dir), time.Now().Format(versionTime)+" "+name), data, 0o600); err != nil {
		return err
	}
	for _, v := range old[min(len(old), keptVersions-1):] {
		os.Remove(filepath.Join(historyDir(dir), v))
	}
	return nil
}

// versions lists the kept versions of a file, newest first.
func versions(dir, name string) ([]string, error) {
	entries, err := os.ReadDir(historyDir(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if len(e.Name()) > len(versionTime) && e.Name()[len(versionTime)+1:] == name {
			out = append(out, e.Name())
		}
	}
	slices.Sort(out)
	slices.Reverse(out)
	return out, nil
}

// EarlierSetup is an old version of the setup that still works.
type EarlierSetup struct {
	ID    string    `json:"id"`
	Until time.Time `json:"until"` // when it was replaced
	About string    `json:"about"`
}

// earlierSetups lists them, newest first.
func earlierSetups(file string) ([]EarlierSetup, error) {
	list, err := versions(filepath.Dir(file), filepath.Base(file))
	if err != nil {
		return nil, err
	}
	out := []EarlierSetup{}
	for _, id := range list {
		data, err := os.ReadFile(filepath.Join(historyDir(filepath.Dir(file)), id))
		if err != nil {
			continue
		}
		c, err := ParseConfig(data, file)
		if err != nil {
			continue // it would not help anybody
		}
		until, _ := time.ParseInLocation(versionTime, id[:len(versionTime)], time.Local)
		var groups []string
		for _, g := range c.Groups {
			groups = append(groups, fmt.Sprintf("%d %s", g.Count, g.Name))
		}
		out = append(out, EarlierSetup{ID: id, Until: until, About: strings.Join(groups, ", ")})
	}
	return out, nil
}

// restoreSetup puts an earlier setup back. The one it replaces becomes an
// earlier setup itself.
func restoreSetup(file, id string) (*Config, error) {
	dir := filepath.Dir(file)
	list, err := versions(dir, filepath.Base(file))
	if err != nil {
		return nil, err
	}
	if !slices.Contains(list, id) {
		return nil, errors.New("this earlier setup is gone")
	}
	data, err := os.ReadFile(filepath.Join(historyDir(dir), id))
	if err != nil {
		return nil, err
	}
	c, err := ParseConfig(data, file)
	if err != nil {
		return nil, err
	}
	if err := keepVersion(dir, file); err != nil {
		return nil, err
	}
	return c, writeFile(file, data, 0o600)
}
