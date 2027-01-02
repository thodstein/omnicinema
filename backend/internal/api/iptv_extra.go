package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/iptv"
)

// iptvProgramSearch serves full-text search over the merged EPG schedule
// (channel name matches use the normalized aliases from the IPTV package).
func (h *handlers) iptvProgramSearch(c *gin.Context) {
	if h.deps.IPTV == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "IPTV-источники не настроены"})
		return
	}
	query := strings.TrimSpace(c.Query("q"))
	if len([]rune(query)) > 120 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "поисковый запрос слишком длинный"})
		return
	}
	limit := 30
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "limit должен быть числом 1..100"})
			return
		}
		limit = value
	}
	// Cold EPG/playlist refresh can take up to ~25s (same budget as /iptv/channels).
	ctx, cancel := contextWithTimeout(c, 30*time.Second)
	defer cancel()
	hits, err := h.deps.IPTV.SearchPrograms(ctx, query, limit)
	if err != nil {
		h.deps.Logger.Warn("iptv program search failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": "не удалось выполнить поиск по программам передач"})
		return
	}
	if hits == nil {
		hits = []iptv.ProgramHit{}
	}
	c.JSON(http.StatusOK, gin.H{"items": hits, "total": len(hits)})
}

type aceStreamStartRequest struct {
	ID string `json:"id"`
}

// iptvAceStreamStart asks the configured AceStream engine to start a session
// for the given content id and returns its HLS/HTTP playback URL.
func (h *handlers) iptvAceStreamStart(c *gin.Context) {
	if h.deps.IPTV == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "IPTV-источники не настроены"})
		return
	}
	var req aceStreamStartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректное тело запроса AceStream"})
		return
	}
	contentID := strings.TrimSpace(req.ID)
	if contentID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "не указан id AceStream-потока"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 20*time.Second)
	defer cancel()
	playURL, err := h.deps.IPTV.StartAceStream(ctx, contentID)
	if err != nil {
		switch {
		case errors.Is(err, iptv.ErrAceStreamInvalidID):
			c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный идентификатор AceStream"})
		case errors.Is(err, iptv.ErrAceStreamUnavailable):
			h.deps.Logger.Warn("acestream start failed", zap.Error(err))
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "AceStream недоступен: движок не запущен или не отвечает"})
		default:
			h.deps.Logger.Warn("acestream start failed", zap.Error(err))
			c.JSON(http.StatusBadGateway, gin.H{"error": "не удалось запустить AceStream-поток"})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"play_url": playURL})
}
