// Command phonecrew runs many light iPhone and Android simulators at once, each
// with its own role, login and IP address, and plays test scripts on them.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const version = "1.3.0"

const usage = `phonecrew runs many light test phones at once.

  phonecrew                       open the page in your browser and do everything there

  phonecrew check                 is everything installed?
  phonecrew plan                  list the phones, without starting any
  phonecrew speed                 add phones one by one and measure how smooth it stays
  phonecrew up                    start the phones and install the app
  phonecrew run [scenario]        play each group's script, or a named scenario
  phonecrew do launch|stop|install
  phonecrew do open <link>
  phonecrew do shot <folder>      save a screenshot of every phone
  phonecrew relay                 keep the relay open while you use phones by hand
  phonecrew status
  phonecrew down [--erase]        switch phones off; --erase also deletes them
  phonecrew mcp                   for AI apps: let them use the phones
  phonecrew get android|browser   fetch what phones need and this computer lacks

Options, after the command:
  -f file       fleet file (default fleet.yaml)
  --only list   some groups or phones, for example --only guards,managers-1
  --flow file   with run: the same script on every chosen phone
  --port n      port of the page (default 8700)
  --yes         with get: you have read Google's terms and accept them
`

var helpWords = []string{"help", "-h", "-help", "--help"}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	useTerminal()
	if err := cli(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "phonecrew:", err)
		os.Exit(1)
	}
}

func cli(ctx context.Context, args []string) error {
	if exe, err := program(); err == nil && isApp(exe) && len(args) == 0 {
		return openApp(ctx, exe, defaultFleetFile(), defaultPagePort)
	}
	if err := findTools(); err != nil {
		return err
	}
	if len(args) == 0 || strings.HasPrefix(args[0], "-") && !slices.Contains(helpWords, args[0]) {
		args = append([]string{"page"}, args...)
	}
	if slices.Contains(helpWords, args[0]) {
		fmt.Print(usage)
		return nil
	}
	command := args[0]
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	file := fs.String("f", defaultFleetFile(), "")
	only := fs.String("only", "", "")
	flow := fs.String("flow", "", "")
	erase := fs.Bool("erase", false, "")
	port := fs.Int("port", defaultPagePort, "")
	hidden := fs.Bool("no-browser", false, "")
	yes := fs.Bool("yes", false, "")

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
	most, known := map[string]int{"check": 0, "plan": 0, "speed": 0, "page": 0, "mcp": 0, "up": 0, "run": 1, "do": 2, "relay": 0, "status": 0, "down": 0, "get": 1}[command]
	if !known {
		return fmt.Errorf("unknown command %q, see phonecrew help", command)
	}
	if len(words) > most {
		return fmt.Errorf("%s doesn't understand %q", command, words[most])
	}

	switch command {
	case "page":
		return openPage(ctx, *file, *port, !*hidden)
	case "mcp":
		return bridgeMCP(ctx, *file, *port)
	case "run":
		return runInTerminal(ctx, *file, *port, *only, strings.Join(words, ""), *flow, os.Stdout)
	case "get":
		if len(words) == 0 {
			return errors.New("get what: android or browser?")
		}
		return getInTerminal(ctx, words[0], *yes)
	}
	c, err := LoadConfig(*file)
	if err != nil {
		return err
	}
	phones, err := c.Select(*only)
	if err != nil {
		return err
	}
	f := NewFleet(c, printTo(os.Stdout))
	if *only == "" && (command == "status" || command == "down") {
		extra, err := f.leftovers(ctx)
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
	case "speed":
		return speedOnly(ctx, *file, *only)
	case "up":
		return f.Up(ctx, phones, false)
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
		if err := f.Down(ctx, phones, *erase); err != nil || !*erase || *only != "" {
			return err
		}
		return f.EraseMasters(ctx)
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
	if action == "open" {
		var err error
		if arg, err = fullLink(arg); err != nil {
			return err
		}
	}
	if action == "shot" {
		if err := os.MkdirAll(arg, 0o755); err != nil {
			return err
		}
	}
	return f.each(ctx, phones, slots(quick), func(p *Phone) error {
		if p.App.none() && (action == "launch" || action == "stop" || action == "install") {
			return errNoApp(p)
		}
		if action == "launch" {
			return f.launch(ctx, p)
		}
		if action == "install" && p.App.Path == "" {
			return errors.New("no app file is chosen for this phone, so there is nothing to install")
		}
		err := f.with(ctx, p, func(d Device) error {
			switch action {
			case "stop":
				if p.App.website() {
					return errors.New("this phone tests a website, and that has nothing to stop")
				}
				return d.Stop(ctx, p)
			case "install":
				return f.install(ctx, p)
			case "open":
				return d.OpenURL(ctx, p, arg)
			case "shot":
				return d.Screenshot(ctx, p, filepath.Join(arg, p.Name+".png"))
			default:
				return fmt.Errorf("unknown action %q", action)
			}
		})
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
	uses := map[string]bool{}
	for _, p := range phones {
		uses[p.Engine] = true
	}
	if uses["ios"] {
		needs = append(needs, need{"xcrun", "install Xcode from the App Store"})
		if *c.IOS.Slim {
			needs = append(needs, need{"simslim", "run: brew install mobai-app/tap/simslim"})
		}
	}
	if uses["emulator"] || uses["redroid"] {
		needs = append(needs, need{"adb", "in Android Studio, open SDK Manager and install Platform-Tools"})
	}
	if uses["emulator"] {
		needs = append(needs, need{"emulator", "in Android Studio, open SDK Manager and install Android Emulator"})
	}
	if uses["redroid"] {
		needs = append(needs, need{"docker", "see docs/android-containers.md"})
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

// getInTerminal fetches tools on a computer that has no screen, such as a server.
func getInTerminal(ctx context.Context, kind string, yes bool) error {
	g := &getter{base: ctx, changed: func() {}}
	offer, err := g.offer(ctx, kind)
	switch {
	case err != nil:
		return err
	case offer.Problem != "":
		return errors.New(offer.Problem)
	case !offer.Lacks:
		fmt.Println("Nothing is missing. This computer has:", offer.Has)
		return nil
	}
	var accepts []string
	for _, t := range offer.Terms {
		if !yes {
			fmt.Printf("%s\n\n%s\n\nDo you accept these terms? Type yes: ", t.Title, t.Text)
			var answer string
			if fmt.Scanln(&answer); !strings.EqualFold(answer, "yes") {
				return errors.New("nothing was fetched, because the terms were not accepted")
			}
		}
		accepts = append(accepts, t.ID)
	}
	if err := g.begin(kind, accepts); err != nil {
		return err
	}
	for what, percent := "", int64(-1); ; {
		now := g.state()
		if now.Now == nil {
			fmt.Println()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if now.Problem != "" {
				return errors.New(now.Problem)
			}
			break
		}
		if now.Now.What != what {
			fmt.Printf("\n%s", now.Now.What)
			what, percent = now.Now.What, -1
		}
		if t := now.Now.Total; t > 0 && now.Now.Done*20/t != percent {
			percent = now.Now.Done * 20 / t
			fmt.Printf(" %d%%", percent*5)
		}
		pause(ctx, 200*time.Millisecond)
	}
	if kind == "android" {
		if why, _ := cantSpeedUp(ctx); why != "" {
			return errors.New("everything is here now, but: " + why)
		}
	}
	fmt.Println("Done.")
	return nil
}

// openPage shows the page in the browser. When it is already open somewhere,
// it only opens another window.
func openPage(ctx context.Context, file string, port int, browser bool) error {
	s, err := NewServer(ctx, file, port)
	if err != nil {
		return err
	}
	link := s.url() + "/?key=" + s.key
	show := func() {
		if browser && showLink(ctx, link) == nil {
			return
		}
		fmt.Println("Open this address in your browser:", link)
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		if pageAt(ctx, s.url(), s.key) {
			show()
			return nil
		}
		return fmt.Errorf("port %d is already used, maybe by a Phonecrew from another folder. Close that first. In Terminal you can also choose another port: --port %d", port, port+1)
	}
	s.reload()
	fmt.Println("phonecrew is running. Close it with Quit on the page, or press Ctrl-C here.")
	show()
	return s.Serve(ln)
}

func pageLog(file string) string {
	return filepath.Join(filepath.Dir(file), ".phonecrew", "logs", "page.log")
}

// startPage opens the page in the background, for the Mac app, or for an AI app
// that came first. The channel tells when it ends, with what it said.
func startPage(exe, file string, port int) (<-chan error, error) {
	if err := os.MkdirAll(filepath.Dir(pageLog(file)), 0o700); err != nil {
		return nil, err
	}
	out, err := os.Create(pageLog(file))
	if err != nil {
		return nil, err
	}
	defer out.Close()
	cmd := exec.Command(exe, "page", "--no-browser", "--port", strconv.Itoa(port), "-f", file)
	cmd.Stdout, cmd.Stderr = out, out
	hideWindows(cmd) // and it keeps running after the program that started it
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	ended := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		if said, _ := os.ReadFile(pageLog(file)); len(bytes.TrimSpace(said)) > 0 {
			err = errors.New(strings.TrimPrefix(string(bytes.TrimSpace(said)), "phonecrew: "))
		}
		ended <- err
	}()
	return ended, nil
}

// speedOnly runs the speed test in the terminal.
func speedOnly(ctx context.Context, file, only string) error {
	s, err := NewServer(ctx, file, 0)
	if err != nil {
		return err
	}
	s.reload()
	defer s.close()
	if s.problem != "" {
		return errors.New(s.problem)
	}
	phones, err := s.c.Select(only)
	if err != nil {
		return err
	}
	s.log.echo = os.Stdout
	return s.SpeedTest(ctx, s.fleet, phones)
}
