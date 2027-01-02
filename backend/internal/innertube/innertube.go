// Package innertube implements the YouTube InnerTube WEB search client shared
// by the YouTube metadata provider and the youtube_adapter balancer. It posts
// to <base_url>/youtubei/v1/search?prettyPrint=false (client WEB, hl ru, gl RU)
// and maps the videoRenderer entries to a small transport-independent item.
package innertube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const (
	// WebClientName/WebClientVersion identify the WEB client used for the
	// search fallback and the guest visitor_id call.
	WebClientName    = "WEB"
	WebClientVersion = "2.20261201.01.00"
	WebUserAgent     = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	maxSearchResponseBytes = 6 << 20
)

// Item is one video of a search response.
type Item struct {
	VideoID  string
	Title    string
	Uploader string
	Duration int // seconds, 0 when the length text is missing
	IsShort  bool
}

// Search posts a WEB search for query to the InnerTube endpoint under baseURL
// and returns its video items. A valid response without videos yields an empty
// slice and nil error; HTTP/network/parse failures return an error.
func Search(ctx context.Context, client *http.Client, baseURL, query string) ([]Item, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return nil, errors.New("innertube: base_url не задан")
	}
	payload := map[string]any{
		"context": map[string]any{"client": map[string]any{
			"clientName":    WebClientName,
			"clientVersion": WebClientVersion,
			"hl":            "ru",
			"gl":            "RU",
		}},
		"query": query,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("innertube: некорректный запрос поиска")
	}
	endpoint := base + "/youtubei/v1/search?prettyPrint=false"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, errors.New("innertube: некорректный запрос поиска")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", WebUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("innertube: поиск недоступен: %w", err)
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxSearchResponseBytes))
	if readErr != nil {
		return nil, fmt.Errorf("innertube: чтение ответа поиска: %w", readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("innertube: поиск HTTP %d", resp.StatusCode)
	}
	items, ok := ParseSearch(body)
	if !ok {
		return nil, errors.New("innertube: некорректный ответ поиска")
	}
	return items, nil
}

// ParseSearch extracts the videoRenderer entries of a WEB search response.
// ok is false when the body is not a JSON object or carries an error payload.
func ParseSearch(body []byte) (items []Item, ok bool) {
	var response struct {
		Error    json.RawMessage `json:"error"`
		Contents struct {
			TwoColumnSearchResultsRenderer struct {
				PrimaryContents struct {
					SectionListRenderer struct {
						Contents []json.RawMessage `json:"contents"`
					} `json:"sectionListRenderer"`
				} `json:"primaryContents"`
			} `json:"twoColumnSearchResultsRenderer"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, false
	}
	if trimmed := strings.TrimSpace(string(response.Error)); trimmed != "" && trimmed != "null" {
		return nil, false
	}
	for _, sectionRaw := range response.Contents.TwoColumnSearchResultsRenderer.PrimaryContents.SectionListRenderer.Contents {
		var section struct {
			ItemSectionRenderer struct {
				Contents []json.RawMessage `json:"contents"`
			} `json:"itemSectionRenderer"`
		}
		if json.Unmarshal(sectionRaw, &section) != nil {
			continue
		}
		for _, itemRaw := range section.ItemSectionRenderer.Contents {
			var entry struct {
				VideoRenderer *struct {
					VideoID string `json:"videoId"`
					Title   struct {
						Runs []struct {
							Text string `json:"text"`
						} `json:"runs"`
					} `json:"title"`
					OwnerText struct {
						Runs []struct {
							Text string `json:"text"`
						} `json:"runs"`
					} `json:"ownerText"`
					LengthText struct {
						SimpleText string `json:"simpleText"`
					} `json:"lengthText"`
					NavigationEndpoint struct {
						ReelWatchEndpoint *json.RawMessage `json:"reelWatchEndpoint"`
					} `json:"navigationEndpoint"`
				} `json:"videoRenderer"`
			}
			if json.Unmarshal(itemRaw, &entry) != nil || entry.VideoRenderer == nil {
				continue
			}
			renderer := entry.VideoRenderer
			if renderer.VideoID == "" {
				continue
			}
			title := runsText(renderer.Title.Runs)
			if title == "" {
				continue
			}
			items = append(items, Item{
				VideoID:  renderer.VideoID,
				Title:    title,
				Uploader: runsText(renderer.OwnerText.Runs),
				Duration: ParseDuration(renderer.LengthText.SimpleText),
				IsShort:  renderer.NavigationEndpoint.ReelWatchEndpoint != nil,
			})
		}
	}
	return items, true
}

func runsText(runs []struct {
	Text string `json:"text"`
}) string {
	var builder strings.Builder
	for _, run := range runs {
		builder.WriteString(run.Text)
	}
	return strings.TrimSpace(builder.String())
}

// ParseDuration parses the "m:ss" / "h:mm:ss" clock shown in search results
// into seconds; malformed input yields 0.
func ParseDuration(raw string) int {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	total := 0
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return 0
		}
		value, err := strconv.Atoi(part)
		if err != nil || value < 0 {
			return 0
		}
		total = total*60 + value
	}
	return total
}
