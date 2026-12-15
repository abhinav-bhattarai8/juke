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
