package transport

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func TestSafeNetworkErrorStripsQueryUserinfoAndSecrets(t *testing.T) {
	raw := &url.Error{
		Op:  "Get",
		URL: "https://user:pass@www.omdbapi.com/?apikey=SUPER%2BSECRET&s=Matrix",
		Err: errors.New("dial tcp: connection refused"),
	}
	err := SafeNetworkError(raw, "SUPER+SECRET")
	got := err.Error()
	for _, forbidden := range []string{"SUPER+SECRET", "SUPER%2BSECRET", "apikey", "user:pass", "s=Matrix", "?"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("sanitized error %q leaks %q", got, forbidden)
		}
	}
	if !strings.Contains(got, "Get https://www.omdbapi.com/:") {
		t.Fatalf("sanitized error must keep op+scheme+host+path, got %q", got)
	}
	if !strings.Contains(got, "connection refused") {
		t.Fatalf("sanitized error must keep nested cause, got %q", got)
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		t.Fatalf("non-context error must not match context sentinels")
	}
}

func TestSafeNetworkErrorNestedURLAndSecrets(t *testing.T) {
	secret := "abcd/ef+gh"
	inner := &url.Error{
		Op:  "Get",
		URL: "https://api.example/search?q=secret+phrase&token=" + url.QueryEscape(secret),
		Err: errors.New("timeout"),
	}
	outer := fmt.Errorf("provider: %w", inner)
	err := SafeNetworkError(outer, secret)
	got := err.Error()
	if strings.Contains(got, "secret+phrase") || strings.Contains(got, "q=") || strings.Contains(got, url.QueryEscape(secret)) {
		t.Fatalf("nested url.Error leaked query: %q", got)
	}
	if !strings.Contains(got, "https://api.example/search") {
		t.Fatalf("sanitized message lost target host/path: %q", got)
	}
}

func TestSafeNetworkErrorPreservesContextErrors(t *testing.T) {
	wrapped := &url.Error{
		Op:  "Get",
		URL: "https://api.example/x?apikey=SECRET",
		Err: fmt.Errorf("read: %w", context.DeadlineExceeded),
	}
	err := SafeNetworkError(wrapped, "SECRET")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("DeadlineExceeded must be preserved, got %v", err)
	}
	if strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "apikey") {
		t.Fatalf("timeout error leaked secret: %v", err)
	}

	canceled := SafeNetworkError(context.Canceled)
	if !errors.Is(canceled, context.Canceled) {
		t.Fatalf("Canceled must be preserved, got %v", canceled)
	}
	if SafeNetworkError(nil) != nil {
		t.Fatal("nil must map to nil")
	}
}

func TestSafeNetworkErrorPlainTextQueryStripping(t *testing.T) {
	err := SafeNetworkError(errors.New("GET https://api.example/v?q=private+title&x=1 failed"), "private title")
	got := err.Error()
	if strings.Contains(got, "private") || strings.Contains(got, "q=") {
		t.Fatalf("plain text leaked query/secrets: %q", got)
	}
	if !strings.Contains(got, "https://api.example/v") {
		t.Fatalf("plain text lost url target: %q", got)
	}
}
