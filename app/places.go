package main

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
)

// A phone keeps its relay port for as long as it exists. Apps and web pages save
// a sign-in under the address of the backend, so a phone that got another port
// because somebody added a phone before it would have to sign in again.

func placesFile(dir string) string { return filepath.Join(dir, ".phonecrew", "ports.json") }

// loadPlaces reads the ports that phones have had. Without the file, phones just
// get new ones.
func loadPlaces(dir string) map[string]int {
	places := map[string]int{}
	if data, err := os.ReadFile(placesFile(dir)); err == nil {
		json.Unmarshal(data, &places)
	}
	return places
}

func savePlaces(dir string, places map[string]int) error {
	if maps.Equal(places, loadPlaces(dir)) {
		return nil
	}
	data, err := json.MarshalIndent(places, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(placesFile(dir)), 0o700); err != nil {
		return err
	}
	return writeFile(placesFile(dir), data, 0o600)
}

// givePorts gives every phone the port it had, or a new one that no other phone
// has had, as long as there is one.
func (c *Config) givePorts() {
	places := loadPlaces(c.dir)
	first, last := c.Relay.FirstPort, c.Relay.FirstPort+2*maxPhones
	taken := map[int]bool{}
	for _, p := range c.phones {
		if port := places[p.Name]; port >= first && port < last && !taken[port] {
			p.Port, taken[port] = port, true
		}
	}
	reserved := maps.Clone(taken)
	for _, port := range places {
		reserved[port] = true
	}
	next := func(used map[int]bool) int {
		for port := first; port < last; port++ {
			if !used[port] {
				return port
			}
		}
		return 0
	}
	for _, p := range c.phones {
		if p.Port != 0 {
			continue
		}
		if p.Port = next(reserved); p.Port == 0 {
			p.Port = next(taken)
		}
		taken[p.Port], reserved[p.Port] = true, true
	}
}

// keepPorts writes down which port every phone has.
func (c *Config) keepPorts() error {
	places := loadPlaces(c.dir)
	for _, p := range c.phones {
		if p.Port == 0 {
			continue
		}
		for name, port := range places {
			if port == p.Port && name != p.Name {
				delete(places, name)
			}
		}
		places[p.Name] = p.Port
	}
	return savePlaces(c.dir, places)
}

// movePorts gives the ports of renamed groups' phones to their new names.
func movePorts(dir string, names map[string]string, phones []*Phone) error {
	places := loadPlaces(dir)
	moved := maps.Clone(places)
	for _, p := range phones {
		to := names[p.Group]
		if port, had := places[p.Name]; had && to != "" && to != p.Group {
			if _, taken := moved[phoneName(to, p.Index)]; !taken {
				moved[phoneName(to, p.Index)] = port
				delete(moved, p.Name)
			}
		}
	}
	return savePlaces(dir, moved)
}

// highestPort is the last port the relay uses.
func (c *Config) highestPort() int {
	port := c.Relay.FirstPort - 1
	for _, p := range c.phones {
		port = max(port, p.Port)
	}
	return port
}
