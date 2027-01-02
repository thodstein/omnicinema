// Package profiles issues and verifies HMAC-signed profile scope sessions
// (kids/standard) so the Hub can enforce profile isolation server-side.
package profiles

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Scope values accepted in profile session tokens.
const (
	ScopeStandard = "standard"
	ScopeKids     = "kids"
)

// DefaultTTL is the lifetime of an issued profile session token.
const DefaultTTL = 12 * time.Hour

const (
	keyDerivationPrefix = "omnicinema-profile:"
	maxTokenLength      = 4096
	maxPayloadBytes     = 1024
)

// Errors returned by SessionManager.
var (
	ErrInvalidToken = errors.New("недействительный токен профиля")
	ErrExpiredToken = errors.New("срок действия токена профиля истёк")
	ErrDisabled     = errors.New("сессии профилей не настроены")
	ErrInvalidScope = errors.New("неизвестный тип профиля")
)

// Claims is the payload of a profile scope token.
type Claims struct {
	Scope     string `json:"scope"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// SessionManager issues and verifies signed profile scope tokens. A manager
// created with an empty secret is disabled: Issue and Verify return
// ErrDisabled and Enabled reports false.
type SessionManager struct {
	key []byte
	ttl time.Duration
	now func() time.Time
}

// NewSessionManager builds a session manager from the secret (typically the
// Hub API token). An empty/blank secret disables sessions.
func NewSessionManager(secret string, ttl time.Duration) *SessionManager {
	return NewSessionManagerWithClock(secret, ttl, time.Now)
}

// NewSessionManagerWithClock builds a session manager with an injectable clock
// (used by tests to verify expiry deterministically). nil now falls back to
// time.Now; ttl <= 0 falls back to DefaultTTL.
func NewSessionManagerWithClock(secret string, ttl time.Duration, now func() time.Time) *SessionManager {
	if now == nil {
		now = time.Now
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	manager := &SessionManager{ttl: ttl, now: now}
	trimmed := strings.TrimSpace(secret)
	if trimmed != "" {
		// Domain-separated key derived from the shared secret.
		sum := sha256.Sum256([]byte(keyDerivationPrefix + trimmed))
		manager.key = sum[:]
	}
	return manager
}

// Enabled reports whether the manager has a signing key.
func (m *SessionManager) Enabled() bool {
	return m != nil && len(m.key) > 0
}

func (m *SessionManager) currentTime() time.Time {
	if m != nil && m.now != nil {
		return m.now()
	}
	return time.Now()
}

func normalizeScope(scope string) string {
	return strings.ToLower(strings.TrimSpace(scope))
}

func validScope(scope string) bool {
	return scope == ScopeStandard || scope == ScopeKids
}

func (m *SessionManager) sign(payload []byte) []byte {
	mac := hmac.New(sha256.New, m.key)
	mac.Write(payload)
	return mac.Sum(nil)
}

// Issue creates a signed profile scope token for scope ("standard" or
// "kids"). The token is base64url(payloadJSON) + "." + base64url(HMAC-SHA256).
func (m *SessionManager) Issue(scope string) (string, time.Time, error) {
	if !m.Enabled() {
		return "", time.Time{}, ErrDisabled
	}
	scope = normalizeScope(scope)
	if !validScope(scope) {
		return "", time.Time{}, ErrInvalidScope
	}
	now := m.currentTime().UTC()
	expiresAt := now.Add(m.ttl)
	claims := Claims{
		Scope:     scope,
		IssuedAt:  now.Unix(),
		ExpiresAt: expiresAt.Unix(),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(m.sign(payload))
	return token, time.Unix(claims.ExpiresAt, 0).UTC(), nil
}

// Verify checks the signature, scope and expiry of a profile scope token.
func (m *SessionManager) Verify(token string) (Claims, error) {
	if !m.Enabled() {
		return Claims{}, ErrDisabled
	}
	token = strings.TrimSpace(token)
	if token == "" || len(token) > maxTokenLength {
		return Claims{}, ErrInvalidToken
	}
	payloadPart, signaturePart, found := strings.Cut(token, ".")
	if !found || payloadPart == "" || signaturePart == "" {
		return Claims{}, ErrInvalidToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(payloadPart)
	if err != nil || len(payload) == 0 || len(payload) > maxPayloadBytes {
		return Claims{}, ErrInvalidToken
	}
	providedSignature, err := base64.RawURLEncoding.DecodeString(signaturePart)
	if err != nil || len(providedSignature) != sha256.Size {
		return Claims{}, ErrInvalidToken
	}
	expectedSignature := m.sign(payload)
	if subtle.ConstantTimeCompare(expectedSignature, providedSignature) != 1 {
		return Claims{}, ErrInvalidToken
	}
	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Claims{}, ErrInvalidToken
	}
	claims.Scope = normalizeScope(claims.Scope)
	if !validScope(claims.Scope) {
		return Claims{}, ErrInvalidScope
	}
	if claims.IssuedAt <= 0 || claims.ExpiresAt <= 0 || claims.ExpiresAt < claims.IssuedAt {
		return Claims{}, ErrInvalidToken
	}
	if !m.currentTime().UTC().Before(time.Unix(claims.ExpiresAt, 0)) {
		return Claims{}, ErrExpiredToken
	}
	return claims, nil
}
