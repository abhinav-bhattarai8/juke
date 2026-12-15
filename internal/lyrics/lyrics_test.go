package lyrics

import (
	"testing"
	"time"
)

func TestParseLRC(t *testing.T) {
	raw := `[ar:Artist]
[ti:Song]
[00:01.50]First line
[00:12.00][00:24.50]Repeated chorus
[01:02]Second minute
text without timestamp
`
	lines := ParseLRC(raw)
	if len(lines) != 4 {
		t.Fatalf("got %d lines, want 4: %+v", len(lines), lines)
	}
	wantTimes := []time.Duration{
		1500 * time.Millisecond,
		12 * time.Second,
		24*time.Second + 500*time.Millisecond,
		62 * time.Second,
	}
	wantText := []string{"First line", "Repeated chorus", "Repeated chorus", "Second minute"}
	for i := range lines {
		if lines[i].Time != wantTimes[i] || lines[i].Text != wantText[i] {
			t.Errorf("line %d = %+v, want time=%v text=%q", i, lines[i], wantTimes[i], wantText[i])
		}
	}
}

func TestParseLRCMillisVariants(t *testing.T) {
	lines := ParseLRC("[00:01.5]a\n[00:02.50]b\n[00:03.500]c\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines", len(lines))
	}
	want := []time.Duration{1500 * time.Millisecond, 2500 * time.Millisecond, 3500 * time.Millisecond}
	for i, w := range want {
		if lines[i].Time != w {
			t.Errorf("line %d time = %v, want %v", i, lines[i].Time, w)
		}
	}
}

func TestLineIndex(t *testing.T) {
	lines := []Line{
		{Time: 1 * time.Second, Text: "a"},
		{Time: 5 * time.Second, Text: "b"},
		{Time: 10 * time.Second, Text: "c"},
	}
	cases := []struct {
		pos  time.Duration
		want int
	}{
		{0, -1},
		{1 * time.Second, 0},
		{4 * time.Second, 0},
		{5 * time.Second, 1},
		{9 * time.Second, 1},
		{100 * time.Second, 2},
	}
	for _, tc := range cases {
		if got := LineIndex(lines, tc.pos); got != tc.want {
			t.Errorf("LineIndex(%v) = %d, want %d", tc.pos, got, tc.want)
		}
	}
}

func TestCleanTitleAndArtist(t *testing.T) {
	cases := map[string]string{
		"Song Name (Official Video)": "Song Name",
		"Song Name [Official Audio]": "Song Name",
		"Song Name (Lyrics)":         "Song Name",
		"Song Name (Remastered)":     "Song Name (Remastered)",
		"Plain Song":                 "Plain Song",
	}
	for in, want := range cases {
		if got := CleanTitle(in); got != want {
			t.Errorf("CleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
	if got := CleanArtist("Some Band - Topic"); got != "Some Band" {
		t.Errorf("CleanArtist = %q", got)
	}
}
