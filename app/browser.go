package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/mingo023/zoes-device/device"
)

// A tab is the open page of a browser phone, reached through the browser's own
// remote control (the Chrome DevTools Protocol). A page that opens another
// window, as many sign-ins do, leads to that window and back.
type tab struct {
	ws    *websocket.Conn
	ended chan struct{}
	home  string // what the home button opens

	mu       sync.Mutex
	last     int
	waiting  map[int]chan answer
	pages    []string // targets, the one on the screen last
	session  string   // of that one
	agent    string
	place    *Place
	shift    bool                // held down
	watchers map[chan []byte]int // who gets moving pictures, and how good ones, see looksOf
	switched chan struct{}       // closed when another page came on the screen
	worlds   map[string]int      // of each session, where the helper lives, see webHelper
	hears    func(pageNews)      // who is told what happens on the page
	touched  time.Time

	login *url.Userinfo   // for the proxy, if it asks for one
	asked map[string]bool // the requests for which it did already

	writeTimeout time.Duration
}

const defaultWSWriteLimit = 10 * time.Second

func (t *tab) writeLimit() time.Duration {
	if t.writeTimeout > 0 {
		return t.writeTimeout
	}
	return defaultWSWriteLimit
}

type answer struct {
	result json.RawMessage
	err    error
}

// The size of the screen that pages see, that of a common phone.
const webWidth, webHeight, webSharp = 393, 852, 2

// openTab connects to a browser, through client if that is on another computer.
func openTab(ctx context.Context, endpoint, home string, login *url.Userinfo, client *http.Client) (*tab, error) {
	ws, _, err := websocket.Dial(ctx, endpoint, &websocket.DialOptions{HTTPClient: client})
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(64 << 20) // pictures come this way
	t := &tab{ws: ws, home: home, login: login, asked: map[string]bool{}, ended: make(chan struct{}), waiting: map[int]chan answer{}, watchers: map[chan []byte]int{}, switched: make(chan struct{}), worlds: map[string]int{}}
	go t.listen()
	var v struct{ Product string }
	err = t.browser(ctx, "Browser.getVersion", nil, &v)
	if err == nil {
		_, number, _ := strings.Cut(v.Product, "/")
		t.agent = "Mozilla/5.0 (Linux; Android 15; Phonecrew) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + number + " Mobile Safari/537.36"
		err = t.browser(ctx, "Target.setDiscoverTargets", fields{"discover": true}, nil)
	}
	var open []string
	if err == nil {
		open, err = t.targets(ctx)
	}
	if err == nil {
		err = errors.New("the browser has no page")
		if len(open) > 0 {
			err = t.show(ctx, open[0])
		}
	}
	if err != nil {
		t.close()
		return nil, err
	}
	return t, nil
}

// targets lists the open pages, the one that was used last first.
func (t *tab) targets(ctx context.Context) ([]string, error) {
	var list struct {
		TargetInfos []struct{ TargetID, Type string }
	}
	err := t.browser(ctx, "Target.getTargets", nil, &list)
	var out []string
	for _, i := range list.TargetInfos {
		if i.Type == "page" {
			out = append(out, i.TargetID)
		}
	}
	return out, err
}

// single closes every page but the one on the screen. After a start there are
// also the pages of last time.
func (t *tab) single(ctx context.Context) error {
	open, err := t.targets(ctx)
	if err != nil {
		return err
	}
	t.mu.Lock()
	shown := t.pages[len(t.pages)-1]
	t.pages = []string{shown}
	t.mu.Unlock()
	for _, id := range open {
		if id != shown {
			t.browser(ctx, "Target.closeTarget", fields{"targetId": id}, nil)
		}
	}
	return t.browser(ctx, "Target.activateTarget", fields{"targetId": shown}, nil)
}

func (t *tab) close() { t.ws.CloseNow() }

type fields map[string]any

// browser and page send a command: to the browser as a whole, or to the page on
// the screen.
func (t *tab) browser(ctx context.Context, method string, params fields, out any) error {
	return t.send(ctx, "", method, params, out)
}

func (t *tab) page(ctx context.Context, method string, params fields, out any) error {
	t.mu.Lock()
	session := t.session
	t.mu.Unlock()
	return t.send(ctx, session, method, params, out)
}

func (t *tab) send(ctx context.Context, session, method string, params fields, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	got := make(chan answer, 1)
	t.mu.Lock()
	t.last++
	id := t.last
	t.waiting[id] = got
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		delete(t.waiting, id)
		t.mu.Unlock()
	}()
	message := fields{"id": id, "method": method}
	if params != nil {
		message["params"] = params
	}
	if session != "" {
		message["sessionId"] = session
	}
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// A write that is given up closes the whole connection, so it gets its own bounded time.
	wctx, wcancel := context.WithTimeout(context.WithoutCancel(ctx), t.writeLimit())
	defer wcancel()
	if err := t.ws.Write(wctx, websocket.MessageText, data); err != nil {
		return errNotRunning
	}
	select {
	case a := <-got:
		if a.err != nil || out == nil {
			return a.err
		}
		return json.Unmarshal(a.result, out)
	case <-t.ended:
		return errNotRunning
	case <-ctx.Done():
		return fmt.Errorf("the browser did not answer: %w", ctx.Err())
	}
}

// listen takes in answers and news until the browser closes.
func (t *tab) listen() {
	defer close(t.ended)
	for {
		_, data, err := t.ws.Read(context.Background())
		if err != nil {
			return
		}
		var m struct {
			ID        int
			Result    json.RawMessage
			Error     *struct{ Message string }
			Method    string
			SessionID string
			Params    json.RawMessage
		}
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		if m.ID != 0 {
			t.mu.Lock()
			got := t.waiting[m.ID]
			t.mu.Unlock()
			if got != nil {
				a := answer{result: m.Result}
				if m.Error != nil {
					a.err = errors.New("the browser says: " + m.Error.Message)
				}
				got <- a
			}
			continue
		}
		t.news(m.Method, m.SessionID, m.Params)
	}
}

func (t *tab) news(method, session string, params json.RawMessage) {
	background := func(do func(context.Context)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			do(ctx)
		}()
	}
	switch method {
	case "Page.screencastFrame":
		var f struct {
			Data      []byte
			SessionID int
		}
		if json.Unmarshal(params, &f) != nil {
			return
		}
		t.mu.Lock()
		for w := range t.watchers {
			select {
			case <-w: // it was too slow for the last one, and only the newest counts
			default:
			}
			w <- f.Data
		}
		small := t.look() == thumbs
		t.mu.Unlock()
		background(func(ctx context.Context) {
			if small { // the next one comes only after the answer
				pause(ctx, smallEvery)
			}
			t.send(ctx, session, "Page.screencastFrameAck", fields{"sessionId": f.SessionID}, nil)
		})
	case "Fetch.requestPaused", "Fetch.authRequired": // only with a proxy that has a password
		background(func(ctx context.Context) { t.signIn(ctx, session, method, params) })
	case "Runtime.bindingCalled":
		t.told(session, params)
	case "Page.frameNavigated":
		background(func(ctx context.Context) { t.helpAgain(ctx, session, params) })
	case "Page.javascriptDialogOpening": // a question of the page: nobody could press a button on it
		background(func(ctx context.Context) {
			t.send(ctx, session, "Page.handleJavaScriptDialog", fields{"accept": true}, nil)
		})
	case "Target.targetCreated":
		var c struct {
			TargetInfo struct{ TargetID, Type, OpenerID string }
		}
		if json.Unmarshal(params, &c) == nil && c.TargetInfo.Type == "page" && c.TargetInfo.OpenerID != "" {
			background(func(ctx context.Context) { t.show(ctx, c.TargetInfo.TargetID) })
		}
	case "Target.targetDestroyed":
		var d struct{ TargetID string }
		if json.Unmarshal(params, &d) != nil {
			return
		}
		t.mu.Lock()
		was := len(t.pages) > 0 && t.pages[len(t.pages)-1] == d.TargetID
		t.pages = slices.DeleteFunc(t.pages, func(id string) bool { return id == d.TargetID })
		back := ""
		if was && len(t.pages) > 0 {
			back = t.pages[len(t.pages)-1]
		}
		t.mu.Unlock()
		if back != "" {
			background(func(ctx context.Context) { t.show(ctx, back) })
		}
	}
}

// signIn lets a request go on, and gives the proxy its name and password. The
// browser remembers them from then on. A website that asks for a password itself
// gets the browser's usual answer.
func (t *tab) signIn(ctx context.Context, session, method string, params json.RawMessage) {
	var r struct {
		RequestID     string
		AuthChallenge struct{ Source string }
	}
	if json.Unmarshal(params, &r) != nil {
		return
	}
	if method == "Fetch.requestPaused" {
		t.send(ctx, session, "Fetch.continueRequest", fields{"requestId": r.RequestID}, nil)
		return
	}
	say := fields{"response": "Default"}
	if r.AuthChallenge.Source == "Proxy" {
		t.mu.Lock()
		again := t.asked[r.RequestID]
		t.asked[r.RequestID] = true
		t.mu.Unlock()
		if say["response"] = "CancelAuth"; !again { // the second time it was wrong
			password, _ := t.login.Password()
			say = fields{"response": "ProvideCredentials", "username": t.login.Username(), "password": password}
		}
	}
	t.send(ctx, session, "Fetch.continueWithAuth", fields{"requestId": r.RequestID, "authChallengeResponse": say}, nil)
}

// show brings a page on the screen and makes the browser treat it as a phone's.
func (t *tab) show(ctx context.Context, target string) error {
	var a struct{ SessionID string }
	if err := t.browser(ctx, "Target.attachToTarget", fields{"targetId": target, "flatten": true}, &a); err != nil {
		return err
	}
	// Only a page in front takes touches and is drawn.
	if err := t.browser(ctx, "Target.activateTarget", fields{"targetId": target}, nil); err != nil {
		return err
	}
	t.mu.Lock()
	place := t.place
	t.mu.Unlock()
	for _, c := range []struct {
		method string
		params fields
	}{
		{"Page.enable", nil},
		{"Emulation.setDeviceMetricsOverride", fields{"width": webWidth, "height": webHeight, "deviceScaleFactor": webSharp, "mobile": true}},
		{"Emulation.setTouchEmulationEnabled", fields{"enabled": true, "maxTouchPoints": 5}},
		{"Emulation.setUserAgentOverride", fields{"userAgent": t.agent, "platform": "Linux armv8l"}},
		{"Emulation.setScrollbarsHidden", fields{"hidden": true}},
	} {
		if err := t.send(ctx, a.SessionID, c.method, c.params, nil); err != nil {
			return err
		}
	}
	if t.login != nil {
		if err := t.send(ctx, a.SessionID, "Fetch.enable", fields{"handleAuthRequests": true}, nil); err != nil {
			return err
		}
	}
	if err := t.help(ctx, a.SessionID); err != nil {
		return err
	}
	if place != nil {
		if err := t.send(ctx, a.SessionID, "Emulation.setGeolocationOverride", place.args(), nil); err != nil {
			return err
		}
	}
	t.mu.Lock()
	t.pages = append(slices.DeleteFunc(t.pages, func(id string) bool { return id == target }), target)
	t.session = a.SessionID
	watched := len(t.watchers) > 0
	close(t.switched)
	t.switched = make(chan struct{})
	t.mu.Unlock()
	if watched {
		return t.film(ctx)
	}
	return nil
}

// smallEvery is the least time between two small pictures of a phone. Ten of
// them move together, so each one gets by with fewer.
const smallEvery = 80 * time.Millisecond

// thumbs is the look of small pictures, for those who want no other.
const thumbs = -1

// look is how good the pictures are now: as the slowest watcher can take them,
// not counting those that make do with small ones. Call it with the lock held.
func (t *tab) look() int {
	level := thumbs
	for _, l := range t.watchers {
		level = max(level, l)
	}
	return level
}

// film starts moving pictures, or starts them anew: then the first one comes at
// once.
func (t *tab) film(ctx context.Context) error {
	t.mu.Lock()
	level := t.look()
	t.mu.Unlock()
	quality, wide := 60, thumbWidth
	if level != thumbs {
		k := looksOf[level]
		quality, wide = k.quality, int(webWidth*webSharp*k.size)
	}
	t.page(ctx, "Page.stopScreencast", nil, nil)
	return t.page(ctx, "Page.startScreencast", fields{"format": "jpeg", "quality": quality, "maxWidth": wide, "maxHeight": 3 * wide}, nil)
}

// watch gives moving pictures, as JPEG files, until stop is called. Pictures
// come only when something moves. level says how good they are, and look changes it.
func (t *tab) watch(ctx context.Context, level int) (pictures <-chan []byte, look func(level int) error, stop func(), err error) {
	w := make(chan []byte, 1)
	t.mu.Lock()
	t.watchers[w] = level
	t.mu.Unlock()
	stop = sync.OnceFunc(func() {
		t.mu.Lock()
		before := t.look()
		delete(t.watchers, w)
		none, other := len(t.watchers) == 0, before != t.look()
		t.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if none {
			t.page(ctx, "Page.stopScreencast", nil, nil)
		} else if other {
			t.film(ctx)
		}
	})
	if err := t.film(ctx); err != nil {
		stop()
		return nil, nil, nil, err
	}
	look = func(level int) error {
		t.mu.Lock()
		if _, watching := t.watchers[w]; !watching {
			t.mu.Unlock()
			return nil
		}
		t.watchers[w] = level
		t.mu.Unlock()
		return t.film(ctx)
	}
	return w, look, stop, nil
}

func (t *tab) open(ctx context.Context, link string) error {
	if err := webLinkAllowed(link); err != nil {
		return err
	}
	var r struct{ ErrorText string }
	if err := t.page(ctx, "Page.navigate", fields{"url": link}, &r); err != nil {
		return err
	}
	if r.ErrorText != "" && r.ErrorText != "net::ERR_ABORTED" { // aborted: a download, or the page went elsewhere
		return fmt.Errorf("%s did not open: %s", link, strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(r.ErrorText, "net::ERR_"), "_", " ")))
	}
	return t.loaded(ctx)
}

// loaded waits until the page is there. One that goes on loading is good enough
// after a while.
func (t *tab) loaded(ctx context.Context) error {
	for began := time.Now(); time.Since(began) < 15*time.Second; {
		var state string
		if err := t.run(ctx, "document.readyState", &state); err == nil && state == "complete" {
			break
		}
		if err := pause(ctx, 100*time.Millisecond); err != nil {
			return err
		}
	}
	return pause(ctx, 150*time.Millisecond)
}

// run lets the page work something out.
func (t *tab) run(ctx context.Context, script string, out any) error {
	t.mu.Lock()
	session := t.session
	t.mu.Unlock()
	return t.evaluate(ctx, session, fields{"expression": script, "returnByValue": true}, out)
}

func (t *tab) evaluate(ctx context.Context, session string, params fields, out any) error {
	var r struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails *struct {
			Text      string
			Exception struct{ Description string }
		}
	}
	if err := t.send(ctx, session, "Runtime.evaluate", params, &r); err != nil {
		return err
	}
	if r.ExceptionDetails != nil {
		return errors.New("the page says: " + cmp.Or(r.ExceptionDetails.Exception.Description, r.ExceptionDetails.Text))
	}
	if out == nil || len(r.Result.Value) == 0 {
		return nil
	}
	return json.Unmarshal(r.Result.Value, out)
}

func (t *tab) picture(ctx context.Context, format string) ([]byte, error) {
	params := fields{"format": format, "optimizeForSpeed": true}
	if format == "jpeg" {
		params["quality"] = 85
	}
	// It takes some 50 ms. But when the page changes at that moment, the browser
	// refuses, or never answers at all. The next try then works.
	var r struct{ Data string }
	var err error
	for _, patience := range []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second} {
		once, cancel := context.WithTimeout(ctx, patience)
		err = t.page(once, "Page.captureScreenshot", params, &r)
		cancel()
		if err == nil {
			return base64.StdEncoding.DecodeString(r.Data)
		}
		if err := pause(ctx, 100*time.Millisecond); err != nil {
			return nil, err
		}
	}
	return nil, err
}

func (t *tab) back(ctx context.Context) error {
	t.mu.Lock()
	extra := ""
	if len(t.pages) > 1 {
		extra = t.pages[len(t.pages)-1]
	}
	t.mu.Unlock()
	if extra != "" {
		return t.browser(ctx, "Target.closeTarget", fields{"targetId": extra}, nil)
	}
	// Only after the answer, which would be lost with the page it comes from.
	return t.run(ctx, "void setTimeout(() => history.back())", nil)
}

/* What a hand does. */

func (t *tab) touch(ctx context.Context, at device.Touch) error {
	t.mu.Lock()
	t.touched = time.Now()
	t.mu.Unlock()
	kind, points := map[device.Phase]string{device.Down: "touchStart", device.Move: "touchMove", device.Up: "touchEnd"}[at.Phase], []fields{}
	if at.Phase != device.Up {
		points = append(points, fields{"x": at.X * webWidth, "y": at.Y * webHeight})
	}
	return t.page(ctx, "Input.dispatchTouchEvent", fields{"type": kind, "touchPoints": points}, nil)
}

// wheel turns the mouse wheel over a point. A finger would do as well, but it
// also moves the slider it happens to start on.
func (t *tab) wheel(ctx context.Context, at device.Touch, dx, dy float64) error {
	return t.page(ctx, "Input.dispatchMouseEvent", fields{"type": "mouseWheel", "x": at.X * webWidth, "y": at.Y * webHeight, "deltaX": dx * webWidth, "deltaY": dy * webHeight}, nil)
}

// webKeys are the keys that do something other than writing a letter.
var webKeys = map[string]int{"Backspace": 8, "Tab": 9, "Enter": 13, "Escape": 27, "Delete": 46,
	"ArrowLeft": 37, "ArrowUp": 38, "ArrowRight": 39, "ArrowDown": 40, "Home": 36, "End": 35}

func (t *tab) key(ctx context.Context, k device.Key) error {
	if strings.HasPrefix(k.Code, "Shift") {
		t.mu.Lock()
		t.shift = k.Down
		t.mu.Unlock()
		return nil
	}
	number, known := webKeys[k.Code]
	if !known {
		t.mu.Lock()
		text := letter(k.Code, t.shift)
		t.mu.Unlock()
		if text == "" || !k.Down {
			return nil
		}
		return t.insert(ctx, text)
	}
	params := fields{"type": "keyUp", "key": k.Code, "code": k.Code, "windowsVirtualKeyCode": number}
	if k.Down {
		params["type"] = "rawKeyDown"
		if k.Code == "Enter" {
			params["type"], params["text"] = "keyDown", "\r"
		}
	}
	return t.page(ctx, "Input.dispatchKeyEvent", params, nil)
}

// insert puts text into the selected field. Dates and times are typed key by key,
// as the browser wants it, unless they are complete, like 2026-12-31 or 07:30.
func (t *tab) insert(ctx context.Context, text string) error {
	var timely, done bool
	if t.ask(ctx, "phonecrew.timely()", &timely) != nil || !timely {
		return t.page(ctx, "Input.insertText", fields{"text": text}, nil)
	}
	if len(text) > 1 {
		if err := t.ask(ctx, "phonecrew.fill("+inWords(text)+")", &done); err != nil || done {
			return err
		}
	}
	for _, r := range text {
		if err := t.page(ctx, "Input.dispatchKeyEvent", fields{"type": "keyDown", "text": string(r), "key": string(r)}, nil); err != nil {
			return err
		}
		if err := t.page(ctx, "Input.dispatchKeyEvent", fields{"type": "keyUp", "key": string(r)}, nil); err != nil {
			return err
		}
	}
	return nil
}

// webThings lists what a person sees on a page: things to press, fields and
// texts, with their places as parts of the screen.
const webThings = `(() => {
	const W = innerWidth, H = innerHeight, out = [], skip = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEMPLATE', 'HEAD', 'svg']);` + webWords + `
	const add = (type, e, r, text, more) => out.push({ type, label: text, id: e.id || e.getAttribute('data-testid') || '', value: '', enabled: !e.disabled && e.getAttribute('aria-disabled') !== 'true',
		frame: { x: r.left / W, y: r.top / H, w: r.width / W, h: r.height / H }, ...more });
	// Something else may be in front of it, such as a notice or a menu.
	const up = e => e.parentElement ?? e.getRootNode().host ?? null, holds = (a, b) => { for (; b; b = up(b)) if (a === b) return true; return false; };
	const under = (x, y) => { let e = document.elementFromPoint(x, y); for (let d; e?.shadowRoot && (d = e.shadowRoot.elementFromPoint(x, y)) && d !== e;) e = d; return e; };
	const behind = (e, r, s) => {
		if (s.pointerEvents === 'none') return false;
		const p = e.parentElement, near = p && p !== document.body && p.getBoundingClientRect().height < H * .3 ? p : e;
		const left = Math.max(0, r.left), right = Math.min(W, r.right), top = Math.max(0, r.top), bottom = Math.min(H, r.bottom);
		return ![[.5, .5], [.2, .5], [.8, .5], [.5, .2], [.5, .8]].some(([u, v]) => { const n = under(left + (right - left) * u, top + (bottom - top) * v); return !n || holds(near, n) || holds(n, e); });
	};
	const walk = root => {
		for (const e of root.children) {
			if (skip.has(e.tagName)) continue;
			const s = getComputedStyle(e);
			if (s.display === 'none' || s.visibility === 'hidden' && !e.children.length) continue;
			const r = e.getBoundingClientRect(), seen = r.width > 0 && r.height > 0 && r.bottom > 0 && r.top < H && r.right > 0 && r.left < W && s.opacity !== '0' && s.visibility !== 'hidden';
			const role = e.getAttribute('role') || '', tag = e.tagName;
			if (seen && (role === 'progressbar' || tag === 'PROGRESS')) add('ProgressBar', e, r, '');
			if (seen && tag === 'IFRAME') { if (!behind(e, r, s)) add('Frame', e, r, ''); continue; }
			if (seen && (tag === 'INPUT' && !/^(submit|button|reset|checkbox|radio|hidden|image|file|range|color)$/.test(e.type) || tag === 'TEXTAREA' || e.isContentEditable && !e.parentElement?.isContentEditable)) {
				if (!behind(e, r, s)) add('TextField', e, r, label(e), { value: words(e.value ?? e.innerText), secure: e.type === 'password' });
				continue;
			}
			if (seen && (/^(BUTTON|SELECT|SUMMARY)$/.test(tag) || tag === 'A' && e.href || tag === 'INPUT' || /^(button|link|tab|menuitem|checkbox|radio|switch|option)$/.test(role))) {
				if (behind(e, r, s)) continue;
				const kind = tag === 'A' || role === 'link' ? 'Link' : e.type === 'checkbox' || e.type === 'radio' || /checkbox|radio|switch/.test(role) ? 'Switch' : 'Button';
				add(kind, e, r, label(e), kind === 'Switch' ? { value: String(e.checked ?? e.getAttribute('aria-checked') === 'true') } : tag === 'SELECT' ? { value: words(e.selectedOptions[0]?.textContent) } : {});
				continue;
			}
			if (seen && tag === 'IMG' && e.alt) add('Image', e, r, words(e.alt));
			const own = words([...e.childNodes].filter(n => n.nodeType === 3).map(n => n.textContent).join(' '));
			if (seen && own) add('Text', e, r, words(e.innerText) || own);
			walk(e);
			if (e.shadowRoot) walk(e.shadowRoot);
		}
	};
	// Flutter draws its apps itself, and only names things once it is asked to, by a
	// click on the middle of this.
	const flutter = document.querySelector('flt-semantics-placeholder');
	if (flutter) {
		const r = flutter.getBoundingClientRect();
		flutter.dispatchEvent(new MouseEvent('click', { bubbles: true, clientX: r.left + r.width / 2, clientY: r.top + r.height / 2 }));
	}
	const list = document.querySelector('phonecrew-list')?.shadowRoot; // it covers the rest
	if (list ?? document.body) walk(list ?? document.body);
	return out.slice(0, 600);
})()`

func (t *tab) things(ctx context.Context) ([]device.Element, error) {
	var out []device.Element
	if err := t.run(ctx, webThings, &out); err != nil {
		return nil, err
	}
	framed := false
	out = slices.DeleteFunc(out, func(e device.Element) bool {
		framed = framed || e.Type == "Frame"
		return e.Type == "Frame"
	})
	if framed {
		out = append(out, t.framed(ctx)...)
	}
	return out, nil
}

// framed lists what is in the pages inside the page, such as a sign-in form that
// another website provides. What can't be read is left out.
func (t *tab) framed(ctx context.Context) (out []device.Element) {
	type frame struct {
		Frame       struct{ ID string }
		ChildFrames []frame
	}
	var tree struct{ FrameTree frame }
	if t.page(ctx, "DOM.enable", nil, nil) != nil || t.page(ctx, "Page.getFrameTree", nil, &tree) != nil {
		return nil
	}
	todo := tree.FrameTree.ChildFrames
	for i := 0; i < len(todo) && i < 12; i++ {
		todo = append(todo, todo[i].ChildFrames...)
		var owner struct{ BackendNodeID int }
		var box struct{ Model struct{ Content []float64 } }
		var world struct{ ExecutionContextID int }
		var things []device.Element
		id := fields{"frameId": todo[i].Frame.ID}
		if t.page(ctx, "DOM.getFrameOwner", id, &owner) != nil ||
			t.page(ctx, "DOM.getBoxModel", fields{"backendNodeId": owner.BackendNodeID}, &box) != nil || len(box.Model.Content) != 8 {
			continue // it isn't shown
		}
		id["worldName"] = "phonecrew-frames"
		if t.page(ctx, "Page.createIsolatedWorld", id, &world) != nil {
			continue
		}
		t.mu.Lock()
		session := t.session
		t.mu.Unlock()
		if t.evaluate(ctx, session, fields{"expression": webThings, "returnByValue": true, "contextId": world.ExecutionContextID}, &things) != nil {
			continue
		}
		at := box.Model.Content // its corners, clockwise from the top left
		x, y, w, h := at[0]/webWidth, at[1]/webHeight, (at[2]-at[0])/webWidth, (at[5]-at[1])/webHeight
		for _, e := range things {
			if e.Type != "Frame" {
				e.Frame = device.Rect{X: x + e.Frame.X*w, Y: y + e.Frame.Y*h, W: e.Frame.W * w, H: e.Frame.H * h}
				out = append(out, e)
			}
		}
	}
	return out
}

/* The phone around it. */

// webSession is a browser phone in somebody's hand.
type webSession struct {
	*tab
	name string
}

func (w *webSession) Info() device.Info { return device.Info{ID: w.name, Name: w.name, Platform: web_} }
func (w *webSession) Screen() device.Screen {
	return device.Screen{Width: webWidth * webSharp, Height: webHeight * webSharp}
}
func (w *webSession) OpenStream(context.Context, device.StreamOptions) (device.Stream, error) {
	return nil, device.ErrUnsupported // see Live.film
}
func (w *webSession) Touch(ctx context.Context, t device.Touch) error { return w.touch(ctx, t) }
func (w *webSession) Press(ctx context.Context, b device.Button) error {
	switch b {
	case device.Home:
		w.mu.Lock()
		home := w.home
		w.mu.Unlock()
		return w.open(ctx, home)
	case device.Back:
		return w.back(ctx)
	}
	return device.ErrUnsupported
}

// webTyping tells whether a field is ready for typing.
const webTyping = `(() => {
	let e = document.activeElement;
	while (e?.shadowRoot?.activeElement) e = e.shadowRoot.activeElement;
	return !!e && (e.isContentEditable || /^(INPUT|TEXTAREA|IFRAME)$/.test(e.tagName));
})()`

// webPasswordFocused reports whether the currently focused element is an editable password input.
const webPasswordFocused = `(() => {
	let e = document.activeElement;
	while (e) {
		if (e.shadowRoot?.activeElement) { e = e.shadowRoot.activeElement; continue; }
		if (e.tagName === 'IFRAME') {
			try {
				const inner = e.contentDocument?.activeElement;
				if (!inner) return 'no';
				e = inner;
				continue;
			} catch {
				return 'cross-frame';
			}
		}
		break;
	}
	return e && e.tagName === 'INPUT' && e.type === 'password' && !e.disabled && !e.readOnly ? 'yes' : 'no';
})()`

func (w *webSession) passwordFieldFocused(ctx context.Context) error {
	until := time.Now().Add(400 * time.Millisecond)
	for {
		var status string
		if err := w.run(ctx, webPasswordFocused, &status); err == nil {
			if status == "yes" {
				return nil
			}
			if status == "cross-frame" && w.framedPasswordFocused(ctx) {
				return nil
			}
		}
		if time.Now().After(until) {
			return errors.New("refused to type password: the selected field is not a password field")
		}
		if err := pause(ctx, 50*time.Millisecond); err != nil {
			return err
		}
	}
}

func (w *webSession) framedPasswordFocused(ctx context.Context) bool {
	type frame struct {
		Frame       struct{ ID string }
		ChildFrames []frame
	}
	var tree struct{ FrameTree frame }
	if w.page(ctx, "Page.getFrameTree", nil, &tree) != nil {
		return false
	}
	todo := tree.FrameTree.ChildFrames
	w.mu.Lock()
	session := w.session
	w.mu.Unlock()
	for i := 0; i < len(todo) && i < 12; i++ {
		todo = append(todo, todo[i].ChildFrames...)
		var world struct{ ExecutionContextID int }
		if w.page(ctx, "Page.createIsolatedWorld", fields{"frameId": todo[i].Frame.ID, "worldName": "phonecrew-frames"}, &world) != nil {
			continue
		}
		var status string
		if w.evaluate(ctx, session, fields{"expression": webPasswordFocused, "returnByValue": true, "contextId": world.ExecutionContextID}, &status) == nil && status == "yes" {
			return true
		}
	}
	return false
}

// Type waits for the field that was just pressed, because a busy Mac takes a
// moment to get there, and what is typed before that is lost.
func (w *webSession) Type(ctx context.Context, text string) error {
	w.mu.Lock()
	until := w.touched.Add(3 * time.Second)
	w.mu.Unlock()
	if soon := time.Now().Add(300 * time.Millisecond); until.Before(soon) {
		until = soon
	}
	for {
		if ready := false; w.run(ctx, webTyping, &ready) != nil || ready {
			break
		}
		if time.Now().After(until) {
			return errors.New("no field is selected, tap one first")
		}
		if err := pause(ctx, 50*time.Millisecond); err != nil {
			return err
		}
	}
	return w.insert(ctx, text)
}
func (w *webSession) Key(ctx context.Context, k device.Key) error { return w.key(ctx, k) }
func (w *webSession) Screenshot(ctx context.Context) ([]byte, error) {
	return w.picture(ctx, "png")
}
func (w *webSession) UI(ctx context.Context) ([]device.Element, error) { return w.things(ctx) }
func (w *webSession) Close() error                                     { return nil } // the page stays open

// web_ is the platform of browser phones, in the library's words.
const web_ device.Platform = "web"

// webBackend is how the live screens find browser phones.
type webBackend struct{}

func (webBackend) Platform() device.Platform                   { return web_ }
func (webBackend) Available(context.Context) error             { return nil }
func (webBackend) List(context.Context) ([]device.Info, error) { return nil, nil }
func (webBackend) Open(ctx context.Context, id string) (device.Session, error) {
	t, err := webTab(ctx, id, "")
	if err != nil {
		return nil, err
	}
	return &webSession{t, filepath.Base(id)}, nil
}

// tabs are the connections to browser phones, by the folder of the phone. All
// that is done with a phone goes through one connection.
var tabs = struct {
	sync.Mutex
	open    map[string]*tab
	opening map[string]*sync.Mutex   // so nobody opens a second one meanwhile
	logins  map[string]*url.Userinfo // for the proxies of phones that have one with a password
}{open: map[string]*tab{}, opening: map[string]*sync.Mutex{}, logins: map[string]*url.Userinfo{}}

// webTab connects to the browser that keeps its things in a folder.
func webTab(ctx context.Context, dir, home string) (*tab, error) {
	return keptTab(ctx, dir, home, func(ctx context.Context, login *url.Userinfo) (*tab, error) {
		port, path, err := devTools(dir)
		if err != nil {
			return nil, err
		}
		return openTab(ctx, "ws://127.0.0.1:"+port+path, home, login, nil)
	})
}

// devTools is where a browser listens for its remote control.
func devTools(dir string) (port, path string, err error) {
	where, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
	port, path, ok := strings.Cut(strings.TrimSpace(string(where)), "\n")
	if err != nil || !ok {
		return "", "", errNotRunning
	}
	return port, path, nil
}

// keptTab returns the connection that is there, or opens one.
func keptTab(ctx context.Context, key, home string, open func(context.Context, *url.Userinfo) (*tab, error)) (*tab, error) {
	tabs.Lock()
	alone := tabs.opening[key]
	if alone == nil {
		alone = &sync.Mutex{}
		tabs.opening[key] = alone
	}
	tabs.Unlock()
	alone.Lock()
	defer alone.Unlock()
	if t := openedTab(key); t != nil {
		if home != "" {
			t.mu.Lock()
			t.home = home
			t.mu.Unlock()
		}
		return t, nil
	}
	tabs.Lock()
	login := tabs.logins[key]
	tabs.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	t, err := open(ctx, login)
	if err != nil {
		return nil, err
	}
	tabs.Lock()
	defer tabs.Unlock()
	tabs.open[key] = t
	return t, nil
}

// openedTab is the connection to a browser phone, if there is one.
func openedTab(key string) *tab {
	tabs.Lock()
	defer tabs.Unlock()
	t := tabs.open[key]
	if t == nil {
		return nil
	}
	select {
	case <-t.ended:
		delete(tabs.open, key)
		return nil
	default:
		return t
	}
}

// closeTab ends the connection. The phone itself stays on.
func closeTab(key string) {
	if t := openedTab(key); t != nil {
		t.close()
		<-t.ended
	}
}
