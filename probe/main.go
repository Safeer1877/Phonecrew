package main

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/mingo023/zoes-device/device"
	"github.com/mingo023/zoes-device/ios"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	ctx := context.Background()
	dir, _ := os.MkdirTemp("", "p")
	b := &ios.Backend{Dir: dir}
	s, err := b.Open(ctx, os.Args[1])
	must(err)
	defer s.Close()
	fmt.Println("screen", s.Screen())
	shot := func(n string) {
		d, err := s.Screenshot(ctx)
		fmt.Println("shot", n, len(d), err)
		os.WriteFile("shots/"+n+".png", d, 0o644)
	}
	for i, o := range []device.StreamOptions{{Bitrate: 2e6, Scale: .45, FPS: 60, KeyInterval: 10 * time.Second}, {Bitrate: 4e6, FPS: 30, KeyInterval: 2 * time.Second}, {Bitrate: 2e6, Scale: .45, KeyInterval: 10 * time.Second}} {
		fmt.Println("=== options", i, o)
		must(s.Press(ctx, device.Home))
		began := time.Now()
		st, err := s.OpenStream(ctx, o)
		must(err)
		var mu sync.Mutex
		var fs []device.Frame
		go func() {
			for f := range st.Frames() {
				mu.Lock()
				fs = append(fs, f)
				mu.Unlock()
			}
		}()
		time.Sleep(4 * time.Second)
		if i == 0 {
			shot("before")
		}
		down := time.Now()
		must(s.Touch(ctx, device.Touch{Phase: device.Down, X: .8, Y: .5}))
		n := 0
		for time.Since(down) < 1500*time.Millisecond {
			p := float64(time.Since(down)) / 1.5e9
			if p > .5 {
				p = 1 - p
			}
			must(s.Touch(ctx, device.Touch{Phase: device.Move, X: .8 - 1.2*p, Y: .5}))
			n++
			if i == 0 && n == 80 {
				go shot("during")
			}
			time.Sleep(8 * time.Millisecond)
		}
		must(s.Touch(ctx, device.Touch{Phase: device.Up, X: .8, Y: .5}))
		up := time.Now()
		time.Sleep(2 * time.Second)
		fmt.Println("moves", n, "stream error", st.Err())
		mu.Lock()
		for _, f := range fs {
			mark := " "
			if f.At.After(down) {
				mark = "*"
			}
			if f.At.After(up) {
				mark = "-"
			}
			k := ""
			if f.Key {
				k = "K"
			}
			fmt.Printf("%s%d:%d%s ", mark, f.At.Sub(began).Milliseconds(), len(f.Data), k)
		}
		fmt.Println()
		mu.Unlock()
		st.Close()
		time.Sleep(time.Second)
	}
}
