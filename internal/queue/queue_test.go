package queue

import (
	"testing"

	"juke/internal/track"
)

func setup(t *testing.T) {
	t.Helper()
	t.Setenv("JUKE_DATA_DIR", t.TempDir())
}

func TestDefaultState(t *testing.T) {
	setup(t)

	st, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Items) != 0 || st.Index != -1 || st.NowPlaying != nil {
		t.Fatalf("unexpected default state: %+v", st)
	}
}

func TestAddPositionClearAndNowPlaying(t *testing.T) {
	setup(t)

	pos, err := Add(track.Track{Title: "One", Artist: "A", Query: "q1", StreamURL: "expire"})
	if err != nil || pos != 1 {
		t.Fatalf("Add = %d, %v; want 1, nil", pos, err)
	}
	pos, err = Add(track.Track{Title: "Two", Artist: "B", Query: "q2"})
	if err != nil || pos != 2 {
		t.Fatalf("Add = %d, %v; want 2, nil", pos, err)
	}

	played := track.Track{Title: "Two", Artist: "B", Query: "q2"}
	if err := SetPosition(1, played); err != nil {
		t.Fatal(err)
	}
	st, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if st.Index != 1 || st.NowPlaying == nil || st.NowPlaying.Title != "Two" {
		t.Fatalf("unexpected state after SetPosition: %+v", st)
	}
	if st.Items[0].StreamURL != "" {
		t.Fatal("stream URL should not persist in queue")
	}

	if err := Clear(); err != nil {
		t.Fatal(err)
	}
	st, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Items) != 0 || st.Index != -1 {
		t.Fatalf("queue not cleared: %+v", st)
	}
	if st.NowPlaying == nil || st.NowPlaying.Title != "Two" {
		t.Fatalf("Clear should preserve NowPlaying: %+v", st.NowPlaying)
	}
	if err := ClearNowPlaying(); err != nil {
		t.Fatal(err)
	}
	st, _ = Load()
	if st.NowPlaying != nil {
		t.Fatalf("NowPlaying not cleared: %+v", st.NowPlaying)
	}
}

func TestRemoveAdjustsIndex(t *testing.T) {
	setup(t)

	for _, title := range []string{"One", "Two", "Three"} {
		if _, err := Add(track.Track{Title: title, Query: title}); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetPosition(2, track.Track{Title: "Three", Query: "Three"}); err != nil {
		t.Fatal(err)
	}
	// Removing an earlier item shifts the active index down by one.
	if err := Remove(0); err != nil {
		t.Fatal(err)
	}
	st, _ := Load()
	if st.Index != 1 || len(st.Items) != 2 || st.Items[0].Title != "Two" {
		t.Fatalf("unexpected state after removing earlier item: %+v", st)
	}
	// Removing the active item keeps index in bounds.
	if err := Remove(1); err != nil {
		t.Fatal(err)
	}
	st, _ = Load()
	if st.Index != 0 || len(st.Items) != 1 || st.Items[0].Title != "Two" {
		t.Fatalf("unexpected state after removing active item: %+v", st)
	}
	if err := Remove(5); err != ErrBadIndex {
		t.Fatalf("expected ErrBadIndex, got %v", err)
	}
}

func TestReplace(t *testing.T) {
	setup(t)

	items := []track.Track{
		{Title: "A", Query: "q-a"},
		{Title: "B", Query: "q-b"},
	}
	if err := Replace(items, 1, items[1]); err != nil {
		t.Fatal(err)
	}
	st, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Items) != 2 || st.Index != 1 || st.NowPlaying == nil || st.NowPlaying.Title != "B" {
		t.Fatalf("unexpected state after Replace: %+v", st)
	}
	if err := Replace(items, 5, items[0]); err != ErrBadIndex {
		t.Fatalf("expected ErrBadIndex, got %v", err)
	}
}
