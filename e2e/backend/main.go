// Command backend is the small test server for the end-to-end checks. It
// answers with who called and from which phone IP, so that a script can read
// both on the phone's screen.
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
)

func main() {
	key := os.Getenv("RELAY_KEY")
	if key == "" {
		log.Fatal("set RELAY_KEY, the secret shared with phonecrew's relay")
	}
	log.Fatal(http.ListenAndServe("127.0.0.1:3000", newServer(key)))
}

func newServer(key string) http.Handler {
	var mu sync.Mutex
	onShift := map[string]bool{}

	mux := http.NewServeMux()
	handle := func(path string, answer func(user, ip string) string) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			// The phone's IP counts only when the request came through our relay.
			if r.Header.Get("X-Relay-Key") != key {
				http.Error(w, "not from the relay", http.StatusForbidden)
				return
			}
			user, pass, ok := r.BasicAuth()
			if !ok || pass != "pass-"+user {
				http.Error(w, "wrong login", http.StatusUnauthorized)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			reply := answer(user, r.Header.Get("X-Phone-IP"))
			log.Print(reply)
			fmt.Fprint(w, reply)
		})
	}
	handle("/clock-in", func(user, ip string) string {
		onShift[user] = true
		return fmt.Sprintf("On shift: %s from %s", user, ip)
	})
	handle("/approve", func(user, ip string) string {
		n := len(onShift)
		clear(onShift)
		return fmt.Sprintf("Approved %d shifts: %s from %s", n, user, ip)
	})
	return mux
}
