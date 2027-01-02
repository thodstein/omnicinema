package profiles

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func fixedClock(at time.Time) func() time.Time {
	return func() time.Time { return at }
}

func TestIssueVerifyRoundTrip(t *testing.T) {
	now := time.Date(2027, 1, 2, 10, 30, 0, 0, time.UTC)
	m := NewSessionManagerWithClock("hub-secret", 12*time.Hour, fixedClock(now))
	if !m.Enabled() {
		t.Fatal("manager with non-empty secret must be enabled")
	}
	// A second manager with the same secret must accept tokens from the first.
	peer := NewSessionManager("hub-secret", time.Hour)

	cases := []struct {
		given string
		want  string
	}{
		{ScopeStandard, ScopeStandard},
		{ScopeKids, ScopeKids},
		{" kids ", ScopeKids},
		{"KIDS", ScopeKids},
		{"Standard", ScopeStandard},
	}
	for _, tc := range cases {
		token, expiresAt, err := m.Issue(tc.given)
		if err != nil {
			t.Fatalf("Issue(%q) error: %v", tc.given, err)
		}
		if token == "" {
			t.Fatalf("Issue(%q) returned empty token", tc.given)
		}
		parts := strings.Split(token, ".")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			t.Fatalf("Issue(%q) token %q must be payload.signature", tc.given, token)
		}
		wantExpires := now.Add(12 * time.Hour)
		if !expiresAt.Equal(wantExpires) {
			t.Fatalf("Issue(%q) expiresAt = %v, want %v", tc.given, expiresAt, wantExpires)
		}
		if expiresAt.Location() != time.UTC {
			t.Fatalf("Issue(%q) expiresAt location = %v, want UTC", tc.given, expiresAt.Location())
		}

		payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
		if err != nil {
			t.Fatalf("payload is not raw base64url: %v", err)
		}
		var raw map[string]any
		if err := json.Unmarshal(payloadBytes, &raw); err != nil {
			t.Fatalf("payload is not JSON: %v", err)
		}
		if raw["scope"] != tc.want {
			t.Fatalf("payload scope = %v, want %q", raw["scope"], tc.want)
		}
		if _, ok := raw["iat"]; !ok {
			t.Fatalf("payload missing iat: %s", payloadBytes)
		}
		if _, ok := raw["exp"]; !ok {
			t.Fatalf("payload missing exp: %s", payloadBytes)
		}

		claims, err := m.Verify(token)
		if err != nil {
			t.Fatalf("Verify(%q) error: %v", tc.given, err)
		}
		if claims.Scope != tc.want {
			t.Fatalf("claims.Scope = %q, want %q", claims.Scope, tc.want)
		}
		if claims.IssuedAt != now.Unix() || claims.ExpiresAt != wantExpires.Unix() {
			t.Fatalf("claims iat/exp = %d/%d, want %d/%d", claims.IssuedAt, claims.ExpiresAt, now.Unix(), wantExpires.Unix())
		}
		peerClaims, err := peer.Verify(token)
		if err != nil || peerClaims.Scope != tc.want {
			t.Fatalf("peer Verify(%q) = %+v, %v", tc.given, peerClaims, err)
		}
	}
}

func TestIssueInvalidScope(t *testing.T) {
	m := NewSessionManagerWithClock("hub-secret", time.Hour, fixedClock(time.Unix(1_800_000_000, 0)))
	for _, scope := range []string{"", "adult", "teen", "18+", "kid"} {
		token, expiresAt, err := m.Issue(scope)
		if !errors.Is(err, ErrInvalidScope) {
			t.Fatalf("Issue(%q) error = %v, want ErrInvalidScope", scope, err)
		}
		if token != "" || !expiresAt.IsZero() {
			t.Fatalf("Issue(%q) must not return token/expiry on error", scope)
		}
	}
}

func TestVerifyRejectsTamperedTokens(t *testing.T) {
	now := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	m := NewSessionManagerWithClock("hub-secret", time.Hour, fixedClock(now))
	token, _, err := m.Issue(ScopeKids)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	parts := strings.Split(token, ".")
	// Flip a middle character (not the last one, whose trailing bits may be
	// base64 padding ignored by the decoder).
	flipMiddle := func(part string) string {
		b := []byte(part)
		mid := len(b) / 2
		if b[mid] == 'A' {
			b[mid] = 'B'
		} else {
			b[mid] = 'A'
		}
		return string(b)
	}
	tamperedPayload := flipMiddle(parts[0]) + "." + parts[1]
	tamperedSignature := parts[0] + "." + flipMiddle(parts[1])

	tokens := []string{
		"",
		"   ",
		"garbage",
		"a.b",
		parts[0] + ".",
		"." + parts[1],
		parts[0] + "." + parts[1] + ".extra",
		tamperedPayload,
		tamperedSignature,
		token + "x",
		strings.Repeat("a", maxTokenLength+1),
	}
	for _, candidate := range tokens {
		if _, err := m.Verify(candidate); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("Verify(%.40q) error = %v, want ErrInvalidToken", candidate, err)
		}
	}

	// Token signed with a different secret must be rejected.
	other := NewSessionManagerWithClock("another-secret", time.Hour, fixedClock(now))
	otherToken, _, err := other.Issue(ScopeKids)
	if err != nil {
		t.Fatalf("other Issue: %v", err)
	}
	if _, err := m.Verify(otherToken); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Verify(other secret token) error = %v, want ErrInvalidToken", err)
	}
}

func TestVerifyRejectsInvalidClaimScope(t *testing.T) {
	now := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	m := NewSessionManagerWithClock("hub-secret", time.Hour, fixedClock(now))
	signClaims := func(claims Claims) string {
		payload, err := json.Marshal(claims)
		if err != nil {
			t.Fatalf("marshal claims: %v", err)
		}
		return base64.RawURLEncoding.EncodeToString(payload) + "." +
			base64.RawURLEncoding.EncodeToString(m.sign(payload))
	}
	for _, scope := range []string{"adult", "", "superuser"} {
		token := signClaims(Claims{Scope: scope, IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Hour).Unix()})
		if _, err := m.Verify(token); !errors.Is(err, ErrInvalidScope) {
			t.Errorf("Verify(scope=%q) error = %v, want ErrInvalidScope", scope, err)
		}
	}
	// Nonsensical lifetimes must not verify even with a valid signature.
	badLifetime := signClaims(Claims{Scope: ScopeKids, IssuedAt: now.Unix(), ExpiresAt: now.Add(-time.Hour).Unix()})
	if _, err := m.Verify(badLifetime); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Verify(inverted lifetime) error = %v, want ErrInvalidToken", err)
	}
	noIssuedAt := signClaims(Claims{Scope: ScopeKids, ExpiresAt: now.Add(time.Hour).Unix()})
	if _, err := m.Verify(noIssuedAt); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Verify(missing iat) error = %v, want ErrInvalidToken", err)
	}
}

func TestVerifyExpiredToken(t *testing.T) {
	now := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	current := now
	m := NewSessionManagerWithClock("hub-secret", time.Hour, func() time.Time { return current })
	token, expiresAt, err := m.Issue(ScopeKids)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if !expiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("expiresAt = %v, want %v", expiresAt, now.Add(time.Hour))
	}

	current = now.Add(59*time.Minute + 59*time.Second)
	if claims, err := m.Verify(token); err != nil || claims.Scope != ScopeKids {
		t.Fatalf("token must verify before expiry: %+v, %v", claims, err)
	}

	current = now.Add(time.Hour)
	if _, err := m.Verify(token); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("exact expiry boundary error = %v, want ErrExpiredToken", err)
	}
	current = now.Add(2 * time.Hour)
	if _, err := m.Verify(token); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("expired token error = %v, want ErrExpiredToken", err)
	}

	// Tampered signature must still surface ErrInvalidToken rather than expiry.
	parts := strings.Split(token, ".")
	tampered := parts[0] + "." + strings.Repeat("A", len(parts[1]))
	if tampered == token {
		tampered = parts[0] + "." + strings.Repeat("B", len(parts[1]))
	}
	if _, err := m.Verify(tampered); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("tampered expired token error = %v, want ErrInvalidToken", err)
	}
}

func TestDisabledSessionManager(t *testing.T) {
	for _, secret := range []string{"", "   ", "\t\n"} {
		m := NewSessionManager(secret, time.Hour)
		if m.Enabled() {
			t.Fatalf("manager with secret %q must be disabled", secret)
		}
		token, expiresAt, err := m.Issue(ScopeKids)
		if !errors.Is(err, ErrDisabled) || token != "" || !expiresAt.IsZero() {
			t.Fatalf("Issue with secret %q = (%q, %v, %v), want ErrDisabled", secret, token, expiresAt, err)
		}
		if _, err := m.Verify("abc.def"); !errors.Is(err, ErrDisabled) {
			t.Fatalf("Verify with secret %q error = %v, want ErrDisabled", secret, err)
		}
	}
	var nilManager *SessionManager
	if nilManager.Enabled() {
		t.Fatal("nil manager must not be enabled")
	}
	if _, _, err := nilManager.Issue(ScopeKids); !errors.Is(err, ErrDisabled) {
		t.Fatalf("nil Issue error = %v, want ErrDisabled", err)
	}
	if _, err := nilManager.Verify("abc.def"); !errors.Is(err, ErrDisabled) {
		t.Fatalf("nil Verify error = %v, want ErrDisabled", err)
	}
	zero := &SessionManager{}
	if zero.Enabled() {
		t.Fatal("zero manager must not be enabled")
	}
	if _, _, err := zero.Issue(ScopeKids); !errors.Is(err, ErrDisabled) {
		t.Fatalf("zero Issue error = %v, want ErrDisabled", err)
	}
}

func TestDefaultAndCustomTTL(t *testing.T) {
	now := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	for _, ttl := range []time.Duration{0, -time.Minute} {
		m := NewSessionManagerWithClock("hub-secret", ttl, fixedClock(now))
		_, expiresAt, err := m.Issue(ScopeStandard)
		if err != nil {
			t.Fatalf("Issue(ttl=%v): %v", ttl, err)
		}
		if !expiresAt.Equal(now.Add(DefaultTTL)) {
			t.Fatalf("ttl=%v expiresAt = %v, want %v", ttl, expiresAt, now.Add(DefaultTTL))
		}
		if DefaultTTL != 12*time.Hour {
			t.Fatalf("DefaultTTL = %v, want 12h", DefaultTTL)
		}
	}

	custom := NewSessionManagerWithClock("hub-secret", 30*time.Minute, fixedClock(now))
	_, expiresAt, err := custom.Issue(ScopeKids)
	if err != nil {
		t.Fatalf("Issue(custom ttl): %v", err)
	}
	if !expiresAt.Equal(now.Add(30 * time.Minute)) {
		t.Fatalf("custom ttl expiresAt = %v, want %v", expiresAt, now.Add(30*time.Minute))
	}
}
