package resolver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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

// VideoPlayerClients lists yt-dlp client profiles tried when resolving video.
// Each candidate is preflighted against googlevideo before being returned, so
// profiles that produce HTTP 403 URLs are skipped automatically.
var VideoPlayerClients = []string{
	"",
	"web",
	"mweb",
	"tv",
	"android_vr",
}

type ytdlpFormat struct {
	FormatID         string            `json:"format_id"`
	URL              string            `json:"url"`
	ACodec           string            `json:"acodec"`
	VCodec           string            `json:"vcodec"`
	ABR              float64           `json:"abr"`
	Height           int               `json:"height"`
	Protocol         string            `json:"protocol"`
	HTTPHeaders      map[string]string `json:"http_headers"`
	RequestedFormats []ytdlpFormat     `json:"requested_formats"`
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
	RequestedFormats   []ytdlpFormat     `json:"requested_formats"`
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
		// YouTube usually offers separate DASH video-only + audio-only
		// progressive HTTP URLs. Ask yt-dlp for a video+audio pair, falling
		// back to a muxed progressive stream when one exists. The two HTTP URLs
		// are passed to mpv as the video file plus --audio-file.
		"-f", "bestvideo[protocol^=http][height<=720]+bestaudio[protocol^=http]/best[protocol^=http][vcodec!=none][acodec!=none]/best[protocol^=http][vcodec!=none]+bestaudio[protocol^=http]/best[protocol^=http]/best",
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

	videoURL, videoHeaders, audioURL, audioHeaders := extractVideoStreams(entry)
	if videoURL == "" {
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

	// Preflight both stream URLs; a 403 here would make mpv exit instantly.
	// Returning an error lets the caller try the next client profile.
	if len(audioHeaders) == 0 {
		audioHeaders = videoHeaders
	}
	if err := preflightMediaURL(ctx, videoURL, videoHeaders, "video"); err != nil {
		return track.Track{}, err
	}
	if strings.TrimSpace(audioURL) != "" {
		if err := preflightMediaURL(ctx, audioURL, audioHeaders, "audio"); err != nil {
			return track.Track{}, err
		}
	}

	return track.Track{
		Title:            title,
		Artist:           artist,
		Query:            durable,
		Duration:         time.Duration(duration * float64(time.Second)),
		Video:            true,
		StreamURL:        videoURL,
		HTTPHeaders:      videoHeaders,
		AudioURL:         audioURL,
		AudioHTTPHeaders: audioHeaders,
	}, nil
}

// preflightMediaURL performs a tiny ranged GET with the stream's headers to
// make sure googlevideo will actually serve the URL. Transient 403s are retried
// briefly, mirroring the audio player's load retry behavior.
func preflightMediaURL(ctx context.Context, rawURL string, headers map[string]string, kind string) error {
	if strings.TrimSpace(rawURL) == "" {
		return nil
	}
	client := &http.Client{Timeout: 8 * time.Second}
	delays := []time.Duration{0, 500 * time.Millisecond, 1000 * time.Millisecond}
	var lastErr error

	for i, delay := range delays {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return fmt.Errorf("build %s preflight request: %w", kind, err)
		}
		req.Header.Set("Range", "bytes=0-0")
		for k, v := range headers {
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			if k == "" || v == "" {
				continue
			}
			switch strings.ToLower(k) {
			case "host", "content-length", "connection", "accept-encoding", "range":
				continue
			}
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("%s stream preflight failed: %w", kind, err)
			if i < len(delays)-1 {
				continue
			}
			return lastErr
		}
		code := resp.StatusCode
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16))
		_ = resp.Body.Close()
		if code >= 200 && code < 300 {
			return nil
		}
		lastErr = fmt.Errorf("%s stream rejected with HTTP %d", kind, code)
		if code == http.StatusForbidden || code == http.StatusTooManyRequests || code >= 500 {
			if i < len(delays)-1 {
				continue
			}
		}
		return lastErr
	}
	if lastErr == nil {
		lastErr = errors.New("unknown preflight error")
	}
	return lastErr
}

// extractVideoStreams picks the best video URL and optional separate audio URL
// from yt-dlp metadata. YouTube normally returns a requested video+audio pair
// (requested_formats); muxed progressive formats are supported as a fallback.
func extractVideoStreams(entry ytdlpEntry) (videoURL string, videoHeaders map[string]string, audioURL string, audioHeaders map[string]string) {
	entryHeaders := entry.HTTPHeaders

	usable := func(u, protocol string) bool {
		u = strings.TrimSpace(u)
		if u == "" || isTVHTML5URL(u) || isHLSURL(u, protocol) {
			return false
		}
		return true
	}
	hasVideo := func(f ytdlpFormat) bool {
		vc := strings.ToLower(strings.TrimSpace(f.VCodec))
		return vc != "" && vc != "none"
	}
	hasAudio := func(f ytdlpFormat) bool {
		ac := strings.ToLower(strings.TrimSpace(f.ACodec))
		return ac != "" && ac != "none"
	}

	// 1. request_downloads / requested_formats carries yt-dlp's selected pair.
	var requested []ytdlpFormat
	for _, rd := range entry.RequestedDownloads {
		if len(rd.RequestedFormats) > 0 {
			requested = append(requested, rd.RequestedFormats...)
		} else if usable(rd.URL, rd.Protocol) {
			requested = append(requested, rd)
		}
	}
	if len(entry.RequestedFormats) > 0 {
		requested = append(requested, entry.RequestedFormats...)
	}
	if len(requested) > 0 {
		var bestVideo, bestAudio *ytdlpFormat
		for i := range requested {
			f := &requested[i]
			if !usable(f.URL, f.Protocol) {
				continue
			}
			if hasVideo(*f) && hasAudio(*f) {
				// Muxed stream: use it directly, no separate audio needed.
				return strings.TrimSpace(f.URL), firstHeaders(f.HTTPHeaders, entryHeaders), "", nil
			}
			if hasVideo(*f) && (bestVideo == nil || f.Height > bestVideo.Height) {
				bestVideo = f
			}
			if hasAudio(*f) && !hasVideo(*f) && (bestAudio == nil || f.ABR > bestAudio.ABR) {
				bestAudio = f
			}
		}
		if bestVideo != nil {
			videoURL = strings.TrimSpace(bestVideo.URL)
			videoHeaders = firstHeaders(bestVideo.HTTPHeaders, entryHeaders)
			if bestAudio != nil {
				audioURL = strings.TrimSpace(bestAudio.URL)
				audioHeaders = firstHeaders(bestAudio.HTTPHeaders, videoHeaders)
			}
			return videoURL, videoHeaders, audioURL, audioHeaders
		}
	}

	// 2. Muxed progressive entry URL fast path.
	if usable(entry.URL, entry.Protocol) && (strings.EqualFold(entry.VCodec, "") || !strings.EqualFold(entry.VCodec, "none")) &&
		(strings.EqualFold(entry.ACodec, "") || !strings.EqualFold(entry.ACodec, "none")) {
		return strings.TrimSpace(entry.URL), entryHeaders, "", nil
	}

	// 3. Fall back to scanning all formats for the best muxed or video+audio pair.
	var bestMuxed, bestVideo, bestAudio *ytdlpFormat
	for i := range entry.Formats {
		f := &entry.Formats[i]
		if !usable(f.URL, f.Protocol) {
			continue
		}
		v, a := hasVideo(*f), hasAudio(*f)
		switch {
		case v && a:
			if bestMuxed == nil || f.Height > bestMuxed.Height {
				bestMuxed = f
			}
		case v:
			if bestVideo == nil || f.Height > bestVideo.Height {
				bestVideo = f
			}
		case a:
			if bestAudio == nil || f.ABR > bestAudio.ABR {
				bestAudio = f
			}
		}
	}
	if bestVideo != nil {
		videoURL = strings.TrimSpace(bestVideo.URL)
		videoHeaders = firstHeaders(bestVideo.HTTPHeaders, entryHeaders)
		if bestAudio != nil {
			audioURL = strings.TrimSpace(bestAudio.URL)
			audioHeaders = firstHeaders(bestAudio.HTTPHeaders, videoHeaders)
		}
		return videoURL, videoHeaders, audioURL, audioHeaders
	}
	if bestMuxed != nil {
		return strings.TrimSpace(bestMuxed.URL), firstHeaders(bestMuxed.HTTPHeaders, entryHeaders), "", nil
	}
	if usable(entry.URL, entry.Protocol) {
		return strings.TrimSpace(entry.URL), entryHeaders, "", nil
	}
	return "", nil, "", nil
}

func firstHeaders(primary, fallback map[string]string) map[string]string {
	if len(primary) > 0 {
		return primary
	}
	return fallback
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
