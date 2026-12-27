package main

import (
	"context"
	"testing"
	"time"
)

const startButton = `[...document.querySelectorAll('#desk button')].find(b => b.textContent.startsWith('Start'))`

// opened opens the page of a team in a real browser. It borrows the one of a phone.
func (m *mouse) opened(phone string, team *desk) (run func(script string, out any), until func(what, script string)) {
	tab, err := m.fleetTab(phone)
	m.must(err)
	m.must(tab.open(m.ctx, team.web.URL+"/?key="+team.s.key))
	run = func(script string, out any) {
		m.t.Helper()
		m.must(tab.run(m.ctx, script, out))
	}
	until = func(what, script string) {
		m.t.Helper()
		ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
		defer cancel()
		for done := false; !done; {
			run(script, &done)
			if !done && pause(ctx, 50*time.Millisecond) != nil {
				m.t.Fatalf("the page never showed %s", what)
			}
		}
	}
	return run, until
}

// Somebody presses + in two groups quickly, and Start right after that. Nothing gets
// lost, no picture goes black, and the phones that copy another one go on.
func TestTeamGrowsOnThePage(t *testing.T) {
	m := newMouseFor(t, "{name: shops, platform: web, count: 2}, {name: stores, platform: web, count: 1}, {name: page, platform: web, count: 1}", shopSite(t))
	go m.s.watch() // as when the program runs
	run, until := m.opened("page-1", m.desk)
	run(`localStorage.setItem('toured', 1); document.querySelector('#tour')?.remove();
		window.more = group => document.querySelector('[aria-label="More phones in ' + group + '"]').click();
		window.seen = new Set(); window.black = [];
		(function look() {
			for (const phone of document.querySelectorAll('.phone')) {
				const name = phone.dataset.name;
				if (!phone.querySelector('img').hidden) seen.add(name); else if (seen.has(name)) black.push(name);
			}
			requestAnimationFrame(look);
		})()`, nil)
	until("the pictures of the phones", `['shops-1', 'shops-2', 'stores-1'].every(n => seen.has(n))`)

	run(`more('shops'); more('stores'); more('shops')`, nil)
	until("the new phones", `document.querySelectorAll('.phone').length === 7`)
	var numbers string
	run(`[...document.querySelectorAll('.group')].map(g => g.ariaLabel + g.querySelector('output').textContent + g.querySelectorAll('.phone').length).join()`, &numbers)
	if numbers != "shops44,stores22,page11" {
		t.Errorf("the groups show %s", numbers)
	}
	if crews := m.s.live.state(); len(crews) != 1 || len(crews[0].Phones) != 3 {
		t.Errorf("who does the same after the team grew: %+v", crews)
	}

	until("a button that starts them", `!`+startButton+`.disabled`)
	run(`more('stores'); `+startButton+`.click()`, nil)
	until("8 phones that are on", `document.querySelector('#howmany').textContent.startsWith('8 of 8 on') && document.querySelectorAll('.phone').length === 8`)
	var black []string
	if run(`black`, &black); len(black) > 0 {
		t.Errorf("pictures went black: %v", black)
	}
}

// The page opens together with the program, so it is there before anybody has
// looked which phones are on.
func TestPageOpensBeforeThePhonesAreKnown(t *testing.T) {
	m, team := newMouse(t, 1, shopSite(t)), newDesk(t, smallTeam)
	run, until := m.opened(m.on[0], team)
	until("the phones", `document.querySelectorAll('.phone').length === 3 && !!document.querySelector('#desk button')`)
	var early bool
	if run(startButton+`.disabled`, &early); !early {
		t.Error("Start can be pressed before anybody knows which phones are off")
	}
	team.s.refresh()
	until("phones that are off", `document.querySelectorAll('.phone.off .face svg').length === 3`)
	until("a Start button that works", `!`+startButton+`.disabled`)
	run(startButton+`.click()`, nil)
	until("all phones on", `document.querySelector('#howmany').textContent.startsWith('3 of 3 on')`)
}
