// Package scoring implements the stream ranking formula from the
// specification:
//
//	Score = (Seeds × 1.5) + Resolution_Weight + (Dub_Match × 50) − (Latency_MS / 100)
package scoring

import "strings"

// ResolutionWeight returns the resolution weight for a quality label.
// Weights are the Q5 engineering proposal documented in
// docs/03_SOURCES_AND_PARSERS.md §2.
func ResolutionWeight(quality string) float64 {
	switch strings.ToUpper(strings.TrimSpace(quality)) {
	case "4K_DV", "4K_HDR":
		return 40
	case "4K":
		return 35
	case "1080P":
		return 25
	case "720P":
		return 15
	case "SD":
		return 5
	default:
		return 0
	}
}

// Score computes the stream score.
func Score(seeds int, quality string, dubMatch bool, latencyMS int) float64 {
	if seeds < 0 {
		seeds = 0
	}
	if latencyMS < 0 {
		latencyMS = 0
	}
	dub := 0.0
	if dubMatch {
		dub = 1.0
	}
	return float64(seeds)*1.5 + ResolutionWeight(quality) + dub*50 - float64(latencyMS)/100
}

// LowSeedThreshold is the seeder count below which a torrent option must be
// demoted in favour of CDN/HLS balancers.
const LowSeedThreshold = 5

// IsLowSeed reports whether a torrent has too few seeders.
func IsLowSeed(seeds int) bool {
	return seeds < LowSeedThreshold
}
