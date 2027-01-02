package intro

// SponsorBlock protocol compatibility: skip-segment hash lookup follows the
// public ajayyy/SponsorBlock project (GPL-3.0, https://github.com/ajayyy/SponsorBlock):
// hash = first 4 lowercase hex chars of sha256(videoID),
// GET /api/skipSegments/{hash}?categories=[...]. Only the documented HTTP
// contract is implemented natively here; no donor source code is copied.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/cache"
)

var sponsorBlockAllowedCategories = map[string]struct{}{
	"sponsor":        {},
	"selfpromo":      {},
	"interaction":    {},
	"intro":          {},
	"outro":          {},
	"preview":        {},
	"music_offtopic": {},
	"filler":         {},
	"poi_highlight":  {},
}

// DefaultSponsorBlockCategories returns the default SponsorBlock category set
// used when neither the request nor the manifest overrides it.
func DefaultSponsorBlockCategories() []string {
	return []string{"sponsor", "selfpromo", "interaction", "intro", "outro"}
}

// NormalizeSponsorBlockCategories lowercases and trims categories, removes
// duplicates and empty values and splits them into known (valid) and unknown
// categories preserving the input order. It does not apply defaults.
func NormalizeSponsorBlockCategories(in []string) (valid []string, unknown []string) {
	valid = make([]string, 0, len(in))
	unknown = make([]string, 0)
	seenValid := make(map[string]bool, len(in))
	seenUnknown := make(map[string]bool)
	for _, raw := range in {
		category := strings.ToLower(strings.TrimSpace(raw))
		if category == "" {
			continue
		}
		if _, ok := sponsorBlockAllowedCategories[category]; ok {
			if !seenValid[category] {
				seenValid[category] = true
				valid = append(valid, category)
			}
			continue
		}
		if !seenUnknown[category] {
			seenUnknown[category] = true
			unknown = append(unknown, category)
		}
	}
	return valid, unknown
}

// sponsorBlockHashPrefix returns the first 4 hex characters of sha256(videoID).
func sponsorBlockHashPrefix(videoID string) string {
	sum := sha256.Sum256([]byte(videoID))
	return fmt.Sprintf("%x", sum[:2])
}

func sponsorBlockCategoriesHash(categories []string) string {
	encoded, err := json.Marshal(categories)
	if err != nil {
		encoded = []byte(strings.Join(categories, ","))
	}
	sum := sha256.Sum256(encoded)
	return fmt.Sprintf("%x", sum[:6])
}

func sponsorBlockCacheKey(hash4 string, categories []string) string {
	return fmt.Sprintf("intro:sb:v1:%s:%s", hash4, sponsorBlockCategoriesHash(categories))
}

type sponsorBlockVideo struct {
	VideoID  string `json:"videoID"`
	Segments []struct {
		Category string    `json:"category"`
		Segment  []float64 `json:"segment"`
	} `json:"segments"`
}

// sponsorBlockSegmentsFor filters the hash prefix response to the requested
// videoID and converts SponsorBlock seconds to milliseconds.
func sponsorBlockSegmentsFor(videos []sponsorBlockVideo, videoID string) []Segment {
	segments := []Segment{}
	for _, video := range videos {
		if video.VideoID != videoID {
			continue
		}
		for _, raw := range video.Segments {
			if len(raw.Segment) < 2 {
				continue
			}
			seg, ok := sanitizeMarkerSeconds(raw.Segment[0], raw.Segment[1])
			if !ok {
				continue
			}
			category := strings.ToLower(strings.TrimSpace(raw.Category))
			if category == "" {
				continue
			}
			seg.Category = category
			segments = append(segments, seg)
			if len(segments) >= maxSegments {
				return segments
			}
		}
	}
	return segments
}

// resolveSponsorBlockCategories picks the categories for a request. A non-empty
// request override replaces the configured list entirely; an override that
// contains only unknown categories disables SponsorBlock for that request.
func resolveSponsorBlockCategories(cfg Config, req MarkerRequest) ([]string, bool) {
	source := cfg.SponsorBlockCategories
	overridden := len(req.Categories) > 0
	if overridden {
		source = req.Categories
	}
	valid, _ := NormalizeSponsorBlockCategories(source)
	if len(valid) == 0 {
		if overridden {
			return nil, false
		}
		return DefaultSponsorBlockCategories(), true
	}
	return valid, true
}

func (s *Service) fetchSponsorBlock(ctx context.Context, cfg Config, store *cache.Store, req MarkerRequest, categories []string) providerOutcome {
	out := providerOutcome{name: "sponsorblock", attempted: true}
	videoID := req.YouTubeID
	hash4 := sponsorBlockHashPrefix(videoID)
	categoriesJSON, err := json.Marshal(categories)
	if err != nil {
		categoriesJSON = []byte("[]")
	}
	key := sponsorBlockCacheKey(hash4, categories)
	if store != nil {
		if data, found, err := store.Get(ctx, key); err == nil && found {
			var cached []sponsorBlockVideo
			if json.Unmarshal(data, &cached) == nil {
				out.succeeded = true
				out.cached = true
				out.segments = sponsorBlockSegmentsFor(cached, videoID)
				return out
			}
		}
	}
	if s.sponsorBlockBreaker != nil && !s.sponsorBlockBreaker.allow(s.clockNow()) {
		// Circuit is open: skip the provider call, return no segments.
		out.attempted = false
		return out
	}
	out.network = true
	query := url.Values{}
	query.Set("categories", string(categoriesJSON))
	endpoint := fmt.Sprintf("%s/api/skipSegments/%s?%s", cfg.SponsorBlockBaseURL, hash4, query.Encode())
	fail := func(err error) providerOutcome {
		if s.sponsorBlockBreaker != nil {
			s.sponsorBlockBreaker.failure(s.clockNow())
		}
		out.err = err
		return out
	}
	reqCtx, cancel := context.WithTimeout(ctx, cfg.SponsorBlockTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fail(err)
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := s.httpClientFor(endpoint).Do(httpReq)
	if err != nil {
		return fail(fmt.Errorf("SponsorBlock недоступен: %w", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// No segments for this hash prefix is a normal answer, not a failure.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if s.sponsorBlockBreaker != nil {
			s.sponsorBlockBreaker.success()
		}
		out.succeeded = true
		return out
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fail(fmt.Errorf("SponsorBlock вернул HTTP %d", resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProviderResponseBytes))
	if err != nil {
		return fail(fmt.Errorf("не удалось прочитать ответ SponsorBlock: %w", err))
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return fail(fmt.Errorf("некорректный ответ SponsorBlock: ожидался JSON-массив"))
	}
	var videos []sponsorBlockVideo
	if err := json.Unmarshal(trimmed, &videos); err != nil {
		return fail(fmt.Errorf("некорректный ответ SponsorBlock: %w", err))
	}
	if s.sponsorBlockBreaker != nil {
		s.sponsorBlockBreaker.success()
	}
	out.succeeded = true
	out.segments = sponsorBlockSegmentsFor(videos, videoID)
	// Cache only positive results for the requested video; empty responses are
	// re-fetched so newly submitted segments show up immediately.
	if len(out.segments) > 0 && store != nil {
		if data, err := json.Marshal(videos); err == nil {
			s.cacheSet(ctx, store, key, data, cfg.CacheTTL)
		}
	}
	return out
}
