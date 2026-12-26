package scoring

import "testing"

func TestResolutionWeights(t *testing.T) {
	cases := map[string]float64{
		"4K_DV": 40, "4k_hdr": 40, "4K": 35, "1080p": 25, "720p": 15, "SD": 5, "Auto": 0, "unknown": 0, "": 0,
	}
	for quality, want := range cases {
		if got := ResolutionWeight(quality); got != want {
			t.Errorf("ResolutionWeight(%q) = %v, want %v", quality, got, want)
		}
	}
}

func TestScoreFormula(t *testing.T) {
	// 100 seeds, 4K_DV, dub match, 250 ms latency:
	// 150 + 40 + 50 - 2.5 = 237.5
	if got := Score(100, "4K_DV", true, 250); got != 237.5 {
		t.Fatalf("Score = %v, want 237.5", got)
	}
	// 10 seeds, 1080p, no dub, 1000 ms: 15 + 25 + 0 - 10 = 30
	if got := Score(10, "1080p", false, 1000); got != 30 {
		t.Fatalf("Score = %v, want 30", got)
	}
	// Dub match outweighs 30 extra seeders: 20*1.5+25+50 < 50*1.5+25+0? check directly
	withDub := Score(20, "1080p", true, 0)
	withoutDub := Score(50, "1080p", false, 0)
	if withDub <= withoutDub {
		t.Fatalf("dub match must matter: %v vs %v", withDub, withoutDub)
	}
	if IsLowSeed(5) || !IsLowSeed(4) || !IsLowSeed(0) {
		t.Fatal("low seed threshold must be seeds < 5")
	}
	if Score(-5, "SD", false, -10) != 5 {
		t.Fatalf("negative inputs must be clamped, got %v", Score(-5, "SD", false, -10))
	}
}

func TestHighQualityBeatsLowLatencyPenalty(t *testing.T) {
	// With realistic latencies the +25 resolution advantage of 4K_DV over 720p
	// outweighs the latency penalty.
	high := Score(20, "4K_DV", false, 300)
	low := Score(20, "720p", false, 100)
	if high <= low {
		t.Fatalf("4K_DV (%.2f) should beat 720p (%.2f) with equal seeds", high, low)
	}
	// The penalty is linear: 4000 ms costs 40 points as defined by the formula.
	if got := Score(0, "Auto", false, 4000); got != -40 {
		t.Fatalf("latency penalty = %v, want -40", got)
	}
}
