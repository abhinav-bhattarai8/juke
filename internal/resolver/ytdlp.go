package resolver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"juke/internal/track"
)

// Empty string means "let yt-dlp use its default clients"; forcing old web
// clients makes yt-dlp skip JS challenge solving and often leaves only HLS
// formats, which mpv's FFmpeg demuxer cannot play (403 on segments).
var DefaultPlayerClients = []string{
	"",
	"android_vr",
	"mweb",
}

type ytdlpFormat struct {
	URL         string            `json:"url"`
	ACodec      string            `json:"acodec"`
	VCodec      string            `json:"vcodec"`
	ABR         float64           `json:"abr"`
	Protocol    string            `json:"protocol"`
	HTTPHeaders map[string]string `json:"http_headers"`
}

type ytdlpEntry struct {
	ID                 string            `json:"id"`
	Title              string            `json:"title"`
	Uploader           string            `json:"uploader"`
	Channel            string            `json:"channel"`
	Artist             string            `json:"artist"`
	URL                string            `json:"url"`
	WebpageURL         string            `json:"webpage_url"`
	Protocol           string            `json:"protocol"`
	ACodec             string            `json:"acodec"`
	VCodec             string            `json:"vcodec"`
	ABR                float64           `json:"abr"`
	Duration           float64           `json:"duration"`
	HTTPHeaders        map[string]string `json:"http_headers"`
	Entries            []ytdlpEntry      `json:"entries"`
	RequestedDownloads []ytdlpFormat     `json:"requested_downloads"`
	Formats            []ytdlpFormat     `json:"formats"`
}

func isTVHTML5URL(rawURL string) bool {
	lower := strings.ToLower(rawURL)
	return strings.Contains(lower, "c=tvhtml5") || strings.Contains(lower, "%2ctvhtml5")
}

func isHLSURL(rawURL, protocol string) bool {
	lowerURL := strings.ToLower(rawURL)
	lowerProto := strings.ToLower(protocol)
	return strings.Contains(lowerProto, "m3u8") ||
		strings.Contains(lowerURL, ".m3u8") ||
		strings.Contains(lowerURL, "hls_playlist")
}

func extractStream(entry ytdlpEntry) (string, map[string]string) {
	headers := entry.HTTPHeaders

	// Fast path: yt-dlp already selected a progressive HTTP(S) stream.
	if u := strings.TrimSpace(entry.URL); u != "" && !isTVHTML5URL(u) && !isHLSURL(u, entry.Protocol) {
		return u, headers
	}

	var bestURL string
	var bestHeaders map[string]string
	bestScore := -1000
	bestABR := -1.0

	consider := func(u string, h map[string]string, acodec, vcodec, protocol string, abr float64) {
		u = strings.TrimSpace(u)
		if u == "" {
			return
		}
		score := 0
		switch {
		case isTVHTML5URL(u):
			score -= 100
		case isHLSURL(u, protocol):
			score -= 50
		default:
			// Progressive HTTP(S) streams go through mpv's HTTP layer, which
			// respects custom headers and does not 403 on segments.
			score += 50
		}
		if acodec != "" && acodec != "none" {
			score += 20
		}
		if vcodec == "" || vcodec == "none" {
			score += 10
		}
		if score > bestScore || (score == bestScore && abr > bestABR) {
			bestScore = score
			bestABR = abr
			bestURL = u
			if len(h) > 0 {
				bestHeaders = h
			} else {
				bestHeaders = headers
			}
		}
	}

	for _, dl := range entry.RequestedDownloads {
		consider(dl.URL, dl.HTTPHeaders, dl.ACodec, dl.VCodec, dl.Protocol, dl.ABR)
	}
	for _, f := range entry.Formats {
		consider(f.URL, f.HTTPHeaders, f.ACodec, f.VCodec, f.Protocol, f.ABR)
	}
	consider(entry.URL, headers, entry.ACodec, entry.VCodec, entry.Protocol, entry.ABR)

	if bestURL != "" && bestScore > -100 {
		return bestURL, bestHeaders
	}

	if u := strings.TrimSpace(entry.URL); u != "" {
		return u, headers
	}
	for _, dl := range entry.RequestedDownloads {
		if u := strings.TrimSpace(dl.URL); u != "" {
			if len(dl.HTTPHeaders) > 0 {
				return u, dl.HTTPHeaders
			}
			return u, headers
		}
	}

	return "", nil
}

func ResolveWithClient(ctx context.Context, query string, playerClient string) (track.Track, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return track.Track{}, errors.New("search query cannot be empty")
	}

	searchTarget := q
	if !strings.HasPrefix(strings.ToLower(q), "http://") && !strings.HasPrefix(strings.ToLower(q), "https://") {
		searchTarget = "ytsearch1:" + q
	}

	args := []string{
		"--no-playlist",
		"--no-download",
		"--no-warnings",
		"--no-progress",
		"--socket-timeout", "10",
		"--retries", "1",
		"--extractor-retries", "1",
	}
	if strings.TrimSpace(playerClient) != "" {
		args = append(args, "--extractor-args", "youtube:player_client="+playerClient)
	}
	args = append(
		args,
		// Prefer progressive HTTP(S) audio; HLS m3u8 streams fail with 403
		// when played through mpv/FFmpeg. Keep HLS only as a last resort.
		"-f", "bestaudio[protocol^=http]/best[protocol^=http]/bestaudio/best",
		"--dump-single-json",
		searchTarget,
	)

	cmd := exec.CommandContext(ctx, "yt-dlp", args...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return track.Track{}, fmt.Errorf("yt-dlp failed: %w (%s)", err, errMsg)
		}
		return track.Track{}, fmt.Errorf("yt-dlp failed: %w", err)
	}

	var root ytdlpEntry
	if err := json.Unmarshal(stdout.Bytes(), &root); err != nil {
		return track.Track{}, fmt.Errorf("parse yt-dlp json: %w", err)
	}

	entry := root
	if strings.TrimSpace(entry.URL) == "" && len(entry.RequestedDownloads) == 0 && len(entry.Formats) == 0 && len(root.Entries) > 0 {
		entry = root.Entries[0]
	}

	streamURL, streamHeaders := extractStream(entry)
	if streamURL == "" {
		return track.Track{}, errors.New("yt-dlp returned empty stream URL")
	}

	title := strings.TrimSpace(entry.Title)
	if title == "" {
		title = strings.TrimSpace(root.Title)
	}

	artist := strings.TrimSpace(entry.Artist)
	if artist == "" {
		artist = strings.TrimSpace(entry.Uploader)
	}
	if artist == "" {
		artist = strings.TrimSpace(root.Artist)
	}
	if artist == "" {
		artist = strings.TrimSpace(root.Uploader)
	}

	duration := entry.Duration
	if duration == 0 {
		duration = root.Duration
	}

	// Durable reference for fresh re-resolution. For search queries prefer the
	// concrete video URL yt-dlp picked so replay hits the same track; for URL
	// inputs keep the user-supplied URL.
	durableQuery := q
	if !looksLikeURL(q) {
		if wu := strings.TrimSpace(entry.WebpageURL); wu != "" {
			durableQuery = wu
		} else if id := strings.TrimSpace(entry.ID); id != "" {
			durableQuery = "https://www.youtube.com/watch?v=" + id
		}
	}

	return track.Track{
		Title:       title,
		Artist:      artist,
		Query:       durableQuery,
		StreamURL:   streamURL,
		Duration:    time.Duration(duration * float64(time.Second)),
		HTTPHeaders: streamHeaders,
	}, nil
}

func ResolveSearch(ctx context.Context, query string) (track.Track, error) {
	return ResolveWithClient(ctx, query, DefaultPlayerClients[0])
}

func looksLikeURL(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// searchEntry is the subset of yt-dlp's flat-playlist JSON used for YouTube
// Music search suggestions. Both playlist-style and single-entry responses are
// tolerated.
type searchEntry struct {
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	Uploader   string        `json:"uploader"`
	Channel    string        `json:"channel"`
	Artist     string        `json:"artist"`
	URL        string        `json:"url"`
	WebpageURL string        `json:"webpage_url"`
	Duration   float64       `json:"duration"`
	Entries    []searchEntry `json:"entries"`
}

// SearchMusic queries YouTube Music's search page for suggestions and returns
// lightweight tracks whose Query points at the YouTube Music watch URL. No
// stream URLs are extracted here; playback resolves them fresh. If the YouTube
// Music search endpoint fails or yields nothing, it falls back to a regular
// yt-dlp YouTube search so suggestions stay reliable.
func SearchMusic(ctx context.Context, query string, limit int) ([]track.Track, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, errors.New("search query cannot be empty")
	}
	if limit <= 0 {
		limit = 8
	}

	musicTarget := "https://music.youtube.com/search?q=" + url.QueryEscape(q)
	tracks, musicErr := searchFlat(ctx, musicTarget, limit)
	if musicErr == nil && len(tracks) > 0 {
		return tracks, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	fallbackTarget := "ytsearch" + strconv.Itoa(limit) + ":" + q
	tracks, fallbackErr := searchFlat(ctx, fallbackTarget, limit)
	if fallbackErr != nil {
		if musicErr != nil {
			return nil, fmt.Errorf("youtube music search failed: %v; fallback failed: %w", musicErr, fallbackErr)
		}
		return nil, fallbackErr
	}
	if len(tracks) == 0 {
		return nil, errors.New("no search results")
	}
	return tracks, nil
}

func searchFlat(ctx context.Context, target string, limit int) ([]track.Track, error) {
	args := []string{
		"--flat-playlist",
		"--no-warnings",
		"--no-progress",
		"--socket-timeout", "10",
		"--retries", "1",
		"--extractor-retries", "1",
		"--playlist-end", strconv.Itoa(limit),
		"--dump-single-json",
		target,
	}
	cmd := exec.CommandContext(ctx, "yt-dlp", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("yt-dlp search failed: %w (%s)", err, errMsg)
		}
		return nil, fmt.Errorf("yt-dlp search failed: %w", err)
	}

	var root searchEntry
	if err := json.Unmarshal(stdout.Bytes(), &root); err != nil {
		return nil, fmt.Errorf("parse yt-dlp search json: %w", err)
	}
	entries := root.Entries
	if len(entries) == 0 && (root.Title != "" || root.ID != "") {
		entries = []searchEntry{root}
	}

	results := make([]track.Track, 0, limit)
	for _, e := range entries {
		if len(results) >= limit {
			break
		}
		watchURL := musicWatchURL(e)
		if watchURL == "" {
			continue
		}
		title := oneLine(e.Title)
		if title == "" {
			continue
		}
		artist := oneLine(firstNonEmpty(e.Artist, e.Uploader, e.Channel))
		artist = strings.TrimSpace(strings.TrimSuffix(artist, " - Topic"))
		results = append(results, track.Track{
			Title:    title,
			Artist:   artist,
			Query:    watchURL,
			Duration: time.Duration(e.Duration * float64(time.Second)),
		})
	}
	return results, nil
}

// musicWatchURL derives a YouTube Music watch URL from a flat search entry.
// Playlist/channel entries without a video id are skipped so suggestions only
// contain playable songs.
func musicWatchURL(e searchEntry) string {
	rawURL := strings.TrimSpace(e.WebpageURL)
	entryURL := strings.TrimSpace(e.URL)
	if rawURL == "" && looksLikeURL(entryURL) {
		rawURL = entryURL
	}
	lowerRaw := strings.ToLower(rawURL)
	if strings.Contains(lowerRaw, "/playlist") ||
		strings.Contains(lowerRaw, "/channel") ||
		strings.Contains(lowerRaw, "/browse") ||
		(strings.Contains(lowerRaw, "list=") && !strings.Contains(lowerRaw, "v=")) {
		return ""
	}

	id := strings.TrimSpace(e.ID)
	if id == "" {
		id = videoIDFromURL(rawURL)
	}
	if id == "" && !looksLikeURL(entryURL) && looksLikeVideoID(entryURL) {
		id = entryURL
	}
	if id != "" && looksLikeVideoID(id) {
		return "https://music.youtube.com/watch?v=" + id
	}
	if looksLikeURL(rawURL) {
		return rawURL
	}
	if looksLikeURL(entryURL) {
		return entryURL
	}
	return ""
}

func videoIDFromURL(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	if v := strings.TrimSpace(parsed.Query().Get("v")); v != "" {
		return v
	}
	// Short links: youtu.be/<id>
	if strings.Contains(strings.ToLower(parsed.Host), "youtu.be") {
		path := strings.Trim(parsed.Path, "/")
		if looksLikeVideoID(path) {
			return path
		}
	}
	return ""
}

func looksLikeVideoID(s string) bool {
	if len(s) != 11 {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
