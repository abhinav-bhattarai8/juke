// Package queue persists the playback queue and lightweight now-playing state
// in a local JSON file. Because every CLI invocation is a separate process,
// this file is the shared state between `play`, `queue`, `next`, `prev` and
// the TUI. Only durable metadata/Query values are stored, never stream URLs.
package queue

import (
	"errors"

	"juke/internal/store"
	"juke/internal/track"
)

// FileName is the JSON file under the juke data directory.
const FileName = "queue.json"

var (
	// ErrQueueEmpty means the queue has no items.
	ErrQueueEmpty = errors.New("queue is empty")
	// ErrEndOfQueue means there is no next track.
	ErrEndOfQueue = errors.New("end of queue")
	// ErrStartOfQueue means there is no previous track.
	ErrStartOfQueue = errors.New("start of queue")
	// ErrBadIndex means an index is outside the queue bounds.
	ErrBadIndex = errors.New("queue index out of range")
)

// State is the persisted queue state.
//
// Items is the ordered queue. Index points at the item currently playing from
// the queue (-1 when an ad-hoc track is playing or nothing is active).
// NowPlaying holds metadata for whatever was last started (ad-hoc or queued).
type State struct {
	Items      []track.Track `json:"items"`
	Index      int           `json:"index"`
	NowPlaying *track.Track  `json:"now_playing,omitempty"`
}

// DefaultState returns an empty queue with no active index.
func DefaultState() State {
	return State{Items: []track.Track{}, Index: -1}
}

// Load reads the queue state. Missing files yield DefaultState.
func Load() (State, error) {
	st := DefaultState()
	if err := store.ReadJSON(FileName, &st); err != nil {
		return DefaultState(), err
	}
	if st.Items == nil {
		st.Items = []track.Track{}
	}
	if st.Index < -1 {
		st.Index = -1
	}
	if st.Index >= len(st.Items) {
		st.Index = len(st.Items) - 1
	}
	if st.NowPlaying != nil {
		np := st.NowPlaying.Clean()
		st.NowPlaying = &np
	}
	return st, nil
}

// Save writes the queue state to disk.
func Save(st State) error {
	if st.Items == nil {
		st.Items = []track.Track{}
	}
	if st.Index < -1 {
		st.Index = -1
	}
	return store.WriteJSON(FileName, st)
}

// Add appends trk to the queue and returns its 1-based position. It does not
// start playback.
func Add(trk track.Track) (position int, err error) {
	st, err := Load()
	if err != nil {
		return 0, err
	}
	st.Items = append(st.Items, trk.Clean())
	if err := Save(st); err != nil {
		return 0, err
	}
	return len(st.Items), nil
}

// Clear empties the queue while preserving NowPlaying metadata.
func Clear() error {
	st, err := Load()
	if err != nil {
		return err
	}
	st.Items = []track.Track{}
	st.Index = -1
	return Save(st)
}

// SetNowPlaying records the currently playing track without altering queue
// items or position. Useful for ad-hoc `play` commands and TUI selection.
func SetNowPlaying(trk track.Track) error {
	st, err := Load()
	if err != nil {
		return err
	}
	clean := trk.Clean()
	st.NowPlaying = &clean
	return Save(st)
}

// ClearNowPlaying removes the now-playing metadata (used on stop/reset).
func ClearNowPlaying() error {
	st, err := Load()
	if err != nil {
		return err
	}
	st.NowPlaying = nil
	return Save(st)
}

// SetPosition marks index as the active queue item and updates NowPlaying.
func SetPosition(index int, played track.Track) error {
	st, err := Load()
	if err != nil {
		return err
	}
	if index < 0 || index >= len(st.Items) {
		return ErrBadIndex
	}
	st.Index = index
	clean := played.Clean()
	st.NowPlaying = &clean
	return Save(st)
}

// Replace swaps the queue contents (e.g. when playing a playlist) and sets the
// active index and now-playing track.
func Replace(items []track.Track, index int, played track.Track) error {
	if index < 0 || index >= len(items) {
		return ErrBadIndex
	}
	cleaned := make([]track.Track, len(items))
	for i, item := range items {
		cleaned[i] = item.Clean()
	}
	np := played.Clean()
	return Save(State{Items: cleaned, Index: index, NowPlaying: &np})
}

// Remove deletes the item at index and adjusts the active index if needed.
func Remove(index int) error {
	st, err := Load()
	if err != nil {
		return err
	}
	if index < 0 || index >= len(st.Items) {
		return ErrBadIndex
	}
	st.Items = append(st.Items[:index], st.Items[index+1:]...)
	switch {
	case st.Index == index:
		// The active item was removed; keep the position pointing at the item
		// that shifted into its slot, or back up at the end.
		if st.Index >= len(st.Items) {
			st.Index = len(st.Items) - 1
		}
	case st.Index > index:
		st.Index--
	}
	return Save(st)
}
