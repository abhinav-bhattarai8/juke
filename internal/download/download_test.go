package download

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseFileName(t *testing.T) {
	cases := []struct {
		name       string
		wantTitle  string
		wantArtist string
	}{
		{"Daft Punk - Veridis Quo [abc123].m4a", "Veridis Quo", "Daft Punk"},
		{"Unknown Artist - Song [id].mp3", "Song", "Unknown Artist"},
		{"Just A Title [xyz].opus", "Just A Title", ""},
		{"Artist - Title (Remix).webm", "Title (Remix)", "Artist"},
	}
	for _, tc := range cases {
		title, artist := parseFileName(tc.name)
		if title != tc.wantTitle || artist != tc.wantArtist {
			t.Errorf("parseFileName(%q) = (%q, %q), want (%q, %q)", tc.name, title, artist, tc.wantTitle, tc.wantArtist)
		}
	}
}

func TestListScansAudioFiles(t *testing.T) {
	dir := t.TempDir()
	files := []string{
		"Artist One - Song One [id1].m4a",
		"Artist Two - Song Two [id2].mp3",
		"notes.txt",
	}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tracks, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 {
		t.Fatalf("got %d tracks, want 2", len(tracks))
	}
	if tracks[0].Title != "Song One" || tracks[0].Artist != "Artist One" {
		t.Fatalf("unexpected first track: %+v", tracks[0])
	}
	if !filepath.IsAbs(tracks[0].Query) {
		t.Fatalf("expected absolute local path, got %q", tracks[0].Query)
	}

	missing, err := List(filepath.Join(dir, "does-not-exist"))
	if err != nil || len(missing) != 0 {
		t.Fatalf("missing dir should return empty list, got %v, %v", missing, err)
	}
}
