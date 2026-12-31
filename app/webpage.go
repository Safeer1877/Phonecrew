package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/mingo023/zoes-device/device"
)

// Browser phones don't have to guess from pictures what the first one does: the
// page itself knows which button is under a finger and how far it is scrolled.
// A small helper lives in every page for that, in a world of its own that the
// page can't see. It tells when something scrolls, and it answers questions.

// webWords is how pages are read: what a thing is called.
const webWords = `
	const words = s => (s || '').replace(/\s+/g, ' ').trim().slice(0, 200);
	const around = e => { const l = e.labels?.[0]; return l && ([...l.childNodes].filter(n => !n.contains(e)).map(n => n.textContent).join(' ').trim() || l.textContent); };
	const label = e => words(e.getAttribute('aria-label') || (e.getAttribute('aria-labelledby') || '').split(' ').map(i => document.getElementById(i)?.textContent).join(' ').trim() ||
		around(e) || e.getAttribute('placeholder') || (/^(submit|button|reset)$/.test(e.type) && e.tagName === 'INPUT' ? e.value : '') || (e.tagName === 'SELECT' ? '' : e.innerText) || e.getAttribute('alt') || e.title || e.name);`

const webHelper = `(() => {
	if (window !== top || globalThis.phonecrew) return;` + webWords + `
	const crew = globalThis.phonecrew = {}, tell = m => phonecrewTell(JSON.stringify(m));
	const PRESS = 'a[href],button,input,select,textarea,summary,label,[role=button],[role=link],[role=tab],[role=menuitem],[role=checkbox],[role=radio],[role=switch],[role=option],[onclick],[contenteditable]';
	const plain = s => s.toLowerCase().replaceAll('\u2019', "'");
	const shown = e => { const r = e.getBoundingClientRect(); return r.width > 0 && r.height > 0; };
	const off = e => !!e.disabled || e.getAttribute('aria-disabled') === 'true';
	const up = e => e.parentElement ?? e.getRootNode().host ?? null;
	const holds = (a, b) => { for (; b; b = up(b)) if (a === b) return true; return false; };
	const under = (x, y) => { let e = document.elementFromPoint(x, y); for (let d; e?.shadowRoot && (d = e.shadowRoot.elementFromPoint(x, y)) && d !== e;) e = d; return e; };

	/* The way to a thing: from the nearest one with a name of its own, or from the top. */
	const path = e => {
		const way = [];
		for (let n = e; n;) {
			const root = n.getRootNode();
			if (n.id && !/\d{4}/.test(n.id) && root.querySelectorAll('#' + CSS.escape(n.id)).length === 1) way.unshift('#' + n.id);
			else if (n.parentNode !== root) { way.unshift([...n.parentElement.children].indexOf(n)); n = n.parentElement; continue; }
			else way.unshift([...root.children].indexOf(n));
			if (!root.host) return way;
			way.unshift('/');
			n = root.host;
		}
	};
	const at = way => {
		let n = document;
		for (const step of way) {
			n = step === '/' ? n.shadowRoot : typeof step === 'number' ? n.children[step] : n.getElementById(step.slice(1));
			if (!n) return null;
		}
		return n;
	};

	/* Scrolling. */
	const scrolled = new Set(), news = new Set(), main = () => document.scrollingElement;
	const places = list => list.filter(e => e.isConnected).map(e => ({ path: e === main() ? [] : path(e), x: e.scrollLeft, y: e.scrollTop }));
	const send = () => { const list = places([...news]); news.clear(); if (list.length) tell({ moved: list }); };
	const moved = e => {
		const t = e.target === document ? main() : e.target;
		if (!t || t.nodeType !== 1) return;
		scrolled.add(t);
		if (!news.size) requestAnimationFrame(send);
		news.add(t);
	};
	addEventListener('scroll', moved, { capture: true, passive: true });
	const roots = new WeakSet(); // what scrolls inside a component is told only there
	addEventListener('touchstart', e => {
		for (const n of e.composedPath()) if (n instanceof ShadowRoot && !roots.has(n)) { roots.add(n); n.addEventListener('scroll', moved, { capture: true, passive: true }); }
	}, { capture: true, passive: true });
	for (const e of document.querySelectorAll('*')) if (e.scrollTop || e.scrollLeft) scrolled.add(e);
	crew.place = () => ({ page: location.pathname, ready: document.readyState === 'complete', at: places([...scrolled]) });
	// go scrolls everything to where it is on another phone, and tells whether it is there.
	crew.go = (list, all) => {
		let there = true;
		const same = new Set();
		const put = (e, x, y) => {
			same.add(e);
			const right = () => Math.abs(e.scrollLeft - x) < 1 && Math.abs(e.scrollTop - y) < 1;
			if (e.scrollLeft !== x || e.scrollTop !== y) e.scrollTo({ left: x, top: y, behavior: 'instant' });
			if (!right()) there = false;
		};
		for (const p of list) { const e = p.path.length ? at(p.path) : main(); if (e) put(e, p.x, p.y); else there = false; }
		if (all) for (const e of scrolled) if (e.isConnected && !same.has(e)) put(e, 0, 0);
		return there;
	};

	/* Tapping. */
	// on is what a switch, a tick or something that opens shows, and '' for all else.
	const on = e => {
		const c = e.tagName === 'LABEL' ? e.control : e.tagName === 'SUMMARY' ? e.parentElement : e;
		if (!c) return '';
		const is = /^(checkbox|radio)$/.test(c.type) ? c.checked : c.tagName === 'DETAILS' ? c.open : c.getAttribute('aria-checked') ?? c.getAttribute('aria-pressed') ?? c.getAttribute('aria-expanded') ?? c.getAttribute('aria-selected');
		return /^(true|false)$/.test(is) ? String(is) : '';
	};
	// One of several choices never goes off by a tap.
	const choice = e => (e.tagName === 'LABEL' ? e.control : e)?.type === 'radio' || /^(radio|tab|option)$/.test(e.getAttribute('role'));
	const alike = (tag, name) => [...document.querySelectorAll(tag)].filter(e => shown(e) && plain(label(e)) === plain(name));
	crew.spot = (x, y) => {
		x *= innerWidth; y *= innerHeight;
		let e = under(x, y);
		if (!e) return null;
		for (let n = e; n; n = up(n)) if (n.matches(PRESS)) { e = n; break; }
		const r = e.getBoundingClientRect(), press = e.matches(PRESS), all = label(e), name = press || all.length < 80 ? all : '', like = name ? alike(e.tagName, name) : [];
		return { path: path(e), tag: e.tagName, name, nth: Math.max(0, like.indexOf(e)), of: like.length, u: (x - r.left) / r.width, v: (y - r.top) / r.height, off: off(e), on: on(e) && choice(e) ? 'false' : on(e) };
	};
	// find tells where the same thing is here, and brings it on the screen.
	crew.find = s => {
		const fits = e => e?.tagName === s.tag && shown(e) && (!s.name || plain(label(e)) === plain(s.name));
		let e = at(s.path);
		if (!fits(e)) {
			const like = s.name ? alike(s.tag, s.name) : [];
			e = like[Math.min(s.nth, like.length - 1)];
		}
		if (!e) return {};
		if (!s.off && off(e)) return { off: true };
		const spot = () => { const r = e.getBoundingClientRect(); return [r.left + r.width * s.u, r.top + r.height * s.v]; };
		const over = ([x, y]) => x >= 0 && y >= 0 && x < innerWidth && y < innerHeight ? under(x, y) : null;
		const free = p => { const o = over(p); return o && (holds(e, o) || holds(o, e)); };
		let p = spot();
		if (!free(p)) { e.scrollIntoView({ block: 'center', inline: 'nearest', behavior: 'instant' }); p = spot(); }
		return free(p) ? { found: true, x: p[0] / innerWidth, y: p[1] / innerHeight, on: on(e) } : { covered: true };
	};
	// A tap that only stops a moving page never becomes a click.
	addEventListener('click', e => { if (e.isTrusted) tell({ clicked: true }); }, { capture: true, passive: true });
	addEventListener('touchend', e => { if (e.defaultPrevented) tell({ clicked: true }); });

	/* Sliders: a finger puts them somewhere, but the value is what counts. */
	const change = (e, value) => {
		e.value = value;
		for (const type of ['input', 'change']) e.dispatchEvent(new Event(type, { bubbles: true, composed: type === 'input' }));
	};
	addEventListener('change', e => { const s = e.composedPath()[0]; if (e.isTrusted && s.type === 'range') tell({ slid: { path: path(s), value: s.value } }); }, true);
	crew.slide = s => { const e = at(s.path); if (e?.type === 'range' && e.value !== s.value) change(e, s.value); };

	/* Dates and times. */
	const active = () => { let e = document.activeElement; while (e?.shadowRoot?.activeElement) e = e.shadowRoot.activeElement; return e; };
	crew.timely = () => /^(date|time|datetime-local|month|week)$/.test(active()?.type);
	addEventListener('mousedown', e => { // typing starts with the first part, wherever it was tapped
		const f = e.composedPath()[0];
		if (/^(date|time|datetime-local|month|week)$/.test(f?.type) && !f.disabled && !f.readOnly) { e.preventDefault(); f.blur(); f.focus(); }
	}, true);
	crew.fill = text => {
		const e = active(), was = e.value;
		e.value = text;
		if (e.value === '') { e.value = was; return false; }
		change(e, text);
		return true;
	};

	/* Drop-down lists. A phone draws them itself, outside of the page, and here
	   nothing would show. So they open as a sheet like a phone's, in the page. */
	const LIST = 'phonecrew-list';
	const theirs = e => { const s = e.composedPath()[0]?.closest?.('select'); return s && !s.multiple && s.size < 2 && !s.disabled && getComputedStyle(s).appearance !== 'base-select' ? s : null; };
	const sheet = s => {
		document.querySelector(LIST)?.remove();
		const host = document.createElement(LIST), root = host.attachShadow({ mode: 'open' }), css = new CSSStyleSheet();
		css.replaceSync(':host{all:initial;position:fixed;inset:0;width:auto;height:auto;margin:0;padding:0;border:0;background:none;z-index:2147483647;font:17px system-ui,sans-serif;color:#111}' +
			'.dim{position:absolute;inset:0;background:#0006}.sheet{position:absolute;inset:auto 0 0;max-height:70%;display:flex;flex-direction:column;background:#fff;border-radius:16px 16px 0 0;overflow:hidden}' +
			'.top{display:flex;align-items:center;padding:6px 8px 6px 20px;border-bottom:1px solid #ddd}b{flex:1;font-size:15px}.list{overflow:auto;overscroll-behavior:contain;padding-bottom:16px}' +
			'button{all:unset;box-sizing:border-box;padding:14px 20px;display:block;width:100%}.top button{width:auto;padding:12px;color:#0a66d6}button[aria-selected=true]{font-weight:600;background:#eef4ff}button:disabled{color:#999}small{display:block;padding:14px 20px 4px;color:#666}');
		root.adoptedStyleSheets = [css];
		const make = (tag, props, ...inside) => { const e = Object.assign(document.createElement(tag), props); e.append(...inside); return e; };
		const close = () => host.remove();
		const list = make('div', { className: 'list', role: 'listbox' });
		let group = null;
		[...s.options].forEach((o, i) => {
			if (o.hidden) return;
			const g = o.parentElement.tagName === 'OPTGROUP' ? o.parentElement : null;
			if (g !== group && g) list.append(make('small', { textContent: g.label }));
			group = g;
			list.append(make('button', { role: 'option', ariaSelected: String(o.selected), disabled: o.disabled || !!g?.disabled, textContent: o.label || o.text, onclick: () => {
				close();
				if (s.selectedIndex === i) return;
				s.selectedIndex = i;
				for (const type of ['input', 'change']) s.dispatchEvent(new Event(type, { bubbles: true, composed: type === 'input' }));
			} }));
		});
		root.append(make('div', { className: 'dim', onclick: close }), make('div', { className: 'sheet', role: 'dialog' }, make('div', { className: 'top' }, make('b', { textContent: label(s) || 'Choose' }), make('button', { textContent: 'Cancel', onclick: close })), list));
		(s.closest('dialog[open]') ?? document.body).append(host);
		host.popover = 'manual';
		host.showPopover();
		list.querySelector('[aria-selected=true]')?.scrollIntoView({ block: 'nearest' });
	};
	addEventListener('mousedown', e => { const s = theirs(e); if (s) { e.preventDefault(); s.focus(); } }, true);
	addEventListener('click', e => { const s = theirs(e); if (s) sheet(s); }, true);
	addEventListener('keydown', e => { if (/^(Enter| )$/.test(e.key)) { const s = theirs(e); if (s) { e.preventDefault(); sheet(s); } } }, true);
})()`

// pageNews is what the helper tells on its own.
type pageNews struct {
	Moved   []webPlace
	Clicked bool
	Slid    *webValue
}

// webValue is where a slider was put.
type webValue struct {
	Path  []any  `json:"path"`
	Value string `json:"value"`
}

// webPlace is how far something is scrolled. The page itself has no path.
type webPlace struct {
	Path []any   `json:"path"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

func (p webPlace) key() string {
	data, _ := json.Marshal(p.Path)
	return string(data)
}

// webState is which page is open and where.
type webState struct {
	Page  string
	Ready bool
	At    []webPlace
}

// webSpot is a thing on a page, in a way that finds it on another phone.
type webSpot struct {
	Path []any   `json:"path"`
	Tag  string  `json:"tag"`
	Name string  `json:"name"`
	Nth  int     `json:"nth"` // which of those with this name
	Of   int     `json:"of"`
	U    float64 `json:"u"` // where on it, as parts of its size
	V    float64 `json:"v"`
	Off  bool    `json:"off"` // it can't be used now
	On   string  `json:"on"`  // of a switch: "true" or "false", before it was tapped
}

// help puts the helper into the page that a session shows now. That has to be
// done for every page anew.
func (t *tab) help(ctx context.Context, session string) error {
	var tree struct {
		FrameTree struct{ Frame struct{ ID string } }
	}
	if err := t.send(ctx, session, "Page.getFrameTree", nil, &tree); err != nil {
		return err
	}
	var world struct{ ExecutionContextID int }
	if err := t.send(ctx, session, "Page.createIsolatedWorld", fields{"frameId": tree.FrameTree.Frame.ID, "worldName": "phonecrew"}, &world); err != nil {
		return err
	}
	id := world.ExecutionContextID
	if err := t.send(ctx, session, "Runtime.addBinding", fields{"name": "phonecrewTell", "executionContextId": id}, nil); err != nil {
		return err
	}
	if err := t.evaluate(ctx, session, fields{"expression": webHelper, "contextId": id}, nil); err != nil {
		return err
	}
	t.mu.Lock()
	t.worlds[session] = id
	t.mu.Unlock()
	return nil
}

// helpAgain is for the next page. The one that is there may be gone again before
// the helper is in it, and then the page after it has its own turn.
func (t *tab) helpAgain(ctx context.Context, session string, params json.RawMessage) {
	var n struct{ Frame struct{ ParentID string } }
	if json.Unmarshal(params, &n) != nil || n.Frame.ParentID != "" {
		return
	}
	t.help(ctx, session)
}

// told takes in what the helper of a page tells.
func (t *tab) told(session string, params json.RawMessage) {
	var b struct {
		Name, Payload string
	}
	var n pageNews
	if json.Unmarshal(params, &b) != nil || b.Name != "phonecrewTell" || json.Unmarshal([]byte(b.Payload), &n) != nil {
		return
	}
	t.mu.Lock()
	hears := t.hears
	if session != t.session {
		hears = nil
	}
	t.mu.Unlock()
	if hears != nil && (n.Clicked || n.Slid != nil || len(n.Moved) > 0) {
		hears(n)
	}
}

// hear names who is told what happens on the page. It must not wait for anything.
func (t *tab) hear(do func(pageNews)) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hears = do
}

// ask puts a question to the helper. While a page is being changed for another
// there is none, so it waits for the next one.
func (t *tab) ask(ctx context.Context, question string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		t.mu.Lock()
		session := t.session
		world := t.worlds[session]
		t.mu.Unlock()
		if world != 0 {
			err := t.evaluate(ctx, session, fields{"expression": question, "returnByValue": true, "contextId": world}, out)
			if err == nil || !strings.Contains(err.Error(), "context") && !strings.Contains(err.Error(), "navigated") {
				return err
			}
			t.mu.Lock()
			if t.worlds[session] == world {
				delete(t.worlds, session)
			}
			t.mu.Unlock()
		}
		if err := pause(ctx, 20*time.Millisecond); err != nil {
			return err
		}
	}
}

func inWords(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func (t *tab) spot(ctx context.Context, x, y float64) (*webSpot, error) {
	var s *webSpot
	return s, t.ask(ctx, "phonecrew.spot("+inWords(x)+","+inWords(y)+")", &s)
}

func (t *tab) state(ctx context.Context) (*webState, error) {
	s := &webState{}
	return s, t.ask(ctx, "phonecrew.place()", s)
}

// bring scrolls the page like another one. With all, whatever isn't named goes
// back to its beginning.
func (t *tab) bring(ctx context.Context, places []webPlace, all bool) (there bool, err error) {
	if places == nil {
		places = []webPlace{}
	}
	return there, t.ask(ctx, "phonecrew.go("+inWords(places)+","+inWords(all)+")", &there)
}

/* How browser phones follow one another. */

// tabOf is the page of a browser phone, or nil for other phones.
func (l *Live) tabOf(ctx context.Context, phone string) *tab {
	if !l.isWeb(phone) {
		return nil
	}
	sess, release, err := l.open(ctx, phone)
	if err != nil {
		return nil
	}
	defer release()
	return tabIn(sess)
}

func (l *Live) isWeb(phone string) bool {
	c := l.s.config()
	if c == nil {
		return false
	}
	p := c.phone(phone)
	return p != nil && p.Platform == string(web_)
}

func tabIn(sess device.Session) *tab {
	if w, ok := original(sess).(*webSession); ok {
		return w.tab
	}
	return nil
}

// direct tells whether nobody needs pictures of the leader: all are browser
// phones, and nothing is recorded. Call it with the lock held.
func (c *crew) direct() bool {
	return c.tab != nil && c.tape == nil && !slices.ContainsFunc(c.followers, func(f *follower) bool { return !f.web })
}

// leads tells whether both the leader and a follower are browser phones.
func (c *crew) leads(f *follower) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tab != nil && f.tab != nil
}

// ownWill is how long after the last touch or key the page may still move
// because of it. What moves later moves by itself, on every phone.
const ownWill = 3 * time.Second

// heard takes note of what the leader's page tells.
func (c *crew) heard(n pageNews) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n.Clicked {
		c.clicked = time.Now()
	}
	if n.Slid != nil {
		c.pass(&step{what: "a slider", act: func(ctx context.Context, f *follower, _ *step) error {
			if f.tab == nil {
				return nil // it made the same movement
			}
			return f.tab.ask(ctx, "phonecrew.slide("+inWords(n.Slid)+")", nil)
		}})
		c.poked()
	}
	if len(n.Moved) == 0 || c.finger == nil && time.Since(c.lastUse) > ownWill {
		return
	}
	if c.trail != nil {
		c.trail.scrolls()
	}
	c.glides(func(s *step) {
		for _, p := range n.Moved {
			s.places[p.key()] = p
		}
	})
}

// glides adds to the scrolling that is going on. Call it with the lock held.
func (c *crew) glides(more func(s *step)) {
	if c.glide == nil {
		s := &step{what: "scrolling", act: glide, places: map[string]webPlace{}, turned: &sum{}}
		c.pass(s)
		c.glide = s
	}
	more(c.glide)
	for _, f := range c.followers {
		if f.web || c.glide.turned.get() != 0 {
			f.addOnce(c.glide)
		}
	}
	c.stirred()
	c.poked() // not at rest yet
}

// turned takes note of a mouse wheel over the leader, by a part of its height.
// Browser phones hear from the page what it scrolled. Others use a finger.
func (c *crew) turned(by float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastUse = time.Now()
	if c.glide == nil {
		c.inputs++
	}
	c.glides(func(s *step) { s.turned.add(by) })
}

// glide scrolls a page to where the leader's is now. A phone that can't keep up
// skips what is old already.
func glide(ctx context.Context, f *follower, s *step) error {
	if f.tab == nil {
		if f.turning != s {
			f.turning, f.turned = s, 0
		}
		for {
			left := s.turned.get() - f.turned
			if abs(left) < .01 {
				return nil // also when a finger did it, which this phone copied
			}
			left = max(-.4, min(.4, left))
			if err := f.scroll(ctx, -left); err != nil {
				return err
			}
			f.turned += left
		}
	}
	f.crew.mu.Lock()
	places := make([]webPlace, 0, len(s.places))
	for _, p := range s.places {
		places = append(places, p)
	}
	f.crew.mu.Unlock()
	began := time.Now()
	if _, err := f.tab.bring(ctx, places, false); err != nil {
		return err
	}
	if f.busier(s) {
		return nil
	}
	return pause(ctx, 30*time.Millisecond-time.Since(began)) // more pictures than that nobody sees
}

// webDrag makes a finger's movement only when it did something else than
// scrolling, such as moving a slider. Scrolling is passed on exactly, by glide.
func (f *follower) webDrag(ctx context.Context, s *step) (needed bool, err error) {
	for began, late := time.Now(), 0; ; {
		scrolled, ended, far := s.moves.sofar()
		if scrolled {
			return false, nil
		}
		if ended {
			if late++; late > 3 { // the page may tell a moment later
				return true, nil
			}
		} else if far > .04 && time.Since(began) > 200*time.Millisecond {
			return true, nil
		}
		if err := pause(ctx, 20*time.Millisecond); err != nil {
			return false, err
		}
	}
}

// webTap presses the thing that the leader pressed, wherever it is on this page.
func (f *follower) webTap(ctx context.Context, s *step) error {
	f.skipped = true // until it is pressed
	if s.halts {
		if did, err := f.crew.didClick(ctx, s); err != nil || !did {
			return err
		}
	}
	began, wait := time.Now(), 30*time.Millisecond
	var other time.Time // since when a switch is found the other way round
	for {
		var at struct {
			X, Y                float64
			Found, Off, Covered bool
			On                  string
		}
		if err := f.tab.ask(ctx, "phonecrew.find("+inWords(s.spot)+")", &at); err != nil {
			return err
		}
		if at.Found {
			f.say("")
			if at.On == s.spot.On || at.On == "" || s.spot.On == "" {
				return f.press(ctx, at.X, at.Y, s.long)
			}
			// It shows already what the leader's shows since the tap. Another tap
			// would undo that. But the one before may still be on its way.
			if other.IsZero() {
				other = time.Now()
			} else if time.Since(other) > switchTakes {
				return nil
			}
			if err := pause(ctx, wait); err != nil {
				return err
			}
			continue
		}
		if at.Covered && time.Since(began) > 300*time.Millisecond {
			if v, err := f.look(ctx, false); err == nil {
				if b := cookieButton(v.things); b != nil {
					f.crew.live.s.log.add(fmt.Sprintf("%s: closed the notice about cookies with %s", f.name, describe(b)))
					if err := f.press(ctx, b.Frame.X+b.Frame.W/2, b.Frame.Y+b.Frame.H/2, 0); err != nil {
						return err
					}
					f.skipped = true
					if err := pause(ctx, 300*time.Millisecond); err != nil {
						return err
					}
					continue
				}
			}
		}
		if time.Since(began) > time.Second {
			if v, err := f.look(ctx, false); err == nil && f.caughtUp(v) {
				f.say("")
				return nil
			}
		}
		if time.Since(began) > giveNotice {
			name := describe(&device.Element{Label: s.spot.Name})
			switch {
			case at.Off:
				f.lost(ctx, "Can't press "+name+" yet, it is greyed out here")
			case at.Covered:
				f.lost(ctx, "Something covers "+name)
			default:
				f.lost(ctx, "Can't find "+name)
			}
		}
		if err := pause(ctx, wait); err != nil {
			return err
		}
		wait = min(wait*3/2, 2*time.Second)
	}
}

// switchTakes is how long a switch may need to show what was chosen.
const switchTakes = 700 * time.Millisecond

// didClick tells whether a tap on the leader did more than stopping a page that
// was still moving.
func (c *crew) didClick(ctx context.Context, s *step) (bool, error) {
	for range 25 {
		c.mu.Lock()
		did := c.clicked.After(s.at.Add(-20 * time.Millisecond))
		c.mu.Unlock()
		if did {
			return true, nil
		}
		if err := pause(ctx, 20*time.Millisecond); err != nil {
			return false, err
		}
	}
	return false, nil
}

// webSettle waits until the leader's page stays the same.
func (c *crew) webSettle() (last *view) {
	for range 20 {
		select {
		case <-c.ctx.Done():
			return nil
		case <-c.poke:
			c.poked()
			return nil
		case <-time.After(120 * time.Millisecond):
		}
		c.mu.Lock()
		inputs, busy := c.inputs, c.finger != nil
		c.mu.Unlock()
		if busy {
			continue
		}
		v, err := c.live.look(c.ctx, c.name, false)
		if err != nil || v.web == nil {
			continue
		}
		v.after = inputs
		if last != nil && last.after == v.after && v.web.Ready && inWords(last.web) == inWords(v.web) && inWords(last.things) == inWords(v.things) {
			return v
		}
		last = v
	}
	return last
}

// webCompare brings this page to where the leader's has come to rest, and makes
// sure that both show the same.
func (f *follower) webCompare(ctx context.Context, s *step) error {
	began, last, still := time.Now(), (*view)(nil), time.Now()
	for wait := time.Duration(0); ; wait = min(max(2*wait, 60*time.Millisecond), slowLook) {
		if err := f.rest(ctx, wait); err != nil || f.busier(s) {
			return err
		}
		if time.Since(began) > slowLook { // the leader's page may have gone on by itself
			if v, err := f.crew.again(ctx, s.number); err != nil {
				return err
			} else if v != nil && v.web != nil {
				s.seen = seen(v)
			}
		}
		want := s.seen.view
		there, err := f.tab.bring(ctx, want.web.At, true)
		if err != nil {
			return err
		}
		v, err := f.look(ctx, false)
		if err != nil {
			return err
		}
		// A page with less on it ends earlier, and one that loads more as it is
		// scrolled needs a moment.
		if (there || time.Since(began) > 2*time.Second) && want.samePage(v) {
			f.say("")
			f.rested = [2]*view{want, v}
			f.confirm(s.number)
			return nil
		}
		if last == nil || !v.rests(last) {
			still = time.Now()
		}
		if time.Since(still) > ownPage && f.settledOwn(s, want, v, last) {
			return nil
		}
		last = v
		if time.Since(began) > slowPage && !f.busier(s) {
			f.lost(ctx, f.elsewhere(want, v))
		}
	}
}

// ownPage is how long a page of another role has to stay as it is, to be taken
// for the one that belongs there.
const ownPage = 500 * time.Millisecond

// samePage tells whether two browser phones show the same page at the same
// place. Names and numbers in it may be each phone's own.
func (v *view) samePage(on *view) bool {
	if v.web == nil || on.web == nil {
		return false
	}
	if share := v.alike(on); v.web.Page != on.web.Page {
		return share >= .85
	} else {
		return share >= .5
	}
}

// alike is the part of the things that both have at the same place.
func (v *view) alike(on *view) float64 {
	count, same := 0, 0
	for i := range on.things {
		if onScreen(on.things[i].Frame) {
			count++
		}
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < .02 }
	for i := range v.things {
		e := &v.things[i]
		if !onScreen(e.Frame) {
			continue
		}
		count++
		if slices.ContainsFunc(on.things, func(o device.Element) bool {
			return o.Type == e.Type && near(o.Frame.X, e.Frame.X) && near(o.Frame.Y, e.Frame.Y) && plainWords(o.Label) == plainWords(e.Label) && (e.Type != "Switch" || o.Value == e.Value)
		}) {
			same++
		}
	}
	if count == 0 {
		return 1
	}
	return min(1, 2*float64(same)/float64(count))
}
