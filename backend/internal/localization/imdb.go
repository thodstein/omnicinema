package localization

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// lookupIMDBViaYTS resolves a movie title to an IMDb id using the configured
// key-free YTS API. It is used when the client only provides a title.
func lookupIMDBViaYTS(ctx context.Context, clientFor func(string) *http.Client, baseURL, title string, year int) (string, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	title = strings.TrimSpace(title)
	if title == "" {
		return "", errors.New("не указано название")
	}
	if baseURL == "" {
		return "", errors.New("YTS base_url не настроен в манифесте")
	}
	params := url.Values{}
	params.Set("query_term", title)
	params.Set("limit", "10")
	params.Set("page", "1")
	endpoint := baseURL + "/list_movies.json?" + params.Encode()
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "OmniCinema-Hub/1.0")
	client := clientFor(endpoint)
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("YTS: сеть: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("YTS: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", fmt.Errorf("YTS: чтение: %w", err)
	}
	var payload struct {
		Status string `json:"status"`
		Data   struct {
			Movies []struct {
				IMDBCode string `json:"imdb_code"`
				Title    string `json:"title"`
				Year     int    `json:"year"`
			} `json:"movies"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("YTS: некорректный JSON: %w", err)
	}
	if payload.Status != "" && !strings.EqualFold(payload.Status, "ok") {
		return "", fmt.Errorf("YTS: статус %q", payload.Status)
	}
	choose := func(movieYear int, code string) bool {
		code = strings.ToLower(strings.TrimSpace(code))
		if !imdbRe.MatchString(code) {
			return false
		}
		return year <= 0 || movieYear == year
	}
	for _, movie := range payload.Data.Movies {
		if choose(movie.Year, movie.IMDBCode) {
			return strings.ToLower(strings.TrimSpace(movie.IMDBCode)), nil
		}
	}
	// If a year was requested but nothing matched, fall back to the first
	// valid result so the user still gets candidates (title is often enough).
	for _, movie := range payload.Data.Movies {
		code := strings.ToLower(strings.TrimSpace(movie.IMDBCode))
		if imdbRe.MatchString(code) {
			return code, nil
		}
	}
	return "", fmt.Errorf("фильм %q не найден в YTS (проверьте IMDb ID вручную)", title)
}
