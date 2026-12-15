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
	Height      int               `json:"height"`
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
	Height             int               `json:"height"`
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
	return ResolveWithClientSource(ctx, query, playerClient, "auto")
}

// ResolveWithClientSource resolves a stream URL for query/URL using one
// yt-dlp client profile. For plain search queries the source controls which
// yt-dlp search backend is used (SoundCloud uses scsearch1; the YouTube-family
// sources keep the original ytsearch1 behavior for playback reliability).
func ResolveWithClientSource(ctx context.Context, query string, playerClient string, source string) (track.Track, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return track.Track{}, errors.New("search query cannot be empty")
	}

	searchTarget := q
	if !looksLikeURL(q) {
		switch NormalizeSource(source) {
		case "soundcloud":
			searchTarget = "scsearch1:" + q
		default:
			searchTarget = "ytsearch1:" + q
		}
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
		} else if id := strings.TrimSpace(entry.ID); looksLikeVideoID(id) {
			durableQuery = "https://www.youtube.com/watch?v=" + id
		}
	}

	return track.Track{
		Title:       title,
		Artist:      artist,
		Query:       durableQuery,
		Duration:    time.Duration(duration * float64(time.Second)),
		Video:       hasVideo(entry) || isVideoURL(durableQuery) || isVideoURL(q),
		StreamURL:   streamURL,
		HTTPHeaders: streamHeaders,
	}, nil
}

// hasVideo reports whether any yt-dlp format for the entry carries video.
func hasVideo(entry ytdlpEntry) bool {
	if vc := strings.ToLower(strings.TrimSpace(entry.VCodec)); vc != "" && vc != "none" {
		return true
	}
	for _, f := range entry.Formats {
		vc := strings.ToLower(strings.TrimSpace(f.VCodec))
		if vc != "" && vc != "none" {
			return true
		}
	}
	for _, dl := range entry.RequestedDownloads {
		vc := strings.ToLower(strings.TrimSpace(dl.VCodec))
		if vc != "" && vc != "none" {
			return true
		}
	}
	return false
}

// isVideoURL recognizes common video pages/sources.
func isVideoURL(raw string) bool {
	if raw == "" {
		return false
	}
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "youtube.com/watch") ||
		strings.Contains(lower, "youtu.be/") ||
		strings.Contains(lower, "music.youtube.com/watch") ||
		strings.Contains(lower, "vimeo.com/") ||
		strings.Contains(lower, "dailymotion.com/video") ||
		strings.Contains(lower, "twitch.tv/videos") ||
		strings.Contains(lower, "/video/")
}

func ResolveSearch(ctx context.Context, query string) (track.Track, error) {
	return ResolveWithClient(ctx, query, DefaultPlayerClients[0])
}

// ResolveVideoWithClient resolves a muxed progressive video+audio stream for a
// YouTube (or other yt-dlp supported) video. It backs `juke watch` / the TUI's
// terminal video mode, which plays the actual video via mpv's terminal output.
func ResolveVideoWithClient(ctx context.Context, query, playerClient string) (track.Track, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return track.Track{}, errors.New("video query cannot be empty")
	}
	searchTarget := q
	if !looksLikeURL(q) {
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
	args = append(args,
		// Prefer a single progressive HTTP stream that already has both video
		// and audio so mpv can render it without a DASH manifest.
		"-f", "best[protocol^=http][vcodec!=none][acodec!=none]/best[protocol^=http]/best",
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
			return track.Track{}, fmt.Errorf("yt-dlp video resolve failed: %w (%s)", err, errMsg)
		}
		return track.Track{}, fmt.Errorf("yt-dlp video resolve failed: %w", err)
	}

	var root ytdlpEntry
	if err := json.Unmarshal(stdout.Bytes(), &root); err != nil {
		return track.Track{}, fmt.Errorf("parse yt-dlp video json: %w", err)
	}
	entry := root
	if strings.TrimSpace(entry.URL) == "" && len(entry.RequestedDownloads) == 0 && len(entry.Formats) == 0 && len(root.Entries) > 0 {
		entry = root.Entries[0]
	}

	streamURL, headers := extractVideoStream(entry)
	if streamURL == "" {
		return track.Track{}, errors.New("yt-dlp returned no playable video stream")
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
	durable := q
	if !looksLikeURL(q) {
		if wu := strings.TrimSpace(entry.WebpageURL); wu != "" {
			durable = wu
		} else if id := strings.TrimSpace(entry.ID); looksLikeVideoID(id) {
			durable = "https://www.youtube.com/watch?v=" + id
		}
	}

	return track.Track{
		Title:       title,
		Artist:      artist,
		Query:       durable,
		Duration:    time.Duration(duration * float64(time.Second)),
		Video:       true,
		StreamURL:   streamURL,
		HTTPHeaders: headers,
	}, nil
}

// extractVideoStream picks the best progressive stream that has both video and
// audio, falling back to whatever progressive URL yt-dlp returned.
func extractVideoStream(entry ytdlpEntry) (string, map[string]string) {
	headers := entry.HTTPHeaders
	if u := strings.TrimSpace(entry.URL); u != "" && !isTVHTML5URL(u) && !isHLSURL(u, entry.Protocol) {
		vc := strings.ToLower(strings.TrimSpace(entry.VCodec))
		if vc == "" || vc != "none" {
			return u, headers
		}
	}

	bestURL := ""
	bestHeaders := headers
	bestScore := -1000
	bestHeight := -1
	bestABR := -1.0

	consider := func(u string, h map[string]string, acodec, vcodec, protocol string, abr float64, height int) {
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
			score += 30
		}
		vc := strings.ToLower(strings.TrimSpace(vcodec))
		ac := strings.ToLower(strings.TrimSpace(acodec))
		if vc != "" && vc != "none" {
			score += 40
		}
		if ac != "" && ac != "none" {
			score += 30
		}
		better := score > bestScore ||
			(score == bestScore && height > bestHeight) ||
			(score == bestScore && height == bestHeight && abr > bestABR)
		if better {
			bestScore = score
			bestHeight = height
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
		consider(dl.URL, dl.HTTPHeaders, dl.ACodec, dl.VCodec, dl.Protocol, dl.ABR, dl.Height)
	}
	for _, f := range entry.Formats {
		consider(f.URL, f.HTTPHeaders, f.ACodec, f.VCodec, f.Protocol, f.ABR, f.Height)
	}
	consider(entry.URL, headers, entry.ACodec, entry.VCodec, entry.Protocol, entry.ABR, entry.Height)

	if bestURL != "" && bestScore > -50 {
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

func looksLikeURL(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// SourceChoices lists the supported search/discovery sources.
var SourceChoices = []string{"auto", "youtube-music", "youtube", "soundcloud"}

// NormalizeSource canonicalizes aliases ("ytm", "sc", etc.) to a source name.
func NormalizeSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "", "auto":
		return "auto"
	case "youtube-music", "ytm", "music", "ytmusic":
		return "youtube-music"
	case "youtube", "yt":
		return "youtube"
	case "soundcloud", "sc":
		return "soundcloud"
	default:
		return strings.ToLower(strings.TrimSpace(source))
	}
}

// ValidSource reports whether source is one of SourceChoices.
func ValidSource(source string) bool {
	s := NormalizeSource(source)
	for _, c := range SourceChoices {
		if s == c {
			return true
		}
	}
	return false
}

// SourceLabel returns a human-readable label for a source.
func SourceLabel(source string) string {
	switch NormalizeSource(source) {
	case "auto":
		return "Auto (YT Music → YouTube → SoundCloud)"
	case "youtube-music":
		return "YouTube Music"
	case "youtube":
		return "YouTube"
	case "soundcloud":
		return "SoundCloud"
	default:
		return source
	}
}

// searchEntry is the subset of yt-dlp's flat-playlist JSON used for search
// suggestions and public playlist imports. Both playlist-style and
// single-entry responses are tolerated.
type searchEntry struct {
	ID           string        `json:"id"`
	Title        string        `json:"title"`
	Uploader     string        `json:"uploader"`
	Channel      string        `json:"channel"`
	Artist       string        `json:"artist"`
	URL          string        `json:"url"`
	WebpageURL   string        `json:"webpage_url"`
	PermalinkURL string        `json:"permalink_url"`
	Duration     float64       `json:"duration"`
	Entries      []searchEntry `json:"entries"`
}

type searchMode int

const (
	modeYouTubeMusic searchMode = iota
	modeYouTube
	modeSoundCloud
)

// SearchMusic queries YouTube Music's search page for suggestions and returns
// lightweight tracks whose Query points at the YouTube Music watch URL. If the
// YouTube Music search fails it falls back to regular YouTube.
func SearchMusic(ctx context.Context, query string, limit int) ([]track.Track, error) {
	return SearchWithSource(ctx, query, "youtube-music", limit)
}

// SearchWithSource searches the chosen source for suggestions. No stream URLs
// are extracted; tracks only carry metadata and a durable watch/page URL.
func SearchWithSource(ctx context.Context, query, source string, limit int) ([]track.Track, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, errors.New("search query cannot be empty")
	}
	if limit <= 0 {
		limit = 8
	}
	source = NormalizeSource(source)
	if !ValidSource(source) {
		return nil, fmt.Errorf("unknown source %q (valid: %s)", source, strings.Join(SourceChoices, ", "))
	}

	switch source {
	case "youtube-music":
		tracks, musicErr := searchYouTubeMusic(ctx, q, limit)
		if musicErr == nil && len(tracks) > 0 {
			return tracks, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		tracks, ytErr := searchYouTube(ctx, q, limit)
		if ytErr != nil {
			if musicErr != nil {
				return nil, fmt.Errorf("youtube music search failed: %v; fallback failed: %w", musicErr, ytErr)
			}
			return nil, ytErr
		}
		return tracks, nil

	case "youtube":
		return searchYouTube(ctx, q, limit)

	case "soundcloud":
		return searchSoundCloud(ctx, q, limit)

	default: // auto: try each source in order
		var errs []string
		if tracks, err := searchYouTubeMusic(ctx, q, limit); err == nil && len(tracks) > 0 {
			return tracks, nil
		} else if err != nil {
			errs = append(errs, "youtube-music: "+err.Error())
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if tracks, err := searchYouTube(ctx, q, limit); err == nil && len(tracks) > 0 {
			return tracks, nil
		} else if err != nil {
			errs = append(errs, "youtube: "+err.Error())
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if tracks, err := searchSoundCloud(ctx, q, limit); err == nil && len(tracks) > 0 {
			return tracks, nil
		} else if err != nil {
			errs = append(errs, "soundcloud: "+err.Error())
		}
		if len(errs) == 0 {
			return nil, errors.New("no search results")
		}
		return nil, fmt.Errorf("search failed on all sources: %s", strings.Join(errs, "; "))
	}
}

func searchYouTubeMusic(ctx context.Context, q string, limit int) ([]track.Track, error) {
	target := "https://music.youtube.com/search?q=" + url.QueryEscape(q)
	tracks, err := fetchFlat(ctx, target, limit, modeYouTubeMusic, "search")
	if err != nil {
		return nil, err
	}
	if len(tracks) == 0 {
		return nil, errors.New("no YouTube Music results")
	}
	return tracks, nil
}

func searchYouTube(ctx context.Context, q string, limit int) ([]track.Track, error) {
	target := "ytsearch" + strconv.Itoa(limit) + ":" + q
	tracks, err := fetchFlat(ctx, target, limit, modeYouTube, "search")
	if err != nil {
		return nil, err
	}
	if len(tracks) == 0 {
		return nil, errors.New("no YouTube results")
	}
	return tracks, nil
}

func searchSoundCloud(ctx context.Context, q string, limit int) ([]track.Track, error) {
	target := "scsearch" + strconv.Itoa(limit) + ":" + q
	tracks, err := fetchFlat(ctx, target, limit, modeSoundCloud, "search")
	if err != nil {
		return nil, err
	}
	if len(tracks) == 0 {
		return nil, errors.New("no SoundCloud results")
	}
	return tracks, nil
}

// FetchPlaylistTracks reads metadata for a public playlist URL (YouTube,
// YouTube Music, SoundCloud, etc.) using yt-dlp's flat playlist extraction.
// A limit <= 0 imports all entries.
func FetchPlaylistTracks(ctx context.Context, target string, limit int) ([]track.Track, error) {
	q := strings.TrimSpace(target)
	if q == "" {
		return nil, errors.New("playlist URL cannot be empty")
	}
	lower := strings.ToLower(q)
	mode := modeYouTube
	switch {
	case strings.Contains(lower, "music.youtube.com"):
		mode = modeYouTubeMusic
	case strings.Contains(lower, "soundcloud.com"):
		mode = modeSoundCloud
	}
	tracks, err := fetchFlat(ctx, q, limit, mode, "playlist")
	if err != nil {
		return nil, err
	}
	if len(tracks) == 0 {
		return nil, errors.New("no tracks found in playlist")
	}
	return tracks, nil
}

// fetchFlat runs yt-dlp with --flat-playlist and converts entries to tracks.
func fetchFlat(ctx context.Context, target string, limit int, mode searchMode, what string) ([]track.Track, error) {
	args := []string{
		"--flat-playlist",
		"--no-warnings",
		"--no-progress",
		"--socket-timeout", "10",
		"--retries", "1",
		"--extractor-retries", "1",
	}
	if limit > 0 {
		args = append(args, "--playlist-end", strconv.Itoa(limit))
	}
	args = append(args, "--dump-single-json", target)

	cmd := exec.CommandContext(ctx, "yt-dlp", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("yt-dlp %s failed: %w (%s)", what, err, errMsg)
		}
		return nil, fmt.Errorf("yt-dlp %s failed: %w", what, err)
	}

	var root searchEntry
	if err := json.Unmarshal(stdout.Bytes(), &root); err != nil {
		return nil, fmt.Errorf("parse yt-dlp %s json: %w", what, err)
	}
	entries := root.Entries
	if len(entries) == 0 && (root.Title != "" || root.ID != "" || root.URL != "" || root.WebpageURL != "") {
		entries = []searchEntry{root}
	}

	results := make([]track.Track, 0, len(entries))
	for _, e := range entries {
		if limit > 0 && len(results) >= limit {
			break
		}
		trk, ok := entryToTrack(e, mode)
		if !ok {
			continue
		}
		results = append(results, trk)
	}
	return results, nil
}

func entryToTrack(e searchEntry, mode searchMode) (track.Track, bool) {
	title := oneLine(e.Title)
	if title == "" {
		return track.Track{}, false
	}
	var query string
	if mode == modeSoundCloud {
		query = soundCloudURL(e)
	} else {
		query = youtubeWatchURL(e, mode == modeYouTubeMusic)
	}
	if query == "" {
		return track.Track{}, false
	}
	artist := oneLine(firstNonEmpty(e.Artist, e.Uploader, e.Channel))
	artist = strings.TrimSpace(strings.TrimSuffix(artist, " - Topic"))
	return track.Track{
		Title:    title,
		Artist:   artist,
		Query:    query,
		Duration: time.Duration(e.Duration * float64(time.Second)),
		// YouTube-family search/playlist results are video pages; SoundCloud
		// items are treated as audio unless resolved metadata says otherwise.
		Video: mode != modeSoundCloud || isVideoURL(query),
	}, true
}

// musicWatchURL derives a YouTube Music watch URL from a flat entry. Kept as a
// helper for tests and callers that specifically want YouTube Music URLs.
func musicWatchURL(e searchEntry) string {
	return youtubeWatchURL(e, true)
}

// youtubeWatchURL derives a canonical watch URL from a flat search/playlist
// entry. Playlist/channel entries without a video id are skipped so
// suggestions only contain playable tracks.
func youtubeWatchURL(e searchEntry, preferMusic bool) string {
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
		host := "https://www.youtube.com"
		if preferMusic {
			host = "https://music.youtube.com"
		}
		return host + "/watch?v=" + id
	}
	if looksLikeURL(rawURL) {
		return rawURL
	}
	if looksLikeURL(entryURL) {
		return entryURL
	}
	return ""
}

func soundCloudURL(e searchEntry) string {
	candidates := []string{
		strings.TrimSpace(e.WebpageURL),
		strings.TrimSpace(e.PermalinkURL),
		strings.TrimSpace(e.URL),
	}
	for _, cand := range candidates {
		if !looksLikeURL(cand) {
			continue
		}
		lower := strings.ToLower(cand)
		if strings.Contains(lower, "/search") || strings.Contains(lower, "/discover") || strings.Contains(lower, "/you/library") {
			continue
		}
		return cand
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
