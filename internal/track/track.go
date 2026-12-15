// Package track defines the core track metadata type shared by the resolver,
// player, playback orchestration, persistence stores and the TUI.
package track

import (
	"fmt"
	"strings"
	"time"
)

// Track holds metadata plus a short-lived stream URL.
//
// StreamURL and HTTPHeaders are deliberately excluded from JSON persistence:
// stream URLs from yt-dlp expire and must always be resolved fresh at playback
// time. Query is the durable reference (a YouTube Music / YouTube URL or the
// original search query) used to resolve that fresh stream.
type Track struct {
	Title    string        `json:"title"`
	Artist   string        `json:"artist,omitempty"`
	Query    string        `json:"query,omitempty"`
	Duration time.Duration `json:"duration,omitempty"`
	// Video is true when the track came from a video source (YouTube/YouTube
	// Music watch pages, other video sites, or yt-dlp formats with video). It
	// lets the TUI enable the retro VHS/video feel only for video tracks.
	Video            bool              `json:"video,omitempty"`
	StreamURL        string            `json:"-"`
	HTTPHeaders      map[string]string `json:"-"`
	AudioURL         string            `json:"-"`
	AudioHTTPHeaders map[string]string `json:"-"`
}

// DisplayName returns a compact "Title — Artist" label for terminal output.
func (t Track) DisplayName() string {
	title := strings.TrimSpace(t.Title)
	artist := strings.TrimSpace(t.Artist)
	switch {
	case title != "" && artist != "":
		return title + " — " + artist
	case title != "":
		return title
	case artist != "":
		return artist
	case t.Query != "":
		return t.Query
	default:
		return "(unknown track)"
	}
}

// Identity returns a stable, case-insensitive key used to de-duplicate tracks
// in history, the Liked list and playlists. Metadata is preferred over Query so
// the same song discovered by search or URL collapses to one entry.
func (t Track) Identity() string {
	title := strings.ToLower(strings.TrimSpace(t.Title))
	artist := strings.ToLower(strings.TrimSpace(t.Artist))
	if title != "" {
		return title + "|" + artist
	}
	return strings.ToLower(strings.TrimSpace(t.Query))
}

// Clean returns a copy safe for persistence: transient stream data is stripped
// and metadata strings are trimmed.
func (t Track) Clean() Track {
	t.Title = strings.TrimSpace(t.Title)
	t.Artist = strings.TrimSpace(t.Artist)
	t.Query = strings.TrimSpace(t.Query)
	t.StreamURL = ""
	t.HTTPHeaders = nil
	t.AudioURL = ""
	t.AudioHTTPHeaders = nil
	return t
}

// FormatDuration renders a duration as m:ss (or h:mm:ss for long tracks).
func FormatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d.Round(time.Second) / time.Second)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}
