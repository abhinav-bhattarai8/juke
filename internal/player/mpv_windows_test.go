package player

import (
	"strings"
	"testing"
)

func TestVideoOutputSequence(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", []string{"tct", "gpu"}},
		{"auto", []string{"tct", "gpu"}},
		{"tct", []string{"tct"}},
		{"gpu", []string{"gpu"}},
		{"window", []string{"gpu"}},
		{"kitty", []string{"kitty"}},
	}
	for _, tc := range cases {
		got := VideoOutputSequence(tc.in)
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("VideoOutputSequence(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestTerminalVideoArgs(t *testing.T) {
	headers := map[string]string{
		"User-Agent":      "TestAgent/1.0",
		"Referer":         "https://example.com",
		"Accept-Language": "en-US,en;q=0.9", // unsafe comma, should be skipped
		"Host":            "example.com",    // managed by mpv
	}
	args := TerminalVideoArgsWithAudio("https://example.com/video.mp4", headers, "https://example.com/audio.m4a", nil, "gpu")
	joined := strings.Join(args, "\n")
	for _, want := range []string{"--vo=gpu", "--user-agent=TestAgent/1.0", "--http-header-fields=Referer: https://example.com", "--audio-file=https://example.com/audio.m4a", "https://example.com/video.mp4"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args missing %q:\n%s", want, joined)
		}
	}
	for _, unwanted := range []string{"Accept-Language", "Host:"} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("args should not include %q:\n%s", unwanted, joined)
		}
	}
}
