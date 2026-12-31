package main

import "testing"

func TestFullLink(t *testing.T) {
	for typed, want := range map[string]string{
		"example.com":                   "https://example.com",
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
	for _, bad := range []string{
		"", "  ", "clock in", "home", "https:", "/rota", "example.", "https://a b",
		"file:///etc/passwd", "FILE:///etc/passwd", "chrome://settings", "chrome-extension://abc/x",
		"chrome-untrusted://x", "devtools://devtools", "data:text/html,<script>",
		"javascript:alert(1)", "javascript:${USERNAME}", "vbscript:x", "blob:https://x",
		"about:blank", "view-source:http://example.com", "filesystem:http://example.com",
	} {
		if got, err := fullLink(bad); err == nil {
			t.Errorf("fullLink(%q) = %q, want an error", bad, got)
		}
	}
}

func TestWebLinkAllowed(t *testing.T) {
	for _, ok := range []string{"about:blank", "http://example.com", "https://example.com/a?b=1"} {
		if err := webLinkAllowed(ok); err != nil {
			t.Errorf("webLinkAllowed(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", "file:///etc/passwd", "chrome://settings", "data:text/html,hi", "javascript:alert(1)", "myapp://home", "http://"} {
		if err := webLinkAllowed(bad); err == nil {
			t.Errorf("webLinkAllowed(%q) = nil, want error", bad)
		}
	}
}

func TestForbidsServerPort(t *testing.T) {
	for _, bad := range []string{
		"http://localhost:8700/",
		"http://127.0.0.1:8700/api/state",
		"http://[::1]:8700/",
		"http://0.0.0.0:8700/",
		"http://10.0.2.2:8700/",
		"http://sub.localhost:8700/",
	} {
		if err := forbidsServerPort(bad, 8700); err == nil {
			t.Errorf("forbidsServerPort(%q, 8700) = nil, want error", bad)
		}
	}
	for _, ok := range []string{"http://localhost:3000/", "https://example.com:8700/", "http://127.0.0.1:8701/"} {
		if err := forbidsServerPort(ok, 8700); err != nil {
			t.Errorf("forbidsServerPort(%q, 8700) = %v, want nil", ok, err)
		}
	}
}
