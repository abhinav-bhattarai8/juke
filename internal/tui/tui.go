// Package tui implements juke's compact, high-contrast Bubble Tea interface.
//
// The TUI is a thin presentation layer over playback.Manager, resolver,
// playlist, queue, history and player: every action persists through the same
// local JSON stores and mpv named pipe used by the non-interactive CLI, so
// both interfaces can be mixed freely.
package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"juke/internal/history"
	"juke/internal/playback"
	"juke/internal/player"
	"juke/internal/playlist"
	"juke/internal/queue"
	"juke/internal/resolver"
	"juke/internal/track"
)

// Tabs shown in the top bar.
const (
	tabNow = iota
	tabSearch
	tabQueue
	tabLibrary
	tabHistory
	tabCount
)

var tabNames = [tabCount]string{"Now", "Search", "Queue", "Library", "History"}

// tickInterval controls how often mpv status/progress is refreshed. This is
// what makes the progress-bar playhead move while audio plays.
const tickInterval = time.Second

// --- Bubble Tea messages ---------------------------------------------------

type tickMsg time.Time

type statusMsg struct {
	state    player.State
	position time.Duration
	duration time.Duration
}

type searchDoneMsg struct {
	query   string
	results []track.Track
	err     error
}

type actionDoneMsg struct {
	label  string
	notice string
	track  track.Track
	err    error
}

// collection is a virtual library row: either Liked or a user playlist.
type collection struct {
	name   string
	tracks []track.Track
	liked  bool
}

// Model is the Bubble Tea application state.
type Model struct {
	mgr *playback.Manager

	width, height int
	tab           int

	// Playback status mirrored from mpv on each tick.
	state      player.State
	nowPlaying *track.Track
	position   time.Duration
	duration   time.Duration
	busy       bool
	busyLabel  string
	notice     string

	// Search / YouTube Music suggestions.
	searchInput        textinput.Model
	searchInputFocused bool
	searching          bool
	searchQuery        string
	searchResults      []track.Track
	searchCursor       int

	// Queue view.
	queueState  queue.State
	queueCursor int

	// Library (Liked + playlists) view.
	liked                []playlist.LikedTrack
	playlists            []playlist.Playlist
	libraryCollections   []collection
	libraryCollectionIdx int
	libraryTracks        []track.Track
	libraryPane          int // 0 collections, 1 tracks
	libraryTrackCursor   int

	// History view.
	historyEntries []history.Entry
	historyCursor  int
}

// Run starts the interactive TUI. It blocks until the user quits.
func Run() error {
	m := newModel()
	program := tea.NewProgram(m, tea.WithAltScreen())
	_, err := program.Run()
	return err
}

func newModel() *Model {
	ti := textinput.New()
	ti.Prompt = "› "
	ti.Placeholder = "song, artist, album..."
	ti.CharLimit = 200
	ti.Width = 40

	m := &Model{
		mgr:                playback.New(),
		searchInput:        ti,
		searchInputFocused: false,
		state:              player.StateNotRunning,
		queueState:         queue.DefaultState(),
	}
	m.reloadAll()
	return m
}

// Init kicks off the status/progress tick loop.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(fetchStatusCmd(m.mgr), tickCmd())
}

func tickCmd() tea.Cmd {
	return tea.Tick(tickInterval, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func fetchStatusCmd(mgr *playback.Manager) tea.Cmd {
	return func() tea.Msg {
		st, err := mgr.Player.Status()
		if err != nil {
			return statusMsg{state: player.StateNotRunning}
		}
		var pos, dur time.Duration
		if st == player.StatePlaying || st == player.StatePaused {
			pos, dur, _ = mgr.Player.Progress()
		}
		return statusMsg{state: st, position: pos, duration: dur}
	}
}

// Update handles all messages and key presses.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		w := msg.Width - 24
		if w < 10 {
			w = 10
		}
		if w > 70 {
			w = 70
		}
		m.searchInput.Width = w
		return m, nil

	case tickMsg:
		return m, tea.Batch(fetchStatusCmd(m.mgr), tickCmd())

	case statusMsg:
		m.state = msg.state
		if msg.state == player.StatePlaying || msg.state == player.StatePaused {
			m.position = msg.position
			if msg.duration > 0 {
				m.duration = msg.duration
			} else if m.nowPlaying != nil && m.nowPlaying.Duration > 0 {
				m.duration = m.nowPlaying.Duration
			}
		} else {
			m.position = 0
			m.duration = 0
		}
		return m, nil

	case searchDoneMsg:
		m.searching = false
		m.searchQuery = msg.query
		if msg.err != nil {
			m.searchResults = nil
			m.searchCursor = 0
			m.setNotice("Search failed: " + msg.err.Error())
			return m, nil
		}
		m.searchResults = msg.results
		m.searchCursor = 0
		if len(msg.results) > 0 {
			// Move focus to the suggestions so arrow keys + Enter play quickly.
			m.blurSearchInput()
			m.setNotice(fmt.Sprintf("%d YouTube Music suggestions — select with ↑/↓, enter to play", len(msg.results)))
		} else {
			m.setNotice("No YouTube Music suggestions found")
		}
		return m, nil

	case actionDoneMsg:
		m.busy = false
		m.busyLabel = ""
		if msg.err != nil {
			m.setNotice(msg.label + " failed: " + msg.err.Error())
		} else {
			if msg.track.DisplayName() != "" && msg.track.DisplayName() != "(unknown track)" {
				np := msg.track
				m.nowPlaying = &np
			}
			if msg.notice != "" {
				m.setNotice(msg.notice)
			} else {
				m.setNotice(msg.label)
			}
			m.reloadAll()
		}
		// Refresh mpv status immediately after any action (play/pause/seek/stop).
		return m, fetchStatusCmd(m.mgr)

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	// Non-key messages (e.g. cursor blink) belong to the focused text input.
	if m.tab == tabSearch && m.searchInputFocused {
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyCtrlC {
		return m, tea.Quit
	}
	key := msg.String()

	// While typing in the search box, only editing/navigation keys are special.
	if m.tab == tabSearch && m.searchInputFocused {
		switch key {
		case "esc":
			m.blurSearchInput()
			return m, nil
		case "enter":
			return m, m.startSearch()
		case "tab":
			if len(m.searchResults) > 0 {
				m.blurSearchInput()
			}
			return m, nil
		case "up":
			if len(m.searchResults) > 0 {
				m.searchCursor--
				m.clampListCursor(&m.searchCursor, len(m.searchResults))
				return m, nil
			}
		case "down":
			if len(m.searchResults) > 0 {
				m.searchCursor++
				m.clampListCursor(&m.searchCursor, len(m.searchResults))
				return m, nil
			}
		}
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		return m, cmd
	}

	// Global quick-access keys.
	switch key {
	case "q":
		return m, tea.Quit
	case "1":
		m.switchTab(tabNow)
		return m, nil
	case "2":
		return m, m.focusSearchInput()
	case "3":
		m.switchTab(tabQueue)
		return m, nil
	case "4":
		m.switchTab(tabLibrary)
		return m, nil
	case "5":
		m.switchTab(tabHistory)
		return m, nil
	case "/":
		return m, m.focusSearchInput()
	case " ":
		if m.state != player.StatePlaying && m.state != player.StatePaused {
			m.setNotice("Nothing is playing")
			return m, nil
		}
		return m, m.togglePauseCmd()
	case "s":
		if m.state == player.StateNotRunning {
			m.setNotice("mpv is not running")
			return m, nil
		}
		return m, m.stopCmd()
	case "n":
		return m, m.nextCmd()
	case "p":
		return m, m.prevCmd()
	case "l":
		return m, m.toggleLikeSelected()
	case "[":
		return m, m.seekCmd(-5 * time.Second)
	case "]":
		return m, m.seekCmd(5 * time.Second)
	case "r":
		m.reloadAll()
		m.setNotice("Refreshed")
		return m, fetchStatusCmd(m.mgr)
	}

	// View-specific navigation and actions.
	switch m.tab {
	case tabSearch:
		switch key {
		case "esc", "tab", "/":
			return m, m.focusSearchInput()
		case "up", "k":
			m.searchCursor--
			m.clampListCursor(&m.searchCursor, len(m.searchResults))
		case "down", "j":
			m.searchCursor++
			m.clampListCursor(&m.searchCursor, len(m.searchResults))
		case "enter":
			return m, m.playSelectedSearch()
		case "a":
			m.queueSelectedSearch()
		}

	case tabQueue:
		switch key {
		case "up", "k":
			m.queueCursor--
			m.clampListCursor(&m.queueCursor, len(m.queueState.Items))
		case "down", "j":
			m.queueCursor++
			m.clampListCursor(&m.queueCursor, len(m.queueState.Items))
		case "g":
			m.queueCursor = 0
		case "G":
			if n := len(m.queueState.Items); n > 0 {
				m.queueCursor = n - 1
			}
		case "enter":
			return m, m.playSelectedQueue()
		case "d", "delete", "backspace":
			m.removeSelectedQueue()
		case "c":
			m.clearQueue()
		}

	case tabLibrary:
		switch key {
		case "tab":
			m.libraryPane = 1 - m.libraryPane
		case "esc", "left", "h":
			m.libraryPane = 0
		case "right":
			m.libraryPane = 1
		case "up", "k":
			m.moveLibrary(-1)
		case "down", "j":
			m.moveLibrary(1)
		case "g":
			m.setLibraryCursor(0)
		case "G":
			m.setLibraryCursor(-1)
		case "enter":
			return m, m.playSelectedLibrary()
		}

	case tabHistory:
		switch key {
		case "up", "k":
			m.historyCursor--
			m.clampListCursor(&m.historyCursor, len(m.historyEntries))
		case "down", "j":
			m.historyCursor++
			m.clampListCursor(&m.historyCursor, len(m.historyEntries))
		case "g":
			m.historyCursor = 0
		case "G":
			if n := len(m.historyEntries); n > 0 {
				m.historyCursor = n - 1
			}
		case "enter":
			return m, m.playSelectedHistory()
		case "c":
			m.clearHistory()
		}
	}
	return m, nil
}

// --- Focus / tabs ----------------------------------------------------------

func (m *Model) focusSearchInput() tea.Cmd {
	m.tab = tabSearch
	m.searchInputFocused = true
	return m.searchInput.Focus()
}

func (m *Model) blurSearchInput() {
	m.searchInputFocused = false
	m.searchInput.Blur()
}

func (m *Model) switchTab(tab int) {
	if tab != tabSearch {
		m.blurSearchInput()
	}
	m.tab = tab
	if tab == tabLibrary {
		m.libraryPane = 0
	}
	m.reloadAll()
}

func (m *Model) setNotice(s string) {
	m.notice = s
}

// --- Local store reloads ---------------------------------------------------

func (m *Model) reloadAll() {
	m.reloadQueue()
	m.reloadLibrary()
	m.reloadHistory()
}

func (m *Model) reloadQueue() {
	st, err := queue.Load()
	if err != nil {
		m.setNotice("Queue load failed: " + err.Error())
		return
	}
	m.queueState = st
	if st.NowPlaying != nil {
		np := *st.NowPlaying
		m.nowPlaying = &np
	} else {
		m.nowPlaying = nil
	}
	m.clampListCursor(&m.queueCursor, len(m.queueState.Items))
}

func (m *Model) reloadLibrary() {
	liked, err := playlist.LoadLiked()
	if err != nil {
		m.setNotice("Liked load failed: " + err.Error())
	} else {
		m.liked = liked
	}
	lists, err := playlist.List()
	if err != nil {
		m.setNotice("Playlist load failed: " + err.Error())
	} else {
		m.playlists = lists
	}

	cols := make([]collection, 0, 1+len(m.playlists))
	likedTracks := make([]track.Track, 0, len(m.liked))
	for _, item := range m.liked {
		likedTracks = append(likedTracks, item.Track)
	}
	cols = append(cols, collection{name: playlist.LikedName, tracks: likedTracks, liked: true})
	for _, pl := range m.playlists {
		cols = append(cols, collection{
			name:   pl.Name,
			tracks: append([]track.Track(nil), pl.Tracks...),
			liked:  false,
		})
	}
	m.libraryCollections = cols
	m.syncLibraryTracks()
}

// syncLibraryTracks clamps cursors and mirrors the selected collection's
// tracks into libraryTracks for rendering and shortcut actions.
func (m *Model) syncLibraryTracks() {
	m.clampListCursor(&m.libraryCollectionIdx, len(m.libraryCollections))
	if len(m.libraryCollections) > 0 {
		m.libraryTracks = m.libraryCollections[m.libraryCollectionIdx].tracks
	} else {
		m.libraryTracks = nil
	}
	m.clampListCursor(&m.libraryTrackCursor, len(m.libraryTracks))
}

func (m *Model) reloadHistory() {
	entries, err := history.Recent(0)
	if err != nil {
		m.setNotice("History load failed: " + err.Error())
		return
	}
	m.historyEntries = entries
	m.clampListCursor(&m.historyCursor, len(m.historyEntries))
}

func (m *Model) clampListCursor(cursor *int, n int) {
	if n <= 0 {
		*cursor = 0
		return
	}
	if *cursor < 0 {
		*cursor = 0
	}
	if *cursor >= n {
		*cursor = n - 1
	}
}

// --- Search actions --------------------------------------------------------

func (m *Model) startSearch() tea.Cmd {
	if m.searching {
		return nil
	}
	q := strings.TrimSpace(m.searchInput.Value())
	if q == "" {
		m.setNotice("Type a song, artist or album to search")
		return nil
	}
	m.searching = true
	m.searchResults = nil
	m.searchCursor = 0
	m.setNotice(fmt.Sprintf("Searching YouTube Music for %q…", q))
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		results, err := resolver.SearchMusic(ctx, q, 10)
		return searchDoneMsg{query: q, results: results, err: err}
	}
}

func (m *Model) playSelectedSearch() tea.Cmd {
	if len(m.searchResults) == 0 {
		return nil
	}
	m.clampListCursor(&m.searchCursor, len(m.searchResults))
	trk := m.searchResults[m.searchCursor]
	mgr := m.mgr
	return m.startPlay("Resolving stream", func(ctx context.Context) (track.Track, error) {
		return mgr.PlayTrack(ctx, trk)
	})
}

func (m *Model) queueSelectedSearch() {
	if len(m.searchResults) == 0 {
		return
	}
	m.clampListCursor(&m.searchCursor, len(m.searchResults))
	trk := m.searchResults[m.searchCursor]
	pos, err := queue.Add(trk)
	if err != nil {
		m.setNotice("Queue add failed: " + err.Error())
		return
	}
	m.reloadQueue()
	m.setNotice(fmt.Sprintf("Queued #%d: %s", pos, trk.DisplayName()))
}

// --- Queue actions ---------------------------------------------------------

func (m *Model) playSelectedQueue() tea.Cmd {
	if len(m.queueState.Items) == 0 {
		return nil
	}
	m.clampListCursor(&m.queueCursor, len(m.queueState.Items))
	idx := m.queueCursor
	mgr := m.mgr
	return m.startPlay("Resolving stream", func(ctx context.Context) (track.Track, error) {
		return mgr.PlayQueueItem(ctx, idx)
	})
}

func (m *Model) removeSelectedQueue() {
	if len(m.queueState.Items) == 0 {
		return
	}
	m.clampListCursor(&m.queueCursor, len(m.queueState.Items))
	idx := m.queueCursor
	removed := m.queueState.Items[idx]
	if err := queue.Remove(idx); err != nil {
		m.setNotice("Queue remove failed: " + err.Error())
		return
	}
	m.reloadQueue()
	m.setNotice("Removed from queue: " + removed.DisplayName())
}

func (m *Model) clearQueue() {
	if len(m.queueState.Items) == 0 {
		m.setNotice("Queue is already empty")
		return
	}
	if err := queue.Clear(); err != nil {
		m.setNotice("Queue clear failed: " + err.Error())
		return
	}
	m.reloadQueue()
	m.setNotice("Queue cleared")
}

// --- Library actions -------------------------------------------------------

func (m *Model) moveLibrary(delta int) {
	if m.libraryPane == 0 {
		if len(m.libraryCollections) == 0 {
			return
		}
		old := m.libraryCollectionIdx
		m.libraryCollectionIdx += delta
		m.clampListCursor(&m.libraryCollectionIdx, len(m.libraryCollections))
		if m.libraryCollectionIdx != old {
			m.libraryTrackCursor = 0
			m.syncLibraryTracks()
		}
		return
	}
	if len(m.libraryTracks) == 0 {
		return
	}
	m.libraryTrackCursor += delta
	m.clampListCursor(&m.libraryTrackCursor, len(m.libraryTracks))
}

func (m *Model) setLibraryCursor(cursor int) {
	if m.libraryPane == 0 {
		if len(m.libraryCollections) == 0 {
			return
		}
		if cursor < 0 {
			cursor = len(m.libraryCollections) - 1
		}
		m.libraryCollectionIdx = cursor
		m.libraryTrackCursor = 0
		m.syncLibraryTracks()
		return
	}
	if len(m.libraryTracks) == 0 {
		return
	}
	if cursor < 0 {
		cursor = len(m.libraryTracks) - 1
	}
	m.libraryTrackCursor = cursor
	m.clampListCursor(&m.libraryTrackCursor, len(m.libraryTracks))
}

func (m *Model) playSelectedLibrary() tea.Cmd {
	if len(m.libraryCollections) == 0 {
		return nil
	}
	m.clampListCursor(&m.libraryCollectionIdx, len(m.libraryCollections))
	col := m.libraryCollections[m.libraryCollectionIdx]
	if len(col.tracks) == 0 {
		m.setNotice(fmt.Sprintf("%q is empty", col.name))
		return nil
	}
	start := 0
	if m.libraryPane == 1 {
		m.clampListCursor(&m.libraryTrackCursor, len(m.libraryTracks))
		start = m.libraryTrackCursor
	}
	name := col.name
	mgr := m.mgr
	return m.startPlay("Resolving stream", func(ctx context.Context) (track.Track, error) {
		return mgr.PlayList(ctx, name, start)
	})
}

// --- History actions -------------------------------------------------------

func (m *Model) playSelectedHistory() tea.Cmd {
	if len(m.historyEntries) == 0 {
		return nil
	}
	m.clampListCursor(&m.historyCursor, len(m.historyEntries))
	trk := m.historyEntries[m.historyCursor].Track
	mgr := m.mgr
	return m.startPlay("Resolving stream", func(ctx context.Context) (track.Track, error) {
		return mgr.PlayTrack(ctx, trk)
	})
}

func (m *Model) clearHistory() {
	if len(m.historyEntries) == 0 {
		m.setNotice("History is already empty")
		return
	}
	if err := history.Clear(); err != nil {
		m.setNotice("History clear failed: " + err.Error())
		return
	}
	m.reloadHistory()
	m.setNotice("History cleared")
}

// --- Like ------------------------------------------------------------------

// likeTarget picks the most relevant track for the `l` hotkey: the selected
// item in list views, or the currently playing track otherwise.
func (m *Model) likeTarget() (track.Track, bool) {
	switch m.tab {
	case tabSearch:
		if !m.searchInputFocused && len(m.searchResults) > 0 {
			m.clampListCursor(&m.searchCursor, len(m.searchResults))
			return m.searchResults[m.searchCursor], true
		}
	case tabQueue:
		if len(m.queueState.Items) > 0 {
			m.clampListCursor(&m.queueCursor, len(m.queueState.Items))
			return m.queueState.Items[m.queueCursor], true
		}
	case tabLibrary:
		if m.libraryPane == 1 && len(m.libraryTracks) > 0 {
			m.clampListCursor(&m.libraryTrackCursor, len(m.libraryTracks))
			return m.libraryTracks[m.libraryTrackCursor], true
		}
	case tabHistory:
		if len(m.historyEntries) > 0 {
			m.clampListCursor(&m.historyCursor, len(m.historyEntries))
			return m.historyEntries[m.historyCursor].Track, true
		}
	}
	if m.nowPlaying != nil {
		return *m.nowPlaying, true
	}
	return track.Track{}, false
}

func (m *Model) toggleLikeSelected() tea.Cmd {
	trk, ok := m.likeTarget()
	if !ok {
		m.setNotice("Nothing to like — play or select a track first")
		return nil
	}
	liked, err := playlist.ToggleLiked(trk)
	if err != nil {
		m.setNotice("Like failed: " + err.Error())
		return nil
	}
	m.reloadLibrary()
	if liked {
		m.setNotice("♥ Liked: " + trk.DisplayName())
	} else {
		m.setNotice("Removed from Liked: " + trk.DisplayName())
	}
	return nil
}

// --- Playback command helpers ---------------------------------------------

// startPlay runs a playback action asynchronously so the UI stays responsive
// while yt-dlp resolves a fresh stream. Only one playback action may run at a
// time to avoid overlapping loadfile commands in mpv.
func (m *Model) startPlay(label string, fn func(context.Context) (track.Track, error)) tea.Cmd {
	if m.busy {
		m.setNotice("Busy: " + m.busyLabel)
		return nil
	}
	m.busy = true
	m.busyLabel = label
	m.setNotice(label + "…")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), playback.PlayTimeout)
		defer cancel()
		trk, err := fn(ctx)
		if err != nil {
			return actionDoneMsg{label: label, err: err}
		}
		return actionDoneMsg{
			label:  label,
			notice: "Now playing: " + trk.DisplayName(),
			track:  trk,
		}
	}
}

func (m *Model) nextCmd() tea.Cmd {
	mgr := m.mgr
	return m.startPlay("Next", func(ctx context.Context) (track.Track, error) {
		return mgr.PlayNext(ctx)
	})
}

func (m *Model) prevCmd() tea.Cmd {
	mgr := m.mgr
	return m.startPlay("Prev", func(ctx context.Context) (track.Track, error) {
		return mgr.PlayPrev(ctx)
	})
}

func (m *Model) togglePauseCmd() tea.Cmd {
	mgr := m.mgr
	return func() tea.Msg {
		if err := mgr.Player.TogglePause(); err != nil {
			return actionDoneMsg{label: "Pause", err: err}
		}
		return actionDoneMsg{label: "Pause", notice: "Toggled pause"}
	}
}

func (m *Model) stopCmd() tea.Cmd {
	mgr := m.mgr
	return func() tea.Msg {
		if err := mgr.Stop(); err != nil {
			return actionDoneMsg{label: "Stop", err: err}
		}
		return actionDoneMsg{label: "Stop", notice: "Stopped"}
	}
}

func (m *Model) seekCmd(delta time.Duration) tea.Cmd {
	if m.state != player.StatePlaying && m.state != player.StatePaused {
		m.setNotice("Nothing is playing")
		return nil
	}
	mgr := m.mgr
	return func() tea.Msg {
		if err := mgr.Player.Seek(delta, false); err != nil {
			return actionDoneMsg{label: "Seek", err: err}
		}
		sign := "+"
		text := delta.Round(time.Second).String()
		if strings.HasPrefix(text, "-") {
			sign = ""
		}
		return actionDoneMsg{label: "Seek", notice: fmt.Sprintf("Seeked %s%s", sign, text)}
	}
}
