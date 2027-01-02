package intro

// AniSkip protocol compatibility: GET /v2/skip-times/{malId}/{episode}?types[]=op&types[]=ed&episodeLength={seconds}
// followed by the public aniskip/aniskip-api project (MIT,
// https://github.com/aniskip/aniskip-api). Only the documented HTTP contract is
// implemented natively here; no donor source code is copied.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/thodstein/omnicinema/backend/internal/cache"
)

type aniSkipResponse struct {
	Found   bool `json:"found"`
	Results []struct {
		Interval struct {
			StartTime float64 `json:"startTime"`
			EndTime   float64 `json:"endTime"`
		} `json:"interval"`
		SkipType string `json:"skipType"`
	} `json:"results"`
}

type aniSkipCacheEntry struct {
	Intro   []Segment `json:"intro"`
	Credits []Segment `json:"credits"`
}

func aniSkipCacheKey(malID, episode, lengthSec int) string {
	return fmt.Sprintf("intro:aniskip:v1:%d:%d:%d", malID, episode, lengthSec)
}

// mapAniSkipResponse converts AniSkip op/ed intervals into skip markers.
// Seconds are converted to milliseconds with math.Round.
func mapAniSkipResponse(raw aniSkipResponse) ([]Segment, []Segment) {
	intro := []Segment{}
	credits := []Segment{}
	for _, item := range raw.Results {
		seg, ok := sanitizeMarkerSeconds(item.Interval.StartTime, item.Interval.EndTime)
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(item.SkipType)) {
		case "op", "mixed-op":
			if len(intro) < maxSegments {
				intro = append(intro, seg)
			}
		case "ed", "mixed-ed":
			if len(credits) < maxSegments {
				credits = append(credits, seg)
			}
		}
	}
	return intro, credits
}

func sanitizeMarkerSeconds(startSec, endSec float64) (Segment, bool) {
	if math.IsNaN(startSec) || math.IsNaN(endSec) || math.IsInf(startSec, 0) || math.IsInf(endSec, 0) {
		return Segment{}, false
	}
	maxSec := float64(maxMarkerMS) / 1000
	if startSec < 0 || startSec > maxSec || endSec <= startSec || endSec > maxSec {
		return Segment{}, false
	}
	startMS := int(math.Round(startSec * 1000))
	endMS := int(math.Round(endSec * 1000))
	if startMS < 0 || startMS > maxMarkerMS || endMS <= startMS || endMS > maxMarkerMS {
		return Segment{}, false
	}
	end := endMS
	return Segment{StartMS: startMS, EndMS: &end}, true
}

func (s *Service) fetchAniSkip(ctx context.Context, cfg Config, store *cache.Store, req MarkerRequest, lengthSec int) providerOutcome {
	out := providerOutcome{name: "aniskip", attempted: true}
	key := aniSkipCacheKey(req.MALID, req.Episode, lengthSec)
	if store != nil {
		if data, found, err := store.Get(ctx, key); err == nil && found {
			var cached aniSkipCacheEntry
			if json.Unmarshal(data, &cached) == nil {
				sanitized := sanitize(providerResponse{Intro: cached.Intro, Credits: cached.Credits})
				out.succeeded = true
				out.cached = true
				out.intro = sanitized.Intro
				out.credits = sanitized.Credits
				out.segments = taggedMarkerSegments(out.intro, out.credits)
				return out
			}
		}
	}
	if s.aniskipBreaker != nil && !s.aniskipBreaker.allow(s.clockNow()) {
		// Circuit is open: skip the provider call, return no segments.
		out.attempted = false
		return out
	}
	out.network = true
	query := url.Values{}
	query.Add("types[]", "op")
	query.Add("types[]", "ed")
	query.Set("episodeLength", strconv.Itoa(lengthSec))
	endpoint := fmt.Sprintf("%s/v2/skip-times/%d/%d?%s", cfg.AniSkipBaseURL, req.MALID, req.Episode, query.Encode())
	fail := func(err error) providerOutcome {
		if s.aniskipBreaker != nil {
			s.aniskipBreaker.failure(s.clockNow())
		}
		out.err = err
		return out
	}
	reqCtx, cancel := context.WithTimeout(ctx, cfg.AniSkipTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fail(err)
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	resp, err := s.httpClientFor(endpoint).Do(httpReq)
	if err != nil {
		return fail(fmt.Errorf("AniSkip недоступен: %w", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// Not found is a normal "no markers" answer, not a failure.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if s.aniskipBreaker != nil {
			s.aniskipBreaker.success()
		}
		out.succeeded = true
		return out
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fail(fmt.Errorf("AniSkip вернул HTTP %d", resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProviderResponseBytes))
	if err != nil {
		return fail(fmt.Errorf("не удалось прочитать ответ AniSkip: %w", err))
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return fail(fmt.Errorf("некорректный ответ AniSkip: ожидался JSON-объект"))
	}
	var raw aniSkipResponse
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return fail(fmt.Errorf("некорректный ответ AniSkip: %w", err))
	}
	introSegs, creditsSegs := mapAniSkipResponse(raw)
	if s.aniskipBreaker != nil {
		s.aniskipBreaker.success()
	}
	out.succeeded = true
	out.intro = introSegs
	out.credits = creditsSegs
	out.segments = taggedMarkerSegments(introSegs, creditsSegs)
	if len(introSegs)+len(creditsSegs) > 0 && store != nil {
		if data, err := json.Marshal(aniSkipCacheEntry{Intro: introSegs, Credits: creditsSegs}); err == nil {
			s.cacheSet(ctx, store, key, data, cfg.CacheTTL)
		}
	}
	return out
}
