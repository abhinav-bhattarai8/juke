// Package lyrics fetches synced/plain lyrics from LRCLIB (https://lrclib.net),
// a free public lyrics API that needs no account or API key, and caches
// results locally in lyrics-cache.json. LRC timestamps are parsed so the TUI
// can highlight the current line as playback moves.
package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"juke/internal/store"
	"juke/internal/track"
)

const (
	apiBase      = "https://lrclib.net"
	userAgent    = "juke/0.2 (https://github.com/abhinav-bhattarai8/juke)"
	cacheFile    = "lyrics-cache.json"
	maxCacheSize = 200
	maxBodyBytes = 2 << 20
)

// ErrNotFound indicates LRCLIB has no lyrics for the track.
var ErrNotFound = errors.New("lyrics not found")

// Line is one timestamped lyric line.
type Line struct {
	Time time.Duration `json:"time"`
	Text string        `json:"text"`
}

// Result is cached lyric data for a track.
type Result struct {
	Title        string    `json:"title,omitempty"`
	Artist       string    `json:"artist,omitempty"`
	Instrumental bool      `json:"instrumental,omitempty"`
	PlainLyrics  string    `json:"plain_lyrics,omitempty"`
	SyncedLyrics string    `json:"synced_lyrics,omitempty"`
	Lines        []Line    `json:"lines,omitempty"`
	FetchedAt    time.Time `json:"fetched_at"`
}

// Empty reports whether the result has no usable lyric content.
func (r Result) Empty() bool {
	return !r.Instrumental && len(r.Lines) == 0 && strings.TrimSpace(r.PlainLyrics) == ""
}

// lrclibRecord matches the subset of LRCLIB's JSON we need.
type lrclibRecord struct {
	ID           int64   `json:"id"`
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	PlainLyrics  string  `json:"plainLyrics"`
	SyncedLyrics string  `json:"syncedLyrics"`
}

// Fetch looks up lyrics for trk, consulting the local cache first. It tries
// LRCLIB's exact /api/get endpoint, then falls back to /api/search.
func Fetch(ctx context.Context, trk track.Track) (Result, error) {
	key := cacheKey(trk)
	cache := loadCache()
	if res, ok := cache[key]; ok && !res.Empty() {
		return res, nil
	}

	title := CleanTitle(trk.Title)
	artist := CleanArtist(trk.Artist)
	if title == "" {
		return Result{}, errors.New("track title is required to fetch lyrics")
	}

	httpCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var exactErr error
	if artist != "" {
		if rec, err := lookupExact(httpCtx, title, artist, trk.Duration); err == nil {
			res := buildResult(rec)
			if !res.Empty() {
				saveCacheResult(cache, key, res)
				return res, nil
			}
		} else {
			exactErr = err
		}
	}

	records, err := search(ctx, title, artist)
	if err != nil {
		if exactErr != nil && !errors.Is(exactErr, ErrNotFound) {
			return Result{}, exactErr
		}
		return Result{}, err
	}
	best := pickBest(records)
	if best == nil {
		return Result{}, ErrNotFound
	}
	res := buildResult(*best)
	if res.Empty() {
		return Result{}, ErrNotFound
	}
	saveCacheResult(cache, key, res)
	return res, nil
}

func lookupExact(ctx context.Context, title, artist string, duration time.Duration) (lrclibRecord, error) {
	params := url.Values{}
	params.Set("track_name", title)
	params.Set("artist_name", artist)
	if duration > 0 {
		params.Set("duration", strconv.Itoa(int(duration.Seconds())))
	}
	var rec lrclibRecord
	if err := getJSON(ctx, apiBase+"/api/get?"+params.Encode(), &rec); err != nil {
		return lrclibRecord{}, err
	}
	return rec, nil
}

func search(ctx context.Context, title, artist string) ([]lrclibRecord, error) {
	params := url.Values{}
	if artist != "" {
		params.Set("track_name", title)
		params.Set("artist_name", artist)
	} else {
		params.Set("q", title)
	}
	var records []lrclibRecord
	// /api/search can occasionally 404 when no match exists; treat like empty.
	if err := getJSON(ctx, apiBase+"/api/search?"+params.Encode(), &records); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if len(records) == 0 && artist != "" {
		// Broaden the query if the fielded search was too strict.
		q := url.Values{}
		q.Set("q", strings.TrimSpace(title+" "+artist))
		if err := getJSON(ctx, apiBase+"/api/search?"+q.Encode(), &records); err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil, ErrNotFound
			}
			return nil, err
		}
	}
	return records, nil
}

func getJSON(ctx context.Context, rawURL string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("lyrics request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("lyrics service returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return fmt.Errorf("read lyrics response: %w", err)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("parse lyrics response: %w", err)
	}
	return nil
}

func pickBest(records []lrclibRecord) *lrclibRecord {
	var synced, plain, instrumental *lrclibRecord
	for i := range records {
		rec := &records[i]
		switch {
		case strings.TrimSpace(rec.SyncedLyrics) != "" && synced == nil:
			synced = rec
		case strings.TrimSpace(rec.PlainLyrics) != "" && plain == nil:
			plain = rec
		case rec.Instrumental && instrumental == nil:
			instrumental = rec
		}
	}
	switch {
	case synced != nil:
		return synced
	case plain != nil:
		return plain
	default:
		return instrumental
	}
}

func buildResult(rec lrclibRecord) Result {
	res := Result{
		Title:        rec.TrackName,
		Artist:       rec.ArtistName,
		Instrumental: rec.Instrumental,
		PlainLyrics:  rec.PlainLyrics,
		SyncedLyrics: rec.SyncedLyrics,
		FetchedAt:    time.Now(),
	}
	if strings.TrimSpace(rec.SyncedLyrics) != "" {
		res.Lines = ParseLRC(rec.SyncedLyrics)
	}
	return res
}

// var bracketRe strips common video/audio suffixes like "(Official Video)" or
// "[Lyrics]" that hurt exact lyric matching but keeps meaningful tags.
var bracketRe = regexp.MustCompile(`(?i)\s*[\(\[\{][^)\]\}]*\b(official|video|audio|lyrics?|visuali[sz]er|m/v|mv|hd|4k|full song|music video)\b[^)\]\}]*[\)\]\}]`)

// CleanTitle removes video/audio noise from YouTube-style titles.
func CleanTitle(title string) string {
	s := strings.TrimSpace(title)
	if s == "" {
		return ""
	}
	cleaned := strings.TrimSpace(bracketRe.ReplaceAllString(s, ""))
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if cleaned == "" {
		return s
	}
	return cleaned
}

// CleanArtist trims YouTube auto-generated " - Topic" suffixes.
func CleanArtist(artist string) string {
	s := strings.TrimSpace(artist)
	s = strings.TrimSpace(strings.TrimSuffix(s, " - Topic"))
	return s
}

// lrcTagRe matches LRC timestamps such as [01:23.45], [1:02], or [00:10.500].
var lrcTagRe = regexp.MustCompile(`\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]`)

// ParseLRC parses timestamped LRC lyrics into sorted lines. Lines with
// multiple leading timestamps emit one entry per timestamp. Metadata tags like
// [ar:Artist] are ignored.
func ParseLRC(raw string) []Line {
	var lines []Line
	for _, rawLine := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		matches := lrcTagRe.FindAllStringSubmatchIndex(line, -1)
		if len(matches) == 0 {
			continue
		}
		// Text starts after the final timestamp tag at the start of the line.
		endTag := matches[len(matches)-1][1]
		text := strings.TrimSpace(line[endTag:])
		for _, m := range matches {
			// Only consume leading timestamps; anything other than previous
			// timestamp tags before this tag means we've reached lyric text.
			if strings.TrimSpace(lrcTagRe.ReplaceAllString(line[:m[0]], "")) != "" {
				break
			}
			minutes, _ := strconv.Atoi(line[m[2]:m[3]])
			seconds, _ := strconv.Atoi(line[m[4]:m[5]])
			var millis int
			if m[6] >= 0 && m[7] > m[6] {
				frac := line[m[6]:m[7]]
				switch len(frac) {
				case 1:
					millis, _ = strconv.Atoi(frac)
					millis *= 100
				case 2:
					millis, _ = strconv.Atoi(frac)
					millis *= 10
				default:
					millis, _ = strconv.Atoi(frac[:3])
				}
			}
			t := time.Duration(minutes)*time.Minute +
				time.Duration(seconds)*time.Second +
				time.Duration(millis)*time.Millisecond
			lines = append(lines, Line{Time: t, Text: text})
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Time < lines[j].Time })
	return lines
}

// LineIndex returns the index of the lyric line active at pos, or -1 if pos is
// before the first line. After the last line it returns the last index.
func LineIndex(lines []Line, pos time.Duration) int {
	if len(lines) == 0 || pos < lines[0].Time {
		return -1
	}
	i := sort.Search(len(lines), func(i int) bool { return lines[i].Time > pos }) - 1
	if i < 0 {
		return -1
	}
	if i >= len(lines) {
		i = len(lines) - 1
	}
	return i
}

// --- cache -----------------------------------------------------------------

func cacheKey(trk track.Track) string {
	key := trk.Identity()
	if key == "" {
		key = strings.ToLower(strings.TrimSpace(trk.Query))
	}
	return key
}

func loadCache() map[string]Result {
	cache := map[string]Result{}
	_ = store.ReadJSON(cacheFile, &cache)
	if cache == nil {
		cache = map[string]Result{}
	}
	return cache
}

func saveCacheResult(cache map[string]Result, key string, res Result) {
	if key == "" {
		return
	}
	cache[key] = res
	if len(cache) > maxCacheSize {
		// Drop the oldest entries by FetchedAt.
		type kv struct {
			key string
			at  time.Time
		}
		all := make([]kv, 0, len(cache))
		for k, v := range cache {
			all = append(all, kv{k, v.FetchedAt})
		}
		sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
		for _, item := range all[:len(all)-maxCacheSize] {
			delete(cache, item.key)
		}
	}
	_ = store.WriteJSON(cacheFile, cache)
}
