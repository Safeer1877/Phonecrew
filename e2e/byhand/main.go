// Command byhand uses real simulated phones the way an AI app does: through
// "phonecrew mcp", which starts the page in the background. It signs in on one
// phone while another copies every touch, and checks that both phones used
// their own login and IP address.
//
//	byhand <phonecrew program> <fleet file>
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	log.SetFlags(0)
	program, fleet := os.Args[1], os.Args[2]
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	cmd := exec.Command(program, "mcp", "-f", fleet)
	cmd.Stderr = os.Stderr
	ai, err := mcp.NewClient(&mcp.Implementation{Name: "byhand", Version: "1"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		log.Fatal(err)
	}
	defer ai.Close()
	use := func(tool string, args map[string]any) string {
		began := time.Now()
		res, err := ai.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			log.Fatalf("%s %v: %v", tool, args, err)
		}
		text := "a picture"
		if t, ok := res.Content[0].(*mcp.TextContent); ok {
			text = t.Text
		}
		if res.IsError {
			log.Fatalf("%s %v: %s", tool, args, text)
		}
		fmt.Printf("%s %v (%d ms)\n%s\n", tool, args, time.Since(began).Milliseconds(), text)
		return text
	}
	key, err := os.ReadFile(filepath.Join(filepath.Dir(fleet), ".phonecrew", "key"))
	if err != nil {
		log.Fatal(err)
	}
	page := func(path string, body any) {
		data, _ := json.Marshal(body)
		r, _ := http.NewRequestWithContext(ctx, "POST", "http://localhost:8700/api/"+path, bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(key)))
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			log.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			log.Fatalf("%s: %s", path, resp.Status)
		}
	}
	defer page("quit", struct{}{})

	leader, copies := "guards-1", "guards-2"
	use("list_phones", nil)
	use("start_phones", map[string]any{"phones": []string{leader, copies}}) // opens the app afresh
	page("follow", map[string]any{"phone": leader, "phones": []string{copies}})
	use("see_screen", map[string]any{"phone": leader})
	use("read_screen", map[string]any{"phone": leader})
	for _, field := range []string{"username", "password"} {
		label := map[string]string{"username": "Email", "password": "Password"}[field]
		use("tap", map[string]any{"phone": leader, "text": label})
		time.Sleep(time.Second)
		use("type_login", map[string]any{"phone": leader, "field": field})
		time.Sleep(time.Second)
	}
	use("tap", map[string]any{"phone": leader, "text": "Clock in"})
	for phone, want := range map[string]string{leader: "On shift: guard1 from 10.20.1.1", copies: "On shift: guard2 from 10.20.1.2"} {
		for try := 1; ; try++ {
			time.Sleep(time.Second)
			if strings.Contains(use("read_screen", map[string]any{"phone": phone}), want) {
				break
			}
			if try == 15 {
				log.Fatalf("%s never showed %q", phone, want)
			}
		}
	}
	fmt.Println("Both phones signed in by hand, each with its own login and IP.")
}
