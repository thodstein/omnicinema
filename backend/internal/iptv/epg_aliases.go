package iptv

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// EPG channel-name normalization and alias matching (ideas from m3u-editor).
// Playlists frequently use names like «Первый канал HD», «Первый (1080p)» or
// «NTV» while XMLTV carries `display-name` «Первый» / «НТВ». Matching order is:
// exact tvg-id, then normalized name + builtin aliases + limited transliteration.

var (
	bracketQualityPattern = regexp.MustCompile(`(?i)[\(\[\{]\s*(?:hd\+?|fhd|uhd|full\s*hd|ultra\s*hd|hdtv|4[кk]|2[кk]|1080[pi]?|720[pi]?|576[pi]?|480[pi]?|sd|hevc|h\.?264|h\.?265|x264|x265|50fps|60fps)\s*[\)\]\}]`)
	trailingQualityToken  = regexp.MustCompile(`(?i)^(?:hd\+?|fhd|uhd|hdtv|4[кk]|1080[pi]?|720[pi]?|576[pi]?|480[pi]?|sd|hevc)$`)
	trailingQualityPair   = regexp.MustCompile(`(?i)^(?:full|ultra)\s+hd$`)
)

// NormalizeChannelName canonicalizes a channel name for EPG alias matching:
// lowercase, ё→е, quality suffixes in parentheses/brackets and trailing
// tokens (HD, FHD, UHD, 4K, 1080p, 720p, HDTV, ...) stripped, punctuation
// replaced by spaces and repeated spaces collapsed.
func NormalizeChannelName(name string) string {
	value := strings.ToLower(strings.TrimSpace(name))
	value = strings.ReplaceAll(value, "ё", "е")
	value = bracketQualityPattern.ReplaceAllString(value, " ")
	var builder strings.Builder
	builder.Grow(len(value))
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
		} else {
			builder.WriteByte(' ')
		}
	}
	fields := strings.Fields(builder.String())
	for len(fields) > 0 {
		n := len(fields)
		if n >= 2 && trailingQualityPair.MatchString(fields[n-2]+" "+fields[n-1]) {
			fields = fields[:n-2]
			continue
		}
		if trailingQualityToken.MatchString(fields[n-1]) {
			fields = fields[:n-1]
			continue
		}
		break
	}
	return strings.Join(fields, " ")
}

// builtinChannelAliases maps an alias spelling (already normalized) to its
// canonical normalized channel name. Both sides are looked up so matching is
// symmetric: «Первый» ↔ «Первый канал», «НТВ» ↔ «NTV» etc.
var builtinChannelAliases = map[string]string{
	// RU federal channels.
	"первый":           "первый канал",
	"1 канал":          "первый канал",
	"channel one":      "первый канал",
	"россия":           "россия 1",
	"russia 1":         "россия 1",
	"вести 24":         "россия 24",
	"russia 24":        "россия 24",
	"ntv":              "нтв",
	"tnt":              "тнт",
	"sts":              "стс",
	"рен":              "рен тв",
	"ren":              "рен тв",
	"ren tv":           "рен тв",
	"пятый":            "пятый канал",
	"5 канал":          "пятый канал",
	"твц":              "тв центр",
	"tv centr":         "тв центр",
	"karusel":          "карусель",
	"матч тв":          "матч",
	"match tv":         "матч",
	"match":            "матч",
	"матч футбол":      "матч футбол 1",
	"domashniy":        "домашний",
	"телеканал звезда": "звезда",
	"che":              "че",
	"muz tv":           "муз тв",
	"россия к":         "культура",
	"россия культура":  "культура",
	"russia k":         "культура",
	"kultura":          "культура",
	"наука 2 0":        "наука",
	"istoriya":         "история",
	"тв3":              "тв 3",
	"тв 3":             "тв 3",
	"2x2":              "2х2",
	"rbk":              "рбк",
	"mir":              "мир",
	"тнт4":             "тнт4",
	"tnt4":             "тнт4",
	// International channels often present in RU playlists/EPG.
	"дискавери":                   "discovery",
	"discovery channel":           "discovery",
	"nat geo":                     "national geographic",
	"national geographic channel": "national geographic",
	"энимал плэнет":               "animal planet",
	"картун нетворк":              "cartoon network",
	"cartoon network":             "cartoon network",
	"никелодион":                  "nickelodeon",
	"евроньюс":                    "euronews",
	"евро ньюс":                   "euronews",
	"tv 1000":                     "tv1000",
	"viasat history":              "viasat history",
	"tlc":                         "tlc",
}

var cyrillicTranslit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ж': "zh",
	'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n",
	'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f",
	'х': "h", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "sch", 'ъ': "",
	'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya", 'ё': "e",
}

// transliterateCyrillic converts a normalized (lowercase, ё→е) string to
// Latin for limited fallback matching. Latin characters pass through.
func transliterateCyrillic(value string) string {
	var builder strings.Builder
	builder.Grow(len(value))
	for _, r := range value {
		if mapped, ok := cyrillicTranslit[r]; ok {
			builder.WriteString(mapped)
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

func canonicalAliasKey(normalized string) string {
	if canonical, ok := builtinChannelAliases[normalized]; ok {
		return canonical
	}
	return normalized
}

// channelNameKeys returns the set of normalized lookup keys for a channel or
// EPG display name: normalized name, its canonical alias, and limited Latin
// transliterations of both.
func channelNameKeys(name string) []string {
	normalized := NormalizeChannelName(name)
	if normalized == "" {
		return nil
	}
	keys := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(key string) {
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		keys = append(keys, key)
	}
	add(normalized)
	canonical := canonicalAliasKey(normalized)
	add(canonical)
	add(transliterateCyrillic(normalized))
	add(transliterateCyrillic(canonical))
	return keys
}

// epgIndex resolves channels to XMLTV channel ids: exact/epg-id first, then
// normalized name/alias keys. Built once per EPG application so matching over
// thousands of channels stays linear-ish.
type epgIndex struct {
	data     *epgDataset
	lowerIDs map[string]string
	nameKeys map[string]string
}

func newEPGIndex(data *epgDataset) *epgIndex {
	idx := &epgIndex{data: data, lowerIDs: make(map[string]string, len(data.Programs)), nameKeys: make(map[string]string)}
	ids := make([]string, 0, len(data.Programs))
	for id := range data.Programs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		if _, exists := idx.lowerIDs[lower]; !exists {
			idx.lowerIDs[lower] = id
		}
	}
	// Display names take priority over EPG-id-derived keys.
	nameIDSet := map[string]bool{}
	for id := range data.Names {
		if len(data.Programs[id]) > 0 {
			nameIDSet[id] = true
		}
	}
	sortedNameIDs := make([]string, 0, len(nameIDSet))
	for id := range nameIDSet {
		sortedNameIDs = append(sortedNameIDs, id)
	}
	sort.Strings(sortedNameIDs)
	register := func(id, name string) {
		if len(data.Programs[id]) == 0 {
			return
		}
		for _, key := range channelNameKeys(name) {
			if _, exists := idx.nameKeys[key]; !exists {
				idx.nameKeys[key] = id
			}
		}
	}
	for _, id := range sortedNameIDs {
		for _, name := range data.Names[id] {
			register(id, name)
		}
	}
	// Fallback for XMLTV feeds without channel display names: allow matching
	// normalized channel name against the normalized EPG channel id.
	for _, id := range ids {
		register(id, id)
	}
	return idx
}

// lookup returns the matched EPG channel id and its programmes. Exact tvg-id
// (case-insensitive) wins over name/alias matching.
func (idx *epgIndex) lookup(ch Channel) (string, []Program) {
	if idx == nil || idx.data == nil {
		return "", nil
	}
	if id := strings.TrimSpace(ch.EPGID); id != "" {
		if programs := idx.data.Programs[id]; len(programs) > 0 {
			return id, programs
		}
		if mapped, ok := idx.lowerIDs[strings.ToLower(id)]; ok {
			if programs := idx.data.Programs[mapped]; len(programs) > 0 {
				return mapped, programs
			}
		}
	}
	for _, key := range channelNameKeys(ch.Name) {
		id, ok := idx.nameKeys[key]
		if !ok {
			continue
		}
		if programs := idx.data.Programs[id]; len(programs) > 0 {
			return id, programs
		}
	}
	return "", nil
}
