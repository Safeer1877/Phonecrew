package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// A Place is where a phone believes to be. Apps for field work often allow a
// clock-in only at the right place.
type Place struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

func (a Place) args() fields {
	return fields{"latitude": a.Lat, "longitude": a.Lon, "accuracy": 10}
}

func (a Place) check() error {
	if a.Lat < -90 || a.Lat > 90 || a.Lon < -180 || a.Lon > 180 {
		return errors.New("a place is a latitude from -90 to 90 and a longitude from -180 to 180, such as 51.5074, -0.1278")
	}
	return nil
}

func (a Place) String() string {
	number := func(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }
	return number(a.Lat) + ", " + number(a.Lon)
}

// readPlace reads "51.5074, -0.1278", as maps show and copy it.
func readPlace(text string) (Place, error) {
	lat, lon, _ := strings.Cut(text, ",")
	a, err1 := strconv.ParseFloat(strings.TrimSpace(lat), 64)
	b, err2 := strconv.ParseFloat(strings.TrimSpace(lon), 64)
	if err1 != nil || err2 != nil {
		return Place{}, errors.New("write a place as latitude, longitude, such as 51.5074, -0.1278")
	}
	return Place{a, b}, Place{a, b}.check()
}

var placeLock sync.Mutex

func locationsFile(dir string) string { return filepath.Join(dir, ".phonecrew", "locations.json") }

func loadLocations(dir string) map[string]Place {
	out := map[string]Place{}
	if data, err := os.ReadFile(locationsFile(dir)); err == nil {
		json.Unmarshal(data, &out)
	}
	return out
}

// loadPlace is where a phone was put last, or nil.
func loadPlace(dir, phone string) *Place {
	if at, ok := loadLocations(dir)[phone]; ok {
		return &at
	}
	return nil
}

// savePlace remembers it for the next start.
func savePlace(dir, phone string, at Place) error {
	placeLock.Lock()
	defer placeLock.Unlock()
	all := loadLocations(dir)
	all[phone] = at
	data, err := json.MarshalIndent(all, "", " ")
	if err != nil {
		return err
	}
	return writeFile(locationsFile(dir), data, 0o600)
}

// Locate puts phones at a place, now and after every start.
func (f *Fleet) Locate(ctx context.Context, phones []*Phone, at Place) error {
	if err := at.check(); err != nil {
		return err
	}
	return f.each(ctx, phones, f.perComputer(quick), func(p *Phone) error {
		if err := f.with(ctx, p, func(d Device) error { return locate(ctx, d, p, at) }); err != nil {
			return err
		}
		f.say(p, "is at %s", at)
		return savePlace(f.c.dir, p.Name, at)
	})
}

func locate(ctx context.Context, d Device, p *Phone, at Place) error {
	l, ok := d.(interface {
		Locate(context.Context, *Phone, Place) error
	})
	if !ok {
		return errors.New("this kind of phone can't change its place")
	}
	return l.Locate(ctx, p, at)
}

func (d *iosDevice) Locate(ctx context.Context, p *Phone, at Place) error {
	return d.simctl(ctx, p, "location", "set", fmt.Sprintf("%f,%f", at.Lat, at.Lon))
}

func (d *emulatorDevice) Locate(ctx context.Context, p *Phone, at Place) error {
	serial, err := d.running(ctx, p)
	if err != nil {
		return err
	}
	return console(ctx, serial, "geo", "fix", fmt.Sprintf("%f", at.Lon), fmt.Sprintf("%f", at.Lat)) // longitude first
}
