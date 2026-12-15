// Package playlist manages local user playlists and the special Liked list.
// Both are persisted as JSON files under the juke data directory. Tracks store
// only metadata plus the durable Query/URL; stream URLs are resolved fresh at
// playback time and never saved.
package playlist

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"juke/internal/store"
	"juke/internal/track"
)

const (
	// PlaylistsFile stores user-created playlists.
	PlaylistsFile = "playlists.json"
	// LikedFile stores the quick "Liked" list.
	LikedFile = "liked.json"
	// LikedName is the reserved display name of the Liked list.
	LikedName = "Liked"
)

var (
	// ErrNotFound indicates a playlist name does not exist.
	ErrNotFound = errors.New("playlist not found")
	// ErrExists indicates a playlist with the same name already exists.
	ErrExists = errors.New("playlist already exists")
	// ErrInvalidName indicates an empty or reserved playlist name.
	ErrInvalidName = errors.New("invalid playlist name")
	// ErrNotLiked indicates a track is not in the Liked list.
	ErrNotLiked = errors.New("track is not in Liked")
)

// Playlist is a named, ordered collection of tracks.
type Playlist struct {
	Name      string        `json:"name"`
	Tracks    []track.Track `json:"tracks"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

// LikedTrack is a track in the Liked list along with when it was liked.
type LikedTrack struct {
	track.Track
	AddedAt time.Time `json:"added_at"`
}

type playlistsFile struct {
	Playlists []Playlist `json:"playlists"`
}

type likedFile struct {
	Tracks []LikedTrack `json:"tracks"`
}

func normalizeName(name string) string {
	return strings.TrimSpace(name)
}

func loadPlaylists() ([]Playlist, error) {
	var f playlistsFile
	if err := store.ReadJSON(PlaylistsFile, &f); err != nil {
		return nil, err
	}
	if f.Playlists == nil {
		f.Playlists = []Playlist{}
	}
	for i := range f.Playlists {
		if f.Playlists[i].Tracks == nil {
			f.Playlists[i].Tracks = []track.Track{}
		}
	}
	return f.Playlists, nil
}

func savePlaylists(lists []Playlist) error {
	if lists == nil {
		lists = []Playlist{}
	}
	return store.WriteJSON(PlaylistsFile, playlistsFile{Playlists: lists})
}

func indexOfPlaylist(lists []Playlist, name string) int {
	name = normalizeName(name)
	for i := range lists {
		if strings.EqualFold(lists[i].Name, name) {
			return i
		}
	}
	return -1
}

// List returns all user playlists in creation order.
func List() ([]Playlist, error) {
	return loadPlaylists()
}

// Create adds a new empty playlist. Names are case-insensitively unique and
// "Liked" is reserved for the built-in Liked list.
func Create(name string) error {
	name = normalizeName(name)
	if name == "" {
		return ErrInvalidName
	}
	if strings.EqualFold(name, LikedName) {
		return fmt.Errorf("%w: %q is reserved for the Liked list", ErrInvalidName, LikedName)
	}
	lists, err := loadPlaylists()
	if err != nil {
		return err
	}
	if indexOfPlaylist(lists, name) >= 0 {
		return fmt.Errorf("%w: %q", ErrExists, name)
	}
	now := time.Now()
	lists = append(lists, Playlist{
		Name:      name,
		Tracks:    []track.Track{},
		CreatedAt: now,
		UpdatedAt: now,
	})
	return savePlaylists(lists)
}

// Get returns the playlist with the given name (case-insensitive).
func Get(name string) (Playlist, error) {
	lists, err := loadPlaylists()
	if err != nil {
		return Playlist{}, err
	}
	idx := indexOfPlaylist(lists, name)
	if idx < 0 {
		return Playlist{}, fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	return lists[idx], nil
}

// Delete removes a playlist permanently.
func Delete(name string) error {
	lists, err := loadPlaylists()
	if err != nil {
		return err
	}
	idx := indexOfPlaylist(lists, name)
	if idx < 0 {
		return fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	lists = append(lists[:idx], lists[idx+1:]...)
	return savePlaylists(lists)
}

// AddTrack appends trk to the named playlist. Duplicate tracks (same
// identity) are ignored; added reports whether the playlist changed.
func AddTrack(name string, trk track.Track) (added bool, err error) {
	lists, err := loadPlaylists()
	if err != nil {
		return false, err
	}
	idx := indexOfPlaylist(lists, name)
	if idx < 0 {
		return false, fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	clean := trk.Clean()
	key := clean.Identity()
	for _, existing := range lists[idx].Tracks {
		if key != "" && existing.Identity() == key {
			return false, nil
		}
	}
	lists[idx].Tracks = append(lists[idx].Tracks, clean)
	lists[idx].UpdatedAt = time.Now()
	return true, savePlaylists(lists)
}

// AddTracks appends multiple tracks to the named playlist in one disk write,
// skipping duplicates (by identity). It returns the number of tracks added.
// This keeps public playlist imports fast for large playlists.
func AddTracks(name string, tracks []track.Track) (added int, err error) {
	lists, err := loadPlaylists()
	if err != nil {
		return 0, err
	}
	idx := indexOfPlaylist(lists, name)
	if idx < 0 {
		return 0, fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	seen := make(map[string]bool, len(lists[idx].Tracks)+len(tracks))
	for _, existing := range lists[idx].Tracks {
		if key := existing.Identity(); key != "" {
			seen[key] = true
		}
	}
	for _, trk := range tracks {
		clean := trk.Clean()
		key := clean.Identity()
		if key != "" && seen[key] {
			continue
		}
		lists[idx].Tracks = append(lists[idx].Tracks, clean)
		if key != "" {
			seen[key] = true
		}
		added++
	}
	if added == 0 {
		return 0, nil
	}
	lists[idx].UpdatedAt = time.Now()
	if err := savePlaylists(lists); err != nil {
		return 0, err
	}
	return added, nil
}

// RemoveTrack removes the track selected by selector (a 1-based index or a
// case-insensitive substring of the track's display name/query) from a
// playlist and returns the removed track.
func RemoveTrack(name, selector string) (track.Track, error) {
	lists, err := loadPlaylists()
	if err != nil {
		return track.Track{}, err
	}
	idx := indexOfPlaylist(lists, name)
	if idx < 0 {
		return track.Track{}, fmt.Errorf("%w: %q", ErrNotFound, name)
	}
	pos, err := selectorIndex(lists[idx].Tracks, selector)
	if err != nil {
		return track.Track{}, err
	}
	removed := lists[idx].Tracks[pos]
	lists[idx].Tracks = append(lists[idx].Tracks[:pos], lists[idx].Tracks[pos+1:]...)
	lists[idx].UpdatedAt = time.Now()
	if err := savePlaylists(lists); err != nil {
		return track.Track{}, err
	}
	return removed, nil
}

func loadLiked() ([]LikedTrack, error) {
	var f likedFile
	if err := store.ReadJSON(LikedFile, &f); err != nil {
		return nil, err
	}
	if f.Tracks == nil {
		f.Tracks = []LikedTrack{}
	}
	return f.Tracks, nil
}

func saveLiked(tracks []LikedTrack) error {
	if tracks == nil {
		tracks = []LikedTrack{}
	}
	return store.WriteJSON(LikedFile, likedFile{Tracks: tracks})
}

// LoadLiked returns the Liked list, most recently liked first.
func LoadLiked() ([]LikedTrack, error) {
	return loadLiked()
}

// LikedTracks returns the tracks of the Liked list without AddedAt metadata.
func LikedTracks() ([]track.Track, error) {
	liked, err := loadLiked()
	if err != nil {
		return nil, err
	}
	out := make([]track.Track, 0, len(liked))
	for _, item := range liked {
		out = append(out, item.Track)
	}
	return out, nil
}

// IsLiked reports whether trk is already in the Liked list.
func IsLiked(trk track.Track) (bool, error) {
	liked, err := loadLiked()
	if err != nil {
		return false, err
	}
	return likedIndex(liked, trk) >= 0, nil
}

func likedIndex(liked []LikedTrack, trk track.Track) int {
	key := trk.Identity()
	if key == "" {
		return -1
	}
	for i := range liked {
		if liked[i].Identity() == key {
			return i
		}
	}
	return -1
}

// Like adds trk to the front of the Liked list. added is false if it was
// already liked.
func Like(trk track.Track) (added bool, err error) {
	liked, err := loadLiked()
	if err != nil {
		return false, err
	}
	if likedIndex(liked, trk) >= 0 {
		return false, nil
	}
	item := LikedTrack{Track: trk.Clean(), AddedAt: time.Now()}
	liked = append([]LikedTrack{item}, liked...)
	return true, saveLiked(liked)
}

// Unlike removes the track selected by selector (1-based index or substring)
// from the Liked list and returns it.
func Unlike(selector string) (track.Track, error) {
	liked, err := loadLiked()
	if err != nil {
		return track.Track{}, err
	}
	tracks := make([]track.Track, len(liked))
	for i := range liked {
		tracks[i] = liked[i].Track
	}
	pos, err := selectorIndex(tracks, selector)
	if err != nil {
		return track.Track{}, fmt.Errorf("%w: %v", ErrNotLiked, err)
	}
	removed := liked[pos].Track
	liked = append(liked[:pos], liked[pos+1:]...)
	if err := saveLiked(liked); err != nil {
		return track.Track{}, err
	}
	return removed, nil
}

// ToggleLiked adds trk if it is not liked, or removes it if it is. The
// returned liked value is the new state.
func ToggleLiked(trk track.Track) (liked bool, err error) {
	list, err := loadLiked()
	if err != nil {
		return false, err
	}
	if pos := likedIndex(list, trk); pos >= 0 {
		list = append(list[:pos], list[pos+1:]...)
		return false, saveLiked(list)
	}
	item := LikedTrack{Track: trk.Clean(), AddedAt: time.Now()}
	list = append([]LikedTrack{item}, list...)
	return true, saveLiked(list)
}

// selectorIndex resolves a user selector against tracks: either a 1-based
// index or a case-insensitive substring of the display name or Query.
func selectorIndex(tracks []track.Track, selector string) (int, error) {
	sel := strings.TrimSpace(selector)
	if sel == "" {
		return -1, errors.New("selector cannot be empty")
	}
	if n, err := strconv.Atoi(sel); err == nil {
		if n < 1 || n > len(tracks) {
			if len(tracks) == 0 {
				return -1, errors.New("list is empty")
			}
			return -1, fmt.Errorf("index %d out of range (1-%d)", n, len(tracks))
		}
		return n - 1, nil
	}
	needle := strings.ToLower(sel)
	for i, t := range tracks {
		if strings.Contains(strings.ToLower(t.DisplayName()), needle) ||
			strings.Contains(strings.ToLower(t.Query), needle) {
			return i, nil
		}
	}
	return -1, fmt.Errorf("no track matching %q", sel)
}
