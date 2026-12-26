// Package release parses torrent/file release names into structured stream
// attributes: quality, codec, voice studio, Russian subtitles, season/episode.
package release

import (
	"regexp"
	"strconv"
	"strings"
)

// Info is the structured result of parsing a release name.
type Info struct {
	Quality     string
	Codec       string
	VoiceStudio string
	HasRUSubs   bool
	Season      int
	Episode     int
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
	return info
}

// NormalizeStudio canonicalizes a studio name for Dub_Match comparisons.
func NormalizeStudio(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(name)), " "))
}
