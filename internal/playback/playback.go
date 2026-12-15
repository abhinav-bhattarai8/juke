// Package playback orchestrates stream resolution and playback. It preserves
// the existing reliability strategy: try each yt-dlp client profile in order
// with per-attempt timeouts, deduplicate candidate stream URLs, and rely on
// player.PlayURL's pipe retry logic for transient googlevideo.com 403s.
//
// It also records history and now-playing state so every CLI command and the
// TUI stay in sync through the local JSON files.
package playback

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"

	"juke/internal/config"
	"juke/internal/history"
	"juke/internal/player"
	"juke/internal/playlist"
	"juke/internal/queue"
	"juke/internal/resolver"
	"juke/internal/track"
)

const (
	// PlayTimeout bounds a whole resolve-and-play operation.
	PlayTimeout = 45 * time.Second
	// AttemptTimeout bounds a single yt-dlp client-profile attempt so one stuck
	// run cannot consume the whole deadline.
	AttemptTimeout = 12 * time.Second
)

// Manager ties together the mpv IPC client, resolver and local stores.
type Manager struct {
	Player *player.Client
	// Source is the default discovery/playback source for plain search
	// queries ("auto", "youtube-music", "youtube", "soundcloud").
	Source string
	// Repeat controls queue wrap/repeat behavior: "off", "all", or "one".
	Repeat string
	// Shuffle makes next-track selection pick a random other queue item.
	Shuffle bool
}

// New returns a Manager using the default user-scoped mpv named pipe and the
// configured default source/playback options.
func New() *Manager {
	cfg := config.Load()
	source := resolver.NormalizeSource(cfg.DefaultSource)
	if !resolver.ValidSource(source) {
		source = "auto"
	}
	return &Manager{
		Player:  player.New(player.DefaultPipeName()),
		Source:  source,
		Repeat:  cfg.Repeat,
		Shuffle: cfg.Shuffle,
	}
}

// isLocalFile reports whether path exists and is a regular file.
func isLocalFile(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// withDefaultTimeout adds PlayTimeout when the caller did not already set a
// deadline, keeping every entry point bounded.
func withDefaultTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, PlayTimeout)
}

// ResolveAndPlay resolves query/URL into a playable stream and starts it in
// mpv, trying yt-dlp client profiles until one succeeds.
func (m *Manager) ResolveAndPlay(ctx context.Context, query string) (track.Track, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return track.Track{}, errors.New("search query cannot be empty")
	}

	// Downloaded/local audio files play directly through mpv without yt-dlp.
	if isLocalFile(q) {
		abs := q
		if a, err := filepath.Abs(q); err == nil {
			abs = a
		}
		if playErr := m.Player.PlayURL(abs, nil); playErr != nil {
			return track.Track{}, playErr
		}
		base := filepath.Base(abs)
		title := strings.TrimSuffix(base, filepath.Ext(base))
		return track.Track{Title: title, Query: abs}, nil
	}

	source := resolver.NormalizeSource(m.Source)
	if !resolver.ValidSource(source) {
		source = "auto"
	}
	isURL := looksLikeURL(q)

	var (
		played  track.Track
		lastErr error
	)
	triedURLs := make(map[string]bool)

	tryProfile := func(profile, src string) bool {
		attemptCtx, attemptCancel := context.WithTimeout(ctx, AttemptTimeout)
		resolved, err := resolver.ResolveWithClientSource(attemptCtx, q, profile, src)
		attemptCancel()
		if err != nil {
			lastErr = err
			return false
		}
		if resolved.StreamURL == "" || triedURLs[resolved.StreamURL] {
			return false
		}
		triedURLs[resolved.StreamURL] = true

		if playErr := m.Player.PlayURL(resolved.StreamURL, resolved.HTTPHeaders); playErr != nil {
			lastErr = playErr
			return false
		}
		played = resolved
		lastErr = nil
		return true
	}

	for _, clientProfile := range resolver.DefaultPlayerClients {
		if tryProfile(clientProfile, source) {
			break
		}
	}

	// Auto source fallback: if YouTube search resolution failed for a plain
	// query, try SoundCloud before giving up.
	if played.StreamURL == "" && source == "auto" && !isURL && ctx.Err() == nil {
		tryProfile(resolver.DefaultPlayerClients[0], "soundcloud")
	}

	if lastErr != nil && played.StreamURL == "" {
		return track.Track{}, lastErr
	}
	if played.StreamURL == "" {
		return track.Track{}, errors.New("yt-dlp did not return a playable stream")
	}
	if strings.TrimSpace(played.Query) == "" {
		played.Query = q
	}
	return played, nil
}

func looksLikeURL(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// PlayQuery resolves and plays an immediate search query or URL, records it in
// history and updates the persisted now-playing metadata.
func (m *Manager) PlayQuery(ctx context.Context, query string) (track.Track, error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	trk, err := m.ResolveAndPlay(ctx, query)
	if err != nil {
		return track.Track{}, err
	}
	played := trk.Clean()
	// History/now-playing persistence is best-effort: failures must not turn a
	// successful playback into an error.
	_ = history.Record(played)
	_ = queue.SetNowPlaying(played)
	return played, nil
}

// PlayStored plays an already-stored track (from history, queue, playlist or
// Liked) by resolving a fresh stream URL from its Query/URL. It records
// history but leaves queue positioning to the caller.
func (m *Manager) PlayStored(ctx context.Context, trk track.Track) (track.Track, error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	target := strings.TrimSpace(trk.Query)
	fallback := strings.TrimSpace(strings.TrimSpace(trk.Title) + " " + strings.TrimSpace(trk.Artist))
	if target == "" {
		target = fallback
	}
	if target == "" {
		return track.Track{}, errors.New("track has no query or URL to resolve")
	}

	resolved, err := m.ResolveAndPlay(ctx, target)
	usedFallback := false
	if err != nil && !isLocalFile(target) && fallback != "" && !strings.EqualFold(fallback, target) {
		// A stored URL may have been removed; fall back to a metadata search.
		if alt, altErr := m.ResolveAndPlay(ctx, fallback); altErr == nil {
			resolved, err = alt, nil
			usedFallback = true
		}
	}
	if err != nil {
		return track.Track{}, err
	}

	// Prefer stored metadata so the track keeps its identity across history and
	// playlists, filling blanks from the fresh resolution. If the stored URL
	// failed and the metadata fallback worked, adopt the fresh reference.
	played := trk.Clean()
	if played.Title == "" {
		played.Title = resolved.Title
	}
	if played.Artist == "" {
		played.Artist = resolved.Artist
	}
	if played.Query == "" || usedFallback {
		played.Query = resolved.Query
	}
	if played.Duration == 0 {
		played.Duration = resolved.Duration
	}
	played = played.Clean()

	_ = history.Record(played)
	return played, nil
}

// PlayTrack plays a stored track and updates now-playing metadata. Use this for
// ad-hoc playback (history replay, TUI selection) that does not belong to the
// queue.
func (m *Manager) PlayTrack(ctx context.Context, trk track.Track) (track.Track, error) {
	played, err := m.PlayStored(ctx, trk)
	if err != nil {
		return track.Track{}, err
	}
	_ = queue.SetNowPlaying(played)
	return played, nil
}

// ResolveMetadata resolves only display metadata (Title, Artist, Duration,
// Query) without keeping any stream URL. Search queries go through YouTube
// Music suggestions; URLs are inspected with yt-dlp. Stream URLs are explicitly
// cleared so they can never be persisted.
func (m *Manager) ResolveMetadata(ctx context.Context, query string) (track.Track, error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	q := strings.TrimSpace(query)
	if q == "" {
		return track.Track{}, errors.New("search query cannot be empty")
	}

	if isLocalFile(q) {
		abs := q
		if a, err := filepath.Abs(q); err == nil {
			abs = a
		}
		base := filepath.Base(abs)
		return track.Track{
			Title: strings.TrimSuffix(base, filepath.Ext(base)),
			Query: abs,
		}, nil
	}

	lower := strings.ToLower(q)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		var lastErr error
		for _, clientProfile := range resolver.DefaultPlayerClients {
			attemptCtx, attemptCancel := context.WithTimeout(ctx, AttemptTimeout)
			trk, err := resolver.ResolveWithClient(attemptCtx, q, clientProfile)
			attemptCancel()
			if err == nil {
				trk.Query = q
				trk.StreamURL = ""
				trk.HTTPHeaders = nil
				return trk.Clean(), nil
			}
			lastErr = err
		}
		return track.Track{}, lastErr
	}

	source := resolver.NormalizeSource(m.Source)
	if !resolver.ValidSource(source) {
		source = "auto"
	}
	results, err := resolver.SearchWithSource(ctx, q, source, 1)
	if err != nil {
		return track.Track{}, err
	}
	if len(results) == 0 {
		return track.Track{}, fmt.Errorf("no results for %q", q)
	}
	trk := results[0]
	trk.StreamURL = ""
	trk.HTTPHeaders = nil
	return trk.Clean(), nil
}

// PlayNext advances the persisted queue and starts the next track.
func (m *Manager) PlayNext(ctx context.Context) (track.Track, error) {
	st, err := queue.Load()
	if err != nil {
		return track.Track{}, err
	}
	if len(st.Items) == 0 {
		return track.Track{}, queue.ErrQueueEmpty
	}
	repeat := strings.ToLower(strings.TrimSpace(m.Repeat))
	if repeat == "" {
		repeat = config.Load().Repeat
	}
	var nextIdx int
	if m.Shuffle && len(st.Items) > 1 {
		nextIdx = rand.Intn(len(st.Items))
		if st.Index >= 0 && nextIdx == st.Index {
			nextIdx = (nextIdx + 1) % len(st.Items)
		}
	} else {
		nextIdx = st.Index + 1
		if st.Index < 0 {
			nextIdx = 0
		}
		if nextIdx >= len(st.Items) {
			if repeat == "all" {
				nextIdx = 0
			} else {
				return track.Track{}, queue.ErrEndOfQueue
			}
		}
	}

	played, err := m.PlayStored(ctx, st.Items[nextIdx])
	if err != nil {
		return track.Track{}, err
	}
	if err := queue.SetPosition(nextIdx, played); err != nil {
		return played, fmt.Errorf("played, but failed to update queue position: %w", err)
	}
	return played, nil
}

// PlayPrev moves the persisted queue back one item and starts it.
func (m *Manager) PlayPrev(ctx context.Context) (track.Track, error) {
	st, err := queue.Load()
	if err != nil {
		return track.Track{}, err
	}
	if len(st.Items) == 0 {
		return track.Track{}, queue.ErrQueueEmpty
	}
	if st.Index <= 0 {
		return track.Track{}, queue.ErrStartOfQueue
	}
	prevIdx := st.Index - 1

	played, err := m.PlayStored(ctx, st.Items[prevIdx])
	if err != nil {
		return track.Track{}, err
	}
	if err := queue.SetPosition(prevIdx, played); err != nil {
		return played, fmt.Errorf("played, but failed to update queue position: %w", err)
	}
	return played, nil
}

// PlayQueueItem starts the queue item at index (0-based) and marks it active.
func (m *Manager) PlayQueueItem(ctx context.Context, index int) (track.Track, error) {
	st, err := queue.Load()
	if err != nil {
		return track.Track{}, err
	}
	if index < 0 || index >= len(st.Items) {
		return track.Track{}, queue.ErrBadIndex
	}
	played, err := m.PlayStored(ctx, st.Items[index])
	if err != nil {
		return track.Track{}, err
	}
	if err := queue.SetPosition(index, played); err != nil {
		return played, fmt.Errorf("played, but failed to update queue position: %w", err)
	}
	return played, nil
}

// PlayList replaces the queue with a local playlist (or the Liked list when
// name is "Liked") and starts the track at start (0-based).
func (m *Manager) PlayList(ctx context.Context, name string, start int) (track.Track, error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	var tracks []track.Track
	if strings.EqualFold(strings.TrimSpace(name), playlist.LikedName) {
		liked, err := playlist.LikedTracks()
		if err != nil {
			return track.Track{}, err
		}
		tracks = liked
	} else {
		pl, err := playlist.Get(name)
		if err != nil {
			return track.Track{}, err
		}
		tracks = append([]track.Track(nil), pl.Tracks...)
	}
	if len(tracks) == 0 {
		return track.Track{}, fmt.Errorf("%q is empty", name)
	}
	if start < 0 || start >= len(tracks) {
		return track.Track{}, fmt.Errorf("track index %d out of range (1-%d)", start+1, len(tracks))
	}

	played, err := m.PlayStored(ctx, tracks[start])
	if err != nil {
		return track.Track{}, err
	}
	if err := queue.Replace(tracks, start, played); err != nil {
		return played, fmt.Errorf("played, but failed to update queue state: %w", err)
	}
	return played, nil
}

// PlayTracks replaces the queue with tracks (for example the TUI's local
// Downloads collection) and starts the entry at start (0-based).
func (m *Manager) PlayTracks(ctx context.Context, tracks []track.Track, start int) (track.Track, error) {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	if len(tracks) == 0 {
		return track.Track{}, errors.New("no tracks to play")
	}
	if start < 0 || start >= len(tracks) {
		return track.Track{}, fmt.Errorf("track index %d out of range (1-%d)", start+1, len(tracks))
	}
	played, err := m.PlayStored(ctx, tracks[start])
	if err != nil {
		return track.Track{}, err
	}
	if err := queue.Replace(tracks, start, played); err != nil {
		return played, fmt.Errorf("played, but failed to update queue state: %w", err)
	}
	return played, nil
}

// Stop halts playback and clears now-playing metadata.
func (m *Manager) Stop() error {
	if err := m.Player.Stop(); err != nil {
		return err
	}
	_ = queue.ClearNowPlaying()
	return nil
}

// Reset hard-resets the mpv process/pipe and clears now-playing metadata.
// Queue contents and history are left intact.
func (m *Manager) Reset() {
	m.Player.Reset()
	_ = queue.ClearNowPlaying()
}
