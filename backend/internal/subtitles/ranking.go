// Идеи ранжирования и дедупликации кандидатов субтитров:
// Augustofabg/AIOsubs (GPL-3.0): сопоставление по content hash, нечёткая
// похожесть релизных имён (порог 85%+) и приоритет языка.
// LavX/bazarr-provider-catalog (MIT): ISO 639-2→1 нормализация языков и
// эвристики сравнения релизов.
package subtitles

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// ReleaseNameMatchThreshold is the similarity threshold above which a
// candidate's release name is considered the same release as the query's
// (AIOsubs-style 85%+ match).
const ReleaseNameMatchThreshold = 0.85

// RankingQuery carries the ranking signals for RankCandidates. Zero values
// disable the corresponding signal.
type RankingQuery struct {
	VideoHash         string
	ReleaseName       string
	PreferredLanguage string
	Season            int
	Episode           int
	Year              int
}

// RankCandidates deduplicates candidates (by download URL, Source+ID and
// subtitle hash) and orders them deterministically:
//
//  1. candidates whose Hash matches query.VideoHash;
//  2. candidates whose release name matches query.ReleaseName with similarity
//     >= ReleaseNameMatchThreshold (higher similarity first);
//  3. language priority: requested language first, then Russian, then English,
//     then unknown/other languages;
//  4. download count and rating tie-break;
//  5. encoding/format quality and deterministic name/id tie-breakers.
//
// The input slice is not modified; a new slice is returned.
func RankCandidates(candidates []Candidate, query RankingQuery) []Candidate {
	if len(candidates) == 0 {
		return nil
	}
	deduped := DedupeCandidates(candidates)
	if len(deduped) == 0 {
		return nil
	}
	preferred := NormalizeLanguage(query.PreferredLanguage)
	if preferred == "" {
		preferred = "ru"
	}
	queryHash := normalizeHashValue(query.VideoHash)
	queryRelease := strings.TrimSpace(query.ReleaseName)
	type item struct {
		candidate  Candidate
		hashMatch  bool
		similarity float64
	}
	items := make([]item, len(deduped))
	for i, c := range deduped {
		items[i] = item{
			candidate:  c,
			hashMatch:  queryHash != "" && normalizeHashValue(c.Hash) == queryHash,
			similarity: releaseSimilarity(queryRelease, candidateReleaseText(c)),
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		ci, cj := items[i].candidate, items[j].candidate
		if items[i].hashMatch != items[j].hashMatch {
			return items[i].hashMatch
		}
		mi := items[i].similarity >= ReleaseNameMatchThreshold
		mj := items[j].similarity >= ReleaseNameMatchThreshold
		if mi != mj {
			return mi
		}
		if mi && mj && items[i].similarity != items[j].similarity {
			return items[i].similarity > items[j].similarity
		}
		li, lj := languagePriorityRank(ci.Language, preferred), languagePriorityRank(cj.Language, preferred)
		if li != lj {
			return li < lj
		}
		if ci.DownloadCount != cj.DownloadCount {
			return ci.DownloadCount > cj.DownloadCount
		}
		ri, rj := ratingValue(ci.Rating), ratingValue(cj.Rating)
		if ri != rj {
			return ri > rj
		}
		if qi, qj := candidateScore(ci), candidateScore(cj); qi != qj {
			return qi > qj
		}
		if ci.Language != cj.Language {
			return ci.Language < cj.Language
		}
		if ci.ReleaseName != cj.ReleaseName {
			return ci.ReleaseName < cj.ReleaseName
		}
		if ci.FileName != cj.FileName {
			return ci.FileName < cj.FileName
		}
		if ci.ID != cj.ID {
			return ci.ID < cj.ID
		}
		return ci.DownloadURL < cj.DownloadURL
	})
	out := make([]Candidate, len(items))
	for i := range items {
		out[i] = items[i].candidate
	}
	return out
}

// DedupeCandidates removes duplicates by normalized download URL, Source+ID
// and normalized subtitle hash. Empty-URL candidates are dropped because they
// cannot be downloaded. Input order is preserved for the surviving entries.
func DedupeCandidates(candidates []Candidate) []Candidate {
	if len(candidates) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(candidates)*2)
	out := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		urlKey := normalizeCandidateURL(c.DownloadURL)
		if urlKey == "" {
			continue
		}
		keys := make([]string, 0, 3)
		keys = append(keys, "url:"+urlKey)
		if source := strings.ToLower(strings.TrimSpace(c.Source)); source != "" {
			if id := strings.ToLower(strings.TrimSpace(c.ID)); id != "" {
				keys = append(keys, "id:"+source+"|"+id)
			}
		} else if id := strings.ToLower(strings.TrimSpace(c.ID)); id != "" {
			keys = append(keys, "id:"+id)
		}
		if hash := normalizeHashValue(c.Hash); hash != "" {
			keys = append(keys, "hash:"+hash)
		}
		duplicate := false
		for _, key := range keys {
			if _, exists := seen[key]; exists {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		for _, key := range keys {
			seen[key] = struct{}{}
		}
		out = append(out, c)
	}
	return out
}

func normalizeCandidateURL(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.TrimRight(value, "/")
	return value
}

func normalizeHashValue(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	value = strings.TrimPrefix(value, "0x")
	return strings.TrimSpace(value)
}

func candidateReleaseText(c Candidate) string {
	if release := strings.TrimSpace(c.ReleaseName); release != "" {
		return release
	}
	return strings.TrimSpace(c.FileName)
}

func releaseSimilarity(queryRelease, candidateRelease string) float64 {
	if queryRelease == "" || candidateRelease == "" {
		return 0
	}
	return ReleaseNameSimilarity(queryRelease, candidateRelease)
}

// ReleaseNameSimilarity computes a deterministic similarity in [0,1] between
// two release names using normalized-token Dice overlap and the Levenshtein
// ratio on normalized strings (whichever is higher). Normalization lowercases,
// folds separators (dots/underscores/brackets) into spaces and keeps unicode
// letters/digits so Cyrillic release names compare correctly as well.
func ReleaseNameSimilarity(a, b string) float64 {
	na := normalizeReleaseName(a)
	nb := normalizeReleaseName(b)
	if na == "" || nb == "" {
		return 0
	}
	if na == nb {
		return 1
	}
	tokensA := strings.Fields(na)
	tokensB := strings.Fields(nb)
	if len(tokensA) == 0 || len(tokensB) == 0 {
		return 0
	}
	return math.Max(tokenDice(tokensA, tokensB), levenshteinRatio(na, nb))
}

func normalizeReleaseName(value string) string {
	var b strings.Builder
	lastSpace := true
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func tokenDice(a, b []string) float64 {
	setA := make(map[string]struct{}, len(a))
	for _, token := range a {
		setA[token] = struct{}{}
	}
	setB := make(map[string]struct{}, len(b))
	shared := 0
	for _, token := range b {
		if _, seen := setB[token]; seen {
			continue
		}
		setB[token] = struct{}{}
		if _, ok := setA[token]; ok {
			shared++
		}
	}
	total := len(setA) + len(setB)
	if total == 0 {
		return 0
	}
	return 2 * float64(shared) / float64(total)
}

// levenshteinRatio returns 1 - distance/maxLen over runes. Inputs are capped
// at 1024 runes to keep the O(n*m) matrix bounded for hostile release names.
func levenshteinRatio(a, b string) float64 {
	ra := []rune(a)
	rb := []rune(b)
	const maxRunes = 1024
	if len(ra) > maxRunes {
		ra = ra[:maxRunes]
	}
	if len(rb) > maxRunes {
		rb = rb[:maxRunes]
	}
	maxLen := len(ra)
	if len(rb) > maxLen {
		maxLen = len(rb)
	}
	if maxLen == 0 {
		return 0
	}
	distance := levenshteinDistance(ra, rb)
	return 1 - float64(distance)/float64(maxLen)
}

func levenshteinDistance(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	previous := make([]int, len(b)+1)
	current := make([]int, len(b)+1)
	for j := 0; j <= len(b); j++ {
		previous[j] = j
	}
	for i := 1; i <= len(a); i++ {
		current[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			current[j] = minInt(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
		}
		previous, current = current, previous
	}
	return previous[len(b)]
}

func minInt(values ...int) int {
	best := values[0]
	for _, v := range values[1:] {
		if v < best {
			best = v
		}
	}
	return best
}

// languagePriorityRank returns a lower-is-better rank: requested language,
// then Russian, then English, then unknown, then other languages.
func languagePriorityRank(lang, preferred string) int {
	code := NormalizeLanguage(lang)
	switch {
	case code != "" && code == preferred:
		return 0
	case code == "ru":
		return 1
	case code == "en":
		return 2
	case code == "" || code == "und":
		return 3
	default:
		return 4
	}
}

// ratingValue normalizes textual or numeric provider ratings into a sortable
// float (good/positive > neutral/not rated > bad).
func ratingValue(raw string) float64 {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return 0
	}
	if parsed, err := strconv.ParseFloat(value, 64); err == nil {
		return parsed
	}
	switch value {
	case "good", "positive", "excellent", "great":
		return 2
	case "ok", "average", "neutral", "not rated":
		return 1
	case "bad", "negative", "poor":
		return -1
	}
	return 0
}
