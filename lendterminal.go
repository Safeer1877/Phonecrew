package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
)

// lendInTerminal lets a computer run phones for another one, without a browser:
// for servers that have no screen. With the code of the other computer it goes
// there, otherwise it shows a code of its own and waits.
func lendInTerminal(ctx context.Context, file string, port int, code, address string, yes bool, in io.Reader, out io.Writer) error {
	abs, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	key, err := loadKey(filepath.Join(filepath.Dir(abs), ".phonecrew", "key"))
	if err != nil {
		return err
	}
	p := page{fmt.Sprintf("http://localhost:%d", port), key}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	own := make(chan error, 1) // when the page that this opened has ended
	if pageAt(ctx, p.base, p.key) {
		own = nil
	} else {
		go func() {
			own <- servePage(ctx, abs, port, func(string, bool) {})
			stop()
		}()
		waitFor(ctx, "opening Phonecrew", 10*time.Second, func() (bool, error) { return pageAt(ctx, p.base, p.key), nil })
		if ctx.Err() != nil {
			return <-own
		}
	}
	l := &lending{page: p, in: bufio.NewReader(in), out: out, yes: yes}
	err = l.agree(ctx, code, address)
	if err == nil && own == nil {
		l.say("Phonecrew is open on this computer, and runs phones for the other one as long as it is.")
		return nil
	}
	if err == nil {
		err = l.goOn(ctx)
	}
	if ctx.Err() != nil { // the person stopped it
		err = nil
	}
	stop()
	if own != nil {
		err = errors.Join(err, <-own)
	}
	return err
}

type lending struct {
	page page
	in   *bufio.Reader
	out  io.Writer
	yes  bool // to the first that comes with the code
}

func (l *lending) say(format string, args ...any) { fmt.Fprintf(l.out, format+"\n", args...) }

// agree returns once this computer runs phones for another one.
func (l *lending) agree(ctx context.Context, code, address string) error {
	var now stateReply
	look := func() error { return l.page.ask(ctx, "GET", "/api/state", nil, &now) }
	if err := look(); err != nil {
		return err
	}
	serves := func() bool { return now.Lent != nil && now.Lent.ID != "" }
	if serves() {
		if code != "" {
			return fmt.Errorf("this computer already runs phones for %s: end that first, on either of the two under Computers", now.Lent.Name)
		}
		return nil
	}
	if code != "" {
		if err := l.page.ask(ctx, "POST", "/api/computers/join", map[string]string{"code": code, "for": forLending}, nil); err != nil {
			return err
		}
		l.say("The other computer was found. Now say yes there, on its page under Computers.")
	} else if err := l.page.ask(ctx, "POST", "/api/door", map[string]bool{"on": true}, nil); err != nil {
		return err
	}
	shown := ""
	for ; ; pause(ctx, 500*time.Millisecond) {
		if err := look(); err != nil {
			return errors.Join(ctx.Err(), err)
		}
		if serves() {
			return nil
		}
		if code != "" {
			if note := now.refusal(); note != "" {
				return errors.New(note)
			}
			continue
		}
		if len(now.Door.Knocks) > 0 {
			if err := l.answer(ctx, now.Door.Knocks[0]); err != nil {
				return err
			}
			shown = ""
			continue
		}
		if len(now.Door.Codes) == 0 {
			if now.Door.Why != "" {
				return errors.New(now.Door.Why)
			}
			if err := l.page.ask(ctx, "POST", "/api/door/code", map[string]any{"address": address}, nil); err != nil {
				return err
			}
			continue
		}
		if first := now.Door.Codes[0].Code; first != shown {
			shown = first
			l.say("On the computer that you work at, open Computers, Add a computer, and type this code:\n")
			for _, c := range now.Door.Codes {
				way := map[string]string{internet: "over the internet", "VPN": "in the same VPN"}[c.Way]
				if way == "" {
					way = "in the same network"
				}
				l.say("  %s   %s (%s)", c.Code, way, c.Address)
			}
			l.say("\nThe code works for ten minutes. Then a new one follows. To stop, press Ctrl-C.")
		}
	}
}

// refusal is why the computer that was asked is not waited for any more.
func (s *stateReply) refusal() string {
	for _, b := range s.Joining {
		if b.ID != "" {
			return ""
		}
	}
	for _, b := range s.Joining {
		return b.Note
	}
	return ""
}

// answer asks the person at the terminal whether a computer may come in.
func (l *lending) answer(ctx context.Context, k knock) error {
	wants := map[string]string{forUsing: "wants to run its phones on this computer", forLending: "wants to run phones for this computer", forControl: "wants to control the phones of this computer"}[k.For]
	l.say("\n%s (%s, %s) knew the code and %s.", k.Name, k.System, k.Address, wants)
	yes := l.yes && k.For == forUsing
	if !yes {
		fmt.Fprint(l.out, "Say yes only if this is your computer or that of somebody you trust. Type yes or no: ")
		said := make(chan string, 1)
		go func() {
			line, err := l.in.ReadString('\n')
			if err != nil && line == "" {
				line = "nobody"
			}
			said <- strings.ToLower(strings.TrimSpace(line))
		}()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case word := <-said:
			if word == "nobody" {
				return errors.New("nobody could be asked: start it in a terminal, or with --yes")
			}
			yes = word == "yes" || word == "y"
		}
	}
	return l.page.ask(ctx, "POST", "/api/door/answer", map[string]any{"id": k.ID, "yes": yes}, nil)
}

// goOn tells what happens, until somebody ends it.
func (l *lending) goOn(ctx context.Context) error {
	said, began := "", time.Now()
	for ; ctx.Err() == nil; pause(ctx, 2*time.Second) {
		var now stateReply
		if err := l.page.ask(ctx, "GET", "/api/state", nil, &now); err != nil {
			continue // it is ending
		}
		if now.Lent == nil || now.Lent.ID == "" {
			return errors.New("the other computer ended it. Its phones here are off")
		}
		line := fmt.Sprintf("This computer runs phones for %s: %d of %d on. Keep this open. To stop, press Ctrl-C.", now.Lent.Name, now.Lent.On, now.Lent.Phones)
		if !now.Lent.Here {
			if time.Since(began) < awayAfter {
				continue // they are just finding each other
			}
			line = fmt.Sprintf("%s can't be reached now. It is found again by itself.", now.Lent.Name)
		}
		if line != said {
			said = line
			l.say("%s %s", time.Now().Format("15:04"), line)
		}
	}
	return nil
}
