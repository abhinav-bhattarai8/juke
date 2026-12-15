// Package tui implements juke's compact, high-contrast Bubble Tea interface.
//
// The TUI is a thin presentation layer over playback.Manager, resolver,
// playlist, queue, history, lyrics, download and player: every action persists
// through the same local JSON stores and mpv named pipe used by the
// non-interactive CLI, so both interfaces can be mixed freely.
package tui

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"juke/internal/config"
	"juke/internal/download"
	"juke/internal/history"
	"juke/internal/lyrics"
	"juke/internal/playback"
	"juke/internal/player"
	"juke/internal/playlist"
	"juke/internal/queue"
	"juke/internal/resolver"
	"juke/internal/track"
	"juke/internal/video"
)

// Tabs shown in the top bar.
const (
	tabNow = iota
	tabSearch
	tabQueue
	tabLibrary
	tabHistory
	tabLyrics
	tabSettings
	tabCount
)

var tabNames = [tabCount]string{"Now", "Search", "Queue", "Lib", "Hist", "Lyrics", "Setup"}

// Animation tick interval drives the visualizer and spinner. mpv
// status/progress is polled every statusEveryTicks ticks.
const (
	tickInterval     = 180 * time.Millisecond
	statusEveryTicks = 5
)

// Modal modes overlay the main body.
const (
	modalNone = iota
	modalPickPlaylist
	modalNewPlaylist
	modalConfirmDelete
	modalEditText
)

// Settings dashboard rows.
const (
	setTheme = iota
	setVisualizer
	setSpinner
	setVideoOutput
	setUiStyle
	setBackground
	setAccent
	setHueShift
	setSaturation
	setBrightness
	setSource
	setFormat
	setRepeat
	setShuffle
	setDownloadDir
	setColor
	settingsCount
)

var settingLabels = [settingsCount]string{
	"Theme",
	"Visualizer",
	"Spinner",
	"Video output",
	"UI style",
	"Background",
	"Accent color",
	"Hue shift",
	"Saturation",
	"Brightness",
	"Default source",
	"Download format",
	"Repeat",
	"Shuffle",
	"Download folder",
	"Color",
}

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

type lyricsDoneMsg struct {
	key    string
	result lyrics.Result
	err    error
}

type videoReadyMsg struct {
	videoURL     string
	videoHeaders map[string]string
	audioURL     string
	audioHeaders map[string]string
	title        string
	err          error
}

type videoStartedMsg struct {
	session *video.Session
	title   string
	err     error
}

type videoStatusMsg struct {
	state    player.State
	position time.Duration
	duration time.Duration
	exited   bool
}

type videoActionMsg struct {
	notice string
	err    error
}

// collection is a virtual library row: Liked, a user playlist or Downloads.
type collection struct {
	name      string
	tracks    []track.Track
	liked     bool
	downloads bool
}

// Model is the Bubble Tea application state.
type Model struct {
	mgr   *playback.Manager
	cfg   config.Config
	theme themeStyles

	width, height int
	tab           int // focused/active view

	// Side-by-side layout. splitTab is the companion view; when focus moves to
	// it, tab and splitTab are swapped so tab always remains the focused view.
	split     bool
	splitTab  int
	focusPane int // 0 = focused view on the left, 1 = focused view on the right

	// Animation and status.
	state      player.State
	nowPlaying *track.Track
	position   time.Duration
	duration   time.Duration
	animFrame  int
	tickCount  int
	busy       bool
	busyLabel  string
	notice     string

	// Search / multi-source suggestions.
	searchInput        textinput.Model
	searchInputFocused bool
	searchSource       string
	searching          bool
	searchQuery        string
	searchResults      []track.Track
	searchCursor       int

	// Queue view.
	queueState  queue.State
	queueCursor int

	// Library (Liked + playlists + Downloads) view.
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

	// Lyrics view.
	lyricsResult   *lyrics.Result
	lyricsTrackKey string
	lyricsLoading  bool
	lyricsErr      string
	lyricsScroll   int

	// Settings dashboard.
	settingsCursor int

	// Managed mpv video session (TUI stays alive while the video window plays).
	video            *video.Session
	videoTitle       string
	videoState       player.State
	videoPos         time.Duration
	videoDur         time.Duration
	videoResumeAudio bool

	// Modal overlay.
	modal       int
	modalInput  textinput.Model
	modalCursor int
	modalTrack  track.Track
	modalTarget string
	modalField  string
	modalErr    string
}

// Run starts the interactive TUI. It blocks until the user quits.
func Run() error {
	m := newModel()
	program := tea.NewProgram(m, tea.WithAltScreen())
	_, err := program.Run()
	m.stopVideo(false)
	return err
}

func newModel() *Model {
	cfg := config.Load()

	ti := textinput.New()
	ti.Prompt = "› "
	ti.Placeholder = "song, artist, album..."
	ti.CharLimit = 200
	ti.Width = 40

	mi := textinput.New()
	mi.Prompt = "› "
	mi.CharLimit = 240
	mi.Width = 34

	source := resolver.NormalizeSource(cfg.DefaultSource)
	if !resolver.ValidSource(source) {
		source = "auto"
	}

	m := &Model{
		mgr:                playback.New(),
		cfg:                cfg,
		theme:              buildTheme(cfg),
		searchInput:        ti,
		modalInput:         mi,
		searchInputFocused: false,
		searchSource:       source,
		state:              player.StateNotRunning,
		queueState:         queue.DefaultState(),
	}
	m.mgr.Source = source
	m.mgr.Repeat = cfg.Repeat
	m.mgr.Shuffle = cfg.Shuffle
	m.reloadAll()
	return m
}

// Init kicks off the animation/status tick loop.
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
		mw := msg.Width - 44
		if mw < 12 {
			mw = 12
		}
		if mw > 40 {
			mw = 40
		}
		m.modalInput.Width = mw
		return m, nil

	case tickMsg:
		m.tickCount++
		// Advance animation only while playing so the spinner/visualizer
		// visibly freeze on pause and stop when idle.
		if m.state == player.StatePlaying {
			m.animFrame++
		}
		cmds := []tea.Cmd{tickCmd()}
		if m.tickCount%statusEveryTicks == 0 {
			if m.video != nil {
				cmds = append(cmds, fetchVideoStatusCmd(m.video))
			} else {
				cmds = append(cmds, fetchStatusCmd(m.mgr))
			}
		}
		return m, tea.Batch(cmds...)

	case statusMsg:
		if m.video != nil {
			return m, nil
		}
		wasActive := m.state == player.StatePlaying || m.state == player.StatePaused
		nowIdle := msg.state == player.StateIdle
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
		// When a track finishes naturally mpv goes idle while NowPlaying stays
		// populated. Auto-advance/loop according to the repeat/shuffle settings.
		if wasActive && nowIdle && !m.busy && m.nowPlaying != nil {
			if cmd := m.autoAdvanceCmd(); cmd != nil {
				return m, cmd
			}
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
			m.blurSearchInput()
			m.setNotice(fmt.Sprintf("%d suggestion(s) — ↑/↓ select, enter play", len(msg.results)))
		} else {
			m.setNotice("No suggestions found")
		}
		return m, nil

	case lyricsDoneMsg:
		if msg.key == m.lyricsTrackKey {
			m.lyricsLoading = false
			if msg.err != nil {
				m.lyricsErr = msg.err.Error()
				m.lyricsResult = nil
			} else {
				res := msg.result
				m.lyricsResult = &res
				m.lyricsErr = ""
			}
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
		cmds := []tea.Cmd{fetchStatusCmd(m.mgr)}
		if m.tab == tabLyrics {
			if cmd := m.ensureLyrics(); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		return m, tea.Batch(cmds...)

	case videoReadyMsg:
		m.busy = false
		m.busyLabel = ""
		if msg.err != nil {
			m.setNotice("Video failed: " + msg.err.Error())
			return m, nil
		}
		// Pause the background audio stream instead of stopping it: its mpv
		// process keeps the stream loaded and its position, so exiting video
		// resumes audio instantly without re-resolving.
		m.videoResumeAudio = false
		if st, err := m.mgr.Player.Status(); err == nil && st == player.StatePlaying {
			if err := m.mgr.Player.TogglePause(); err == nil {
				m.videoResumeAudio = true
			}
		}
		m.busy = true
		m.busyLabel = "Opening video window"
		m.setNotice("Opening mpv video window…")
		prep := msg
		return m, func() tea.Msg {
			sess, err := video.Start(prep.videoURL, prep.videoHeaders, prep.audioURL, prep.audioHeaders, prep.title)
			return videoStartedMsg{session: sess, title: prep.title, err: err}
		}

	case videoStartedMsg:
		m.busy = false
		m.busyLabel = ""
		if msg.err != nil {
			if m.videoResumeAudio {
				if paused, err := m.mgr.Player.IsPaused(); err == nil && paused {
					_ = m.mgr.Player.TogglePause()
				}
				m.videoResumeAudio = false
			}
			m.setNotice("Video failed: " + msg.err.Error())
			return m, fetchStatusCmd(m.mgr)
		}
		m.video = msg.session
		m.videoTitle = msg.title
		m.videoState = player.StatePlaying
		m.videoPos = 0
		m.videoDur = 0
		m.setNotice("Video playing in mpv — press V or Esc to close")
		return m, nil

	case videoStatusMsg:
		if m.video == nil {
			return m, nil
		}
		if msg.exited {
			short := m.video.ShortLived()
			m.stopVideo(true)
			if short {
				m.setNotice("Video failed to start — check mpv-video-debug.log")
			} else {
				m.setNotice("Video ended — back in juke")
			}
			return m, fetchStatusCmd(m.mgr)
		}
		m.videoState = msg.state
		m.videoPos = msg.position
		if msg.duration > 0 {
			m.videoDur = msg.duration
		}
		return m, nil

	case videoActionMsg:
		if msg.err != nil {
			m.setNotice("Video control failed: " + msg.err.Error())
		} else if msg.notice != "" {
			m.setNotice(msg.notice)
		}
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	// Non-key messages (e.g. cursor blink) belong to the focused text input.
	if m.modal == modalNewPlaylist || m.modal == modalEditText {
		var cmd tea.Cmd
		m.modalInput, cmd = m.modalInput.Update(msg)
		return m, cmd
	}
	if m.tab == tabSearch && m.searchInputFocused {
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyCtrlC {
		m.stopVideo(false)
		return m, tea.Quit
	}
	key := msg.String()

	// Modal overlays capture keys first.
	if m.modal != modalNone {
		return m.handleModalKey(msg)
	}

	// While typing in the search box, only editing/navigation keys are special.
	if m.tab == tabSearch && m.searchInputFocused {
		switch key {
		case "esc":
			m.blurSearchInput()
			return m, nil
		case "enter":
			return m, m.startSearch()
		case "ctrl+s":
			m.cycleSearchSource()
			return m, nil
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

	// While a managed mpv video window is open, keep key handling in the TUI.
	if m.video != nil {
		switch key {
		case "V", "esc", "s":
			m.stopVideo(true)
			m.setNotice("Video closed — back in juke")
			return m, fetchStatusCmd(m.mgr)
		case " ":
			return m, m.videoTogglePause()
		case "[":
			return m, m.videoSeek(-5 * time.Second)
		case "]":
			return m, m.videoSeek(5 * time.Second)
		case "q":
			m.stopVideo(false)
			return m, tea.Quit
		}
	}

	// Quick-access number keys for tabs 1..7.
	if len(key) == 1 && key[0] >= '1' && key[0] <= '0'+byte(tabCount) {
		return m, m.switchTab(int(key[0] - '1'))
	}

	// Global quick-access keys.
	switch key {
	case "q":
		m.stopVideo(false)
		return m, tea.Quit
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
	case "P":
		return m, m.openAddToPlaylistModal()
	case "[":
		return m, m.seekCmd(-5 * time.Second)
	case "]":
		return m, m.seekCmd(5 * time.Second)
	case "t":
		m.cycleTheme(1)
		return m, nil
	case "v":
		m.cycleVisualizer(1)
		return m, nil
	case "D":
		return m, m.downloadSelected()
	case "V":
		return m, m.watchVideoCmd()
	case "\\":
		return m, m.toggleSplit()
	case "w":
		return m, m.toggleSplitFocus()
	case "m":
		m.cycleRepeat(1)
		return m, nil
	case "z":
		m.toggleShuffle()
		return m, nil
	case "r":
		m.cfg = config.Load()
		m.theme = buildTheme(m.cfg)
		m.searchSource = resolver.NormalizeSource(m.cfg.DefaultSource)
		m.mgr.Source = m.searchSource
		m.mgr.Repeat = m.cfg.Repeat
		m.mgr.Shuffle = m.cfg.Shuffle
		m.reloadAll()
		m.setNotice("Refreshed")
		cmds := []tea.Cmd{fetchStatusCmd(m.mgr)}
		if m.tab == tabLyrics {
			m.resetLyrics()
			if cmd := m.ensureLyrics(); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		return m, tea.Batch(cmds...)
	}

	// View-specific navigation and actions.
	switch m.tab {
	case tabSearch:
		switch key {
		case "esc", "tab", "/":
			return m, m.focusSearchInput()
		case "S":
			m.cycleSearchSource()
		case "up", "k":
			m.searchCursor--
			m.clampListCursor(&m.searchCursor, len(m.searchResults))
		case "down", "j":
			m.searchCursor++
			m.clampListCursor(&m.searchCursor, len(m.searchResults))
		case "g":
			m.searchCursor = 0
		case "G":
			if n := len(m.searchResults); n > 0 {
				m.searchCursor = n - 1
			}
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
		case "N":
			m.modalTrack = track.Track{}
			return m, m.openNewPlaylistModal()
		case "x", "delete":
			m.removeLibrarySelection()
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

	case tabLyrics:
		switch key {
		case "up", "k":
			m.lyricsScroll--
			if m.lyricsScroll < 0 {
				m.lyricsScroll = 0
			}
		case "down", "j":
			m.lyricsScroll++
		case "g":
			m.lyricsScroll = 0
		}

	case tabSettings:
		switch key {
		case "up", "k":
			m.settingsCursor--
			m.clampListCursor(&m.settingsCursor, settingsCount)
		case "down", "j":
			m.settingsCursor++
			m.clampListCursor(&m.settingsCursor, settingsCount)
		case "left", "h":
			return m, m.cycleSetting(-1)
		case "right", "enter", " ":
			return m, m.cycleSetting(1)
		}
	}
	return m, nil
}

// --- Modal handling --------------------------------------------------------

func (m *Model) handleModalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	switch m.modal {
	case modalNewPlaylist, modalEditText:
		switch key {
		case "esc":
			m.closeModal()
			return m, nil
		case "enter":
			if m.modal == modalNewPlaylist {
				m.submitNewPlaylist()
			} else {
				m.submitEditModal()
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.modalInput, cmd = m.modalInput.Update(msg)
		return m, cmd

	case modalPickPlaylist:
		switch key {
		case "esc", "q":
			m.closeModal()
			return m, nil
		case "up", "k":
			m.modalCursor--
			m.clampListCursor(&m.modalCursor, len(m.playlists)+2)
			return m, nil
		case "down", "j":
			m.modalCursor++
			m.clampListCursor(&m.modalCursor, len(m.playlists)+2)
			return m, nil
		case "enter":
			return m, m.choosePlaylistOption()
		}
		return m, nil

	case modalConfirmDelete:
		switch key {
		case "y", "Y", "enter":
			name := m.modalTarget
			m.closeModal()
			if err := playlist.Delete(name); err != nil {
				m.setNotice("Delete failed: " + err.Error())
				return m, nil
			}
			m.reloadLibrary()
			m.setNotice(fmt.Sprintf("Deleted playlist %q", name))
		case "esc", "n", "N", "q":
			m.closeModal()
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) closeModal() {
	m.modal = modalNone
	m.modalInput.Blur()
	m.modalCursor = 0
	m.modalErr = ""
	m.modalTrack = track.Track{}
	m.modalTarget = ""
	m.modalField = ""
}

func (m *Model) openAddToPlaylistModal() tea.Cmd {
	trk, ok := m.likeTarget()
	if !ok {
		m.setNotice("Nothing to add — play or select a track first")
		return nil
	}
	m.modal = modalPickPlaylist
	m.modalTrack = trk
	m.modalCursor = 0
	m.modalErr = ""
	return nil
}

func (m *Model) openNewPlaylistModal() tea.Cmd {
	m.modal = modalNewPlaylist
	m.modalInput.SetValue("")
	m.modalInput.Placeholder = "playlist name"
	m.modalErr = ""
	return m.modalInput.Focus()
}

func (m *Model) choosePlaylistOption() tea.Cmd {
	n := len(m.playlists)
	switch {
	case m.modalCursor == 0:
		added, err := playlist.Like(m.modalTrack)
		if err != nil {
			m.modalErr = err.Error()
			return nil
		}
		name := m.modalTrack.DisplayName()
		m.closeModal()
		m.reloadLibrary()
		if added {
			m.setNotice("♥ Liked: " + name)
		} else {
			m.setNotice("Already liked: " + name)
		}
		return nil

	case m.modalCursor >= 1 && m.modalCursor <= n:
		pl := m.playlists[m.modalCursor-1]
		name := m.modalTrack.DisplayName()
		added, err := playlist.AddTrack(pl.Name, m.modalTrack)
		if err != nil {
			m.modalErr = err.Error()
			return nil
		}
		plName := pl.Name
		m.closeModal()
		m.reloadLibrary()
		if added {
			m.setNotice(fmt.Sprintf("Added to %q: %s", plName, name))
		} else {
			m.setNotice(fmt.Sprintf("Already in %q: %s", plName, name))
		}
		return nil

	default: // "+ New playlist…"
		return m.openNewPlaylistModal()
	}
}

func (m *Model) submitNewPlaylist() {
	name := strings.TrimSpace(m.modalInput.Value())
	if name == "" {
		m.modalErr = "Playlist name cannot be empty"
		return
	}
	if err := playlist.Create(name); err != nil {
		m.modalErr = err.Error()
		return
	}
	addedTrack := false
	hasTrack := strings.TrimSpace(m.modalTrack.Query) != "" || m.modalTrack.Title != ""
	if hasTrack {
		added, err := playlist.AddTrack(name, m.modalTrack)
		if err != nil {
			m.closeModal()
			m.reloadLibrary()
			m.setNotice(fmt.Sprintf("Created %q, but adding track failed: %v", name, err))
			return
		}
		addedTrack = added
	}
	m.closeModal()
	m.reloadLibrary()
	if m.tab == tabLibrary {
		for i := range m.libraryCollections {
			if strings.EqualFold(m.libraryCollections[i].name, name) {
				m.libraryCollectionIdx = i
				m.libraryTrackCursor = 0
				m.syncLibraryTracks()
				break
			}
		}
	}
	if addedTrack {
		m.setNotice(fmt.Sprintf("Created playlist %q and added track", name))
	} else {
		m.setNotice(fmt.Sprintf("Created playlist %q", name))
	}
}

// removeLibrarySelection removes a track from the selected playlist/Liked list
// when the tracks pane is focused, or asks to delete the selected playlist when
// the collections pane is focused.
func (m *Model) removeLibrarySelection() {
	if m.tab != tabLibrary {
		return
	}
	if m.libraryPane == 0 {
		m.requestDeleteSelectedPlaylist()
		return
	}
	if len(m.libraryCollections) == 0 {
		return
	}
	m.clampListCursor(&m.libraryCollectionIdx, len(m.libraryCollections))
	col := m.libraryCollections[m.libraryCollectionIdx]
	if col.downloads {
		m.setNotice("Downloads are local files — remove them from the download folder")
		return
	}
	if len(m.libraryTracks) == 0 {
		m.setNotice("No track selected")
		return
	}
	m.clampListCursor(&m.libraryTrackCursor, len(m.libraryTracks))
	idx := m.libraryTrackCursor
	trk := m.libraryTracks[idx]
	selector := strconv.Itoa(idx + 1)

	if col.liked {
		if _, err := playlist.Unlike(selector); err != nil {
			m.setNotice("Remove from Liked failed: " + err.Error())
			return
		}
		m.reloadLibrary()
		m.setNotice("Removed from Liked: " + trk.DisplayName())
		return
	}

	if _, err := playlist.RemoveTrack(col.name, selector); err != nil {
		m.setNotice("Remove from playlist failed: " + err.Error())
		return
	}
	m.reloadLibrary()
	m.setNotice(fmt.Sprintf("Removed from %q: %s", col.name, trk.DisplayName()))
}

func (m *Model) requestDeleteSelectedPlaylist() {
	if m.tab != tabLibrary || m.libraryPane != 0 {
		return
	}
	m.clampListCursor(&m.libraryCollectionIdx, len(m.libraryCollections))
	if len(m.libraryCollections) == 0 {
		return
	}
	col := m.libraryCollections[m.libraryCollectionIdx]
	if col.liked || col.downloads {
		m.setNotice(fmt.Sprintf("%q is built-in and cannot be deleted", col.name))
		return
	}
	m.modal = modalConfirmDelete
	m.modalTarget = col.name
	m.modalErr = ""
}

func (m *Model) openEditDownloadDirModal() tea.Cmd {
	m.modal = modalEditText
	m.modalField = "download_dir"
	m.modalInput.SetValue(m.cfg.DownloadDir)
	m.modalInput.Placeholder = "folder path"
	m.modalErr = ""
	return m.modalInput.Focus()
}

func (m *Model) openEditAccentModal() tea.Cmd {
	m.modal = modalEditText
	m.modalField = "accent"
	m.modalInput.SetValue(m.cfg.Accent)
	m.modalInput.Placeholder = "#RRGGBB or default"
	m.modalErr = ""
	return m.modalInput.Focus()
}

func (m *Model) submitEditModal() {
	value := strings.TrimSpace(m.modalInput.Value())
	switch m.modalField {
	case "download_dir":
		if value == "" {
			m.modalErr = "Folder cannot be empty"
			return
		}
		cfg := m.cfg
		if err := config.Set(&cfg, "download_dir", value); err != nil {
			m.modalErr = err.Error()
			return
		}
		if err := config.Save(cfg); err != nil {
			m.modalErr = "Save failed: " + err.Error()
			return
		}
		m.cfg = config.Load()
		m.closeModal()
		m.reloadLibrary()
		m.setNotice("Download folder: " + m.cfg.DownloadDir)
	case "accent":
		cfg := m.cfg
		if err := config.Set(&cfg, "accent", value); err != nil {
			m.modalErr = err.Error()
			return
		}
		if err := config.Save(cfg); err != nil {
			m.modalErr = "Save failed: " + err.Error()
			return
		}
		m.cfg = config.Load()
		m.theme = buildTheme(m.cfg)
		m.closeModal()
		if m.cfg.Accent == "" {
			m.setNotice("Accent color: theme default")
		} else {
			m.setNotice("Accent color: " + m.cfg.Accent)
		}
	default:
		m.closeModal()
	}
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

func (m *Model) switchTab(tab int) tea.Cmd {
	if tab < 0 || tab >= tabCount {
		return nil
	}
	if tab != tabSearch {
		m.blurSearchInput()
	}
	m.tab = tab
	if tab == tabLibrary {
		m.libraryPane = 0
	}
	m.reloadAll()
	if tab == tabLyrics {
		return m.ensureLyrics()
	}
	return nil
}

// toggleSplit turns the side-by-side layout on or off. The first time it opens
// Now beside Lyrics when on Now, or Now beside any other focused view.
func (m *Model) toggleSplit() tea.Cmd {
	if m.split {
		m.split = false
		m.focusPane = 0
		m.blurSearchInput()
		m.setNotice("Side-by-side view off")
		return nil
	}
	m.split = true
	m.focusPane = 0
	if m.tab == tabNow {
		m.splitTab = tabLyrics
	} else {
		m.splitTab = tabNow
	}
	m.reloadAll()
	m.setNotice("Side-by-side on · w switches pane · 1-7 changes focused view")
	return nil
}

// toggleSplitFocus swaps focus between the two side-by-side panes.
func (m *Model) toggleSplitFocus() tea.Cmd {
	if !m.split {
		m.setNotice("Side-by-side is off — press \\ to open it")
		return nil
	}
	m.blurSearchInput()
	m.tab, m.splitTab = m.splitTab, m.tab
	m.focusPane = 1 - m.focusPane
	m.reloadAll()
	m.setNotice("Focused: " + tabNames[m.tab])
	return nil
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

	newKey := ""
	if m.nowPlaying != nil {
		newKey = m.nowPlaying.Identity()
	}
	if newKey != m.lyricsTrackKey {
		m.resetLyrics()
	}
}

func (m *Model) resetLyrics() {
	m.lyricsResult = nil
	m.lyricsErr = ""
	m.lyricsLoading = false
	m.lyricsTrackKey = ""
	m.lyricsScroll = 0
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

	cols := make([]collection, 0, 2+len(m.playlists))
	likedTracks := make([]track.Track, 0, len(m.liked))
	for _, item := range m.liked {
		likedTracks = append(likedTracks, item.Track)
	}
	cols = append(cols, collection{name: playlist.LikedName, tracks: likedTracks, liked: true})
	for _, pl := range m.playlists {
		cols = append(cols, collection{
			name:   pl.Name,
			tracks: append([]track.Track(nil), pl.Tracks...),
		})
	}
	// Downloaded audio files form a playable local collection.
	if downloaded, err := download.List(m.cfg.DownloadDir); err == nil && len(downloaded) > 0 {
		cols = append(cols, collection{name: "Downloads", tracks: downloaded, downloads: true})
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

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func cycleChoice(current string, choices []string, delta int) string {
	idx := 0
	for i, c := range choices {
		if c == current {
			idx = i
			break
		}
	}
	n := len(choices)
	if n == 0 {
		return current
	}
	idx = (idx + delta) % n
	if idx < 0 {
		idx += n
	}
	return choices[idx]
}

func (m *Model) cycleSearchSource() {
	m.searchSource = cycleChoice(m.searchSource, resolver.SourceChoices, 1)
	m.setNotice("Search source: " + resolver.SourceLabel(m.searchSource))
}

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
	source := m.searchSource
	m.setNotice(fmt.Sprintf("Searching %s for %q…", resolver.SourceLabel(source), q))
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		results, err := resolver.SearchWithSource(ctx, q, source, 10)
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
	mgr := m.mgr
	name := col.name
	liked := col.liked
	downloads := col.downloads
	tracks := append([]track.Track(nil), col.tracks...)
	return m.startPlay("Resolving stream", func(ctx context.Context) (track.Track, error) {
		switch {
		case liked:
			return mgr.PlayList(ctx, playlist.LikedName, start)
		case downloads:
			return mgr.PlayTracks(ctx, tracks, start)
		default:
			return mgr.PlayList(ctx, name, start)
		}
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

// --- Lyrics ----------------------------------------------------------------

// ensureLyrics fetches lyrics once for the current track. Repeated tab switches
// reuse the in-memory result; LRCLIB results are also cached on disk.
func (m *Model) ensureLyrics() tea.Cmd {
	if m.nowPlaying == nil {
		return nil
	}
	key := m.nowPlaying.Identity()
	if key == "" {
		key = strings.ToLower(strings.TrimSpace(m.nowPlaying.Query))
	}
	if m.lyricsTrackKey == key && (m.lyricsResult != nil || m.lyricsErr != "" || m.lyricsLoading) {
		return nil
	}
	m.lyricsTrackKey = key
	m.lyricsResult = nil
	m.lyricsErr = ""
	m.lyricsLoading = true
	m.lyricsScroll = 0
	trk := *m.nowPlaying
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 16*time.Second)
		defer cancel()
		res, err := lyrics.Fetch(ctx, trk)
		return lyricsDoneMsg{key: key, result: res, err: err}
	}
}

// --- Like ------------------------------------------------------------------

// likeTarget picks the most relevant track for the `l`, `P`, `D` shortcuts: the
// selected item in list views, or the currently playing track otherwise.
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

// downloadSelected saves the selected/current track into the configured
// download folder using the configured format, without interrupting playback.
func (m *Model) downloadSelected() tea.Cmd {
	trk, ok := m.likeTarget()
	if !ok {
		m.setNotice("Nothing to download — play or select a track first")
		return nil
	}
	if m.busy {
		m.setNotice("Busy: " + m.busyLabel)
		return nil
	}
	if trk.Query != "" {
		if info, err := os.Stat(trk.Query); err == nil && !info.IsDir() {
			m.setNotice("Already local: " + trk.Query)
			return nil
		}
	}
	dir := m.cfg.DownloadDir
	format := m.cfg.DownloadFormat
	m.busy = true
	m.busyLabel = "Downloading"
	m.setNotice("Downloading " + trk.DisplayName() + " → " + dir)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		saved, err := download.Download(ctx, trk, dir, format)
		if err != nil {
			return actionDoneMsg{label: "Download", err: err}
		}
		return actionDoneMsg{label: "Download", notice: "Saved: " + saved}
	}
}

// watchVideoCmd resolves a real video stream for the selected/current track
// and prepares an mpv terminal-video invocation (V key).
func (m *Model) watchVideoCmd() tea.Cmd {
	trk, ok := m.likeTarget()
	if !ok {
		m.setNotice("Nothing to watch — play or select a video track first")
		return nil
	}
	if m.busy {
		m.setNotice("Busy: " + m.busyLabel)
		return nil
	}
	if m.video != nil {
		m.setNotice("Video already playing — press V or Esc to close it")
		return nil
	}
	target := strings.TrimSpace(trk.Query)
	if target == "" {
		target = strings.TrimSpace(strings.TrimSpace(trk.Title) + " " + strings.TrimSpace(trk.Artist))
	}
	if target == "" {
		m.setNotice("Track has no URL or query for video playback")
		return nil
	}
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		m.setNotice("Video mode needs a video URL or search, not a local audio file")
		return nil
	}
	m.busy = true
	m.busyLabel = "Preparing video"
	m.setNotice("Resolving video stream…")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		var lastErr error
		for _, profile := range resolver.VideoPlayerClients {
			attemptCtx, attemptCancel := context.WithTimeout(ctx, 18*time.Second)
			resolved, err := resolver.ResolveVideoWithClient(attemptCtx, target, profile)
			attemptCancel()
			if err == nil && strings.TrimSpace(resolved.StreamURL) != "" {
				title := resolved.DisplayName()
				if title == "(unknown track)" {
					title = ""
				}
				return videoReadyMsg{
					videoURL:     resolved.StreamURL,
					videoHeaders: resolved.HTTPHeaders,
					audioURL:     resolved.AudioURL,
					audioHeaders: resolved.AudioHTTPHeaders,
					title:        title,
				}
			}
			if err != nil {
				lastErr = err
			}
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("no playable video stream found")
		}
		return videoReadyMsg{err: lastErr}
	}
}

// fetchVideoStatusCmd polls the managed video mpv session.
func fetchVideoStatusCmd(sess *video.Session) tea.Cmd {
	return func() tea.Msg {
		if sess == nil || sess.Exited() {
			return videoStatusMsg{exited: true}
		}
		st, err := sess.Client().Status()
		if err != nil || st == player.StateNotRunning {
			return videoStatusMsg{exited: true}
		}
		var pos, dur time.Duration
		if st == player.StatePlaying || st == player.StatePaused {
			pos, dur, _ = sess.Client().Progress()
		}
		return videoStatusMsg{state: st, position: pos, duration: dur}
	}
}

// stopVideo closes the managed mpv video window and clears session state.
// When resume is true and audio was playing before video started, the paused
// background audio mpv is resumed seamlessly at its saved position.
func (m *Model) stopVideo(resume bool) {
	if m.video == nil {
		return
	}
	m.video.Stop()
	m.video = nil
	m.videoState = player.StateNotRunning
	m.videoPos = 0
	m.videoDur = 0
	if m.videoResumeAudio {
		if resume {
			if paused, err := m.mgr.Player.IsPaused(); err == nil && paused {
				_ = m.mgr.Player.TogglePause()
			}
		} else {
			// App is quitting; stop the paused background stream so no hidden
			// paused mpv process is left behind.
			_ = m.mgr.Player.Stop()
		}
		m.videoResumeAudio = false
	}
	m.state = player.StateIdle
}

func (m *Model) videoTogglePause() tea.Cmd {
	sess := m.video
	if sess == nil {
		return nil
	}
	return func() tea.Msg {
		if err := sess.Client().TogglePause(); err != nil {
			return videoActionMsg{err: err}
		}
		return videoActionMsg{notice: "Video pause toggled"}
	}
}

func (m *Model) videoSeek(delta time.Duration) tea.Cmd {
	sess := m.video
	if sess == nil {
		return nil
	}
	return func() tea.Msg {
		if err := sess.Client().Seek(delta, false); err != nil {
			return videoActionMsg{err: err}
		}
		sign := "+"
		text := delta.Round(time.Second).String()
		if strings.HasPrefix(text, "-") {
			sign = ""
		}
		return videoActionMsg{notice: fmt.Sprintf("Video seeked %s%s", sign, text)}
	}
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

// --- Settings dashboard ----------------------------------------------------

func (m *Model) settingValue(row int) string {
	switch row {
	case setTheme:
		return m.cfg.Theme
	case setVisualizer:
		return m.cfg.Visualizer
	case setSpinner:
		return m.cfg.Spinner
	case setVideoOutput:
		return m.cfg.VideoOutput
	case setUiStyle:
		return m.cfg.UiStyle
	case setBackground:
		return m.cfg.Background
	case setAccent:
		if m.cfg.Accent == "" {
			return "theme default"
		}
		return m.cfg.Accent
	case setHueShift:
		return fmt.Sprintf("%d°", m.cfg.HueShift)
	case setSaturation:
		return fmt.Sprintf("%d%%", m.cfg.Saturation)
	case setBrightness:
		return fmt.Sprintf("%d%%", m.cfg.Brightness)
	case setSource:
		return m.cfg.DefaultSource
	case setFormat:
		return m.cfg.DownloadFormat
	case setRepeat:
		return m.cfg.Repeat
	case setShuffle:
		if m.cfg.Shuffle {
			return "on"
		}
		return "off"
	case setDownloadDir:
		return m.cfg.DownloadDir
	case setColor:
		if m.cfg.Color {
			return "on"
		}
		return "off"
	}
	return ""
}

func (m *Model) persistConfig() bool {
	if err := config.Save(m.cfg); err != nil {
		m.setNotice("Config save failed: " + err.Error())
		return false
	}
	return true
}

func (m *Model) cycleTheme(delta int) {
	m.cfg.Theme = cycleChoice(m.cfg.Theme, config.ThemeChoices, delta)
	m.theme = buildTheme(m.cfg)
	if m.persistConfig() {
		m.setNotice("Theme: " + m.cfg.Theme)
	}
}

func (m *Model) cycleVisualizer(delta int) {
	m.cfg.Visualizer = cycleChoice(m.cfg.Visualizer, config.VisualizerChoices, delta)
	if m.persistConfig() {
		m.setNotice("Visualizer: " + m.cfg.Visualizer)
	}
}

func (m *Model) cycleRepeat(delta int) {
	m.cfg.Repeat = cycleChoice(m.cfg.Repeat, config.RepeatChoices, delta)
	m.mgr.Repeat = m.cfg.Repeat
	if m.persistConfig() {
		m.setNotice("Repeat: " + m.cfg.Repeat)
	}
}

func (m *Model) toggleShuffle() {
	m.cfg.Shuffle = !m.cfg.Shuffle
	m.mgr.Shuffle = m.cfg.Shuffle
	if m.persistConfig() {
		if m.cfg.Shuffle {
			m.setNotice("Shuffle: on")
		} else {
			m.setNotice("Shuffle: off")
		}
	}
}

func (m *Model) cycleSetting(delta int) tea.Cmd {
	switch m.settingsCursor {
	case setTheme:
		m.cycleTheme(delta)
	case setVisualizer:
		m.cycleVisualizer(delta)
	case setSpinner:
		m.cfg.Spinner = cycleChoice(m.cfg.Spinner, config.SpinnerChoices, delta)
		if m.persistConfig() {
			m.setNotice("Spinner: " + m.cfg.Spinner)
		}
	case setVideoOutput:
		m.cfg.VideoOutput = cycleChoice(m.cfg.VideoOutput, config.VideoOutputChoices, delta)
		if m.persistConfig() {
			m.setNotice("Video output: " + m.cfg.VideoOutput)
		}
	case setUiStyle:
		m.cfg.UiStyle = cycleChoice(m.cfg.UiStyle, config.UiStyleChoices, delta)
		if m.persistConfig() {
			m.setNotice("UI style: " + m.cfg.UiStyle)
		}
	case setBackground:
		m.cfg.Background = cycleChoice(m.cfg.Background, config.BackgroundChoices, delta)
		if m.persistConfig() {
			m.setNotice("Background: " + m.cfg.Background)
		}
	case setAccent:
		if delta > 0 {
			return m.openEditAccentModal()
		}
	case setHueShift:
		m.cfg.HueShift = ((m.cfg.HueShift+delta*15)%360 + 360) % 360
		m.theme = buildTheme(m.cfg)
		if m.persistConfig() {
			m.setNotice(fmt.Sprintf("Hue shift: %d°", m.cfg.HueShift))
		}
	case setSaturation:
		m.cfg.Saturation = clampInt(m.cfg.Saturation+delta*10, 0, 200)
		m.theme = buildTheme(m.cfg)
		if m.persistConfig() {
			m.setNotice(fmt.Sprintf("Saturation: %d%%", m.cfg.Saturation))
		}
	case setBrightness:
		m.cfg.Brightness = clampInt(m.cfg.Brightness+delta*10, 40, 200)
		m.theme = buildTheme(m.cfg)
		if m.persistConfig() {
			m.setNotice(fmt.Sprintf("Brightness: %d%%", m.cfg.Brightness))
		}
	case setSource:
		m.cfg.DefaultSource = cycleChoice(m.cfg.DefaultSource, config.SourceChoices, delta)
		m.searchSource = m.cfg.DefaultSource
		m.mgr.Source = m.cfg.DefaultSource
		if m.persistConfig() {
			m.setNotice("Default source: " + resolver.SourceLabel(m.cfg.DefaultSource))
		}
	case setFormat:
		m.cfg.DownloadFormat = cycleChoice(m.cfg.DownloadFormat, config.FormatChoices, delta)
		if m.persistConfig() {
			m.setNotice("Download format: " + m.cfg.DownloadFormat)
		}
	case setRepeat:
		m.cycleRepeat(delta)
	case setShuffle:
		m.toggleShuffle()
	case setDownloadDir:
		if delta > 0 {
			return m.openEditDownloadDirModal()
		}
	case setColor:
		m.cfg.Color = !m.cfg.Color
		m.theme = buildTheme(m.cfg)
		if m.persistConfig() {
			if m.cfg.Color {
				m.setNotice("Color: on")
			} else {
				m.setNotice("Color: off (monochrome)")
			}
		}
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

// autoAdvanceCmd picks the next action when the current track finishes:
// repeat-one replays it, repeat-all wraps the queue, shuffle picks a random
// queue item, and otherwise playback advances to the next queued track.
func (m *Model) autoAdvanceCmd() tea.Cmd {
	qst := m.queueState
	mgr := m.mgr

	switch m.cfg.Repeat {
	case "one":
		if qst.Index >= 0 && qst.Index < len(qst.Items) {
			idx := qst.Index
			return m.startPlay("Repeat", func(ctx context.Context) (track.Track, error) {
				return mgr.PlayQueueItem(ctx, idx)
			})
		}
		if m.nowPlaying != nil {
			trk := *m.nowPlaying
			return m.startPlay("Repeat", func(ctx context.Context) (track.Track, error) {
				return mgr.PlayTrack(ctx, trk)
			})
		}
		return nil
	}

	if len(qst.Items) > 0 {
		hasNext := qst.Index >= 0 && qst.Index+1 < len(qst.Items)
		if hasNext || m.cfg.Repeat == "all" || (m.cfg.Shuffle && len(qst.Items) > 1) {
			return m.startPlay("Auto-next", func(ctx context.Context) (track.Track, error) {
				return mgr.PlayNext(ctx)
			})
		}
	}

	if (m.cfg.Repeat == "all" || m.cfg.Repeat == "one") && m.nowPlaying != nil {
		trk := *m.nowPlaying
		return m.startPlay("Repeat", func(ctx context.Context) (track.Track, error) {
			return mgr.PlayTrack(ctx, trk)
		})
	}
	return nil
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
