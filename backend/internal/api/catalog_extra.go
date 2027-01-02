package api

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

var extraMediaIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:_.-]{0,199}$`)

func knownExtraVideoMediaType(value string) bool {
	switch value {
	case "movie", "series", "dorama", "anime", "ai_series":
		return true
	default:
		return false
	}
}

func mediaIDSource(mediaID string) string {
	if idx := strings.IndexByte(mediaID, ':'); idx > 0 {
		return mediaID[:idx]
	}
	return mediaID
}

func nonNilSeasons(seasons []catalog.Season) []catalog.Season {
	if seasons == nil {
		seasons = []catalog.Season{}
	}
	for i := range seasons {
		if seasons[i].Episodes == nil {
			seasons[i].Episodes = []catalog.Episode{}
		}
	}
	return seasons
}

func (h *handlers) writeCatalogExtraError(c *gin.Context, err error, fallback string) {
	switch {
	case errors.Is(err, catalog.ErrInvalidParameter):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, catalog.ErrCapabilityUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	default:
		h.deps.Logger.Warn("catalog extras failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": fallback})
	}
}

// catalogSeasons serves GET /api/v1/catalog/seasons.
func (h *handlers) catalogSeasons(c *gin.Context) {
	requestedProfile, allowed := effectiveProfile(c, c.Query("profile_type"))
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": profileKidsDeniedMessage})
		return
	}
	profileType, ok := parseProfile(requestedProfile, false)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "profile_type должен быть standard или kids"})
		return
	}
	mediaID := strings.TrimSpace(c.Query("media_id"))
	if mediaID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "укажите параметр media_id"})
		return
	}
	if len([]rune(mediaID)) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный media_id"})
		return
	}
	if !extraMediaIDPattern.MatchString(mediaID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "media_id содержит недопустимые символы"})
		return
	}
	season := 0
	if raw := strings.TrimSpace(c.Query("season")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "season должен быть числом от 1 до 100"})
			return
		}
		season = parsed
	}
	if h.deps.Catalog == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "каталог не настроен"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 8*time.Second)
	defer cancel()
	seasons, err := h.deps.Catalog.Seasons(ctx, profileType, mediaID, season)
	if err != nil {
		h.writeCatalogExtraError(c, err, "каталог временно недоступен")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"media_id": mediaID,
		"source":   mediaIDSource(mediaID),
		"seasons":  nonNilSeasons(seasons),
	})
}

// catalogVideos serves GET /api/v1/catalog/videos.
func (h *handlers) catalogVideos(c *gin.Context) {
	requestedProfile, allowed := effectiveProfile(c, c.Query("profile_type"))
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": profileKidsDeniedMessage})
		return
	}
	profileType, ok := parseProfile(requestedProfile, false)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "profile_type должен быть standard или kids"})
		return
	}
	mediaID := strings.TrimSpace(c.Query("media_id"))
	title := strings.TrimSpace(c.Query("title"))
	if len([]rune(mediaID)) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный media_id"})
		return
	}
	if mediaID != "" && !extraMediaIDPattern.MatchString(mediaID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "media_id содержит недопустимые символы"})
		return
	}
	if len([]rune(title)) > 300 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинное название"})
		return
	}
	if mediaID == "" && title == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "укажите media_id или title"})
		return
	}
	year := 0
	if raw := strings.TrimSpace(c.Query("year")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || (parsed != 0 && (parsed < 1800 || parsed > 2200)) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный год"})
			return
		}
		year = parsed
	}
	mediaType := strings.ToLower(strings.TrimSpace(c.Query("media_type")))
	if mediaType != "" && !knownExtraVideoMediaType(mediaType) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный media_type"})
		return
	}
	if h.deps.Catalog == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "каталог не настроен"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 8*time.Second)
	defer cancel()
	videos, err := h.deps.Catalog.Videos(ctx, profileType, catalog.VideoRequest{
		MediaID:   mediaID,
		Title:     title,
		Year:      year,
		MediaType: mediaType,
	})
	if err != nil {
		h.writeCatalogExtraError(c, err, "каталог временно недоступен")
		return
	}
	if videos == nil {
		videos = []catalog.Video{}
	}
	c.JSON(http.StatusOK, gin.H{"media_id": mediaID, "videos": videos})
}

// catalogPeople serves GET /api/v1/catalog/people (person search via q,
// person works via id).
func (h *handlers) catalogPeople(c *gin.Context) {
	requestedProfile, allowed := effectiveProfile(c, c.Query("profile_type"))
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": profileKidsDeniedMessage})
		return
	}
	profileType, ok := parseProfile(requestedProfile, false)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "profile_type должен быть standard или kids"})
		return
	}
	personIDRaw := strings.TrimSpace(c.Query("id"))
	query := strings.TrimSpace(c.Query("q"))
	if personIDRaw != "" && query != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "укажите только один из параметров q или id"})
		return
	}
	if personIDRaw == "" && query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "укажите параметр q или id"})
		return
	}
	rawLimit := strings.TrimSpace(c.Query("limit"))
	if personIDRaw != "" {
		personID, err := strconv.Atoi(personIDRaw)
		if err != nil || personID <= 0 || personID > 1_000_000_000 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный параметр id"})
			return
		}
		limit := 12
		if rawLimit != "" {
			parsed, err := strconv.Atoi(rawLimit)
			if err != nil || parsed < 1 || parsed > 30 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "limit должен быть числом от 1 до 30"})
				return
			}
			limit = parsed
		}
		if h.deps.Catalog == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "каталог не настроен"})
			return
		}
		ctx, cancel := contextWithTimeout(c, 8*time.Second)
		defer cancel()
		person, items, err := h.deps.Catalog.PersonWorks(ctx, profileType, personID, limit)
		if err != nil {
			h.writeCatalogExtraError(c, err, "каталог временно недоступен")
			return
		}
		if items == nil {
			items = []catalog.MediaCard{}
		}
		if person.KnownFor == nil {
			person.KnownFor = []string{}
		}
		c.JSON(http.StatusOK, gin.H{"person": person, "items": items, "total": len(items)})
		return
	}
	if len([]rune(query)) > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный запрос"})
		return
	}
	limit := 10
	if rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > 20 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "limit должен быть числом от 1 до 20"})
			return
		}
		limit = parsed
	}
	if h.deps.Catalog == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "каталог не настроен"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 8*time.Second)
	defer cancel()
	people, err := h.deps.Catalog.SearchPeople(ctx, profileType, query, limit)
	if err != nil {
		h.writeCatalogExtraError(c, err, "каталог временно недоступен")
		return
	}
	if people == nil {
		people = []catalog.Person{}
	}
	c.JSON(http.StatusOK, gin.H{"people": people, "total": len(people)})
}

// catalogSchedule serves POST /api/v1/catalog/schedule.
func (h *handlers) catalogSchedule(c *gin.Context) {
	var req struct {
		Shows       []catalog.ScheduleShow `json:"shows"`
		Days        int                    `json:"days"`
		ProfileType string                 `json:"profile_type"`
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
	from := time.Time{}
	if raw := strings.TrimSpace(c.Query("from")); raw != "" {
		parsed, err := time.Parse("2006-01-02", raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "from должен быть датой в формате YYYY-MM-DD"})
			return
		}
		from = parsed.UTC()
	}
	rawProfile := strings.TrimSpace(c.Query("profile_type"))
	if rawProfile == "" {
		rawProfile = req.ProfileType
	}
	requestedProfile, allowed := effectiveProfile(c, rawProfile)
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": profileKidsDeniedMessage})
		return
	}
	profileType, ok := parseProfile(requestedProfile, false)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "profile_type должен быть standard или kids"})
		return
	}
	if req.Days < 0 || req.Days > 14 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "days должен быть числом от 1 до 14"})
		return
	}
	if h.deps.Catalog == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "каталог не настроен"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 8*time.Second)
	defer cancel()
	result, err := h.deps.Catalog.Schedule(ctx, profileType, req.Shows, from, req.Days)
	if err != nil {
		h.writeCatalogExtraError(c, err, "каталог временно недоступен")
		return
	}
	if result.Episodes == nil {
		result.Episodes = []catalog.ScheduleEpisode{}
	}
	if result.Popular == nil {
		result.Popular = []catalog.MediaCard{}
	}
	c.JSON(http.StatusOK, result)
}
