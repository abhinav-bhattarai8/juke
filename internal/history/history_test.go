package history

import (
	"testing"
	"time"

	"juke/internal/track"
)

func setup(t *testing.T) {
	t.Helper()
	t.Setenv("JUKE_DATA_DIR", t.TempDir())
}

func TestRecordDeduplicatesAndTracksPlayCount(t *testing.T) {
	setup(t)

	first := track.Track{Title: "Song A", Artist: "Artist", Query: "q-a", Duration: time.Minute}
	if err := Record(first); err != nil {
		t.Fatal(err)
	}
	second := track.Track{Title: "Song B", Artist: "Artist", Query: "q-b"}
	if err := Record(second); err != nil {
		t.Fatal(err)
	}
	// Replaying Song A (different case, fresh metadata) increments its count
	// and moves it to the top.
	firstAgain := track.Track{Title: "song a", Artist: "ARTIST", Query: "q-a-new"}
	if err := Record(firstAgain); err != nil {
		t.Fatal(err)
	}

	entries, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	if entries[0].Title != "song a" {
		t.Fatalf("expected replayed track first, got %q", entries[0].Title)
	}
	if entries[0].PlayCount != 2 {
		t.Fatalf("PlayCount = %d, want 2", entries[0].PlayCount)
	}
	if entries[0].Query != "q-a-new" {
		t.Fatalf("expected refreshed query, got %q", entries[0].Query)
	}
	if entries[1].Title != "Song B" || entries[1].PlayCount != 1 {
		t.Fatalf("unexpected second entry: %+v", entries[1])
	}
}

func TestRecentLimitAndClear(t *testing.T) {
	setup(t)

	for _, title := range []string{"One", "Two", "Three"} {
		if err := Record(track.Track{Title: title, Artist: "A"}); err != nil {
			t.Fatal(err)
		}
	}
	recent, err := Recent(2)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 2 {
		t.Fatalf("Recent(2) returned %d entries", len(recent))
	}

	if err := Clear(); err != nil {
		t.Fatal(err)
	}
	entries, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty history after clear, got %d", len(entries))
	}
}

func TestRecordStripsStreamURL(t *testing.T) {
	setup(t)

	trk := track.Track{
		Title:     "Song",
		Artist:    "Artist",
		Query:     "q",
		StreamURL: "https://googlevideo.example/expiring",
	}
	if err := Record(trk); err != nil {
		t.Fatal(err)
	}
	entries, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].StreamURL != "" {
		t.Fatalf("stream URL should not persist: %+v", entries)
	}
}
