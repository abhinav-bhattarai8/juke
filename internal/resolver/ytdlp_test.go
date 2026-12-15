package resolver

import "testing"

func TestExtractStreamPrefersProgressiveAudio(t *testing.T) {
	entry := ytdlpEntry{
		Formats: []ytdlpFormat{
			{
				URL:      "https://example.com/hls.m3u8",
				ACodec:   "opus",
				VCodec:   "none",
				ABR:      160,
				Protocol: "m3u8_native",
			},
			{
				URL:      "https://www.youtube.com/watch?v=abc&c=tvhtml5",
				ACodec:   "opus",
				VCodec:   "none",
				ABR:      160,
				Protocol: "https",
			},
			{
				URL:         "https://example.com/audio.m4a",
				ACodec:      "aac",
				VCodec:      "none",
				ABR:         128,
				Protocol:    "https",
				HTTPHeaders: map[string]string{"User-Agent": "ua"},
			},
		},
	}
	streamURL, headers := extractStream(entry)
	if streamURL != "https://example.com/audio.m4a" {
		t.Fatalf("got %q, want progressive audio URL", streamURL)
	}
	if headers["User-Agent"] != "ua" {
		t.Fatalf("expected headers from chosen format, got %v", headers)
	}
}

func TestExtractStreamSkipsTVHTML5(t *testing.T) {
	entry := ytdlpEntry{
		URL:      "https://www.youtube.com/watch?v=abc&c=tvhtml5",
		Protocol: "https",
		Formats: []ytdlpFormat{
			{URL: "https://example.com/audio", ACodec: "aac", VCodec: "none", Protocol: "https"},
		},
	}
	streamURL, _ := extractStream(entry)
	if streamURL != "https://example.com/audio" {
		t.Fatalf("got %q, want fallback progressive format", streamURL)
	}
}

func TestMusicWatchURL(t *testing.T) {
	cases := []struct {
		name  string
		entry searchEntry
		want  string
	}{
		{
			name:  "id builds music url",
			entry: searchEntry{ID: "dQw4w9WgXcQ", Title: "Song"},
			want:  "https://music.youtube.com/watch?v=dQw4w9WgXcQ",
		},
		{
			name:  "youtube watch url converts via id",
			entry: searchEntry{URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", Title: "Song"},
			want:  "https://music.youtube.com/watch?v=dQw4w9WgXcQ",
		},
		{
			name:  "short link id",
			entry: searchEntry{WebpageURL: "https://youtu.be/dQw4w9WgXcQ", Title: "Song"},
			want:  "https://music.youtube.com/watch?v=dQw4w9WgXcQ",
		},
		{
			name:  "bare id in url field",
			entry: searchEntry{URL: "dQw4w9WgXcQ", Title: "Song"},
			want:  "https://music.youtube.com/watch?v=dQw4w9WgXcQ",
		},
		{
			name:  "playlist entries skipped",
			entry: searchEntry{URL: "https://music.youtube.com/playlist?list=PL123", Title: "Mix"},
			want:  "",
		},
		{
			name:  "browse entries skipped",
			entry: searchEntry{URL: "https://music.youtube.com/channel/UC123", Title: "Channel"},
			want:  "",
		},
	}
	for _, tc := range cases {
		if got := musicWatchURL(tc.entry); got != tc.want {
			t.Errorf("%s: musicWatchURL = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestLooksLikeVideoID(t *testing.T) {
	if !looksLikeVideoID("dQw4w9WgXcQ") {
		t.Fatal("expected valid video id")
	}
	for _, bad := range []string{"", "short", "dQw4w9WgXcQ!", "toolongvideoid123"} {
		if looksLikeVideoID(bad) {
			t.Errorf("expected %q to be rejected", bad)
		}
	}
}
