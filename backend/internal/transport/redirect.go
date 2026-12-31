package transport

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
)

const maxGuardedRedirects = 10

// NewRedirectGuardedClient returns a shallow copy of base whose CheckRedirect
// validates every redirect hop: at most 10 hops, http/https only, no userinfo,
// and the target host must not be localhost, an IP literal, a single-label
// service name or a .local/.lan/.internal/.home.arpa name. No DNS resolution
// is performed here; the DoH dialer rejects private resolved addresses and
// this guard blocks obvious internal targets without extra network I/O.
func NewRedirectGuardedClient(base *http.Client) *http.Client {
	if base == nil {
		base = &http.Client{}
	}
	clone := *base
	previous := base.CheckRedirect
	clone.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxGuardedRedirects {
			return errors.New("слишком много редиректов")
		}
		if req == nil || req.URL == nil {
			return errors.New("некорректный редирект")
		}
		if err := ValidateRedirectURL(req.URL); err != nil {
			return err
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	return &clone
}

// ValidateRedirectURL reports whether an upstream redirect target is safe for
// metadata providers: http(s) without userinfo and with a public DNS hostname.
func ValidateRedirectURL(u *url.URL) error {
	if u == nil {
		return errors.New("некорректный редирект")
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("редирект на неподдерживаемую схему %q запрещён", u.Scheme)
	}
	if u.User != nil {
		return errors.New("редирект с параметрами userinfo запрещён")
	}
	host := normalizeRedirectHost(u.Hostname())
	if host == "" {
		return errors.New("редирект без хоста запрещён")
	}
	if isBlockedRedirectHost(host) {
		return fmt.Errorf("редирект на локальный или приватный адрес %q запрещён", host)
	}
	return nil
}

func normalizeRedirectHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.Trim(host, "[]")
	return strings.TrimSuffix(host, ".")
}

func isBlockedRedirectHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		// IP literals are rejected entirely for redirects: metadata providers
		// always use DNS hostnames, and literals evade hostname policies.
		return true
	}
	if host == "localhost" || host == "host.docker.internal" {
		return true
	}
	for _, suffix := range []string{
		".localhost", ".local", ".lan", ".internal", ".home.arpa", ".localdomain",
	} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	if !strings.Contains(host, ".") {
		return true
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 {
			return true
		}
	}
	return false
}
