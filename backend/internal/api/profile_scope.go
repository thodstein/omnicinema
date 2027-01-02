package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/profiles"
)

const (
	// profileScopeHeader carries the signed profile scope token issued by
	// POST /api/v1/profiles/session.
	profileScopeHeader = "X-Omni-Profile"

	profileScopeContextKey = "omni_profile_scope"

	profileScopeInvalidMessage = "недействительная или истёкшая сессия профиля"
	profileKidsDeniedMessage   = "активен детский профиль: стандартный профиль недоступен"
	profileDisabledMessage     = "профильные сессии не настроены"
)

// profileScopeMiddleware verifies the optional signed X-Omni-Profile header.
// Requests without the header keep the legacy behavior (profile_type from the
// query/body is trusted as before). A presented header must carry a valid,
// unexpired profile session; otherwise the request is rejected with 401.
func profileScopeMiddleware(manager *profiles.SessionManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := strings.TrimSpace(c.GetHeader(profileScopeHeader))
		if raw == "" {
			c.Next()
			return
		}
		if manager == nil || !manager.Enabled() {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": profileScopeInvalidMessage})
			return
		}
		claims, err := manager.Verify(raw)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": profileScopeInvalidMessage})
			return
		}
		c.Set(profileScopeContextKey, claims.Scope)
		c.Next()
	}
}

func profileScopeFromContext(c *gin.Context) string {
	if c == nil {
		return ""
	}
	value, ok := c.Get(profileScopeContextKey)
	if !ok {
		return ""
	}
	scope, _ := value.(string)
	return scope
}

// effectiveProfile applies an active signed kids scope to the requested
// profile. ok=false means the request contradicts the kids scope
// (profile_type=standard) and the caller must respond 403. Under an active
// kids scope an empty or kids requested profile resolves to kids; otherwise
// the requested value is returned unchanged for parseProfile/validation.
func effectiveProfile(c *gin.Context, requested string) (string, bool) {
	if profileScopeFromContext(c) == profiles.ScopeKids {
		switch strings.ToLower(strings.TrimSpace(requested)) {
		case "", catalog.ProfileKids:
			return catalog.ProfileKids, true
		case catalog.ProfileStandard:
			return "", false
		}
	}
	return requested, true
}

// profileSession serves POST /api/v1/profiles/session: it issues an
// HMAC-signed profile scope token for the requested profile type.
func (h *handlers) profileSession(c *gin.Context) {
	if h.deps.Profiles == nil || !h.deps.Profiles.Enabled() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": profileDisabledMessage})
		return
	}
	var req struct {
		ProfileType string `json:"profile_type"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBodyBytes)
	if err := c.ShouldBindJSON(&req); err != nil {
		if isBodyTooLarge(err) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "тело запроса слишком большое"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректное тело запроса"})
		return
	}
	profileType := strings.ToLower(strings.TrimSpace(req.ProfileType))
	if profileType != catalog.ProfileStandard && profileType != catalog.ProfileKids {
		c.JSON(http.StatusBadRequest, gin.H{"error": "profile_type должен быть standard или kids"})
		return
	}
	token, expiresAt, err := h.deps.Profiles.Issue(profileType)
	if err != nil {
		switch {
		case errors.Is(err, profiles.ErrDisabled):
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": profileDisabledMessage})
		case errors.Is(err, profiles.ErrInvalidScope):
			c.JSON(http.StatusBadRequest, gin.H{"error": "profile_type должен быть standard или kids"})
		default:
			h.deps.Logger.Warn("profile session issue failed", zap.Error(err))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "не удалось создать сессию профиля"})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"token":        token,
		"profile_type": profileType,
		"expires_at":   expiresAt.UTC().Format(time.RFC3339),
	})
}
