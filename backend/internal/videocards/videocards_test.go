package videocards

import (
	"testing"

	"github.com/thodstein/omnicinema/backend/internal/catalog"
)

func TestFilterByCategory(t *testing.T) {
	cards := []catalog.MediaCard{
		{ID: "m", Category: "movies"},
		{ID: "c", Category: "clips"},
		{ID: "x", Category: "concerts"},
		{ID: "s", Category: "series"},
	}
	if got := FilterByCategory(cards, ""); len(got) != len(cards) {
		t.Fatalf("empty category must keep all cards: %+v", got)
	}
	if got := FilterByCategory(cards, "clips"); len(got) != 1 || got[0].ID != "c" {
		t.Fatalf("clips filter = %+v", got)
	}
	if got := FilterByCategory(cards, " MOVIES "); len(got) != 1 || got[0].ID != "m" {
		t.Fatalf("case-insensitive filter = %+v", got)
	}
	if got := FilterByCategory(cards, "unknown"); len(got) != 0 {
		t.Fatalf("unknown category must be empty: %+v", got)
	}
}
