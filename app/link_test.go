package main

import "testing"

func TestFullLink(t *testing.T) {
	for typed, want := range map[string]string{
		"virtiozs.com":                  "https://virtiozs.com",
		" example.com/login?next=a:b ":  "https://example.com/login?next=a:b",
		"staging.example.com:8443/x":    "https://staging.example.com:8443/x",
		"localhost:3000":                "http://localhost:3000",
		"192.168.1.20:8080/health":      "http://192.168.1.20:8080/health",
		"my-mac.local":                  "http://my-mac.local",
		"https://example.com":           "https://example.com",
		"HTTP://example.com":            "HTTP://example.com",
		"myapp://home":                  "myapp://home",
		"com.example.app:/oauth?code=1": "com.example.app:/oauth?code=1",
		"mailto:a@example.com":          "mailto:a@example.com",
		"tel:+4912345":                  "tel:+4912345",
		"${BACKEND_URL}/rota":           "${BACKEND_URL}/rota",
	} {
		if got, err := fullLink(typed); err != nil || got != want {
			t.Errorf("fullLink(%q) = %q, %v, want %q", typed, got, err, want)
		}
	}
	for _, bad := range []string{"", "  ", "clock in", "home", "https:", "/rota", "example.", "https://a b"} {
		if got, err := fullLink(bad); err == nil {
			t.Errorf("fullLink(%q) = %q, want an error", bad, got)
		}
	}
}
