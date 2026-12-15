// Package history persists automatically logged playback history in a local
// JSON file. Entries are stored newest-first and de-duplicated by track
// identity so replayed songs increment PlayCount instead of duplicating rows.
package history

import (
	"errors"
	"sort"
	"time"

	"juke/internal/store"
	"juke/internal/track"
)

// FileName is the JSON file under the juke data directory.
const FileName = "history.json"

// MaxEntries caps the history file so it never grows without bound.
const MaxEntries = 1000

// Entry is one played track. Track is embedded so its fields serialize at the
// top level alongside LastPlayed and PlayCount.
type Entry struct {
	track.Track
	LastPlayed time.Time `json:"last_played"`
	PlayCount  int       `json:"play_count"`
}

// Load returns all history entries, newest first. A missing file yields an
// empty slice.
func Load() ([]Entry, error) {
	var entries []Entry
	if err := store.ReadJSON(FileName, &entries); err != nil {
		return nil, err
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].LastPlayed.After(entries[j].LastPlayed)
	})
	return entries, nil
}

// Save replaces the on-disk history with entries.
func Save(entries []Entry) error {
	if entries == nil {
		entries = []Entry{}
	}
	return store.WriteJSON(FileName, entries)
}

// Record logs a played track. If the same track is already in history its
// metadata is refreshed, PlayCount is incremented and it moves to the top.
// Persisted tracks are cleaned so expiring stream URLs are never written.
func Record(trk track.Track) error {
	entries, err := Load()
	if err != nil {
		return err
	}
	clean := trk.Clean()
	now := time.Now()
	key := clean.Identity()

	for i := range entries {
		if key != "" && entries[i].Identity() == key {
			updated := entries[i]
			updated.Track = clean
			updated.LastPlayed = now
			updated.PlayCount++

			// Rebuild the slice to avoid aliasing when moving the entry to the
			// front of the list.
			next := make([]Entry, 0, len(entries))
			next = append(next, updated)
			next = append(next, entries[:i]...)
			next = append(next, entries[i+1:]...)
			entries = next
			if len(entries) > MaxEntries {
				entries = entries[:MaxEntries]
			}
			return Save(entries)
		}
	}

	entry := Entry{Track: clean, LastPlayed: now, PlayCount: 1}
	entries = append([]Entry{entry}, entries...)
	if len(entries) > MaxEntries {
		entries = entries[:MaxEntries]
	}
	return Save(entries)
}

// Recent returns up to limit entries, newest first. A limit <= 0 returns all.
func Recent(limit int) ([]Entry, error) {
	entries, err := Load()
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(entries) > limit {
		entries = entries[:limit]
	}
	return entries, nil
}

// Clear removes all history entries.
func Clear() error {
	return Save([]Entry{})
}

// ErrNoEntries is returned by helpers that need at least one history entry.
var ErrNoEntries = errors.New("history is empty")
