// Command phonecrew runs many light iPhone and Android simulators at once, each
// with its own role, login and IP address, and plays test scripts on them.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
)

const usage = `phonecrew runs many light test phones at once.

  phonecrew check                 is everything installed?
  phonecrew plan                  list the phones, without starting any
  phonecrew capacity              add phones one by one and find how many fit
  phonecrew up                    start the phones and install the app
  phonecrew run [scenario]        play each group's script, or a named scenario
  phonecrew do launch|stop|install
  phonecrew do open <link>
  phonecrew do shot <folder>      save a screenshot of every phone
  phonecrew relay                 keep the relay open while you use phones by hand
  phonecrew status
  phonecrew down [--erase]        switch phones off; --erase also deletes them

Options, after the command:
  -f file       fleet file (default fleet.yaml)
  --only list   some groups or phones, for example --only guards,managers-1
  --flow file   with run: the same script on every chosen phone
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := cli(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "phonecrew:", err)
		os.Exit(1)
	}
}

func cli(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(usage)
		return nil
	}
	command := args[0]
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	file := fs.String("f", "fleet.yaml", "")
	only := fs.String("only", "", "")
	flow := fs.String("flow", "", "")
	erase := fs.Bool("erase", false, "")

	// Accept options before and after words, as in: run shift-day --only guards
	var words []string
	for rest := args[1:]; ; {
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		words = append(words, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	most, known := map[string]int{"check": 0, "plan": 0, "capacity": 0, "up": 0, "run": 1, "do": 2, "relay": 0, "status": 0, "down": 0}[command]
	if !known {
		return fmt.Errorf("unknown command %q, see phonecrew help", command)
	}
	if len(words) > most {
		return fmt.Errorf("%s doesn't understand %q", command, words[most])
	}

	c, err := LoadConfig(*file)
	if err != nil {
		return err
	}
	phones, err := c.Select(*only)
	if err != nil {
		return err
	}
	f := NewFleet(c, os.Stdout)
	if *only == "" && (command == "status" || command == "down") {
		extra, err := c.leftovers(ctx)
		if err != nil {
			return err
		}
		phones = append(phones[:len(phones):len(phones)], extra...)
	}
	switch command {
	case "check":
		return check(ctx, c, phones)
	case "plan":
		for _, p := range phones {
			user := p.Account.Username
			if user == "" {
				user = "no login"
			}
			f.say(p, "%-8s %-12s %-15s %-22s %s", p.Platform, p.Role, p.IP, p.BackendURL(), user)
		}
		return nil
	case "capacity":
		return f.Capacity(ctx, phones)
	case "up":
		return f.Up(ctx, phones)
	case "run":
		scenario := ""
		if len(words) == 1 {
			scenario = words[0]
		}
		return f.Run(ctx, phones, scenario, *flow)
	case "do":
		return do(ctx, f, phones, words)
	case "relay":
		relay, err := StartRelay(c, phones)
		if err != nil {
			return err
		}
		fmt.Printf("Relay open for %d phones. Press Ctrl-C to stop.\n", len(phones))
		<-ctx.Done()
		relay.Close()
		return nil
	case "status":
		return f.Status(ctx, phones)
	default:
		return f.Down(ctx, phones, *erase)
	}
}

func do(ctx context.Context, f *Fleet, phones []*Phone, words []string) error {
	if len(words) == 0 {
		return errors.New("do needs an action: launch, stop, install, open or shot")
	}
	action, arg := words[0], ""
	if len(words) == 2 {
		arg = words[1]
	}
	if needs := action == "open" || action == "shot"; needs != (arg != "") {
		return fmt.Errorf("do %s: wrong number of words, see phonecrew help", action)
	}
	if action == "shot" {
		if err := os.MkdirAll(arg, 0o755); err != nil {
			return err
		}
	}
	return f.each(ctx, phones, 4, func(p *Phone) error {
		d := f.c.device(p)
		var err error
		switch action {
		case "launch":
			err = d.Launch(ctx, p)
		case "stop":
			err = d.Stop(ctx, p)
		case "install":
			if p.App.Path == "" {
				return errors.New("the app has no path in the fleet file")
			}
			err = d.Install(ctx, p)
		case "open":
			err = d.OpenURL(ctx, p, arg)
		case "shot":
			err = d.Screenshot(ctx, p, filepath.Join(arg, p.Name+".png"))
		default:
			return fmt.Errorf("unknown action %q", action)
		}
		if err == nil {
			f.say(p, "%s done", action)
		}
		return err
	})
}

// check looks for every tool and file the chosen phones need.
func check(ctx context.Context, c *Config, phones []*Phone) error {
	type need struct{ tool, fix string }
	needs := []need{{"maestro-runner", "see https://github.com/devicelab-dev/maestro-runner#install"}}
	platforms := map[string]bool{}
	for _, p := range phones {
		platforms[p.Platform] = true
	}
	if platforms["ios"] {
		needs = append(needs, need{"xcrun", "install Xcode from the App Store"})
		if *c.IOS.Slim {
			needs = append(needs, need{"simslim", "run: brew install mobai-app/tap/simslim"})
		}
	}
	if platforms["android"] {
		needs = append(needs, need{"adb", "install Android Studio, then add its platform-tools folder to PATH"})
		if c.Android.Engine == "redroid" {
			needs = append(needs, need{"docker", "see docs/android-containers.md"})
		} else {
			needs = append(needs, need{"emulator", "install Android Studio, then add its emulator folder to PATH"})
		}
	}
	problems := 0
	report := func(ok bool, what, fix string) {
		if ok {
			fmt.Printf("ok       %s\n", what)
			return
		}
		problems++
		fmt.Printf("MISSING  %s: %s\n", what, fix)
	}
	for _, n := range needs {
		_, err := exec.LookPath(n.tool)
		report(err == nil, n.tool, n.fix)
	}
	seen := map[string]bool{"": true}
	for _, p := range phones {
		for _, path := range []string{p.App.Path, p.Flow} {
			if !seen[path] {
				seen[path] = true
				_, err := os.Stat(path)
				report(err == nil, path, "file not found")
			}
		}
	}
	if m, err := readMemory(ctx); err != nil {
		report(false, "memory reading", err.Error())
	} else {
		fmt.Printf("ok       %d%% of memory is free\n", m.FreePercent)
	}
	if problems > 0 {
		return fmt.Errorf("%d things are missing", problems)
	}
	return nil
}
