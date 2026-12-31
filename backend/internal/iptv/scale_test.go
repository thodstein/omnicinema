package iptv

import (
	"fmt"
	"strings"
	"testing"
)

// TestParseM3UHandlesFiveThousandChannels guards against accidental channel
// caps: the manifest merges multiple iptv-org categories (over 5000 channels
// in total), so the parser must keep every entry.
func TestParseM3UHandlesFiveThousandChannels(t *testing.T) {
	const total = 5200
	var builder strings.Builder
	builder.WriteString("#EXTM3U\n")
	for i := 0; i < total; i++ {
		fmt.Fprintf(&builder, "#EXTINF:-1 tvg-id=\"ch%d.example\" tvg-name=\"Channel %d\" group-title=\"Test\",Channel %d\n", i, i, i)
		fmt.Fprintf(&builder, "https://example.org/live/ch%d.m3u8\n", i)
	}
	channels, err := ParseM3U(strings.NewReader(builder.String()), "scale_playlist", 1)
	if err != nil {
		t.Fatalf("ParseM3U: %v", err)
	}
	if len(channels) != total {
		t.Fatalf("channels = %d, want %d (no hardcoded cap below 5000)", len(channels), total)
	}
	if channels[0].EPGID != "ch0.example" || channels[total-1].Name != fmt.Sprintf("Channel %d", total-1) {
		t.Fatalf("unexpected channel boundaries: first=%+v last=%+v", channels[0], channels[total-1])
	}
}
