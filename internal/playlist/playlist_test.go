package playlist

import (
	"errors"
	"testing"

	"juke/internal/track"
)

func setup(t *testing.T) {
	t.Helper()
	t.Setenv("JUKE_DATA_DIR", t.TempDir())
}

func TestPlaylistCRUDAndTracks(t *testing.T) {
	setup(t)

	if err := Create("Road Trip"); err != nil {
		t.Fatal(err)
	}
	if err := Create("road trip"); !errors.Is(err, ErrExists) {
		t.Fatalf("expected ErrExists for duplicate name, got %v", err)
	}
	if err := Create(LikedName); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("expected ErrInvalidName for reserved name, got %v", err)
	}
	if err := Create("   "); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("expected ErrInvalidName for blank name, got %v", err)
	}

	song := track.Track{Title: "Song", Artist: "Artist", Query: "q-1", StreamURL: "expiring"}
	added, err := AddTrack("road trip", song)
	if err != nil || !added {
		t.Fatalf("AddTrack = %v, %v; want true, nil", added, err)
	}
	added, err = AddTrack("Road Trip", song)
	if err != nil || added {
		t.Fatalf("duplicate AddTrack = %v, %v; want false, nil", added, err)
	}
	if _, err := AddTrack("Missing", song); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	pl, err := Get("ROAD TRIP")
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Tracks) != 1 {
		t.Fatalf("got %d tracks, want 1", len(pl.Tracks))
	}
	if pl.Tracks[0].StreamURL != "" {
		t.Fatal("stream URL should not be persisted in playlist")
	}

	if _, err := AddTrack("Road Trip", track.Track{Title: "Second", Artist: "B", Query: "q-2"}); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveTrack("Road Trip", "second")
	if err != nil {
		t.Fatal(err)
	}
	if removed.Title != "Second" {
		t.Fatalf("removed %q, want Second", removed.Title)
	}
	removed, err = RemoveTrack("Road Trip", "1")
	if err != nil {
		t.Fatal(err)
	}
	if removed.Title != "Song" {
		t.Fatalf("removed %q, want Song", removed.Title)
	}

	if err := Delete("road trip"); err != nil {
		t.Fatal(err)
	}
	if _, err := Get("Road Trip"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestLikedListOperations(t *testing.T) {
	setup(t)

	song := track.Track{Title: "Song", Artist: "Artist", Query: "q-1"}
	added, err := Like(song)
	if err != nil || !added {
		t.Fatalf("Like = %v, %v; want true, nil", added, err)
	}
	added, err = Like(song)
	if err != nil || added {
		t.Fatalf("duplicate Like = %v, %v; want false, nil", added, err)
	}
	ok, err := IsLiked(song)
	if err != nil || !ok {
		t.Fatalf("IsLiked = %v, %v; want true, nil", ok, err)
	}

	tracks, err := LikedTracks()
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 || tracks[0].Title != "Song" {
		t.Fatalf("unexpected liked tracks: %+v", tracks)
	}

	if _, err := Unlike("missing"); err == nil {
		t.Fatal("expected error removing unknown liked track")
	}
	removed, err := Unlike("song")
	if err != nil {
		t.Fatal(err)
	}
	if removed.Title != "Song" {
		t.Fatalf("unexpected removed track: %+v", removed)
	}

	// Toggle adds then removes.
	liked, err := ToggleLiked(song)
	if err != nil || !liked {
		t.Fatalf("ToggleLiked add = %v, %v; want true, nil", liked, err)
	}
	liked, err = ToggleLiked(song)
	if err != nil || liked {
		t.Fatalf("ToggleLiked remove = %v, %v; want false, nil", liked, err)
	}
}
