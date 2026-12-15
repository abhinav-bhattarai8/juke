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

func TestSourceNormalizationAndValidation(t *testing.T) {
	cases := map[string]string{
		"":              "auto",
		"auto":          "auto",
		"ytm":           "youtube-music",
		"music":         "youtube-music",
		"YouTube-Music": "youtube-music",
		"yt":            "youtube",
		"sc":            "soundcloud",
	}
	for in, want := range cases {
		if got := NormalizeSource(in); got != want {
			t.Errorf("NormalizeSource(%q) = %q, want %q", in, got, want)
		}
	}
	for _, valid := range SourceChoices {
		if !ValidSource(valid) {
			t.Errorf("ValidSource(%q) = false", valid)
		}
	}
	if ValidSource("spotify") {
		t.Error("spotify should not be a valid source")
	}
}

func TestEntryToTrackModes(t *testing.T) {
	ytEntry := searchEntry{
		ID:       "dQw4w9WgXcQ",
		Title:    "Song",
		Uploader: "Artist - Topic",
		Duration: 200,
	}
	trk, ok := entryToTrack(ytEntry, modeYouTube)
	if !ok {
		t.Fatal("expected YouTube entry to convert")
	}
	if trk.Query != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" || trk.Artist != "Artist" {
		t.Fatalf("unexpected YouTube track: %+v", trk)
	}
	if !trk.Video {
		t.Fatalf("YouTube track should be flagged as video: %+v", trk)
	}

	trk, ok = entryToTrack(ytEntry, modeYouTubeMusic)
	if !ok || trk.Query != "https://music.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Fatalf("unexpected YouTube Music track: %+v, ok=%v", trk, ok)
	}
	if !trk.Video {
		t.Fatalf("YouTube Music track should be flagged as video: %+v", trk)
	}

	scEntry := searchEntry{
		Title:        "Cloud Song",
		Uploader:     "Cloud Artist",
		PermalinkURL: "https://soundcloud.com/artist/cloud-song",
		Duration:     120,
	}
	trk, ok = entryToTrack(scEntry, modeSoundCloud)
	if !ok {
		t.Fatal("expected SoundCloud entry to convert")
	}
	if trk.Query != "https://soundcloud.com/artist/cloud-song" || trk.Artist != "Cloud Artist" {
		t.Fatalf("unexpected SoundCloud track: %+v", trk)
	}
	if trk.Video {
		t.Fatalf("SoundCloud audio track should not be flagged as video: %+v", trk)
	}
	if _, ok := entryToTrack(searchEntry{URL: "https://soundcloud.com/search?q=x", Title: "x"}, modeSoundCloud); ok {
		t.Fatal("search page entry should be skipped")
	}
}

func TestExtractVideoStreamPrefersMuxedProgressive(t *testing.T) {
	entry := ytdlpEntry{
		Formats: []ytdlpFormat{
			{URL: "https://example.com/hls.m3u8", ACodec: "opus", VCodec: "avc1", Protocol: "m3u8_native", Height: 1080},
			{URL: "https://example.com/video-only.m4v", ACodec: "none", VCodec: "avc1", Protocol: "https", Height: 1080},
			{URL: "https://example.com/muxed-720.mp4", ACodec: "mp4a", VCodec: "avc1", Protocol: "https", Height: 720},
		},
	}
	got, _ := extractVideoStream(entry)
	if got != "https://example.com/muxed-720.mp4" {
		t.Fatalf("extractVideoStream = %q, want muxed progressive", got)
	}
	// Fast path returns a progressive muxed entry URL.
	entry2 := ytdlpEntry{URL: "https://example.com/selected.mp4", VCodec: "avc1", Protocol: "https"}
	got, _ = extractVideoStream(entry2)
	if got != "https://example.com/selected.mp4" {
		t.Fatalf("extractVideoStream fast path = %q", got)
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
