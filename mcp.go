package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/mingo023/zoes-device/device"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const mcpGuide = `These tools control a fleet of simulated phones for testing apps. Each phone has a group, a role, its own login and its own IP address.
Start with list_phones. To use a phone by hand: read_screen, then tap or type_text, then read_screen again. Use type_login for usernames and passwords; you never see them.
To do the same on many phones, or again later, save the steps with save_script and play them with run_script. Work on many phones takes minutes: when a tool answers "still working", call get_progress.`

// mcpWait is how long a tool call may take before it answers "still working".
// AI apps give up on calls that take much longer.
var mcpWait = 45 * time.Second

type (
	noInput  struct{}
	phonesIn struct {
		Phones []string `json:"phones,omitempty" jsonschema:"names of phones or groups; leave out for all phones"`
	}
	phoneIn struct {
		Phone string `json:"phone" jsonschema:"name of one phone, from list_phones"`
	}
	tapIn struct {
		Phone string   `json:"phone" jsonschema:"name of one phone"`
		Text  string   `json:"text,omitempty" jsonschema:"the text or id of the thing to tap, as read_screen shows it"`
		X     *float64 `json:"x,omitempty" jsonschema:"instead of text: how far from the left, 0 to 1"`
		Y     *float64 `json:"y,omitempty" jsonschema:"instead of text: how far from the top, 0 to 1"`
	}
	swipeIn struct {
		Phone     string `json:"phone" jsonschema:"name of one phone"`
		Direction string `json:"direction" jsonschema:"which way the finger moves: up, down, left or right. Up scrolls further down a page"`
	}
	typeIn struct {
		Phone string `json:"phone" jsonschema:"name of one phone"`
		Text  string `json:"text" jsonschema:"text for the selected field; tap the field first"`
	}
	loginIn struct {
		Phone string `json:"phone" jsonschema:"name of one phone"`
		Field string `json:"field" jsonschema:"username or password; tap the field first"`
	}
	pressIn struct {
		Phone  string `json:"phone" jsonschema:"name of one phone"`
		Button string `json:"button" jsonschema:"home, or on Android also back"`
	}
	runIn struct {
		Phones  []string `json:"phones,omitempty" jsonschema:"names of phones or groups; leave out for all phones"`
		Script  string   `json:"script,omitempty" jsonschema:"a script from list_phones; leave out to play each group's own script"`
		Routine string   `json:"routine,omitempty" jsonschema:"or a routine from list_phones: several scripts in order"`
	}
	stepIn struct {
		Do   string `json:"do" jsonschema:"open, open-fresh (signed out), tap, type, username, password, see, not-see, find (scroll to), clear, back, hide-keys, photo or link"`
		Text string `json:"text,omitempty" jsonschema:"needed for tap, type, see, not-see, find, photo and link"`
	}
	saveIn struct {
		Name      string   `json:"name" jsonschema:"letters, numbers, spaces and dashes"`
		Steps     []stepIn `json:"steps" jsonschema:"what to do, in order"`
		Overwrite bool     `json:"overwrite,omitempty" jsonschema:"replace a script that already has this name"`
	}
	scriptIn struct {
		Name string `json:"name" jsonschema:"a script from list_phones"`
	}
)

// mcp lets AI apps use the phones through the Model Context Protocol.
func (s *Server) mcp() http.Handler {
	srv := s.mcpServer()
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

func (s *Server) mcpServer() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "phonecrew", Version: version}, &mcp.ServerOptions{
		Instructions: mcpGuide, Capabilities: &mcp.ServerCapabilities{}})

	tool(srv, "list_phones", "List the phones with group, role, IP and whether they are on, off or asleep, and the scripts and routines. A phone that is asleep wakes by itself when you use it.", looks,
		func(context.Context, noInput) (string, error) { s.refresh(); return s.describe(), nil })
	tool(srv, "start_phones", "Switch phones on and open the app.", changes,
		func(ctx context.Context, in phonesIn) (string, error) {
			return s.work(ctx, request{Action: "start", Only: in.Phones})
		})
	tool(srv, "stop_phones", "Switch phones off. Android phones with Google services forget everything when they go off.", removes,
		func(ctx context.Context, in phonesIn) (string, error) {
			return s.work(ctx, request{Action: "stop", Only: in.Phones})
		})
	tool(srv, "run_script", "Play a script or a routine on phones and wait for the result.", changes,
		func(ctx context.Context, in runIn) (string, error) {
			return s.work(ctx, request{Action: "run", Only: in.Phones, Script: in.Script, Routine: in.Routine})
		})
	tool(srv, "get_progress", "Wait for the work that was started last and tell what happened.", looks,
		func(ctx context.Context, _ noInput) (string, error) { return s.progress(ctx) })
	tool(srv, "cancel_work", "Stop everything that is going on now: scripts, and the starting of phones.", changes,
		func(context.Context, noInput) (string, error) { s.cancel(0); return "Stopping.", nil })

	tool(srv, "read_screen", "List the texts, buttons and fields on a phone's screen.", looks,
		func(ctx context.Context, in phoneIn) (string, error) {
			elements, err := s.live.read(ctx, in.Phone)
			return describeScreen(elements), err
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "see_screen", Description: "See a phone's screen as a picture. read_screen is quicker for finding what to tap.", Annotations: looks},
		func(ctx context.Context, _ *mcp.CallToolRequest, in phoneIn) (*mcp.CallToolResult, any, error) {
			picture, err := s.picture(ctx, in.Phone)
			if err != nil {
				return nil, nil, err
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: picture, MIMEType: "image/jpeg"}}}, nil, nil
		})
	tool(srv, "tap", "Tap something on a phone's screen.", changes, s.tap)
	tool(srv, "swipe", "Swipe across a phone's screen, to scroll or change page.", changes, s.swipe)
	tool(srv, "type_text", "Type into the selected field.", changes, func(ctx context.Context, in typeIn) (string, error) {
		return s.byHand(ctx, in.Phone, func(sess device.Session) error { return sess.Type(ctx, in.Text) })
	})
	tool(srv, "type_login", "Type the phone's own test username or password into the selected field, without showing it.", changes,
		func(ctx context.Context, in loginIn) (string, error) {
			return "Typed.", s.live.typeLogin(ctx, in.Phone, in.Field)
		})
	tool(srv, "press", "Press a button of the phone.", changes, func(ctx context.Context, in pressIn) (string, error) {
		return s.byHand(ctx, in.Phone, func(sess device.Session) error { return sess.Press(ctx, device.Button(in.Button)) })
	})

	tool(srv, "read_script", "Read a saved script.", looks,
		func(_ context.Context, in scriptIn) (string, error) { return s.scripts.Read(in.Name) })
	tool(srv, "save_script", "Save steps as a script that can be played on any phone. Use the steps username and password for logins, so every phone uses its own.", removes,
		func(_ context.Context, in saveIn) (string, error) {
			script := scriptInput{Name: in.Name}
			if in.Overwrite {
				script.Was = in.Name
			}
			for _, step := range in.Steps {
				script.Steps = append(script.Steps, Step(step))
			}
			return "Saved. Play it with run_script.", s.saveScript(script)
		})
	return srv
}

func hint(readOnly, destructive bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: readOnly, DestructiveHint: &destructive, OpenWorldHint: ptr(false)}
}

var looks, changes, removes = hint(true, false), hint(false, false), hint(false, true)

// schema describes the input of a tool. Lists and pointers would get two types,
// such as "null or array", which not every AI understands.
func schema[In any]() *jsonschema.Schema {
	s, err := jsonschema.For[In](nil)
	if err != nil {
		panic(err) // a mistake in the types above
	}
	for _, p := range s.Properties {
		for _, kind := range p.Types {
			if kind != "null" {
				p.Type = kind
			}
		}
		p.Types = nil
	}
	return s
}

// tool adds a tool that answers with text.
func tool[In any](srv *mcp.Server, name, about string, hints *mcp.ToolAnnotations, do func(context.Context, In) (string, error)) {
	mcp.AddTool(srv, &mcp.Tool{Name: name, Description: about, Annotations: hints, InputSchema: schema[In]()},
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
			text, err := do(ctx, in)
			if err != nil {
				return nil, nil, err
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
		})
}

func (s *Server) describe() string {
	st := s.state()
	if !st.Ready {
		return "The setup is not finished. Ask the user to open " + s.url() + " and finish it. " + st.Problem
	}
	var b strings.Builder
	for _, p := range st.Phones {
		fmt.Fprintf(&b, "%s: %s, group %s, role %s, IP %s, %s", p.Name, cmp.Or(p.State, "state unknown"), p.Group, p.Role, p.IP, p.Platform)
		if p.Note != "" {
			fmt.Fprintf(&b, " (last: %s)", p.Note)
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "Scripts: %s\nRoutines: %s\n", listOr(st.Scripts, "none"), listOr(st.Routines, "none"))
	for _, j := range st.Jobs {
		fmt.Fprintf(&b, "Now: %s\n", j.Name)
	}
	return b.String()
}

func listOr(names []string, none string) string {
	if len(names) == 0 {
		return none
	}
	return strings.Join(names, ", ")
}

// work starts a job and waits a while for it.
func (s *Server) work(ctx context.Context, in request) (string, error) {
	t, err := s.start(in)
	if err != nil {
		return "", err
	}
	return s.await(ctx, t)
}

func (s *Server) progress(ctx context.Context) (string, error) {
	s.mu.Lock()
	t := s.last
	if n := len(s.jobs); n > 0 {
		t = s.jobs[n-1]
	}
	s.mu.Unlock()
	if t == nil {
		return "Nothing has been started yet.", nil
	}
	return s.await(ctx, t)
}

func (s *Server) await(ctx context.Context, t *job) (string, error) {
	select {
	case <-t.done:
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(mcpWait):
		return t.Name + ": still working. Call get_progress to wait for the result.\n" + s.log.of(t.ID, t.began), nil
	}
	text := s.log.of(t.ID, t.began)
	if t.err != nil {
		return "", fmt.Errorf("%s did not work: %w\n%s", t.Name, t.err, text)
	}
	return t.Name + ": done.\n" + text, nil
}

func (s *Server) picture(ctx context.Context, phone string) ([]byte, error) {
	f, _ := s.phonesIn()
	if f == nil {
		return nil, errNoSetup
	}
	p := f.c.phone(phone)
	if p == nil {
		return nil, fmt.Errorf("no phone is called %q", phone)
	}
	var screen []byte
	err := f.with(ctx, p, func(d Device) (err error) { screen, err = d.Capture(ctx, p); return err })
	if err != nil {
		return nil, err
	}
	return thumbnail(screen)
}

// describeScreen writes one line per thing on the screen.
func describeScreen(elements []device.Element) string {
	var b strings.Builder
	for _, e := range elements {
		value := e.Value
		if e.Secure {
			value = "" // never pass on a password
		}
		if e.Label == "" && value == "" && e.ID == "" {
			continue
		}
		kind := e.Type[strings.LastIndexAny(e.Type, ".")+1:]
		fmt.Fprintf(&b, "%s %q", kind, e.Label)
		if value != "" {
			fmt.Fprintf(&b, " value %q", value)
		}
		if e.ID != "" {
			fmt.Fprintf(&b, " id %q", e.ID)
		}
		if !e.Enabled {
			b.WriteString(" (disabled)")
		}
		fmt.Fprintf(&b, " at %.2f, %.2f\n", e.Frame.X+e.Frame.W/2, e.Frame.Y+e.Frame.H/2)
	}
	if b.Len() == 0 {
		return "Nothing readable is on the screen. Try see_screen."
	}
	return b.String()
}

// byHand does one thing on one phone.
func (s *Server) byHand(ctx context.Context, phone string, do func(device.Session) error) (string, error) {
	sess, release, err := s.live.open(ctx, phone)
	if err != nil {
		return "", err
	}
	defer release()
	return "Done.", do(sess)
}

func (s *Server) tap(ctx context.Context, in tapIn) (string, error) {
	x, y := 0.0, 0.0
	switch {
	case in.X != nil && in.Y != nil:
		x, y = *in.X, *in.Y
	case in.Text != "":
		elements, err := s.live.read(ctx, in.Phone)
		if err != nil {
			return "", err
		}
		e := findElement(elements, in.Text)
		if e == nil {
			return "", fmt.Errorf("%q is not on the screen now. On it:\n%s", in.Text, describeScreen(elements))
		}
		x, y = e.Frame.X+e.Frame.W/2, e.Frame.Y+e.Frame.H/2
	default:
		return "", errors.New("say what to tap: text, or x and y")
	}
	if x < 0 || x > 1 || y < 0 || y > 1 {
		return "", errors.New("that is outside the screen, swipe to it first")
	}
	return s.byHand(ctx, in.Phone, func(sess device.Session) error {
		return stroke(ctx, sess, device.Touch{X: x, Y: y}, device.Touch{X: x, Y: y}, 60*time.Millisecond)
	})
}

// findElement prefers an exact match over one in different letter case, and
// that over one that only contains the text.
func findElement(elements []device.Element, text string) *device.Element {
	fits := []func(string) bool{
		func(s string) bool { return s == text },
		func(s string) bool { return strings.EqualFold(s, text) },
		func(s string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(text)) },
	}
	for _, fit := range fits {
		var found *device.Element
		for i, e := range elements {
			if !fit(e.Label) && !fit(e.ID) && (e.Secure || !fit(e.Value)) {
				continue
			}
			// A page called "Sign in" often has a button of that name too.
			if !strings.HasSuffix(e.Type, "Text") {
				return &elements[i]
			}
			if found == nil {
				found = &elements[i]
			}
		}
		if found != nil {
			return found
		}
	}
	return nil
}

func (s *Server) swipe(ctx context.Context, in swipeIn) (string, error) {
	ends := map[string][2]device.Touch{
		"up":    {{X: .5, Y: .7}, {X: .5, Y: .3}},
		"down":  {{X: .5, Y: .3}, {X: .5, Y: .7}},
		"left":  {{X: .85, Y: .5}, {X: .15, Y: .5}},
		"right": {{X: .15, Y: .5}, {X: .85, Y: .5}},
	}
	e, ok := ends[in.Direction]
	if !ok {
		return "", errors.New("the direction is up, down, left or right")
	}
	return s.byHand(ctx, in.Phone, func(sess device.Session) error {
		return stroke(ctx, sess, e[0], e[1], 300*time.Millisecond)
	})
}

// stroke moves a finger over the screen and always lifts it again.
func stroke(ctx context.Context, sess device.Session, from, to device.Touch, took time.Duration) error {
	from.Phase = device.Down
	if err := sess.Touch(ctx, from); err != nil {
		return err
	}
	const step = 15 * time.Millisecond
	for at := step; at < took && ctx.Err() == nil; at += step {
		time.Sleep(step)
		part := float64(at) / float64(took)
		sess.Touch(ctx, device.Touch{Phase: device.Move, X: from.X + (to.X-from.X)*part, Y: from.Y + (to.Y-from.Y)*part})
	}
	to.Phase = device.Up
	return sess.Touch(context.WithoutCancel(ctx), to)
}

// bridgeMCP connects an AI app that talks through standard input and output to
// the running page, and starts the page first when needed.
func bridgeMCP(ctx context.Context, file string, port int) error {
	base, key, err := findPage(ctx, file, port)
	if err != nil {
		return err
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "phonecrew-bridge", Version: version}, nil)
	page, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: base + "/mcp",
		HTTPClient: &http.Client{Transport: withKey(key)}}, nil)
	if err != nil {
		return err
	}
	defer page.Close()
	tools, err := page.ListTools(ctx, nil)
	if err != nil {
		return err
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "phonecrew", Version: version}, &mcp.ServerOptions{
		Instructions: mcpGuide, Capabilities: &mcp.ServerCapabilities{}})
	for _, t := range tools.Tools {
		srv.AddTool(t, func(ctx context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return page.CallTool(ctx, &mcp.CallToolParams{Name: r.Params.Name, Arguments: r.Params.Arguments})
		})
	}
	err = srv.Run(ctx, &mcp.StdioTransport{})
	if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

type withKey string

func (k withKey) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(k))
	return http.DefaultTransport.RoundTrip(r)
}

// pageAt tells whether the page for this fleet file is open at an address.
func pageAt(ctx context.Context, base, key string) bool { return pageVersion(ctx, base, key) != "" }

func findPage(ctx context.Context, file string, port int) (base, key string, err error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", "", err
	}
	if key, err = loadKey(filepath.Join(filepath.Dir(abs), ".phonecrew", "key")); err != nil {
		return "", "", err
	}
	base = fmt.Sprintf("http://localhost:%d", port)
	if pageAt(ctx, base, key) {
		return base, key, nil
	}
	exe, err := program()
	if err != nil {
		return "", "", err
	}
	ended, err := startPage(exe, abs, port)
	if err != nil {
		return "", "", err
	}
	err = waitFor(ctx, "opening the phonecrew page", 20*time.Second, func() (bool, error) {
		select {
		case err := <-ended:
			if pageAt(ctx, base, key) { // another start was faster
				return true, nil
			}
			return false, cmp.Or(err, errors.New("the phonecrew page closed again"))
		default:
			return pageAt(ctx, base, key), nil
		}
	})
	return base, key, err
}
