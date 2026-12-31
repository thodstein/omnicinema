package transport

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// networkError carries a sanitized network error message while preserving
// errors.Is for context cancellation/deadline sentinels through Unwrap.
type networkError struct {
	msg   string
	cause error
}

func (e *networkError) Error() string { return e.msg }
func (e *networkError) Unwrap() error { return e.cause }

var reURLInText = regexp.MustCompile(`(?i)https?://[^\s"'<>()]+`)

// SafeNetworkError returns an error whose message never contains URL query
// strings, URL userinfo or any of the provided secrets (for example API keys
// passed as ?apikey=...). *url.Error values are reduced to Op + scheme/host/
// path + a sanitized nested cause. errors.Is(err, context.Canceled) and
// errors.Is(err, context.DeadlineExceeded) are preserved.
func SafeNetworkError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &networkError{
			msg:   sanitizeNetworkText("сетевой запрос превысил таймаут: "+context.DeadlineExceeded.Error(), secrets),
			cause: context.DeadlineExceeded,
		}
	}
	if errors.Is(err, context.Canceled) {
		return &networkError{
			msg:   sanitizeNetworkText("сетевой запрос отменён: "+context.Canceled.Error(), secrets),
			cause: context.Canceled,
		}
	}
	return &networkError{msg: sanitizeNetworkText(describeNetworkError(err, 0), secrets)}
}

func describeNetworkError(err error, depth int) string {
	if err == nil {
		return ""
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && depth < 4 {
		target := redactURL(urlErr.URL)
		cause := describeNetworkError(urlErr.Err, depth+1)
		switch {
		case target == "" && cause == "":
			return urlErr.Op
		case target == "":
			return urlErr.Op + ": " + cause
		case cause == "":
			return urlErr.Op + " " + target
		default:
			return urlErr.Op + " " + target + ": " + cause
		}
	}
	return err.Error()
}

// redactURL keeps scheme, host and path while dropping userinfo, query and
// fragment so credentials embedded in a request URL never reach logs.
func redactURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if parsed, err := url.Parse(raw); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		parsed.User = nil
		parsed.RawQuery = ""
		parsed.ForceQuery = false
		parsed.Fragment = ""
		return parsed.String()
	}
	// Fallback for malformed URLs: cut query/fragment and userinfo manually.
	if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
		raw = raw[:idx]
	}
	if idx := strings.Index(raw, "://"); idx >= 0 {
		rest := raw[idx+3:]
		if at := strings.Index(rest, "@"); at >= 0 {
			rest = rest[at+1:]
		}
		raw = raw[:idx+3] + rest
	}
	return raw
}

func sanitizeNetworkText(text string, secrets []string) string {
	if text == "" {
		return text
	}
	text = reURLInText.ReplaceAllStringFunc(text, func(match string) string {
		return redactURL(match)
	})
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if secret == "" {
			continue
		}
		text = strings.ReplaceAll(text, secret, "***")
		for _, variant := range []string{url.QueryEscape(secret), url.PathEscape(secret)} {
			if variant != "" && variant != secret {
				text = strings.ReplaceAll(text, variant, "***")
			}
		}
	}
	// Any query string that survived the URL rewrite (e.g. inside a nested
	// error message keyed without scheme) is dropped as defense in depth.
	if idx := strings.IndexByte(text, '?'); idx >= 0 {
		// Only cut a query if it looks like key=value pairs with no spaces
		// before the next colon-free token boundary.
		rest := text[idx:]
		if sp := strings.IndexAny(rest, " \t\n"); sp > 0 {
			tail := rest[sp:]
			query := rest[:sp]
			if looksLikeQuery(query) {
				text = text[:idx] + tail
			}
		} else if looksLikeQuery(rest) {
			text = text[:idx]
		}
	}
	return text
}

func looksLikeQuery(fragment string) bool {
	if len(fragment) < 2 {
		return false
	}
	return strings.Contains(fragment, "=") && !strings.Contains(fragment, "://")
}

// RedactSecrets removes the given secret values (and their query-escaped
// forms) from a text string. It is used by provider error paths that cannot
// wrap a network error directly.
func RedactSecrets(text string, secrets ...string) string {
	return sanitizeNetworkText(text, secrets)
}
