// Package api exposes the HTTP contract of OmniCinema Hub (/api/v1/*).
package api

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
	"github.com/thodstein/omnicinema/backend/internal/health"
	"github.com/thodstein/omnicinema/backend/internal/intro"
	"github.com/thodstein/omnicinema/backend/internal/iptv"
	"github.com/thodstein/omnicinema/backend/internal/localization"
	"github.com/thodstein/omnicinema/backend/internal/manifest"
	"github.com/thodstein/omnicinema/backend/internal/profiles"
	"github.com/thodstein/omnicinema/backend/internal/streams"
	"github.com/thodstein/omnicinema/backend/internal/subtitles"
	"github.com/thodstein/omnicinema/backend/internal/syncplay"
	"github.com/thodstein/omnicinema/backend/internal/vault"
)

// Deps are the dependencies of the HTTP API.
type Deps struct {
	Token           string
	Manifest        *manifest.Loader
	Health          *health.Tracker
	Catalog         *catalog.Service
	Resolver        *streams.Resolver
	Streamer        *streams.Streamer
	IPTV            *iptv.Service
	Vault           *vault.Service
	VaultToken      string
	Localization    *localization.Service
	Intro           *intro.Service
	Scrobble        *ScrobbleHolder
	SyncPlay        *syncplay.Service
	Profiles        *profiles.SessionManager // HMAC profile scope sessions (X-Omni-Profile); nil => derived from Token
	Logger          *zap.Logger
	HealthProviders []string
	// HealthProvidersFunc, when set, replaces HealthProviders on every call so
	// manifest hot reloads (new balancers/searchers) show up immediately.
	HealthProvidersFunc func() []string
}

type handlers struct {
	deps Deps
}

// NewRouter builds the Gin router with the implemented API endpoints:
// GET /api/v1/health, GET /api/v1/sources/manifest, GET /api/v1/catalog/home,
// GET /api/v1/catalog/search. All routes require Authorization: Bearer.
func NewRouter(deps Deps) *gin.Engine {
	if deps.Logger == nil {
		deps.Logger = zap.NewNop()
	}
	if len(deps.HealthProviders) == 0 && deps.HealthProvidersFunc == nil {
		deps.HealthProviders = []string{"torrserver", "prowlarr", "jacred", "pocketbase"}
	}
	if deps.Profiles == nil && strings.TrimSpace(deps.Token) != "" {
		deps.Profiles = profiles.NewSessionManager(deps.Token, profiles.DefaultTTL)
	}
	router := gin.New()
	router.Use(gin.Recovery())
	h := &handlers{deps: deps}

	v1 := router.Group("/api/v1")
	v1.Use(requireBearer(deps.Token))
	// Session issuance stays outside the X-Omni-Profile scope middleware so a
	// client with a stale or expired session can always request a new token.
	v1.POST("/profiles/session", h.profileSession)
	v1.Use(profileScopeMiddleware(deps.Profiles))
	v1.GET("/health", h.health)
	v1.GET("/sources/manifest", h.sourcesManifest)
	v1.GET("/catalog/home", h.catalogHome)
	v1.GET("/catalog/search", h.catalogSearch)
	v1.GET("/catalog/similar", h.catalogSimilar)
	v1.GET("/catalog/seasons", h.catalogSeasons)
	v1.GET("/catalog/videos", h.catalogVideos)
	v1.GET("/catalog/people", h.catalogPeople)
	v1.POST("/catalog/schedule", h.catalogSchedule)
	v1.POST("/streams/resolve", h.streamsResolve)
	v1.POST("/torrents/stream", h.torrentStream)
	v1.GET("/torrents/stats", h.torrentStats)
	v1.POST("/torrents/stop", h.torrentStop)
	v1.GET("/iptv/channels", h.iptvChannels)
	v1.GET("/iptv/programs/search", h.iptvProgramSearch)
	v1.POST("/iptv/acestream/start", h.iptvAceStreamStart)
	v1.GET("/subtitles/search", h.subtitlesSearch)
	v1.POST("/subtitles/translate", h.subtitlesTranslate)
	v1.GET("/localization/config", h.localizationConfig)
	v1.POST("/localization/jobs", h.createLocalizationJob)
	v1.GET("/localization/jobs/:id", h.getLocalizationJob)
	v1.GET("/localization/files/:id/:name", h.localizationFile)
	v1.HEAD("/localization/files/:id/:name", h.localizationFile)
	v1.GET("/intro/markers", h.introMarkers)
	v1.GET("/scrobble/status", scrobbleStatusHandler(deps.Scrobble, deps.Logger))
	v1.POST("/scrobble", scrobblePostHandler(deps.Scrobble, deps.Logger))
	v1.POST("/syncplay/rooms", syncplayCreateHandler(deps.SyncPlay, deps.Logger))
	v1.GET("/syncplay/rooms/:id", syncplayGetHandler(deps.SyncPlay, deps.Logger))
	v1.POST("/syncplay/rooms/:id/state", syncplayUpdateStateHandler(deps.SyncPlay, deps.Logger))
	v1.POST("/syncplay/rooms/:id/join", syncplayJoinHandler(deps.SyncPlay, deps.Logger))
	v1.POST("/syncplay/rooms/:id/leave", syncplayLeaveHandler(deps.SyncPlay, deps.Logger))
	v1.DELETE("/syncplay/rooms/:id", syncplayDeleteHandler(deps.SyncPlay, deps.Logger))
	vaultGroup := v1.Group("/vault", requireVaultToken(deps.VaultToken))
	vaultGroup.GET("/adult/catalog", h.vaultCatalog)
	return router
}

// requireVaultToken guards every /api/v1/vault/* route with X-Vault-Token.
func (h *handlers) introMarkers(c *gin.Context) {
	if h.deps.Intro == nil || !h.deps.Intro.Enabled() {
		c.JSON(http.StatusOK, gin.H{
			"enabled":  false,
			"type":     "movie",
			"intro":    []intro.Segment{},
			"credits":  []intro.Segment{},
			"segments": []intro.Segment{},
		})
		return
	}
	parsePositive := func(name string, max int) (int, bool) {
		raw := strings.TrimSpace(c.Query(name))
		if raw == "" {
			return 0, true
		}
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 || value > max {
			c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный параметр " + name})
			return 0, false
		}
		return value, true
	}
	tmdbID, ok := parsePositive("tmdb_id", 10_000_000)
	if !ok {
		return
	}
	season, ok := parsePositive("season", 1000)
	if !ok {
		return
	}
	episode, ok := parsePositive("episode", 10000)
	if !ok {
		return
	}
	malID, ok := parsePositive("mal_id", 10_000_000)
	if !ok {
		return
	}
	episodeLength, ok := parsePositive("episode_length", 86400)
	if !ok {
		return
	}
	youtubeID := strings.TrimSpace(c.Query("youtube_id"))
	if youtubeID != "" {
		valid := len(youtubeID) == 11
		for _, r := range youtubeID {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
				valid = false
				break
			}
		}
		if !valid {
			c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный параметр youtube_id"})
			return
		}
	}
	var categories []string
	var unknownCategories []string
	if raw := strings.TrimSpace(c.Query("categories")); raw != "" {
		parts := make([]string, 0, 4)
		for _, part := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				parts = append(parts, trimmed)
			}
		}
		categories, unknownCategories = intro.NormalizeSponsorBlockCategories(parts)
		if len(unknownCategories) > 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "неизвестные категории SponsorBlock: " + strings.Join(unknownCategories, ", ")})
			return
		}
	}
	ctx, cancel := contextWithTimeout(c, 5*time.Second)
	defer cancel()
	markers, err := h.deps.Intro.MarkersFor(ctx, intro.MarkerRequest{
		IMDBID:           c.Query("imdb_id"),
		TMDBID:           strconv.Itoa(tmdbID),
		MALID:            malID,
		Season:           season,
		Episode:          episode,
		EpisodeLengthSec: episodeLength,
		YouTubeID:        youtubeID,
		Categories:       categories,
	})
	if err != nil {
		if errors.Is(err, intro.ErrInvalidQuery) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, intro.ErrDisabled) {
			c.JSON(http.StatusOK, gin.H{
				"enabled":  false,
				"type":     "movie",
				"intro":    []intro.Segment{},
				"credits":  []intro.Segment{},
				"segments": []intro.Segment{},
			})
			return
		}
		h.deps.Logger.Warn("intro markers failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": "не удалось получить маркеры интро и титров"})
		return
	}
	segments := markers.Segments
	if segments == nil {
		segments = []intro.Segment{}
	}
	c.JSON(http.StatusOK, gin.H{
		"enabled":  true,
		"type":     markers.Type,
		"provider": markers.Provider,
		"intro":    markers.Intro,
		"credits":  markers.Credits,
		"segments": segments,
	})
}

func requireVaultToken(token string) gin.HandlerFunc {
	expected := strings.TrimSpace(token)
	return func(c *gin.Context) {
		if expected == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Vault не настроен: задайте VAULT_TOKEN"})
			return
		}
		provided := strings.TrimSpace(c.GetHeader("X-Vault-Token"))
		if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "требуется действующий X-Vault-Token"})
			return
		}
		c.Next()
	}
}

func (h *handlers) vaultCatalog(c *gin.Context) {
	page := 1
	if raw := strings.TrimSpace(c.Query("page")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 1000 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "page должен быть положительным числом"})
			return
		}
		page = parsed
	}
	if h.deps.Vault == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Vault-каталог не настроен"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 6*time.Second)
	defer cancel()
	items, err := h.deps.Vault.Catalog(ctx, c.Query("q"))
	if err != nil {
		if errors.Is(err, vault.ErrEmptyQuery) || strings.Contains(err.Error(), "слишком длинный") {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		h.deps.Logger.Warn("vault catalog failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": "Vault-каталог временно недоступен"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "page": page, "total": len(items)})
}

func (h *handlers) iptvChannels(c *gin.Context) {
	if h.deps.IPTV == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "IPTV-источники не настроены"})
		return
	}
	// Cold refresh downloads 13+ playlists and 6 large EPG archives in
	// parallel; the client waits up to 35s for this response.
	ctx, cancel := contextWithTimeout(c, 30*time.Second)
	defer cancel()
	channels, err := h.deps.IPTV.Channels(ctx)
	if err != nil {
		h.deps.Logger.Warn("iptv channels failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": "не удалось загрузить IPTV-плейлисты"})
		return
	}
	group := strings.TrimSpace(c.Query("group"))
	filtered := make([]iptv.Channel, 0, len(channels))
	for _, ch := range channels {
		if group == "" || strings.EqualFold(ch.Group, group) {
			filtered = append(filtered, ch)
		}
	}
	c.JSON(http.StatusOK, gin.H{"channels": filtered, "total": len(filtered)})
}

const maxJSONBodyBytes = 64 << 10

func isBodyTooLarge(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}

const maxLocalizationBodyBytes = 2 << 20

func writeLocalizationError(c *gin.Context, h *handlers, err error, fallback string) {
	switch {
	case errors.Is(err, localization.ErrDisabled):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	case errors.Is(err, localization.ErrInvalidRequest):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, localization.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	default:
		h.deps.Logger.Warn("localization request failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": fallback})
	}
}

func (h *handlers) subtitlesSearch(c *gin.Context) {
	if h.deps.Localization == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "RU-локализация не настроена"})
		return
	}
	parseInt := func(name string, max int) (int, bool) {
		raw := strings.TrimSpace(c.Query(name))
		if raw == "" {
			return 0, true
		}
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 || value > max {
			c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный параметр " + name})
			return 0, false
		}
		return value, true
	}
	year, ok := parseInt("year", 2200)
	if !ok {
		return
	}
	season, ok := parseInt("season", 1000)
	if !ok {
		return
	}
	episode, ok := parseInt("episode", 10000)
	if !ok {
		return
	}
	tvdbID, ok := parseInt("tvdb_id", 100_000_000)
	if !ok {
		return
	}
	var fileSize int64
	if raw := strings.TrimSpace(c.Query("file_size")); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 || value > 1<<50 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный параметр file_size"})
			return
		}
		fileSize = value
	}
	videoHash := strings.TrimSpace(c.Query("video_hash"))
	if videoHash != "" {
		valid := len(videoHash) >= 8 && len(videoHash) <= 64
		for _, r := range videoHash {
			if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
				valid = false
				break
			}
		}
		if !valid {
			c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный параметр video_hash"})
			return
		}
	}
	language := strings.TrimSpace(c.Query("language"))
	if len(language) > 16 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректный параметр language"})
		return
	}
	releaseName := strings.TrimSpace(c.Query("release_name"))
	if len(releaseName) > 256 {
		releaseName = releaseName[:256]
	}
	q := subtitles.Query{
		IMDBID:        strings.TrimSpace(c.Query("imdb_id")),
		Title:         strings.TrimSpace(c.Query("title")),
		OriginalTitle: strings.TrimSpace(c.Query("original_title")),
		ReleaseName:   releaseName,
		Language:      language,
		VideoHash:     videoHash,
		FileSize:      fileSize,
		TVDBID:        tvdbID,
		Year:          year,
		Season:        season,
		Episode:       episode,
	}
	if q.IMDBID == "" && q.Title == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "укажите imdb_id или title"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 35*time.Second)
	defer cancel()
	cands, err := h.deps.Localization.SearchSubtitles(ctx, q)
	if err != nil {
		writeLocalizationError(c, h, err, "не удалось получить список субтитров")
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": cands, "total": len(cands)})
}

func (h *handlers) subtitlesTranslate(c *gin.Context) {
	if h.deps.Localization == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "RU-локализация не настроена"})
		return
	}
	var req struct {
		Format         string `json:"format"`
		Content        string `json:"content"`
		SourceLanguage string `json:"source_language"`
		TargetLanguage string `json:"target_language"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxLocalizationBodyBytes)
	if err := c.ShouldBindJSON(&req); err != nil {
		if isBodyTooLarge(err) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "тело запроса слишком большое"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректное тело запроса"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 120*time.Second)
	defer cancel()
	format, content, err := h.deps.Localization.Translate(ctx, req.Format, req.Content, req.SourceLanguage, req.TargetLanguage)
	if err != nil {
		writeLocalizationError(c, h, err, "переводчик недоступен")
		return
	}
	c.JSON(http.StatusOK, gin.H{"format": format, "content": content})
}

func (h *handlers) localizationConfig(c *gin.Context) {
	if h.deps.Localization == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "RU-локализация не настроена"})
		return
	}
	c.JSON(http.StatusOK, h.deps.Localization.Info())
}

func (h *handlers) createLocalizationJob(c *gin.Context) {
	if h.deps.Localization == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "RU-локализация не настроена"})
		return
	}
	var req localization.JobRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxLocalizationBodyBytes)
	if err := c.ShouldBindJSON(&req); err != nil {
		if isBodyTooLarge(err) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "тело запроса слишком большое"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректное тело запроса"})
		return
	}
	job, err := h.deps.Localization.CreateJob(req)
	if err != nil {
		writeLocalizationError(c, h, err, "не удалось создать задание локализации")
		return
	}
	c.JSON(http.StatusAccepted, job)
}

func (h *handlers) getLocalizationJob(c *gin.Context) {
	if h.deps.Localization == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "RU-локализация не настроена"})
		return
	}
	job, ok := h.deps.Localization.GetJob(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "задание не найдено"})
		return
	}
	c.JSON(http.StatusOK, job)
}

func (h *handlers) localizationFile(c *gin.Context) {
	if h.deps.Localization == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "RU-локализация не настроена"})
		return
	}
	artifact, err := h.deps.Localization.OpenArtifact(c.Param("id"), c.Param("name"))
	if err != nil || artifact == nil || artifact.Reader == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "файл не найден"})
		return
	}
	if artifact.Closer != nil {
		defer func() { _ = artifact.Closer.Close() }()
	}
	c.Header("Content-Type", artifact.ContentType)
	c.Header("Cache-Control", "private, max-age=3600")
	c.Header("Content-Disposition", `inline; filename="`+sanitizeFilename(c.Param("name"))+`"`)
	http.ServeContent(c.Writer, c.Request, c.Param("name"), artifact.ModTime, artifact.Reader)
}

func sanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, `"`, "")
	name = strings.ReplaceAll(name, "\r", "")
	name = strings.ReplaceAll(name, "\n", "")
	return name
}

func (h *handlers) streamsResolve(c *gin.Context) {
	var req streams.ResolveRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBodyBytes)
	if err := c.ShouldBindJSON(&req); err != nil {
		if isBodyTooLarge(err) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "тело запроса слишком большое"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "тело запроса должно содержать title"})
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "тело запроса должно содержать title"})
		return
	}
	if validationErr := validateResolveRequest(&req); validationErr != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": validationErr})
		return
	}
	scopedProfile, allowed := effectiveProfile(c, req.ProfileType)
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": profileKidsDeniedMessage})
		return
	}
	req.ProfileType = scopedProfile
	if h.deps.Resolver == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "резолвер потоков не настроен"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 6*time.Second)
	defer cancel()
	options, partial, err := h.deps.Resolver.ResolveDetailed(ctx, req)
	if err != nil {
		h.deps.Logger.Warn("streams resolve failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": "не удалось получить потоки"})
		return
	}
	if partial {
		// Some balancers were cut off by the 4.5 s deadline; the client may
		// re-request shortly after, when the slow source has warmed its cache.
		c.Header("X-Omni-Partial", "1")
	}
	c.JSON(http.StatusOK, options)
}

var resolveMediaIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:_.-]{0,199}$`)
var resolveIMDBPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{0,32}$`)

// validateResolveRequest enforces strict field limits and URL/scheme checks so
// external clients cannot inject arbitrary upstream targets into balancers.
func validateResolveRequest(req *streams.ResolveRequest) string {
	req.OriginalTitle = strings.TrimSpace(req.OriginalTitle)
	req.MediaID = strings.TrimSpace(req.MediaID)
	req.IMDBID = strings.TrimSpace(req.IMDBID)
	req.Category = strings.TrimSpace(req.Category)
	req.SourceURL = strings.TrimSpace(req.SourceURL)
	req.PreferredStudio = strings.TrimSpace(req.PreferredStudio)
	req.ProfileType = strings.TrimSpace(strings.ToLower(req.ProfileType))
	if len([]rune(req.Title)) > 300 || len([]rune(req.OriginalTitle)) > 300 {
		return "слишком длинное название"
	}
	if req.MediaID != "" && !resolveMediaIDPattern.MatchString(req.MediaID) {
		return "media_id содержит недопустимые символы"
	}
	if len(req.IMDBID) > 32 || !resolveIMDBPattern.MatchString(req.IMDBID) {
		return "некорректный imdb_id"
	}
	if len([]rune(req.PreferredStudio)) > 120 {
		return "слишком длинное название студии озвучки"
	}
	if req.ProfileType != "" && req.ProfileType != catalog.ProfileStandard && req.ProfileType != catalog.ProfileKids {
		return "profile_type должен быть standard или kids"
	}
	if req.Category != "" && req.Category != "all" {
		if strings.EqualFold(req.Category, "adult") {
			return "контент для взрослых доступен только через Vault"
		}
		known := false
		for _, category := range catalog.KnownCategories {
			if req.Category == category {
				known = true
				break
			}
		}
		if !known {
			return "неизвестная категория"
		}
	}
	if req.Year != 0 && (req.Year < 1800 || req.Year > 2200) {
		return "некорректный год"
	}
	if req.KPID < 0 || req.KPID > 1_000_000_000 {
		return "некорректный kp_id"
	}
	if req.Season < 0 || req.Season > 1000 || req.Episode < 0 || req.Episode > 10000 {
		return "некорректный номер сезона или серии"
	}
	if req.SourceURL != "" {
		if len(req.SourceURL) > 500 {
			return "слишком длинный source_url"
		}
		parsed, err := url.Parse(req.SourceURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
			return "source_url должен быть http(s) URL"
		}
	}
	return ""
}

func (h *handlers) torrentStream(c *gin.Context) {
	var req streams.StreamRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxJSONBodyBytes)
	if err := c.ShouldBindJSON(&req); err != nil {
		if isBodyTooLarge(err) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "тело запроса слишком большое"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "некорректное тело запроса"})
		return
	}
	if h.deps.Streamer == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "TorrServer не настроен"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 10*time.Second)
	defer cancel()
	result, err := h.deps.Streamer.Stream(ctx, req)
	if err != nil {
		switch {
		case errors.Is(err, streams.ErrInvalidMagnet),
			errors.Is(err, streams.ErrInvalidDeviceClass),
			strings.Contains(err.Error(), "file_index"):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		default:
			h.deps.Logger.Warn("torrent stream failed", zap.Error(err))
			c.JSON(http.StatusBadGateway, gin.H{"error": "TorrServer недоступен или не принял торрент"})
		}
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *handlers) torrentStats(c *gin.Context) {
	if h.deps.Streamer == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "TorrServer не настроен"})
		return
	}
	hash := strings.ToLower(strings.TrimSpace(c.Query("hash")))
	if hash == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "укажите параметр hash"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 5*time.Second)
	defer cancel()
	stats, found, err := h.deps.Streamer.Stats(ctx, hash)
	if err != nil {
		if errors.Is(err, streams.ErrInvalidTorrentHash) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		h.deps.Logger.Warn("torrent stats failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": "TorrServer недоступен"})
		return
	}
	if !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "торрент не найден в TorrServer"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"hash": hash, "cache_stats": stats})
}

func (h *handlers) torrentStop(c *gin.Context) {
	var req struct {
		Hash string `json:"hash"`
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
	hash, err := streams.NormalizeTorrentHash(req.Hash)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if h.deps.Streamer == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "TorrServer не настроен"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 10*time.Second)
	defer cancel()
	if err := h.deps.Streamer.Stop(ctx, hash); err != nil {
		if errors.Is(err, streams.ErrInvalidTorrentHash) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		h.deps.Logger.Warn("torrent stop failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": "TorrServer недоступен"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"stopped": true, "hash": hash})
}

func requireBearer(token string) gin.HandlerFunc {
	expected := strings.TrimSpace(token)
	return func(c *gin.Context) {
		if expected == "" {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
				"error": "Hub не настроен: задайте HUB_API_TOKEN",
			})
			return
		}
		header := strings.TrimSpace(c.GetHeader("Authorization"))
		const prefix = "Bearer "
		if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "требуется авторизация"})
			return
		}
		provided := strings.TrimSpace(header[len(prefix):])
		if subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			c.Header("WWW-Authenticate", "Bearer")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "неверный токен"})
			return
		}
		c.Next()
	}
}

// healthProviderNames returns the configured provider names plus every
// dynamically tracked name (catalog:*, balancer:*, searchers) without
// duplicates.
func (h *handlers) healthProviderNames() []string {
	configured := h.deps.HealthProviders
	if h.deps.HealthProvidersFunc != nil {
		configured = h.deps.HealthProvidersFunc()
	}
	names := make([]string, 0, len(configured))
	seen := make(map[string]bool, len(configured))
	for _, name := range configured {
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	if h.deps.Health != nil {
		extra := h.deps.Health.Names()
		sort.Strings(extra)
		for _, name := range extra {
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	return names
}

func (h *handlers) health(c *gin.Context) {
	snap := h.deps.Manifest.Active()
	if snap == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable", "error": "манифест не загружен"})
		return
	}
	providers := []health.ProviderState{}
	if h.deps.Health != nil {
		providers = h.deps.Health.Snapshot(h.healthProviderNames())
	}
	c.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"service": "omnicinema-hub",
		"manifest": gin.H{
			"version":   snap.Manifest.ManifestVersion,
			"loaded_at": snap.LoadedAt,
			"source":    snap.Source,
			"warnings":  nonNil(snap.Warnings),
		},
		"providers": providers,
	})
}

func (h *handlers) sourcesManifest(c *gin.Context) {
	snap := h.deps.Manifest.Active()
	if snap == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "манифест не загружен"})
		return
	}
	providers := []health.ProviderState{}
	if h.deps.Health != nil {
		providers = h.deps.Health.Snapshot(h.healthProviderNames())
	}
	c.JSON(http.StatusOK, gin.H{
		"manifest":      snap.Manifest,
		"loaded_at":     snap.LoadedAt,
		"source":        snap.Source,
		"warnings":      nonNil(snap.Warnings),
		"providers":     providers,
		"refresh_error": h.deps.Manifest.RefreshError(),
	})
}

func (h *handlers) catalogHome(c *gin.Context) {
	requestedProfile, allowed := effectiveProfile(c, c.Query("profile_type"))
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": profileKidsDeniedMessage})
		return
	}
	profileType, ok := parseProfile(requestedProfile, true)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "profile_type обязателен: standard или kids"})
		return
	}
	category, ok := parseCategory(c.Query("category"))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "неизвестная категория"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 6*time.Second)
	defer cancel()
	shelves, err := h.deps.Catalog.Home(ctx, profileType, category)
	if err != nil {
		h.deps.Logger.Warn("catalog home failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": "каталог временно недоступен"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"shelves": shelves})
}

func (h *handlers) catalogSearch(c *gin.Context) {
	// Profile scope is checked before parameter validation: a kids session
	// asking for profile_type=standard is always denied with 403.
	requestedProfile, allowed := effectiveProfile(c, c.Query("profile_type"))
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": profileKidsDeniedMessage})
		return
	}
	query := strings.TrimSpace(c.Query("q"))
	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "параметр q обязателен"})
		return
	}
	if len([]rune(query)) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный запрос"})
		return
	}
	profileType, ok := parseProfile(requestedProfile, false)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "profile_type должен быть standard или kids"})
		return
	}
	category, ok := parseCategory(c.Query("category"))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "неизвестная категория"})
		return
	}
	ctx, cancel := contextWithTimeout(c, 6*time.Second)
	defer cancel()
	cards, err := h.deps.Catalog.Search(ctx, query, profileType, category)
	if err != nil {
		h.deps.Logger.Warn("catalog search failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": "поиск временно недоступен"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": cards, "total": len(cards)})
}

func (h *handlers) catalogSimilar(c *gin.Context) {
	requestedProfile, allowed := effectiveProfile(c, c.Query("profile_type"))
	if !allowed {
		c.JSON(http.StatusForbidden, gin.H{"error": profileKidsDeniedMessage})
		return
	}
	profileType, ok := parseProfile(requestedProfile, true)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "profile_type обязателен: standard или kids"})
		return
	}
	category, ok := parseCategory(c.Query("category"))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "неизвестная категория"})
		return
	}
	excludeID := strings.TrimSpace(c.Query("exclude_id"))
	if len([]rune(excludeID)) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный exclude_id"})
		return
	}
	mediaType := strings.TrimSpace(c.Query("media_type"))
	if len([]rune(mediaType)) > 40 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный media_type"})
		return
	}
	genre := strings.TrimSpace(c.Query("genre"))
	if len([]rune(genre)) > 60 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "слишком длинный genre"})
		return
	}
	limit := 12
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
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
	ctx, cancel := contextWithTimeout(c, 6*time.Second)
	defer cancel()
	items, err := h.deps.Catalog.Similar(ctx, profileType, category, excludeID, mediaType, genre, limit)
	if err != nil {
		h.deps.Logger.Warn("catalog similar failed", zap.Error(err))
		c.JSON(http.StatusBadGateway, gin.H{"error": "каталог временно недоступен"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func parseProfile(value string, required bool) (string, bool) {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" {
		if required {
			return "", false
		}
		return catalog.ProfileStandard, true
	}
	if value != catalog.ProfileStandard && value != catalog.ProfileKids {
		return "", false
	}
	return value, true
}

func parseCategory(value string) (string, bool) {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" || value == "all" {
		return "", true
	}
	for _, known := range catalog.KnownCategories {
		if value == known {
			return value, true
		}
	}
	return "", false
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
