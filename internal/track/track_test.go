package track

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDisplayName(t *testing.T) {
	cases := []struct {
		trk  Track
		want string
	}{
		{Track{Title: "Song", Artist: "Artist"}, "Song — Artist"},
		{Track{Title: "Song"}, "Song"},
		{Track{Artist: "Artist"}, "Artist"},
		{Track{Query: "https://example.com"}, "https://example.com"},
		{Track{}, "(unknown track)"},
	}
	for _, tc := range cases {
		if got := tc.trk.DisplayName(); got != tc.want {
			t.Errorf("DisplayName(%+v) = %q, want %q", tc.trk, got, tc.want)
		}
	}
}

func TestIdentity(t *testing.T) {
	a := Track{Title: "  Song ", Artist: "Artist", Query: "url-a"}
	b := Track{Title: "song", Artist: "ARTIST", Query: "url-b"}
	if a.Identity() != b.Identity() {
		t.Fatalf("expected matching identities, got %q and %q", a.Identity(), b.Identity())
	}
	c := Track{Query: "https://music.youtube.com/watch?v=x"}
	if c.Identity() != "https://music.youtube.com/watch?v=x" {
		t.Fatalf("expected query fallback identity, got %q", c.Identity())
	}
}

func TestCleanStripsTransientStreamData(t *testing.T) {
	trk := Track{
		Title:       " Song ",
		Artist:      " Artist ",
		Query:       " q ",
		StreamURL:   "https://expiring.example/stream",
		HTTPHeaders: map[string]string{"User-Agent": "x"},
	}
	clean := trk.Clean()
	if clean.StreamURL != "" || clean.HTTPHeaders != nil {
		t.Fatalf("Clean left transient fields: %+v", clean)
	}
	if clean.Title != "Song" || clean.Artist != "Artist" || clean.Query != "q" {
		t.Fatalf("Clean did not trim strings: %+v", clean)
	}
}

func TestJSONDoesNotPersistStreamURL(t *testing.T) {
	trk := Track{
		Title:       "Song",
		Artist:      "Artist",
		Query:       "https://music.youtube.com/watch?v=abc",
		StreamURL:   "https://googlevideo.example/expiring",
		HTTPHeaders: map[string]string{"Authorization": "secret"},
		Duration:    3*time.Minute + 20*time.Second,
	}
	data, err := json.Marshal(trk)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if strings.Contains(s, "googlevideo") || strings.Contains(s, "Authorization") {
		t.Fatalf("JSON leaked transient stream data: %s", s)
	}
	if !strings.Contains(s, `"title":"Song"`) || !strings.Contains(s, `"query":"https://music.youtube.com/watch?v=abc"`) {
		t.Fatalf("unexpected JSON: %s", s)
	}
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0:00"},
		{65 * time.Second, "1:05"},
		{3*time.Hour + 2*time.Minute + 5*time.Second, "3:02:05"},
		{-5 * time.Second, "0:00"},
	}
	for _, tc := range cases {
		if got := FormatDuration(tc.d); got != tc.want {
			t.Errorf("FormatDuration(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}
