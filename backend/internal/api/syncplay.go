package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/syncplay"
)

var syncplayRoomIDPattern = regexp.MustCompile(`^[A-Z0-9]{4,12}$`)

// syncplayError maps service sentinel errors to HTTP responses with Russian
// messages. Unknown errors are logged and reported as 500.
func syncplayError(c *gin.Context, logger *zap.Logger, err error) {
	switch {
	case errors.Is(err, syncplay.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "Комната не найдена или истекла"})
	case errors.Is(err, syncplay.ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": "Неверный ключ ведущего"})
	case errors.Is(err, syncplay.ErrRoomFull):
		c.JSON(http.StatusConflict, gin.H{"error": "Комната заполнена"})
	case errors.Is(err, syncplay.ErrInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		if logger != nil {
			logger.Warn("syncplay request failed", zap.Error(err))
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Ошибка SyncPlay"})
	}
}

func syncplayRoomID(c *gin.Context) (string, bool) {
	id := strings.TrimSpace(c.Param("id"))
	if !syncplayRoomIDPattern.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный код комнаты"})
		return "", false
	}
	return id, true
}

// bindOptionalJSON decodes a JSON body into out. An empty body is accepted
// (out stays zero-valued); malformed or oversized bodies produce a response
// and false.
func bindOptionalJSON(c *gin.Context, out any) bool {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBodyBytes)
	err := c.ShouldBindJSON(out)
	if err == nil || errors.Is(err, io.EOF) {
		return true
	}
	if isBodyTooLarge(err) {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "тело запроса слишком большое"})
		return false
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": "некорректное тело запроса"})
	return false
}

// syncplayCreateHandler creates a watch-together room and returns its id plus
// the single-use host key.
func syncplayCreateHandler(svc *syncplay.Service, logger *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SyncPlay не настроен"})
			return
		}
		var body struct {
			HostName string `json:"host_name"`
		}
		if !bindOptionalJSON(c, &body) {
			return
		}
		result, err := svc.Create(body.HostName)
		if err != nil {
			syncplayError(c, logger, err)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// syncplayGetHandler returns the current room view and refreshes the member
// heartbeat when member_id is supplied.
func syncplayGetHandler(svc *syncplay.Service, logger *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SyncPlay не настроен"})
			return
		}
		id, ok := syncplayRoomID(c)
		if !ok {
			return
		}
		memberID := strings.TrimSpace(c.Query("member_id"))
		if len(memberID) > 64 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный member_id"})
			return
		}
		room, err := svc.Get(id, memberID)
		if err != nil {
			syncplayError(c, logger, err)
			return
		}
		c.JSON(http.StatusOK, room)
	}
}

// syncplayUpdateStateHandler applies a host playback state update.
func syncplayUpdateStateHandler(svc *syncplay.Service, logger *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SyncPlay не настроен"})
			return
		}
		id, ok := syncplayRoomID(c)
		if !ok {
			return
		}
		var body struct {
			HostKey    string  `json:"host_key"`
			MediaTitle string  `json:"media_title"`
			MediaURL   string  `json:"media_url"`
			PositionMS int64   `json:"position_ms"`
			IsPlaying  bool    `json:"is_playing"`
			Rate       float64 `json:"rate"`
			Action     string  `json:"action"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBodyBytes)
		if err := c.ShouldBindJSON(&body); err != nil {
			if isBodyTooLarge(err) {
				c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "тело запроса слишком большое"})
				return
			}
			c.JSON(http.StatusBadRequest, gin.H{"error": "некорректное тело запроса"})
			return
		}
		if strings.TrimSpace(body.HostKey) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "не указан ключ ведущего"})
			return
		}
		room, err := svc.UpdateState(id, body.HostKey, syncplay.StateUpdate{
			MediaTitle: body.MediaTitle,
			MediaURL:   body.MediaURL,
			PositionMS: body.PositionMS,
			IsPlaying:  body.IsPlaying,
			Rate:       body.Rate,
			Action:     body.Action,
		})
		if err != nil {
			syncplayError(c, logger, err)
			return
		}
		c.JSON(http.StatusOK, room)
	}
}

// syncplayJoinHandler adds a member to the room and returns its member id.
func syncplayJoinHandler(svc *syncplay.Service, logger *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SyncPlay не настроен"})
			return
		}
		id, ok := syncplayRoomID(c)
		if !ok {
			return
		}
		var body struct {
			Name string `json:"name"`
		}
		if !bindOptionalJSON(c, &body) {
			return
		}
		result, err := svc.Join(id, body.Name)
		if err != nil {
			syncplayError(c, logger, err)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// syncplayLeaveHandler removes a member from the room.
func syncplayLeaveHandler(svc *syncplay.Service, logger *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SyncPlay не настроен"})
			return
		}
		id, ok := syncplayRoomID(c)
		if !ok {
			return
		}
		var body struct {
			MemberID string `json:"member_id"`
		}
		if !bindOptionalJSON(c, &body) {
			return
		}
		memberID := strings.TrimSpace(body.MemberID)
		if memberID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "не указан member_id"})
			return
		}
		if err := svc.Leave(id, memberID); err != nil {
			syncplayError(c, logger, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"left": true})
	}
}

// syncplayDeleteHandler closes the room (host key required).
func syncplayDeleteHandler(svc *syncplay.Service, logger *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if svc == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "SyncPlay не настроен"})
			return
		}
		id, ok := syncplayRoomID(c)
		if !ok {
			return
		}
		var body struct {
			HostKey string `json:"host_key"`
		}
		if c.Request.Body != nil && c.Request.ContentLength != 0 {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBodyBytes)
			if err := json.NewDecoder(c.Request.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
				if isBodyTooLarge(err) {
					c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "тело запроса слишком большое"})
					return
				}
				c.JSON(http.StatusBadRequest, gin.H{"error": "некорректное тело запроса"})
				return
			}
		}
		if strings.TrimSpace(body.HostKey) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "не указан ключ ведущего"})
			return
		}
		if err := svc.Delete(id, body.HostKey); err != nil {
			syncplayError(c, logger, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"deleted": true})
	}
}
