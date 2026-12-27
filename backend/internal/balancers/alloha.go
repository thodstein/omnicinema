package balancers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/thodstein/omnicinema/backend/internal/streams"
)

// Alloha is a balancer adapter for the Alloha TV API v2
// (https://apbugall.org/v2, link host https://torso-as.stloadi.live).
// Token/secret come from env (ALLOHA_TOKEN, ALLOHA_SECRET_TOKEN); response
// formats verified live against /movies/name/list and /movies/search and the
// lampac-nextgen Alloha module.
type Alloha struct {
	id          string
	baseURL     string
	linkHost    string
	token       string
	secretToken string
	publicIP    string
	http        *http.Client
}

// NewAlloha creates an Alloha balancer adapter.
func NewAlloha(baseURL, linkHost, token, secretToken, publicIP, id string, httpClient *http.Client) *Alloha {
	if strings.TrimSpace(id) == "" {
		id = "alloha_adapter"
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Alloha{
		id:          id,
		baseURL:     strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		linkHost:    strings.TrimRight(strings.TrimSpace(linkHost), "/"),
		token:       strings.TrimSpace(token),
		secretToken: strings.TrimSpace(secretToken),
		publicIP:    strings.TrimSpace(publicIP),
		http:        httpClient,
	}
}

// ID implements streams.Balancer.
func (a *Alloha) ID() string { return a.id }

// Search implements streams.Balancer.
func (a *Alloha) Search(ctx context.Context, query string) ([]streams.StreamOption, error) {
	return a.SearchRequest(ctx, streams.ResolveRequest{Title: query})
}

type allohaTranslation struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Quality string `json:"quality"`
	UHD     bool   `json:"uhd"`
}

type allohaEpisode struct {
	Episode      int                 `json:"episode"`
	Translations []allohaTranslation `json:"translations"`
}

type allohaSeason struct {
	Season   int             `json:"season"`
	Episodes []allohaEpisode `json:"episodes"`
}

type allohaItem struct {
	Name         string `json:"name"`
	OriginalName string `json:"original_name"`
	Year         int    `json:"year"`
	Token        string `json:"token"`
	Poster       string `json:"poster"`
	Category     struct {
		Slug string `json:"slug"`
	} `json:"category"`
	Translations []allohaTranslation `json:"translations"`
	Seasons      []allohaSeason      `json:"seasons"`
	Flags        struct {
		UHD          bool `json:"uhd"`
		DirectorsCut bool `json:"directors_cut"`
	} `json:"flags"`
}

type allohaListRoot struct {
	Data []allohaItem `json:"data"`
}

type allohaItemRoot struct {
	Data json.RawMessage `json:"data"`
}

type allohaDirectRoot struct {
	Data struct {
		File struct {
			Tracks []struct {
				Label string `json:"label"`
				Src   string `json:"src"`
			} `json:"tracks"`
			HLSSource []struct {
				Default bool              `json:"default"`
				Quality map[string]string `json:"quality"`
			} `json:"hlsSource"`
		} `json:"file"`
	} `json:"data"`
}

// SearchRequest implements streams.RequestBalancer.
func (a *Alloha) SearchRequest(ctx context.Context, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	if a.token == "" {
		return nil, fmt.Errorf("ALLOHA_TOKEN РЅРµ Р·Р°РґР°РЅ")
	}
	if a.baseURL == "" {
		return nil, fmt.Errorf("alloha: base_url РЅРµ Р·Р°РґР°РЅ РІ РјР°РЅРёС„РµСЃС‚Рµ")
	}
	item, err := a.findItem(ctx, req)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, fmt.Errorf("alloha: РЅРёС‡РµРіРѕ РЅРµ РЅР°Р№РґРµРЅРѕ")
	}
	if strings.TrimSpace(item.Token) == "" {
		return nil, fmt.Errorf("alloha: Сѓ СЌР»РµРјРµРЅС‚Р° РЅРµС‚ token")
	}
	// /movies/name/list returns short cards; /movies/token/{token} returns
	// full details including seasons. Fetch details when a serial is requested.
	if len(item.Seasons) == 0 && len(item.Translations) == 0 {
		if detailed, derr := a.fetchItemToken(ctx, item.Token); derr == nil && detailed != nil {
			item = detailed
		}
	}
	if item.Category.Slug == "serial" || item.Category.Slug == "tv-show" || item.Category.Slug == "anime-serial" || len(item.Seasons) > 0 {
		return a.serialOptions(ctx, item, req)
	}
	return a.movieOptions(ctx, item, req)
}

func (a *Alloha) findItem(ctx context.Context, req streams.ResolveRequest) (*allohaItem, error) {
	if imdb := strings.TrimSpace(req.IMDBID); imdb != "" {
		endpoint := a.baseURL + "/movies/search?" + url.Values{"imdb": {imdb}}.Encode()
		body, err := a.get(ctx, endpoint)
		if err != nil {
			return nil, err
		}
		var root allohaItemRoot
		if err := json.Unmarshal([]byte(body), &root); err != nil {
			return nil, fmt.Errorf("alloha: СЂР°Р·Р±РѕСЂ РїРѕРёСЃРєР° РїРѕ imdb: %w", err)
		}
		var item allohaItem
		if err := json.Unmarshal(root.Data, &item); err == nil && (item.Token != "" || item.Name != "") {
			return &item, nil
		}
		var list []allohaItem
		if err := json.Unmarshal(root.Data, &list); err == nil && len(list) > 0 {
			return &list[0], nil
		}
	}
	title := firstNonEmpty(req.Title, req.OriginalTitle)
	if title == "" {
		return nil, fmt.Errorf("alloha: РїСѓСЃС‚РѕР№ Р·Р°РїСЂРѕСЃ")
	}
	endpoint := a.baseURL + "/movies/name/list?" + url.Values{"name": {title}}.Encode()
	body, err := a.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var root allohaListRoot
	if err := json.Unmarshal([]byte(body), &root); err != nil {
		return nil, fmt.Errorf("alloha: СЂР°Р·Р±РѕСЂ СЃРїРёСЃРєР°: %w", err)
	}
	if len(root.Data) == 0 && strings.TrimSpace(req.OriginalTitle) != "" && req.OriginalTitle != req.Title {
		body, err = a.get(ctx, a.baseURL+"/movies/name/list?"+url.Values{"name": {req.OriginalTitle}}.Encode())
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(body), &root); err != nil {
			return nil, fmt.Errorf("alloha: СЂР°Р·Р±РѕСЂ СЃРїРёСЃРєР°: %w", err)
		}
	}
	if len(root.Data) == 0 {
		return nil, nil
	}
	best := 0
	if req.Year > 0 {
		for i, candidate := range root.Data {
			if candidate.Year == req.Year && (titlesMatch(candidate.Name, req.Title, req.OriginalTitle) || titlesMatch(candidate.OriginalName, req.Title, req.OriginalTitle)) {
				best = i
				break
			}
		}
	} else {
		for i, candidate := range root.Data {
			if titlesMatch(candidate.Name, req.Title, req.OriginalTitle) || titlesMatch(candidate.OriginalName, req.Title, req.OriginalTitle) {
				best = i
				break
			}
		}
	}
	return &root.Data[best], nil
}

func (a *Alloha) fetchItemToken(ctx context.Context, token string) (*allohaItem, error) {
	endpoint := a.baseURL + "/movies/token/" + url.PathEscape(token)
	body, err := a.get(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var root allohaItemRoot
	if err := json.Unmarshal([]byte(body), &root); err != nil {
		return nil, err
	}
	var item allohaItem
	if err := json.Unmarshal(root.Data, &item); err != nil {
		return nil, err
	}
	if item.Token == "" {
		item.Token = token
	}
	return &item, nil
}

func (a *Alloha) movieOptions(ctx context.Context, item *allohaItem, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	translations := item.Translations
	if len(translations) == 0 {
		// /movies/search older v2 shape may only expose iframe-less translations after detail lookup.
		if detailed, err := a.fetchItemToken(ctx, item.Token); err == nil && detailed != nil && len(detailed.Translations) > 0 {
			item = detailed
			translations = detailed.Translations
		}
	}
	if len(translations) == 0 {
		return nil, fmt.Errorf("alloha: РЅРµС‚ РѕР·РІСѓС‡РµРє РґР»СЏ С„РёР»СЊРјР°")
	}
	return a.translationOptions(ctx, item, translations, 0, 0, req, "")
}

func (a *Alloha) serialOptions(ctx context.Context, item *allohaItem, req streams.ResolveRequest) ([]streams.StreamOption, error) {
	seasons := append([]allohaSeason(nil), item.Seasons...)
	if len(seasons) == 0 {
		if detailed, err := a.fetchItemToken(ctx, item.Token); err == nil && detailed != nil && len(detailed.Seasons) > 0 {
			item = detailed
			seasons = append(seasons, detailed.Seasons...)
		}
	}
	if len(seasons) == 0 {
		return nil, fmt.Errorf("alloha: Сѓ СЃРµСЂРёР°Р»Р° РЅРµС‚ СЃРµР·РѕРЅРѕРІ")
	}
	sort.SliceStable(seasons, func(i, j int) bool { return seasons[i].Season < seasons[j].Season })
	season := seasons[0]
	if req.Season > 0 {
		found := false
		for _, candidate := range seasons {
			if candidate.Season == req.Season {
				season = candidate
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("alloha: СЃРµР·РѕРЅ %d РЅРµ РЅР°Р№РґРµРЅ", req.Season)
		}
	}
	episodes := append([]allohaEpisode(nil), season.Episodes...)
	if len(episodes) == 0 {
		return nil, fmt.Errorf("alloha: РІ СЃРµР·РѕРЅРµ РЅРµС‚ СЃРµСЂРёР№")
	}
	sort.SliceStable(episodes, func(i, j int) bool { return episodes[i].Episode < episodes[j].Episode })
	episode := episodes[0]
	if req.Episode > 0 {
		found := false
		for _, candidate := range episodes {
			if candidate.Episode == req.Episode {
				episode = candidate
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("alloha: СЃРµСЂРёСЏ %d РЅРµ РЅР°Р№РґРµРЅР°", req.Episode)
		}
	}
	translations := episode.Translations
	if len(translations) == 0 {
		translations = item.Translations
	}
	if len(translations) == 0 {
		return nil, fmt.Errorf("alloha: РЅРµС‚ РѕР·РІСѓС‡РµРє РґР»СЏ СЃРµСЂРёРё")
	}
	return a.translationOptions(ctx, item, translations, season.Season, episode.Episode, req, "")
}

func (a *Alloha) translationOptions(ctx context.Context, item *allohaItem, translations []allohaTranslation, season, episode int, req streams.ResolveRequest, _ string) ([]streams.StreamOption, error) {
	if a.linkHost == "" {
		return nil, fmt.Errorf("alloha: link_host РЅРµ Р·Р°РґР°РЅ РІ РјР°РЅРёС„РµСЃС‚Рµ")
	}
	limit := len(translations)
	if limit > 4 {
		limit = 4
	}
	translations = translations[:limit]
	type result struct {
		options []streams.StreamOption
		err     error
	}
	results := make([]result, len(translations))
	var group errgroup.Group
	for i := range translations {
		i := i
		group.Go(func() error {
			translation := translations[i]
			if translation.ID <= 0 {
				results[i].err = fmt.Errorf("РЅРµС‚ id РѕР·РІСѓС‡РєРё")
				return nil
			}
			params := url.Values{}
			params.Set("secret_token", a.secretToken)
			params.Set("token_movie", item.Token)
			params.Set("translation", strconv.Itoa(translation.ID))
			if season > 0 {
				params.Set("season", strconv.Itoa(season))
			}
			if episode > 0 {
				params.Set("episode", strconv.Itoa(episode))
			}
			if a.publicIP != "" {
				params.Set("ip", a.publicIP)
			}
			endpoint := a.linkHost + "/direct?" + params.Encode()
			body, err := a.getNoAuth(ctx, endpoint)
			if err != nil {
				results[i].err = err
				return nil
			}
			var root allohaDirectRoot
			if err := json.Unmarshal([]byte(body), &root); err != nil {
				results[i].err = fmt.Errorf("alloha: СЂР°Р·Р±РѕСЂ direct: %w", err)
				return nil
			}
			var hlsSources = root.Data.File.HLSSource
			if len(hlsSources) == 0 {
				results[i].err = fmt.Errorf("alloha: direct РЅРµ РІРµСЂРЅСѓР» hlsSource")
				return nil
			}
			chosen := hlsSources[0]
			for _, source := range hlsSources {
				if source.Default {
					chosen = source
					break
				}
			}
			hasSubs := len(root.Data.File.Tracks) > 0
			var opts []streams.StreamOption
			keys := make([]string, 0, len(chosen.Quality))
			for k := range chosen.Quality {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, qualityKey := range keys {
				playURL := normalizeCollapsURL(chosen.Quality[qualityKey])
				if playURL == "" {
					continue
				}
				quality := normalizeQuality(qualityKey + "p")
				title := firstNonEmpty(item.Name, item.OriginalName, req.Title)
				if season > 0 {
					title += fmt.Sprintf(" вЂ” СЃРµР·РѕРЅ %d, СЃРµСЂРёСЏ %d", season, episode)
				}
				sourceID := fmt.Sprintf("%s:alloha:%s:%d:%s", a.id, item.Token, translation.ID, qualityKey)
				if season > 0 {
					sourceID += fmt.Sprintf(":s%d:e%d", season, episode)
				}
				if opt, ok := option(a.id, sourceID, title, quality, playURL, translation.Name, hasSubs); ok {
					opts = append(opts, opt)
				}
			}
			if len(opts) == 0 {
				results[i].err = fmt.Errorf("alloha: РЅРµС‚ РІР°Р»РёРґРЅС‹С… РїРѕС‚РѕРєРѕРІ")
				return nil
			}
			results[i].options = opts
			return nil
		})
	}
	_ = group.Wait()
	var options []streams.StreamOption
	var errorsList []string
	seen := map[string]bool{}
	for _, res := range results {
		if res.err != nil {
			errorsList = append(errorsList, res.err.Error())
			continue
		}
		for _, opt := range res.options {
			if seen[opt.PlayURL] {
				continue
			}
			seen[opt.PlayURL] = true
			options = append(options, opt)
		}
	}
	if len(options) == 0 {
		if len(errorsList) > 0 {
			return nil, fmt.Errorf("alloha: %s", strings.Join(errorsList, "; "))
		}
		return nil, fmt.Errorf("alloha: РїРѕС‚РѕРєРё РЅРµ РЅР°Р№РґРµРЅС‹")
	}
	return options, nil
}

func (a *Alloha) get(ctx context.Context, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	return a.do(req, rawURL)
}

func (a *Alloha) getNoAuth(ctx context.Context, rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	return a.do(req, rawURL)
}

func (a *Alloha) do(req *http.Request, rawURL string) (string, error) {
	resp, err := a.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("alloha: Р·Р°РїСЂРѕСЃ %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("alloha: %s HTTP %d", rawURL, resp.StatusCode)
	}
	return string(body), nil
}
