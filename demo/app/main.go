// Command app is Harbour Staff, a made-up staff app for a web browser. The
// pictures and films in the README show Phonecrew testing it. Nothing in it is
// real: the people, the places and the work don't exist.
//
//	go run ./demo/app        serves it on http://localhost:3000
package main

import (
	"crypto/rand"
	_ "embed"
	"flag"
	"html/template"
	"log"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed app.html
var pages string

type person struct {
	Mail, Name, Role, Password string

	Clocked string // the time of day, or "" before work
}

type shift struct{ ID, Day, Hours, Place, Address, Task string }

type message struct{ ID, From, Title, Text string }

var (
	people = []*person{
		{Mail: "amina@example.com", Name: "Amina Yusuf", Role: "Guard", Password: "harbour-amina"},
		{Mail: "tom@example.com", Name: "Tom Becker", Role: "Guard", Password: "harbour-tom"},
		{Mail: "lena@example.com", Name: "Lena Novak", Role: "Guard", Password: "harbour-lena"},
		{Mail: "omar@example.com", Name: "Omar Haddad", Role: "Guard", Password: "harbour-omar"},
		{Mail: "rosa@example.com", Name: "Rosa Lima", Role: "Cleaner", Password: "harbour-rosa"},
		{Mail: "jin@example.com", Name: "Jin Park", Role: "Cleaner", Password: "harbour-jin"},
		{Mail: "maya@example.com", Name: "Maya Olsen", Role: "Cleaner", Password: "harbour-maya"},
		{Mail: "ines@example.com", Name: "Ines Costa", Role: "Supervisor", Password: "harbour-ines"},
		{Mail: "karim@example.com", Name: "Karim Aziz", Role: "Supervisor", Password: "harbour-karim"},
		{Mail: "grace@example.com", Name: "Grace Bell", Role: "Manager", Password: "harbour-grace"},
		{Mail: "daniel@example.com", Name: "Daniel Roy", Role: "Manager", Password: "harbour-daniel"},
		{Mail: "noah@example.com", Name: "Noah Lind", Role: "Camera room", Password: "harbour-noah"},
	}
	shifts = []shift{
		{"gate", "Monday", "07:00 to 15:00", "Harbour Gate 2", "17 Quay Street", "Patrol every 30 minutes"},
		{"hall", "Tuesday", "07:00 to 15:00", "Ferry hall", "3 Pier Road", "Check the side doors at noon"},
		{"park", "Thursday", "15:00 to 23:00", "Car park, level 1", "20 Dock Lane", "Close the barrier at 22:00"},
	}
	messages = []message{
		{"radio", "Ines Costa", "New radio channel", "From Monday all teams use channel 4. Channel 2 stays free for emergencies."},
		{"keys", "Grace Bell", "Keys for the ferry hall", "The keys are now in the cabinet beside the lift. Please write down when you take them."},
	}
)

type server struct {
	page *template.Template

	mu       sync.Mutex
	sessions map[string]*person
}

// view is what a page gets to show.
type view struct {
	Page, Tab, Error string
	Me               *person
	Address          string // the IP address that this phone comes from
	Team             []*person
	Shifts           []shift
	Shift            shift
	Messages         []message
	Message          message
}

func (v view) First() string { return strings.Fields(v.Me.Name)[0] }
func (v view) Kind() string  { return strings.ToLower(strings.Fields(v.Me.Role)[0]) }

func (v view) OnDuty() (n int) {
	for _, p := range v.Team {
		if p.Clocked != "" {
			n++
		}
	}
	return n
}

func main() {
	addr := flag.String("addr", "localhost:3000", "where to serve the app")
	flag.Parse()
	s := &server{page: template.Must(template.New("app").Parse(pages)), sessions: map[string]*person{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.show("today"))
	mux.HandleFunc("GET /shifts", s.show("shifts"))
	mux.HandleFunc("GET /shifts/{id}", s.show("shift"))
	mux.HandleFunc("GET /messages", s.show("messages"))
	mux.HandleFunc("GET /messages/{id}", s.show("message"))
	mux.HandleFunc("GET /me", s.show("me"))
	mux.HandleFunc("POST /login", s.login)
	mux.HandleFunc("POST /clock", s.clock)
	mux.HandleFunc("POST /logout", s.logout)
	log.Println("Harbour Staff on http://" + *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

// who is signed in on this phone, or nil. The caller holds the lock.
func (s *server) who(r *http.Request) *person {
	c, err := r.Cookie("session")
	if err != nil {
		return nil
	}
	return s.sessions[c.Value]
}

func (s *server) show(page string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		v := view{Page: page, Tab: page, Me: s.who(r), Address: from(r), Shifts: shifts, Messages: messages}
		if v.Me == nil {
			s.write(w, view{Page: "login"})
			return
		}
		for _, p := range people {
			if p.Role == "Guard" || p.Role == "Cleaner" {
				v.Team = append(v.Team, p)
			}
		}
		id := r.PathValue("id")
		if i := slices.IndexFunc(shifts, func(x shift) bool { return x.ID == id }); i >= 0 {
			v.Shift, v.Tab = shifts[i], "shifts"
		} else if i := slices.IndexFunc(messages, func(x message) bool { return x.ID == id }); i >= 0 {
			v.Message, v.Tab = messages[i], "messages"
		} else if id != "" {
			http.NotFound(w, r)
			return
		}
		s.write(w, v)
	}
}

func (s *server) write(w http.ResponseWriter, v view) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := s.page.Execute(w, v); err != nil {
		log.Println(err)
	}
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	mail := strings.ToLower(strings.TrimSpace(r.FormValue("mail")))
	for _, p := range people {
		if p.Mail == mail && p.Password == r.FormValue("password") {
			id := rand.Text()
			s.sessions[id] = p
			http.SetCookie(w, &http.Cookie{Name: "session", Value: id, Path: "/", HttpOnly: true, MaxAge: 7 * 24 * 3600})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	}
	s.write(w, view{Page: "login", Error: "Wrong e-mail or password"})
}

// clock starts or ends the work of whoever is signed in.
func (s *server) clock(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.who(r); p != nil {
		if p.Clocked == "" {
			p.Clocked = time.Now().Format("15:04")
		} else {
			p.Clocked = ""
		}
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, err := r.Cookie("session"); err == nil {
		delete(s.sessions, c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: "session", Path: "/", MaxAge: -1})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// from is the address that Phonecrew gives this phone, see docs/your-app.md. A
// real app must only believe the header in a test system.
func from(r *http.Request) string {
	if ip := r.Header.Get("X-Phone-IP"); ip != "" {
		return ip
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}
