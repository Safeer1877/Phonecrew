package main

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	// hostRE matches addresses as people type them: a host, maybe a port, and
	// whatever comes after.
	hostRE = regexp.MustCompile(`^([a-zA-Z0-9.-]+)(:\d+)?([/?#].*)?$`)
	// schemeRE matches the start of a whole link, such as https:, mailto: or myapp:.
	schemeRE = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:.`)

	forbiddenSchemes = map[string]bool{
		"file": true, "chrome": true, "chrome-extension": true, "chrome-untrusted": true,
		"devtools": true, "data": true, "javascript": true, "vbscript": true,
		"blob": true, "about": true, "view-source": true, "filesystem": true,
	}
)

// fullLink completes a link that somebody typed, because phones only open whole
// ones: example.com becomes https://example.com. App links stay as they are, and
// so do links that a script puts together from ${...}.
func fullLink(typed string) (string, error) {
	link := strings.TrimSpace(typed)
	if link == "" {
		return "", errors.New("write a link to open")
	}
	if scheme, _, ok := strings.Cut(link, ":"); ok {
		if low := strings.ToLower(scheme); forbiddenSchemes[low] {
			return "", fmt.Errorf("%s links are not allowed", low)
		}
	}
	switch {
	case strings.Contains(link, "${"):
		return link, nil
	case !strings.ContainsAny(link, " \t\r\n"):
		if m := hostRE.FindStringSubmatch(link); m != nil {
			host := m[1]
			if _, err := netip.ParseAddr(host); err == nil || host == "localhost" || strings.HasSuffix(host, ".local") {
				return "http://" + link, nil // on this Mac or its network, where https is rare
			}
			if i := strings.LastIndex(host, "."); i > 0 && i < len(host)-1 {
				return "https://" + link, nil
			}
		} else if schemeRE.MatchString(link) {
			return link, nil
		}
	}
	return "", fmt.Errorf("%q is not a link. Write an address such as example.com, or an app link such as myapp://home", link)
}

func webLinkAllowed(link string) error {
	if link == "about:blank" {
		return nil
	}
	u, err := url.Parse(link)
	if err != nil {
		return fmt.Errorf("%q is not a valid web link", link)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s links are not allowed on browser phones", scheme)
	}
	return nil
}

func forbidsServerPort(link string, serverPort int) error {
	if serverPort <= 0 {
		return nil
	}
	u, err := url.Parse(link)
	if err != nil {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	local := host == "localhost" || host == "10.0.2.2" || strings.HasSuffix(host, ".localhost")
	if !local {
		if ip, err := netip.ParseAddr(host); err == nil {
			ip = ip.Unmap()
			local = ip.IsLoopback() || ip.IsUnspecified()
		}
	}
	if !local {
		return nil
	}
	port := portOf(u)
	if port == 0 {
		port, _ = strconv.Atoi(u.Port())
	}
	if port == serverPort {
		return errors.New("opening Phonecrew's own address is not allowed")
	}
	return nil
}

// fullAddress completes the address of a website or backend. What can't be one
// stays as it was typed, for the check of the whole setup to explain.
func fullAddress(typed string) string {
	if link, err := fullLink(typed); err == nil {
		return link
	}
	return strings.TrimSpace(typed)
}

// errNoAppFor explains why a phone could not open a link.
func errNoAppFor(link string) error {
	if strings.HasPrefix(link, "http://") || strings.HasPrefix(link, "https://") {
		return fmt.Errorf("the phone could not open %s", link)
	}
	return fmt.Errorf("no app on this phone opens %s", link)
}

// own turns the backend's address into the phone's own way to it.
func (c *Config) own(p *Phone, link string) string {
	if p.Port == 0 {
		return link
	}
	if rest, same := strings.CutPrefix(link, strings.TrimSuffix(c.Backend, "/")); same && (rest == "" || strings.ContainsAny(rest[:1], "/?#")) {
		return p.BackendURL() + rest
	}
	return link
}
