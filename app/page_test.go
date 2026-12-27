package main

import (
	"context"
	"testing"
	"time"
)

// opened opens the page itself in a real browser. It borrows the one of a phone.
func (m *mouse) opened(phone string) (run func(script string, out any), until func(what, script string)) {
	tab, err := m.fleetTab(phone)
	m.must(err)
	go m.s.watch() // as when the program runs
	m.must(tab.open(m.ctx, m.web.URL+"/?key="+m.s.key))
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
	run, until := m.opened("page-1")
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

	const start = `[...document.querySelectorAll('#desk button')].find(b => b.textContent.startsWith('Start'))`
	until("a button that starts them", `!`+start+`.disabled`)
	run(`more('stores'); `+start+`.click()`, nil)
	until("8 phones that are on", `document.querySelector('#howmany').textContent.startsWith('8 of 8 on') && document.querySelectorAll('.phone').length === 8`)
	var black []string
	if run(`black`, &black); len(black) > 0 {
		t.Errorf("pictures went black: %v", black)
	}
}
