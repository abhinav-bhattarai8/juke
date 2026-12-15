package cli

import (
	"testing"
	"time"
)

func TestParseSeekArg(t *testing.T) {
	cases := []struct {
		raw      string
		delta    time.Duration
		absolute bool
		wantErr  bool
	}{
		{"+5", 5 * time.Second, false, false},
		{"-10", -10 * time.Second, false, false},
		{"+5s", 5 * time.Second, false, false},
		{"60", 60 * time.Second, true, false},
		{"60s", 60 * time.Second, true, false},
		{"-5s", -5 * time.Second, false, false},
		{"abc", 0, false, true},
		{"", 0, false, true},
	}
	for _, tc := range cases {
		delta, absolute, err := parseSeekArg(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseSeekArg(%q) expected error", tc.raw)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseSeekArg(%q) unexpected error: %v", tc.raw, err)
			continue
		}
		if delta != tc.delta || absolute != tc.absolute {
			t.Errorf("parseSeekArg(%q) = %v, %v; want %v, %v", tc.raw, delta, absolute, tc.delta, tc.absolute)
		}
	}
}

func TestExtractSourceFlag(t *testing.T) {
	source, rest, err := extractSourceFlag([]string{"--source", "sc", "some", "song"})
	if err != nil || source != "soundcloud" || len(rest) != 2 || rest[0] != "some" || rest[1] != "song" {
		t.Fatalf("extractSourceFlag = %q, %v, %v", source, rest, err)
	}
	source, rest, err = extractSourceFlag([]string{"--source=ytm", "query"})
	if err != nil || source != "youtube-music" || len(rest) != 1 || rest[0] != "query" {
		t.Fatalf("extractSourceFlag = %q, %v, %v", source, rest, err)
	}
	if _, _, err := extractSourceFlag([]string{"--source", "spotify", "x"}); err == nil {
		t.Fatal("expected error for unknown source")
	}
	if _, _, err := extractSourceFlag([]string{"--source"}); err == nil {
		t.Fatal("expected error for missing source value")
	}
}

func TestFormatProgressBar(t *testing.T) {
	got := formatProgressBar(11, 0, 100*time.Second)
	want := "[●░░░░░░░░░░] 0:00 / 1:40"
	if got != want {
		t.Fatalf("formatProgressBar = %q, want %q", got, want)
	}
	got = formatProgressBar(11, 100*time.Second, 100*time.Second)
	want = "[██████████●] 1:40 / 1:40"
	if got != want {
		t.Fatalf("formatProgressBar = %q, want %q", got, want)
	}
}
