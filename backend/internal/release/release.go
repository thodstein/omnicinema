// Package release parses torrent/file release names into structured stream
// attributes: quality, codec, voice studio, Russian subtitles, season/episode,
// plus Anitomy-style attributes (fansub/release group, CRC32, source, audio,
// container, episode ranges, release version, batch/complete/end flags,
// uncensored marker).
//
// Идеи и тест-кейсы разбора: erengy/anitomy (MPL-2.0), nssteinbrenner/anitogo
// Реализация написана самостоятельно на Go; исходный код Anitomy не копировался.
package release

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Info is the structured result of parsing a release name.
//
// Existing fields (semantics preserved from the original parser):
//   - Quality: "4K_DV", "4K_HDR", "4K", "1080p", "720p", "SD" or "Auto".
//   - Codec: "HEVC", "AVC", "AV1" or "".
//   - VoiceStudio: canonical studio from the known list (first match wins).
//   - HasRUSubs: Russian subtitle marker ("Rus Sub", "субтитры", ...).
//   - Season, Episode: int season/episode (SxxExx, "сезон", "эпизод"/"серия").
//
// Added fields (Anitomy-style):
//   - Resolution: raw resolution token: "2160p", "1080p", "720p", "1080i",
//     "480p", "4K" (from 4K/UHD) or dimensions "1280x720".
//   - Fansub: leading bracketed fansub/group: "[TaigaSubs] Title..." → "TaigaSubs".
//   - Group: release group after a dash ("...x264-ESiR" → "ESiR",
//     "..._-_THORA" → "THORA") or a trailing bracket tag ("[niizk]" → "niizk").
//   - CRC32: 8-hex checksum in brackets/parentheses, upper-cased ("ABCD1234").
//   - Source: canonical source: "BD", "BDRip", "DVD", "HDTV", "WEB-DL",
//     "WEBRip", "WEB", "TV" (or "").
//   - Audio: earliest audio codec token: "FLAC", "AAC", "AC3", "EAC3", "DTS",
//     "TrueHD", "Opus", "MP3", "Vorbis", "OGG", "PCM" (or "").
//   - Container: media container from the file extension: "mkv", "mp4",
//     "avi", "ts", "webm", "mov", "wmv", "flv", "rmvb", "mpg", "mpeg",
//     "ogm", "vob", "3gp" (archives 7z/zip/rar leave it empty).
//   - Batch: explicit "Batch"/"Collection" token, episode range or episode list.
//   - EpisodeRangeStart, EpisodeRangeEnd: inclusive bounds of an episode range
//     ("01-12", "01~12", "S01E01-E03") or episode list ("01+02").
//   - Version: release version from vN (e.g. "01v2" → 2); 0 if absent or v0.
//   - Uncensored: "Uncensored" / "без цензуры" marker.
//   - Complete: explicit "Complete" token.
//   - End: explicit "END" marker (final episode).
type Info struct {
	Quality     string
	Codec       string
	VoiceStudio string
	HasRUSubs   bool
	Season      int
	Episode     int

	Resolution        string
	Fansub            string
	Group             string
	CRC32             string
	Source            string
	Audio             string
	Container         string
	Batch             bool
	EpisodeRangeStart int
	EpisodeRangeEnd   int
	Version           int
	Uncensored        bool
	Complete          bool
	End               bool
}

var (
	reDV     = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(dv|dolby[ ._-]?vision)(?:[^a-z0-9]|$)`)
	reHDR    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(hdr|hdr10|hdr10\+)(?:[^a-z0-9]|$)`)
	re2160   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(2160p|4k|uhd)(?:[^a-z0-9]|$)`)
	re1080   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])1080p(?:[^a-z0-9]|$)`)
	re720    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])720p(?:[^a-z0-9]|$)`)
	reSD     = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(480p|576p|dvdrip|dvdscr|hdtvrip|webrip[ ._-]?sd)(?:[^a-z0-9]|$)`)
	reHEVC   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(hevc|h[ .]?265|x265)(?:[^a-z0-9]|$)`)
	reAVC    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(avc|h[ .]?264|x264)(?:[^a-z0-9]|$)`)
	reAV1    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])av1(?:[^a-z0-9]|$)`)
	reSxxExx = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,2})[ ._-]?e(\d{1,3})(?:[^a-z0-9]|$)`)
	reSeason = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:сезон|season)[ ._-]?(\d{1,2})(?:[^a-z0-9]|$)`)
	reEp     = regexp.MustCompile(`(?i)(?:^|[^a-zа-я0-9])(?:эпизод|episode|ep|сери[яию])[ ._-]?(\d{1,3})(?:[^a-zа-я0-9]|$)`)
	reRUSubs = regexp.MustCompile(`(?i)(?:^|[^a-zа-я0-9])(rus[ ._-]?(?:eng[ ._-]?)?sub(?:s|titles)?|ru[ ._-]?sub|русск\p{L}*[ ._-]?субтитр\p{L}*|субтитр\p{L}*)(?:[^a-zа-я0-9]|$)`)
)

// Extended parser regexes (new fields only; existing fields keep the original
// regexes above to preserve their exact output).
var (
	reResolutionPI      = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(\d{3,4})([pi])(?:[^a-z0-9]|$)`)
	reResolution4K      = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:4k|uhd)(?:[^a-z0-9]|$)`)
	reResolutionDim     = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(\d{3,4})[x×х](\d{3,4})(?:[^a-z0-9]|$)`)
	reVersion           = regexp.MustCompile(`(?i)(?:^|[^a-z])v(\d{1,2})(?:[^a-z0-9]|$)`)
	reSeasonShort       = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,2})(?:[^a-z0-9]|$)`)
	reSeasonSaison      = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])saison[ ._-]?(\d{1,2})(?:[^a-z0-9]|$)`)
	reSxE               = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(\d{1,2})x(\d{1,2})(?:[^a-z0-9]|$)`)
	reSxxExxFallback    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,2})[ ._-]?e(\d{1,4})(?:v\d{1,2})?(?:[^a-z0-9]|$)`)
	reSxxExxRange       = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s(\d{1,2})[ ._-]?e(\d{1,3})[ ._-]?[-~–—][ ._-]?(?:s(\d{1,2})[ ._-]?)?e?(\d{1,3})(?:v\d{1,2})?(?:[^a-z0-9]|$)`)
	reEpLoose           = regexp.MustCompile(`(?i)(?:^|[^a-zа-яё0-9])(?:episode|эпизод|ep)[ ._-]*(\d{1,3})(?:v\d{1,2})?(?:[^a-zа-яё0-9]|$)`)
	reUncensored        = regexp.MustCompile(`(?i)(?:^|[^a-zа-яё0-9])(?:uncensored|без[ ._-]?цензуры)(?:[^a-zа-яё0-9]|$)`)
	reComplete          = regexp.MustCompile(`(?i)(?:^|[^a-zа-яё0-9])complete(?:[^a-zа-яё0-9]|$)`)
	reBatch             = regexp.MustCompile(`(?i)(?:^|[^a-zа-яё0-9])(?:batch|collection)(?:[^a-zа-яё0-9]|$)`)
	reEnd               = regexp.MustCompile(`(?i)(?:^|[^a-zа-яё0-9])end(?:[^a-zа-яё0-9]|$)`)
	reContainerExt      = regexp.MustCompile(`(?i)^(mkv|mp4|avi|ts|webm|mov|wmv|flv|rmvb|mpg|mpeg|m2ts|ogm|vob|3gp|m4v|7z|zip|rar)$`)
	reCRCValue          = regexp.MustCompile(`^[0-9A-Fa-f]{8}$`)
	reCRCBare           = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([0-9a-f]{8})(?:[^a-z0-9]|$)`)
	reXviD              = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:xvid|divx\d*)(?:[^a-z0-9]|$)`)
	reBitDepth          = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])\d+[ ._-]?bits?(?:[^a-z0-9]|$)`)
	reFPS               = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])\d+fps(?:[^a-z0-9]|$)`)
	reHi10P             = regexp.MustCompile(`(?i)^hi\d+p?$`)
	reHxCodec           = regexp.MustCompile(`(?i)^(?:h|x)(?:264|265)$`)
	reChannelCount      = regexp.MustCompile(`^\d+ch$`)
	reCodecDivx         = regexp.MustCompile(`(?i)^divx\d*$`)
	reRangeAtom         = regexp.MustCompile(`^#?(\d{1,3})(?:[vV]\d{1,2})?[-~](\d{1,3})(?:[vV]\d{1,2})?$`)
	reListAtom          = regexp.MustCompile(`^#?(\d{1,3})(?:\+\d{1,3})+$`)
	reEpisodeToken      = regexp.MustCompile(`(?i)^(?:ex|sp|ova|oad|op|ed)?#?(\d{1,3})(?:[vV](\d{1,2}))?([a-eA-E])?$`)
	reEpisodeLikeAtom   = regexp.MustCompile(`(?i)^(?:s\d{1,2}[ ._-]?e\d{1,3}(?:[-~](?:s\d{1,2}[ ._-]?)?e?\d{1,3})?|s\d{1,2}|ep?\d{1,4}|\d{1,3}[vV]\d{1,2}[a-e]?|#?\d{1,3}(?:v\d{1,2})?[-~+]\d{1,3}(?:v\d{1,2})?(?:\+\d{1,3})?)$`)
	reResolutionToken   = regexp.MustCompile(`(?i)^\d{3,4}[pi]$`)
	reResolutionDimOnly = regexp.MustCompile(`(?i)^\d{3,4}[x×х]\d{3,4}$`)
	reSeasonToken       = regexp.MustCompile(`(?i)^s\d{1,2}$`)
	reVersionToken      = regexp.MustCompile(`(?i)^v\d{1,2}$`)
	reNumericToken      = regexp.MustCompile(`^\d+$`)
	reRegionCode        = regexp.MustCompile(`(?i)^r\d$`)
	reEpisodeLiteral    = regexp.MustCompile(`(?i)^(?:episode|эпизод|ep|серия|серии|серию)$`)
	reSubtitlesTrailing = regexp.MustCompile(`(?i)^(?:softsubs?|hardsubs?|subs?|subtitles?)$`)
)

type studioPattern struct {
	name    string
	pattern *regexp.Regexp
}

var studios = []studioPattern{
	{"Кубик в Кубе", regexp.MustCompile(`(?i)кубик[ ._-]?в[ ._-]?кубе|kubik[ ._-]?v[ ._-]?kube`)},
	{"Sony Sci-Fi", regexp.MustCompile(`(?i)sony[ ._-]?sci[ ._-]?fi`)},
	{"AniLibria", regexp.MustCompile(`(?i)anilibria`)},
	{"AniDUB", regexp.MustCompile(`(?i)anidub`)},
	{"LostFilm", regexp.MustCompile(`(?i)lostfilm`)},
	{"HDrezka", regexp.MustCompile(`(?i)hdrezka|rezka`)},
	{"TVShows", regexp.MustCompile(`(?i)tvshows`)},
	{"Дубляж", regexp.MustCompile(`(?i)(?:^|[^a-zа-я0-9])(дубляж|дублированный|dub(?:bed)?)(?:[^a-zа-я0-9]|$)`)},
}

// Parse extracts stream attributes from a release or file name.
func Parse(name string) Info {
	var info Info
	switch {
	case re2160.MatchString(name) && reDV.MatchString(name):
		info.Quality = "4K_DV"
	case re2160.MatchString(name) && reHDR.MatchString(name):
		info.Quality = "4K_HDR"
	case re2160.MatchString(name):
		info.Quality = "4K"
	case re1080.MatchString(name):
		info.Quality = "1080p"
	case re720.MatchString(name):
		info.Quality = "720p"
	case reSD.MatchString(name):
		info.Quality = "SD"
	default:
		info.Quality = "Auto"
	}

	switch {
	case reHEVC.MatchString(name):
		info.Codec = "HEVC"
	case reAVC.MatchString(name):
		info.Codec = "AVC"
	case reAV1.MatchString(name):
		info.Codec = "AV1"
	}

	for _, studio := range studios {
		if studio.pattern.MatchString(name) {
			info.VoiceStudio = studio.name
			break
		}
	}
	info.HasRUSubs = reRUSubs.MatchString(name)

	if m := reSxxExx.FindStringSubmatch(name); len(m) == 3 {
		info.Season, _ = strconv.Atoi(m[1])
		info.Episode, _ = strconv.Atoi(m[2])
	} else {
		if m := reSeason.FindStringSubmatch(name); len(m) == 2 {
			info.Season, _ = strconv.Atoi(m[1])
		}
		if m := reEp.FindStringSubmatch(name); len(m) == 2 {
			info.Episode, _ = strconv.Atoi(m[1])
		}
	}

	trimmed := strings.TrimSpace(name)
	base := trimmed
	container := ""
	if dot := strings.LastIndexByte(trimmed, '.'); dot > 0 && dot < len(trimmed)-1 {
		ext := strings.TrimSpace(trimmed[dot+1:])
		if reContainerExt.MatchString(ext) {
			base = strings.TrimSpace(trimmed[:dot])
			container = normalizeContainer(ext)
		}
	}

	info.Container = container
	info.Resolution = parseResolution(base)
	info.Source = parseSource(base)
	info.Audio = earliestKey(base, audioPatterns)
	info.Version = parseVersion(base)
	info.Uncensored = reUncensored.MatchString(base)
	info.Complete = reComplete.MatchString(base)
	info.End = reEnd.MatchString(base)
	info.Batch = reBatch.MatchString(base)

	scan := scanName(base)
	info.Fansub, _ = parseFansub(base, scan.brackets)
	info.CRC32 = parseCRC(base, scan.brackets)
	items := buildTopItems(scan)
	info.Group = parseGroup(items, leadingBracketIdx(base, scan.brackets))

	parseSeasonEpisodeExtras(&info, base, scan.atoms)
	return info
}

// NormalizeStudio canonicalizes a studio name for Dub_Match comparisons.
func NormalizeStudio(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(name)), " "))
}

// ---------------------------------------------------------------------------
// Source / audio token tables
// ---------------------------------------------------------------------------

type keyPattern struct {
	re    *regexp.Regexp
	value string
}

// Strong source tokens take priority over weak media-type words ("WEB", "TV")
// regardless of position, so "Code_Geass_R2_TV_[...][HDTV]" yields HDTV and
// "[TV-J] ... [BD ...]" yields BD.
var strongSourcePatterns = []keyPattern{
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])web[ ._-]?dl(?:[^a-z0-9]|$)`), "WEB-DL"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])web[ ._-]?rip(?:[^a-z0-9]|$)`), "WEBRip"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])bdrip(?:[^a-z0-9]|$)`), "BDRip"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:bdremux|blu-?ray|bd)(?:[^a-z0-9]|$)`), "BD"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:dvdrip|dvdscr|dvd)(?:[^a-z0-9]|$)`), "DVD"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:hdtvrip|hdtv)(?:[^a-z0-9]|$)`), "HDTV"},
}

var (
	reSourceWeb = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])web(?:[^a-z0-9]|$)`)
	reSourceTV  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])tv(?:[^a-z0-9]|$)`)
)

func parseSource(base string) string {
	if v := earliestKey(base, strongSourcePatterns); v != "" {
		return v
	}
	if reSourceWeb.MatchString(base) {
		return "WEB"
	}
	if reSourceTV.MatchString(base) {
		return "TV"
	}
	return ""
}

var audioPatterns = []keyPattern{
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])flac(?:x\d+)?(?:[^a-z]|$)`), "FLAC"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])aac(?:x\d+)?(?:[^a-z]|$)`), "AAC"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])ac-?3(?:[^a-z]|$)`), "AC3"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:eac-?3|ddp)(?:[^a-z]|$)`), "EAC3"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])dts(?:[^a-z]|$)`), "DTS"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])truehd(?:[^a-z]|$)`), "TrueHD"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])opus(?:[^a-z]|$)`), "Opus"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])mp3(?:[^a-z]|$)`), "MP3"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])vorbis(?:[^a-z]|$)`), "Vorbis"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])ogg(?:[^a-z]|$)`), "OGG"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])lpcm(?:[^a-z]|$)`), "PCM"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])pcm(?:[^a-z]|$)`), "PCM"},
	{regexp.MustCompile(`(?i)(?:^|[^a-z0-9])dd(?:[ .]?[257][ .]?[01])?(?:[^a-z]|$)`), "AC3"},
}

func earliestKey(s string, pats []keyPattern) string {
	bestIdx, bestLen := -1, 0
	best := ""
	for _, p := range pats {
		loc := p.re.FindStringIndex(s)
		if loc == nil {
			continue
		}
		l := loc[1] - loc[0]
		if bestIdx < 0 || loc[0] < bestIdx || (loc[0] == bestIdx && l > bestLen) {
			bestIdx, bestLen, best = loc[0], l, p.value
		}
	}
	return best
}

func normalizeContainer(ext string) string {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case "mkv", "mp4", "avi", "ts", "webm", "mov", "wmv", "flv", "rmvb", "mpg", "mpeg", "ogm", "vob", "3gp":
		return strings.ToLower(strings.TrimSpace(ext))
	case "m2ts":
		return "ts"
	case "m4v":
		return "mp4"
	default:
		return ""
	}
}

func parseResolution(base string) string {
	if m := reResolutionPI.FindStringSubmatch(base); len(m) == 3 {
		return m[1] + strings.ToLower(m[2])
	}
	if reResolution4K.MatchString(base) {
		return "4K"
	}
	if m := reResolutionDim.FindStringSubmatch(base); len(m) == 3 {
		return m[1] + "x" + m[2]
	}
	return ""
}

func parseVersion(base string) int {
	best := 0
	for _, m := range reVersion.FindAllStringSubmatch(base, -1) {
		if len(m) != 2 {
			continue
		}
		if n, err := strconv.Atoi(m[1]); err == nil && n > best {
			best = n
		}
	}
	return best
}

// ---------------------------------------------------------------------------
// Tokenizer: splits a name into plain atoms and bracket tokens
// ---------------------------------------------------------------------------

type atom struct {
	text    string
	sep     rune
	bracket bool
	start   int
}

type bracketToken struct {
	content string
	open    rune
	start   int
	end     int
}

type scanResult struct {
	atoms    []atom
	brackets []bracketToken
}

var bracketOpens = map[rune]rune{
	'[': ']',
	'(': ')',
	'{': '}',
	'【': '】',
	'（': '）',
	'「': '」',
	'『': '』',
}

var innerBracketDelims = map[rune]bool{
	'[': true, ']': true, '(': true, ')': true, '{': true, '}': true,
	'【': true, '】': true, '（': true, '）': true, '「': true, '」': true, '『': true, '』': true,
}

func isAtomDelim(r rune) bool {
	return unicode.IsSpace(r) || r == '_' || r == '.' || r == ','
}

func normalizeDash(r rune) rune {
	switch r {
	case '–', '—', '‒', '−':
		return '-'
	}
	return r
}

func scanName(s string) scanResult {
	runes := []rune(s)
	var res scanResult
	pendingSep := rune(0)
	i := 0
	for i < len(runes) {
		r := normalizeDash(runes[i])
		if closeR, ok := bracketOpens[r]; ok {
			j := i + 1
			for j < len(runes) && normalizeDash(runes[j]) != closeR {
				j++
			}
			if j >= len(runes) {
				pendingSep = r
				i++
				continue
			}
			res.brackets = append(res.brackets, bracketToken{
				content: string(runes[i+1 : j]),
				open:    r,
				start:   i,
				end:     j + 1,
			})
			innerPending := r
			k := i + 1
			for k < j {
				rr := normalizeDash(runes[k])
				if isAtomDelim(rr) || innerBracketDelims[rr] {
					innerPending = rr
					k++
					continue
				}
				start := k
				var b strings.Builder
				for k < j {
					rr = normalizeDash(runes[k])
					if isAtomDelim(rr) || innerBracketDelims[rr] {
						break
					}
					b.WriteRune(rr)
					k++
				}
				res.atoms = append(res.atoms, atom{text: b.String(), sep: innerPending, bracket: true, start: start})
				innerPending = 0
			}
			pendingSep = closeR
			i = j + 1
			continue
		}
		if isAtomDelim(r) {
			pendingSep = r
			i++
			continue
		}
		start := i
		var b strings.Builder
		for i < len(runes) {
			rr := normalizeDash(runes[i])
			if isAtomDelim(rr) {
				break
			}
			if _, ok := bracketOpens[rr]; ok {
				break
			}
			b.WriteRune(rr)
			i++
		}
		res.atoms = append(res.atoms, atom{text: b.String(), sep: pendingSep, bracket: false, start: start})
		pendingSep = 0
	}
	return res
}

type topItem struct {
	bracket    bool
	text       string
	content    string
	open       rune
	start      int
	sep        rune
	bracketIdx int
}

func buildTopItems(scan scanResult) []topItem {
	items := make([]topItem, 0, len(scan.atoms)+len(scan.brackets))
	for _, a := range scan.atoms {
		if a.bracket {
			continue
		}
		items = append(items, topItem{text: a.text, start: a.start, sep: a.sep, bracketIdx: -1})
	}
	for i, b := range scan.brackets {
		items = append(items, topItem{bracket: true, content: b.content, open: b.open, start: b.start, bracketIdx: i})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].start < items[j].start })
	return items
}

// ---------------------------------------------------------------------------
// Fansub, CRC32, Group extraction
// ---------------------------------------------------------------------------

func splitBracketTokens(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		if unicode.IsSpace(r) {
			return true
		}
		switch r {
		case '_', '.', ',', '/', '+', '&', '-', '(', ')', '[', ']', '{', '}', '【', '】', '（', '）', '「', '」', '『', '』', ':', ';', '\'', '\u2019', '"', '!', '?', '•', '´', '`', '#', '@', '★', '☆':
			return true
		}
		return false
	})
}

var technicalWords = map[string]bool{
	"bd": true, "blu": true, "ray": true, "bluray": true, "bdrip": true, "bdremux": true,
	"dvd": true, "dvdrip": true, "dvdscr": true, "hdtv": true, "hdtvrip": true,
	"web": true, "dl": true, "webrip": true, "webdl": true, "tv": true, "remux": true,
	"hd": true, "sd": true, "fhd": true, "qhd": true, "uhd": true, "4k": true,
	"hevc": true, "avc": true, "av1": true, "xvid": true, "h264": true, "h265": true,
	"x264": true, "x265": true,
	"flac": true, "aac": true, "ac3": true, "eac3": true, "dts": true, "truehd": true,
	"opus": true, "mp3": true, "ogg": true, "vorbis": true, "pcm": true, "lpcm": true,
	"dd": true, "ddp": true, "dd2": true, "dd5": true, "es": true, "ma": true,
	"sub": true, "subs": true, "subtitle": true, "subtitles": true, "softsub": true,
	"softsubs": true, "hardsub": true, "hardsubs": true, "rus": true, "russian": true,
	"ru": true, "eng": true, "english": true, "en": true, "jpn": true, "japanese": true,
	"jap": true, "jp": true, "fr": true, "fra": true, "fre": true, "french": true,
	"ger": true, "deu": true, "de": true, "spa": true, "it": true, "ita": true, "por": true,
	"pt": true, "br": true, "chi": true, "chs": true, "cht": true, "ch": true, "cn": true,
	"big5": true, "gb": true, "kor": true, "ko": true, "swe": true, "nor": true, "dan": true,
	"fin": true, "pol": true, "cze": true, "hun": true, "tur": true, "ukr": true, "uk": true,
	"multi": true, "dual": true, "dualaudio": true, "audio": true, "vostfr": true,
	"vost": true, "vf": true, "vo": true, "raw": true, "raws": true,
	"end": true, "final": true, "batch": true, "complete": true, "uncensored": true,
	"censored": true, "director": true, "cut": true, "version": true, "remaster": true,
	"remastered": true, "fixed": true, "fix": true, "patch": true, "repack": true,
	"proper": true, "internal": true, "limited": true, "edition": true, "bonus": true,
	"extra": true, "extras": true, "menu": true, "creditless": true, "clean": true,
	"chap": true, "chapters": true, "chapter": true, "encoded": true, "encode": true,
	"encoder": true, "by": true, "rip": true, "bits": true, "bit": true, "bpp": true,
	"season": true, "saison": true, "сезон": true, "episode": true, "эпизод": true,
	"ep": true, "серия": true, "серии": true, "серию": true, "vol": true, "volume": true,
	"part": true, "disc": true, "disk": true, "cd": true, "preview": true, "trailer": true,
	"teaser": true, "pv": true, "cm": true, "nc": true, "op": true, "ed": true,
	"ova": true, "oad": true, "ona": true, "movie": true, "special": true, "specials": true,
	"hdr": true, "hdr10": true, "dv": true, "dolby": true, "vision": true,
	"mkv": true, "mp4": true, "avi": true, "ts": true, "webm": true, "mov": true,
	"wmv": true, "flv": true, "rmvb": true, "mpg": true, "mpeg": true, "ogm": true,
	"vob": true, "3gp": true, "7z": true, "zip": true, "rar": true,
	"hi10": true, "hi10p": true, "10bit": true, "8bit": true, "da": true,
	"ver": true, "vos": true, "atmos": true,
	"繁体": true, "简体": true, "繁體": true, "簡體": true, "中字": true, "双语": true, "雙語": true,
	"日文": true, "中文": true, "字幕": true,
}

func isTechnicalToken(tok string) bool {
	t := strings.ToLower(strings.TrimSpace(tok))
	if t == "" {
		return true
	}
	if reNumericToken.MatchString(t) {
		return true
	}
	if reVersionToken.MatchString(t) || reSeasonToken.MatchString(t) || reRegionCode.MatchString(t) {
		return true
	}
	if reHi10P.MatchString(t) || reHxCodec.MatchString(t) || reCodecDivx.MatchString(t) || reChannelCount.MatchString(t) {
		return true
	}
	if reResolutionToken.MatchString(t) || reResolutionDimOnly.MatchString(t) || reResolution4K.MatchString(t) {
		return true
	}
	if reBitDepth.MatchString(t) || reFPS.MatchString(t) || reCRCValue.MatchString(t) {
		return true
	}
	if isEpisodeLikeAtom(t) {
		return true
	}
	if isNeutralTagToken(t) {
		return true
	}
	for _, p := range audioPatterns {
		if p.re.MatchString(t) {
			return true
		}
	}
	if parseSource(t) != "" {
		return true
	}
	return technicalWords[t]
}

func isNeutralTagToken(t string) bool {
	if technicalWords[t] {
		return true
	}
	if reSubtitlesTrailing.MatchString(t) || reEpisodeLiteral.MatchString(t) {
		return true
	}
	return false
}

func isTechnicalContent(s string) bool {
	c := strings.TrimSpace(s)
	if c == "" || reCRCValue.MatchString(c) {
		return true
	}
	if reResolutionPI.MatchString(c) || reResolution4K.MatchString(c) || reResolutionDim.MatchString(c) {
		return true
	}
	if reHEVC.MatchString(c) || reAVC.MatchString(c) || reAV1.MatchString(c) || reXviD.MatchString(c) {
		return true
	}
	if reBitDepth.MatchString(c) || reFPS.MatchString(c) {
		return true
	}
	if reVersion.MatchString(c) {
		return true
	}
	if parseSource(c) != "" {
		return true
	}
	for _, p := range audioPatterns {
		if p.re.MatchString(c) {
			return true
		}
	}
	for _, tok := range splitBracketTokens(c) {
		if isTechnicalToken(tok) {
			return true
		}
	}
	return false
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func allTokensTechnical(s string) bool {
	tokens := splitBracketTokens(s)
	if len(tokens) == 0 {
		return true
	}
	for _, tok := range tokens {
		if !isTechnicalToken(tok) {
			return false
		}
	}
	return true
}

var groupStopwords = map[string]bool{
	"pv": true, "sp": true, "ova": true, "oad": true, "ona": true, "movie": true,
	"film": true, "special": true, "specials": true, "preview": true, "trailer": true,
	"teaser": true, "cm": true, "op": true, "ed": true, "nc": true, "end": true,
	"final": true, "batch": true, "complete": true, "uncensored": true, "director": true,
	"cut": true, "remaster": true, "remastered": true, "fixed": true, "fix": true,
	"patch": true, "repack": true, "proper": true, "internal": true, "limited": true,
	"edition": true, "bonus": true, "extra": true, "extras": true, "menu": true,
	"creditless": true, "clean": true, "sub": true, "subs": true, "vostfr": true,
	"multi": true, "dual": true, "audio": true, "raw": true, "raws": true,
	"episode": true, "season": true, "vol": true, "volume": true, "part": true,
	"disc": true, "disk": true, "cd": true, "tv": true, "bd": true, "dvd": true,
	"hd": true, "sd": true, "vd": true, "dv": true, "hi10p": true, "hi10": true,
}

func validGroupName(s string) string {
	g := strings.TrimSpace(s)
	if g == "" {
		return ""
	}
	g = strings.Trim(g, "_- ")
	if g == "" {
		return ""
	}
	if reCRCValue.MatchString(g) {
		return ""
	}
	n := len([]rune(g))
	if n < 2 || n > 64 {
		return ""
	}
	if !hasLetter(g) {
		return ""
	}
	lower := strings.ToLower(g)
	if groupStopwords[lower] {
		return ""
	}
	if allTokensTechnical(g) {
		return ""
	}
	return g
}

func isEpisodeLikeAtom(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" {
		return false
	}
	if reEpisodeLikeAtom.MatchString(t) {
		return true
	}
	if _, _, ok := parseRangeAtom(t); ok {
		return true
	}
	if _, _, ok := parseListAtom(t); ok {
		return true
	}
	return false
}

func scanPrefixOnlySpaces(base string, start int) bool {
	runes := []rune(base)
	if start < 0 || start > len(runes) {
		return false
	}
	return strings.TrimSpace(string(runes[:start])) == ""
}

func leadingBracketIdx(base string, brackets []bracketToken) int {
	if len(brackets) == 0 {
		return -1
	}
	b := brackets[0]
	if b.open != '[' && b.open != '【' && b.open != '『' {
		return -1
	}
	if !scanPrefixOnlySpaces(base, b.start) {
		return -1
	}
	return 0
}

func parseFansub(base string, brackets []bracketToken) (string, int) {
	idx := leadingBracketIdx(base, brackets)
	if idx < 0 {
		return "", -1
	}
	b := brackets[idx]
	content := strings.TrimSpace(b.content)
	if b.open == '[' {
		for strings.HasPrefix(content, "[") {
			content = strings.TrimPrefix(content, "[")
		}
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return "", -1
	}
	if reCRCValue.MatchString(content) {
		return "", -1
	}
	if !hasLetter(content) {
		return "", -1
	}
	// A leading bracket with many words is usually a bracketed title, not a fansub.
	if len(strings.Fields(content)) > 4 {
		return "", -1
	}
	if leadingBracketTechnical(content) {
		toks := splitBracketTokens(content)
		if len(toks) == 1 && leadingLangTags[strings.ToLower(toks[0])] && !leadingRawTechnical(content) {
			return content, idx
		}
		return "", -1
	}
	return content, idx
}

var leadingLangTags = map[string]bool{
	"ch": true, "gb": true, "ru": true, "en": true, "eng": true, "jpn": true, "jp": true,
}

func leadingRawTechnical(content string) bool {
	c := strings.TrimSpace(content)
	return reCRCValue.MatchString(c) || reResolutionPI.MatchString(c) || reResolution4K.MatchString(c) ||
		reResolutionDim.MatchString(c) || reHEVC.MatchString(c) || reAVC.MatchString(c) || reAV1.MatchString(c) ||
		reXviD.MatchString(c) || reBitDepth.MatchString(c) || reFPS.MatchString(c) || reVersion.MatchString(c) ||
		isEpisodeLikeAtom(c)
}

func leadingBracketTechnical(content string) bool {
	if leadingRawTechnical(content) {
		return true
	}
	return allTokensTechnical(content)
}

func parseCRC(base string, brackets []bracketToken) string {
	for _, b := range brackets {
		c := strings.TrimSpace(b.content)
		if reCRCValue.MatchString(c) {
			return strings.ToUpper(c)
		}
	}
	// Some releases place the checksum outside brackets (e.g. "..._-_E83AD672.mkv").
	for _, m := range reCRCBare.FindAllStringSubmatch(base, -1) {
		if len(m) != 2 {
			continue
		}
		tok := m[1]
		hasDigit, hasHexLetter := false, false
		for _, r := range tok {
			if r >= '0' && r <= '9' {
				hasDigit = true
			}
			if (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') {
				hasHexLetter = true
			}
		}
		if hasDigit && hasHexLetter {
			return strings.ToUpper(tok)
		}
	}
	return ""
}

func parseGroup(items []topItem, leadingIdx int) string {
	leadingItem := -1
	if leadingIdx >= 0 {
		for i, it := range items {
			if it.bracket && it.bracketIdx == leadingIdx {
				leadingItem = i
				break
			}
		}
	}
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.bracket {
			if i == leadingItem {
				return ""
			}
			if it.open == '(' || it.open == '（' || it.open == '[' || it.open == '【' || it.open == '{' || it.open == '『' || it.open == '「' {
				content := strings.TrimSpace(it.content)
				if content == "" || reCRCValue.MatchString(content) {
					continue
				}
				if !hasLetter(content) {
					continue
				}
				if b, ok := bracketGroupCandidate(content); ok {
					if hasPriorGroupContext(items, i, leadingItem) {
						return b
					}
					return ""
				}
				// technical/neutral bracket: continue scanning left
				continue
			}
			continue
		}
		txt := strings.TrimSpace(it.text)
		if txt == "" || txt == "-" {
			continue
		}
		if g := dashGroupFromAtom(txt); g != "" {
			return g
		}
		if isNeutralAtom(txt) {
			continue
		}
		if i > 0 && !items[i-1].bracket && strings.TrimSpace(items[i-1].text) == "-" {
			prevDash := items[i-1]
			ok := false
			if i-2 >= 0 {
				prevPrev := items[i-2]
				if prevPrev.bracket {
					ok = true
				} else {
					pt := strings.TrimSpace(prevPrev.text)
					if pt != "" && !reNumericToken.MatchString(pt) {
						if prevDash.sep == '_' || isTechnicalContent(pt) {
							ok = true
						}
					}
				}
			} else if prevDash.sep == '_' {
				ok = true
			}
			if ok {
				if g := validGroupName(txt); g != "" {
					return g
				}
			}
		}
		return ""
	}
	return ""
}

func hasPriorGroupContext(items []topItem, idx, leadingItem int) bool {
	for j := 0; j < idx; j++ {
		if j == leadingItem {
			continue
		}
		it := items[j]
		if it.bracket {
			return true
		}
		txt := strings.TrimSpace(it.text)
		if txt == "" || txt == "-" {
			continue
		}
		if hasLetter(txt) {
			return true
		}
	}
	return false
}

func bracketGroupCandidate(content string) (string, bool) {
	c := strings.TrimSpace(content)
	if c == "" || reCRCValue.MatchString(c) {
		return "", false
	}
	if strings.Contains(c, ",") {
		parts := strings.Split(c, ",")
		var kept []string
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" || isTechnicalContent(p) {
				continue
			}
			if g := validGroupName(p); g != "" {
				kept = append(kept, g)
			}
		}
		if len(kept) == 1 {
			return kept[0], true
		}
		return "", false
	}
	if isTechnicalContent(c) {
		return "", false
	}
	g := validGroupName(c)
	return g, g != ""
}

func dashGroupFromAtom(text string) string {
	t := strings.TrimSpace(text)
	if t == "" || !strings.Contains(t, "-") {
		return ""
	}
	if isEpisodeLikeAtom(t) {
		return ""
	}
	idx := strings.LastIndexByte(t, '-')
	if idx < 0 {
		return ""
	}
	prefix := t[:idx]
	suffix := strings.TrimSpace(t[idx+1:])
	if suffix == "" {
		return ""
	}
	if prefix != "" {
		last := []rune(prefix)
		r := last[len(last)-1]
		if unicode.IsLetter(r) && !isTechnicalContent(prefix) {
			return ""
		}
	}
	return validGroupName(suffix)
}

func isNeutralAtom(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" || t == "-" {
		return true
	}
	if !hasLetter(t) {
		return true
	}
	if isEpisodeLikeAtom(t) || isTechnicalContent(t) {
		return true
	}
	if reSeasonToken.MatchString(t) || reVersionToken.MatchString(t) || reEpisodeLiteral.MatchString(t) {
		return true
	}
	if reSubtitlesTrailing.MatchString(t) {
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// Episode / season / range extraction
// ---------------------------------------------------------------------------

var excludedEpisodeNumbers = map[int]bool{
	264: true, 265: true, 480: true, 576: true, 720: true, 1080: true, 1280: true,
	1920: true, 2160: true, 3840: true, 4096: true, 2048: true, 1024: true,
	848: true, 640: true, 360: true, 400: true, 852: true, 960: true, 704: true,
	692: true, 1072: true, 1904: true,
}

func parseRangeAtom(text string) (int, int, bool) {
	m := reRangeAtom.FindStringSubmatch(strings.TrimSpace(text))
	if len(m) != 3 {
		return 0, 0, false
	}
	start, err1 := strconv.Atoi(m[1])
	end, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	if start < 1 || end <= start || end > 999 {
		return 0, 0, false
	}
	if excludedEpisodeNumbers[start] && excludedEpisodeNumbers[end] {
		return 0, 0, false
	}
	return start, end, true
}

func parseListAtom(text string) (int, int, bool) {
	t := strings.TrimSpace(text)
	if !reListAtom.MatchString(t) {
		return 0, 0, false
	}
	t = strings.TrimPrefix(t, "#")
	parts := strings.Split(t, "+")
	if len(parts) < 2 {
		return 0, 0, false
	}
	first, last := 0, 0
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 999 {
			return 0, 0, false
		}
		if i == 0 {
			first = n
		}
		last = n
	}
	if last <= first {
		return 0, 0, false
	}
	return first, last, true
}

func parseEpisodeToken(text string) (int, bool) {
	t := strings.TrimSpace(text)
	if t == "" {
		return 0, false
	}
	m := reEpisodeToken.FindStringSubmatch(t)
	if len(m) != 4 {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 || excludedEpisodeNumbers[n] {
		return 0, false
	}
	return n, true
}

func parseSeasonEpisodeExtras(info *Info, base string, atoms []atom) {
	// SxxExx with 4-digit episode or attached version suffix (e.g. S01E06v2).
	if info.Episode == 0 {
		if m := reSxxExxFallback.FindStringSubmatch(base); len(m) == 3 {
			s, _ := strconv.Atoi(m[1])
			e, _ := strconv.Atoi(m[2])
			if s > 0 && e > 0 {
				if info.Season == 0 {
					info.Season = s
				}
				info.Episode = e
			}
		}
	}
	// 1x03 notation.
	if info.Season == 0 && info.Episode == 0 {
		if m := reSxE.FindStringSubmatch(base); len(m) == 3 {
			s, _ := strconv.Atoi(m[1])
			e, _ := strconv.Atoi(m[2])
			if s > 0 && e > 0 {
				info.Season = s
				info.Episode = e
			}
		}
	}
	// Loose episode marker ("Ep. 01", "Episode 14", "Эпизод 3").
	if info.Episode == 0 {
		if m := reEpLoose.FindStringSubmatch(base); len(m) == 2 {
			if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
				info.Episode = n
			}
		}
	}
	// Season fallbacks: "saison 2", standalone "S2".
	if info.Season == 0 {
		if m := reSeasonSaison.FindStringSubmatch(base); len(m) == 2 {
			if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
				info.Season = n
			}
		}
	}
	if info.Season == 0 {
		if m := reSeasonShort.FindStringSubmatch(base); len(m) == 2 {
			if n, err := strconv.Atoi(m[1]); err == nil && n > 0 {
				info.Season = n
			}
		}
	}
	// SxxExx ranges, e.g. S01E01-E03 / S01E01-S01E03 / S01E01-03.
	if m := reSxxExxRange.FindStringSubmatch(base); len(m) == 5 {
		start, _ := strconv.Atoi(m[2])
		end, _ := strconv.Atoi(m[4])
		if start >= 1 && end > start && end <= 9999 {
			info.EpisodeRangeStart = start
			info.EpisodeRangeEnd = end
			info.Batch = true
			if info.Episode == 0 {
				info.Episode = start
			}
		}
	}

	type epCandidate struct {
		priority int
		index    int
		episode  int
	}
	var candidates []epCandidate
	lastPlainCandidateIdx := -1
	for i := len(atoms) - 1; i >= 0; i-- {
		if atoms[i].bracket {
			continue
		}
		txt := strings.TrimSpace(atoms[i].text)
		if txt == "" || txt == "-" {
			continue
		}
		if isPlainNoiseAtom(txt) {
			continue
		}
		lastPlainCandidateIdx = i
		break
	}

	rangeSet := info.EpisodeRangeStart > 0
	for idx, a := range atoms {
		txt := strings.TrimSpace(a.text)
		if txt == "" {
			continue
		}
		if start, end, ok := parseRangeAtom(txt); ok {
			if !rangeSet {
				info.EpisodeRangeStart = start
				info.EpisodeRangeEnd = end
				info.Batch = true
				rangeSet = true
			}
			candidates = append(candidates, epCandidate{priority: 1, index: idx, episode: start})
			continue
		}
		if start, end, ok := parseListAtom(txt); ok {
			if !rangeSet {
				info.EpisodeRangeStart = start
				info.EpisodeRangeEnd = end
				info.Batch = true
				rangeSet = true
			}
			candidates = append(candidates, epCandidate{priority: 1, index: idx, episode: start})
			continue
		}
		if decimalContinuation(atoms, idx) {
			continue
		}
		trimmed := txt
		dashPrefixed := false
		if strings.HasPrefix(trimmed, "-") && len(trimmed) > 1 {
			trimmed = trimmed[1:]
			dashPrefixed = true
		}
		ep, ok := parseEpisodeToken(trimmed)
		if !ok {
			continue
		}
		prevDash := false
		if idx > 0 && !atoms[idx-1].bracket && strings.TrimSpace(atoms[idx-1].text) == "-" {
			prevDash = true
		}
		if idx > 0 && isExcludedPrevForEpisode(atoms[idx-1], ep) {
			continue
		}
		if idx+1 < len(atoms) && isExcludedNextForEpisode(atoms[idx+1]) {
			continue
		}
		nextIsDash := idx+1 < len(atoms) && !atoms[idx+1].bracket && strings.TrimSpace(atoms[idx+1].text) == "-"
		nextDashFollowedByNumber := nextIsDash && idx+2 < len(atoms) && isEpisodeNumberAtom(atoms[idx+2])
		if nextIsDash && !nextDashFollowedByNumber {
			if idx+2 < len(atoms) && isTechnicalContent(strings.TrimSpace(atoms[idx+2].text)) {
				// "Rozen Maiden 3 - PV": a title number before a type tag.
				if !dashPrefixed && !prevDash {
					continue
				}
			}
			// "01 - Title" or "Show 05 - Subtitle" episode prefix.
			candidates = append(candidates, epCandidate{priority: 1, index: idx, episode: ep})
			continue
		}
		priority := 0
		switch {
		case dashPrefixed || prevDash || strings.HasPrefix(txt, "#"):
			priority = 1
		case a.bracket:
			priority = 2
		default:
			if idx == lastPlainCandidateIdx {
				priority = 2
			} else {
				continue
			}
		}
		candidates = append(candidates, epCandidate{priority: priority, index: idx, episode: ep})
	}

	if len(candidates) > 0 && info.Episode == 0 {
		best := candidates[0]
		for _, c := range candidates[1:] {
			if c.priority < best.priority || (c.priority == best.priority && c.index < best.index) {
				best = c
			}
		}
		info.Episode = best.episode
	}
}

func isPlainNoiseAtom(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" || t == "-" {
		return true
	}
	lower := strings.ToLower(t)
	if lower == "h" || lower == "x" {
		return true
	}
	if _, ok := parseEpisodeToken(t); ok {
		return false
	}
	if reNumericToken.MatchString(t) {
		return true
	}
	if _, _, ok := parseRangeAtom(t); ok {
		return false
	}
	if _, _, ok := parseListAtom(t); ok {
		return false
	}
	if isTechnicalContent(t) {
		return true
	}
	if reSeasonToken.MatchString(t) || reVersionToken.MatchString(t) || reEpisodeLiteral.MatchString(t) {
		return true
	}
	return false
}

func isEpisodeNumberAtom(a atom) bool {
	txt := strings.TrimSpace(a.text)
	if txt == "" {
		return false
	}
	if strings.HasPrefix(txt, "-") && len(txt) > 1 {
		txt = txt[1:]
	}
	if _, ok := parseEpisodeToken(txt); ok {
		return true
	}
	if _, _, ok := parseRangeAtom(txt); ok {
		return true
	}
	if _, _, ok := parseListAtom(txt); ok {
		return true
	}
	return false
}

func isExcludedPrevForEpisode(prev atom, episode int) bool {
	txt := strings.ToLower(strings.TrimSpace(prev.text))
	switch txt {
	case "season", "сезон", "saison":
		// A number right after a season word is usually the season number,
		// but numbers above 12 as in "2nd Season 24" are episodes.
		return episode <= 12
	case "h", "x", "vol", "volume", "part", "chapter", "chapters",
		"disc", "disk", "cd", "episode", "эпизод", "ep", "s", "movie", "film", "no":
		return true
	}
	return false
}

func isExcludedNextForEpisode(next atom) bool {
	txt := strings.ToLower(strings.TrimSpace(next.text))
	switch txt {
	case "bit", "bits", "fps", "hz", "kbps", "mbps", "ch", "p", "i", "gb", "mb":
		return true
	}
	return false
}

func decimalContinuation(atoms []atom, idx int) bool {
	txt := strings.TrimSpace(atoms[idx].text)
	if !strings.ContainsAny(txt, "0123456789") {
		return false
	}
	if idx > 0 {
		prev := strings.TrimSpace(atoms[idx-1].text)
		if atoms[idx].sep == '.' && reNumericToken.MatchString(prev) {
			return true
		}
	}
	if idx+1 < len(atoms) && atoms[idx+1].sep == '.' {
		next := strings.TrimSpace(atoms[idx+1].text)
		if next != "" && next[0] >= '0' && next[0] <= '9' {
			if !reResolutionToken.MatchString(next) && !reResolutionDimOnly.MatchString(next) {
				return true
			}
		}
	}
	return false
}
