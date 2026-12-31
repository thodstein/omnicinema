package api

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/scrobble"
)

// ScrobbleHolder holds the active scrobble service so manifest hot reloads can
// swap provider endpoints/credentials without rebuilding the router.
type ScrobbleHolder struct {
	mu  sync.RWMutex
	svc *scrobble.Service
}

// NewScrobbleHolder wraps svc (which may be nil when scrobbling is not wired).
func NewScrobbleHolder(svc *scrobble.Service) *ScrobbleHolder {
	return &ScrobbleHolder{svc: svc}
}

// Set swaps the active service atomically.
func (h *ScrobbleHolder) Set(svc *scrobble.Service) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.svc = svc
	h.mu.Unlock()
}

// Get returns the current service or nil.
func (h *ScrobbleHolder) Get() *scrobble.Service {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.svc
}

// scrobbleStatusHandler reports whether scrobbling is enabled and which
// providers have credentials configured. Secrets are never returned.
func scrobbleStatusHandler(holder *ScrobbleHolder, logger *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		svc := holder.Get()
		if svc == nil {
			c.JSON(http.StatusOK, gin.H{
				"enabled":   false,
				"providers": []scrobble.ProviderStatus{},
			})
			return
		}
		enabled, providers := svc.Status()
		if providers == nil {
			providers = []scrobble.ProviderStatus{}
		}
		anyConfigured := false
		for _, p := range providers {
			if p.Configured {
				anyConfigured = true
				break
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"enabled":   enabled && anyConfigured,
			"providers": providers,
		})
	}
}

// scrobblePostHandler forwards one watch event (start/pause/stop) to the
// selected scrobbling provider through the Hub service.
func scrobblePostHandler(holder *ScrobbleHolder, logger *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		svc := holder.Get()
		if svc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Скробблинг не настроен"})
			return
		}
		log := logger
		if log == nil {
			log = zap.NewNop()
		}
		var req scrobble.Request
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBodyBytes)
		if err := c.ShouldBindJSON(&req); err != nil {
			if isBodyTooLarge(err) {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "тело запроса слишком большое"})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": "некорректное тело запроса"})
			return
		}
		ctx, cancel := contextWithTimeout(c, 6*time.Second)
		defer cancel()
		result, err := svc.Scrobble(ctx, req)
		if err != nil {
			if errors.Is(err, scrobble.ErrInvalidRequest) {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			log.Warn("scrobble failed",
				zap.String("provider", req.Provider),
				zap.String("action", req.Action),
				zap.Error(err),
			)
			c.JSON(http.StatusBadGateway, gin.H{"error": "Скробблинг недоступен"})
			return
		}
		c.JSON(http.StatusOK, result)
	}
}
