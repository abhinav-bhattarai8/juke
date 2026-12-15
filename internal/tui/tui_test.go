package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"juke/internal/config"
	"juke/internal/lyrics"
	"juke/internal/player"
	"juke/internal/playlist"
	"juke/internal/queue"
	"juke/internal/track"
	"juke/internal/video"
)

func testModel(t *testing.T) *Model {
	t.Helper()
	t.Setenv("JUKE_DATA_DIR", t.TempDir())
	m := newModel()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return m
}

func key(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func TestViewRendersAllTabsWithoutPanic(t *testing.T) {
	m := testModel(t)
	_ = queue.SetNowPlaying(track.Track{
		Title:  "Test Song (Official Video)",
		Artist: "Test Artist",
		Query:  "https://music.youtube.com/watch?v=dQw4w9WgXcQ",
	})
	m.reloadAll()
	m.state = player.StatePlaying
	m.position = 90_000_000_000
	m.duration = 180_000_000_000

	for i := 0; i < tabCount; i++ {
		m.tab = i
		out := m.View()
		if strings.TrimSpace(out) == "" {
			t.Fatalf("tab %d rendered empty view", i)
		}
		lines := strings.Split(out, "\n")
		if len(lines) != 30 {
			t.Fatalf("tab %d rendered %d lines, want 30", i, len(lines))
		}
	}
}

func TestSettingsDashboardCyclesConfigAndSaves(t *testing.T) {
	m := testModel(t)
	m.tab = tabSettings

	before := m.cfg.Theme
	m.Update(key("right")) // cycle theme
	if m.cfg.Theme == before {
		t.Fatalf("theme did not cycle from %q", before)
	}
	if m.theme.Name == "" {
		t.Fatal("theme styles not applied")
	}
	m.Update(key("down")) // visualizer
	beforeViz := m.cfg.Visualizer
	m.Update(key("right"))
	if m.cfg.Visualizer == beforeViz {
		t.Fatalf("visualizer did not cycle from %q", beforeViz)
	}

	// Find repeat row and cycle it.
	m.settingsCursor = setRepeat
	beforeRepeat := m.cfg.Repeat
	m.Update(key("right"))
	if m.cfg.Repeat == beforeRepeat {
		t.Fatalf("repeat did not cycle from %q", beforeRepeat)
	}
	if m.mgr.Repeat != m.cfg.Repeat {
		t.Fatalf("manager repeat %q did not sync with config %q", m.mgr.Repeat, m.cfg.Repeat)
	}

	// Shuffle toggle.
	m.settingsCursor = setShuffle
	beforeShuffle := m.cfg.Shuffle
	m.Update(key("right"))
	if m.cfg.Shuffle == beforeShuffle {
		t.Fatal("shuffle did not toggle")
	}
	if m.mgr.Shuffle != m.cfg.Shuffle {
		t.Fatalf("manager shuffle %v did not sync with config %v", m.mgr.Shuffle, m.cfg.Shuffle)
	}
}

func TestPlaylistModalsAndVisualizerStates(t *testing.T) {
	m := testModel(t)
	_ = queue.SetNowPlaying(track.Track{
		Title:  "Song",
		Artist: "Artist",
		Query:  "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
	})
	m.reloadAll()
	m.state = player.StatePlaying

	// Open add-to-playlist modal from Now Playing.
	m.Update(key("P"))
	if m.modal != modalPickPlaylist {
		t.Fatalf("expected playlist picker modal, got %d", m.modal)
	}
	if out := m.View(); !strings.Contains(out, "Add to playlist") {
		t.Fatalf("modal text missing from view:\n%s", out)
	}
	// Choose "New playlist…" (cursor after Liked + existing playlists).
	m.modalCursor = len(m.playlists) + 1
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.modal != modalNewPlaylist {
		t.Fatalf("expected new playlist modal, got %d", m.modal)
	}
	m.modalInput.SetValue("Road Trip")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.modal != modalNone {
		t.Fatalf("modal should close after create, got %d", m.modal)
	}
	found := false
	for _, c := range m.libraryCollections {
		if c.name == "Road Trip" && len(c.tracks) == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("new playlist with track not found: %+v", m.libraryCollections)
	}

	// Every visualizer style should render content while playing.
	for _, style := range []string{"bars", "blocks", "wave", "dots", "spectrum"} {
		m.cfg.Visualizer = style
		lines := m.renderVisualizerLines(style, 40, 4, 7, true)
		if len(lines) != 4 {
			t.Fatalf("style %q rendered %d lines, want 4", style, len(lines))
		}
		nonEmpty := false
		for _, l := range lines {
			if strings.TrimSpace(l) != "" {
				nonEmpty = true
			}
		}
		if !nonEmpty {
			t.Fatalf("style %q rendered blank lines", style)
		}
	}
	m.cfg.Visualizer = "bars"
	m.tab = tabNow
	if out := m.View(); strings.Contains(out, "space pause · n/p next/prev · [ ] seek") == false {
		t.Fatalf("footer hints missing from Now view:\n%s", out)
	}

	// Lyrics tab renders without a fetch having completed.
	m.tab = tabLyrics
	if out := m.View(); !strings.Contains(out, "LYRICS") {
		t.Fatalf("lyrics view missing header:\n%s", out)
	}
}

func TestSplitViewAndMarquee(t *testing.T) {
	m := testModel(t)
	m.Update(key("\\"))
	if !m.split {
		t.Fatal("expected split view to open")
	}
	if m.focusPane != 0 {
		t.Fatalf("focusPane = %d, want 0", m.focusPane)
	}
	focusedBefore := m.tab
	companionBefore := m.splitTab
	m.Update(key("w"))
	if m.focusPane != 1 || m.tab != companionBefore || m.splitTab != focusedBefore {
		t.Fatalf("focus swap failed: tab=%d splitTab=%d focus=%d", m.tab, m.splitTab, m.focusPane)
	}
	out := m.View()
	if !strings.Contains(out, "│") {
		t.Fatalf("expected pane divider in split view:\n%s", out)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 30 {
		t.Fatalf("split view rendered %d lines, want 30", len(lines))
	}
	m.Update(key("\\"))
	if m.split {
		t.Fatal("expected split view to close")
	}

	long := "This is a very long song title that should scroll across the player"
	a := marquee(long, 20, 0)
	b := marquee(long, 20, 30)
	if a == b {
		t.Fatalf("marquee did not animate: %q", a)
	}
	if marquee("Short", 20, 5) != "Short" {
		t.Fatal("short title should not scroll")
	}
}

func assertLinesFitWidth(t *testing.T, m *Model, label string) {
	t.Helper()
	out := m.View()
	wantW := m.width - 2
	if wantW < 1 {
		wantW = m.width
	}
	for i, line := range strings.Split(out, "\n") {
		if w := lipgloss.Width(line); w != wantW {
			t.Fatalf("%s line %d width %d, want exact padded width %d: %q", label, i, w, wantW, line)
		}
	}
}

func TestRenderedLinesFitWidthSingleAndSplit(t *testing.T) {
	m := testModel(t)
	_ = queue.SetNowPlaying(track.Track{
		Title:  "A Very Long Song Title That Should Scroll Across The Big Player Screen Without Wrapping",
		Artist: "Some Artist With A Reasonably Long Name",
		Query:  "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		Video:  true,
	})
	if err := playlist.Create("A Playlist With A Longish Name"); err != nil {
		t.Fatal(err)
	}
	if _, err := playlist.AddTrack("A Playlist With A Longish Name", track.Track{Title: "Song A", Artist: "Artist A", Query: "https://music.youtube.com/watch?v=dQw4w9WgXcQ"}); err != nil {
		t.Fatal(err)
	}
	m.reloadAll()
	m.state = player.StatePlaying
	m.position = 30_000_000_000
	m.duration = 180_000_000_000
	m.lyricsResult = &lyrics.Result{
		Lines: []lyrics.Line{
			{Time: 20_000_000_000, Text: "A long lyric line that should be truncated safely inside a narrow split pane without wrapping or breaking colors"},
			{Time: 40_000_000_000, Text: "Second line"},
		},
	}
	m.lyricsTrackKey = m.nowPlaying.Identity()

	for _, width := range []int{60, 80, 100, 132} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 32})
		for tab := 0; tab < tabCount; tab++ {
			m.tab = tab
			assertLinesFitWidth(t, m, fmt.Sprintf("single tab %d width %d", tab, width))
		}
		// Split Now + Lyrics and Search + Library with animated content.
		m.split = true
		m.focusPane = 0
		m.tab = tabNow
		m.splitTab = tabLyrics
		assertLinesFitWidth(t, m, fmt.Sprintf("split now+lyrics width %d", width))
		m.tab = tabSearch
		m.splitTab = tabLibrary
		m.searchInputFocused = true
		m.searchInput.SetValue("a fairly long search query for narrow panes")
		assertLinesFitWidth(t, m, fmt.Sprintf("split search+library width %d", width))
		m.searchInputFocused = false
		m.split = false
	}
}

func TestSearchListNavigationStaysInsideViewport(t *testing.T) {
	m := testModel(t)
	m.tab = tabSearch
	m.searchInput.SetValue("a very long search query that used to overflow the header line when blurred")
	m.searchInputFocused = false
	for i := 0; i < 30; i++ {
		m.searchResults = append(m.searchResults, track.Track{
			Title:    fmt.Sprintf("Result %02d with a long title that needs truncation", i+1),
			Artist:   "Artist Name",
			Query:    fmt.Sprintf("https://music.youtube.com/watch?v=aaaaaaaaa%02d", i),
			Duration: 180_000_000_000,
		})
	}
	for _, width := range []int{60, 80, 100} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		m.searchCursor = 0
		for step := 0; step < len(m.searchResults); step++ {
			out := m.View()
			lines := strings.Split(out, "\n")
			if len(lines) != 24 {
				t.Fatalf("width %d step %d rendered %d lines, want 24", width, step, len(lines))
			}
			for i, line := range lines {
				if lw := lipgloss.Width(line); lw > width {
					t.Fatalf("width %d step %d line %d too wide (%d): %q", width, step, i, lw, line)
				}
			}
			// The highlighted row must contain the current cursor's title.
			want := fmt.Sprintf("Result %02d", m.searchCursor+1)
			if !strings.Contains(out, want) {
				t.Fatalf("width %d cursor %d not visible in viewport", width, m.searchCursor)
			}
			if m.searchCursor < len(m.searchResults)-1 {
				m.Update(tea.KeyMsg{Type: tea.KeyDown})
			}
		}
	}
}

func TestSettingsDashboardShowsAllOptions(t *testing.T) {
	m := testModel(t)
	m.tab = tabSettings
	out := m.View()
	for _, label := range []string{"Theme", "Visualizer", "Spinner", "Video output", "UI style", "Background", "Accent color", "Hue shift", "Saturation", "Brightness", "Repeat", "Shuffle", "Download folder", "Color"} {
		if !strings.Contains(out, label) {
			t.Errorf("settings view missing %q:\n%s", label, out)
		}
	}
}

func TestRemoveTracksFromPlaylistAndLiked(t *testing.T) {
	m := testModel(t)

	if err := playlist.Create("Mix"); err != nil {
		t.Fatal(err)
	}
	trackA := track.Track{Title: "Song A", Artist: "Artist A", Query: "https://www.youtube.com/watch?v=aaaaaaaaaaa"}
	trackB := track.Track{Title: "Song B", Artist: "Artist B", Query: "https://www.youtube.com/watch?v=bbbbbbbbbbb"}
	if _, err := playlist.AddTrack("Mix", trackA); err != nil {
		t.Fatal(err)
	}
	if _, err := playlist.AddTrack("Mix", trackB); err != nil {
		t.Fatal(err)
	}
	if _, err := playlist.Like(trackA); err != nil {
		t.Fatal(err)
	}

	m.tab = tabLibrary
	m.libraryPane = 1
	m.reloadLibrary()

	// Find and select the "Mix" playlist.
	mixIdx := -1
	for i, c := range m.libraryCollections {
		if c.name == "Mix" {
			mixIdx = i
		}
	}
	if mixIdx < 0 {
		t.Fatalf("Mix playlist missing from library: %+v", m.libraryCollections)
	}
	m.libraryCollectionIdx = mixIdx
	m.libraryTrackCursor = 0
	m.syncLibraryTracks()

	m.Update(key("x"))
	pl, err := playlist.Get("Mix")
	if err != nil {
		t.Fatal(err)
	}
	if len(pl.Tracks) != 1 || pl.Tracks[0].Title != "Song B" {
		t.Fatalf("expected Song A removed from playlist, got %+v", pl.Tracks)
	}

	// Select Liked and remove its track.
	m.libraryCollectionIdx = 0
	m.libraryTrackCursor = 0
	m.syncLibraryTracks()
	m.Update(key("x"))
	liked, err := playlist.LoadLiked()
	if err != nil {
		t.Fatal(err)
	}
	if len(liked) != 0 {
		t.Fatalf("expected Liked to be empty, got %+v", liked)
	}
}

func TestCustomizationStylesRenderWithinTerminal(t *testing.T) {
	m := testModel(t)
	_ = queue.SetNowPlaying(track.Track{
		Title:  "A Very Long Song Title For Background And Glass Testing",
		Artist: "Artist Name",
		Query:  "https://music.youtube.com/watch?v=dQw4w9WgXcQ",
		Video:  true,
	})
	m.reloadAll()
	m.state = player.StatePlaying
	m.position = 12_000_000_000
	m.duration = 180_000_000_000

	for _, style := range config.UiStyleChoices {
		for _, bg := range config.BackgroundChoices {
			m.cfg.UiStyle = style
			m.cfg.Background = bg
			m.cfg.Accent = "#FF00AA"
			m.theme = buildTheme(m.cfg)

			for _, width := range []int{80, 100} {
				m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
				m.split = false
				m.tab = tabNow
				assertLinesFitWidth(t, m, fmt.Sprintf("%s/%s single width %d", style, bg, width))
				if lines := strings.Split(m.View(), "\n"); len(lines) != 30 {
					t.Fatalf("%s/%s single width %d rendered %d lines", style, bg, width, len(lines))
				}
				m.split = true
				m.splitTab = tabLyrics
				assertLinesFitWidth(t, m, fmt.Sprintf("%s/%s split width %d", style, bg, width))
				m.split = false
			}
		}
	}

	// Every theme and color-slider combination should build and render cleanly.
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	for _, theme := range config.ThemeChoices {
		for _, sliders := range [][3]int{{0, 100, 100}, {45, 140, 115}, {180, 0, 90}} {
			m.cfg.Theme = theme
			m.cfg.HueShift, m.cfg.Saturation, m.cfg.Brightness = sliders[0], sliders[1], sliders[2]
			m.theme = buildTheme(m.cfg)
			m.tab = tabNow
			assertLinesFitWidth(t, m, fmt.Sprintf("theme %s sliders %v", theme, sliders))
		}
	}
}

func TestColorTransformsAndSliders(t *testing.T) {
	if got := transformHex("#00E5FF", 0, 100, 100); got != "#00E5FF" {
		t.Fatalf("default transform changed color: %s", got)
	}
	gray := transformHex("#FF0000", 0, 0, 100)
	if gray != "#808080" && gray != "#7F7F7F" {
		t.Fatalf("zero saturation should be gray, got %s", gray)
	}
	rotated := transformHex("#FF0000", 120, 100, 100)
	if rotated == "#FF0000" {
		t.Fatalf("hue rotation did not change red: %s", rotated)
	}

	m := testModel(t)
	m.tab = tabSettings
	before := m.cfg.HueShift
	m.settingsCursor = setHueShift
	m.Update(key("right"))
	if m.cfg.HueShift == before {
		t.Fatal("hue shift slider did not move")
	}
	m.settingsCursor = setSaturation
	satBefore := m.cfg.Saturation
	m.Update(key("left"))
	if m.cfg.Saturation == satBefore {
		t.Fatal("saturation slider did not move")
	}
	m.settingsCursor = setBrightness
	briBefore := m.cfg.Brightness
	m.Update(key("right"))
	if m.cfg.Brightness == briBefore {
		t.Fatal("brightness slider did not move")
	}
}

func TestAccentSettingModal(t *testing.T) {
	m := testModel(t)
	m.tab = tabSettings
	m.settingsCursor = setAccent
	m.Update(key("right"))
	if m.modal != modalEditText || m.modalField != "accent" {
		t.Fatalf("expected accent edit modal, got modal=%d field=%q", m.modal, m.modalField)
	}
	m.modalInput.SetValue("#123456")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.modal != modalNone {
		t.Fatalf("modal should close, got %d", m.modal)
	}
	if m.cfg.Accent != "#123456" {
		t.Fatalf("accent = %q, want #123456", m.cfg.Accent)
	}
	// Invalid value keeps modal open.
	m.Update(key("right"))
	m.modalInput.SetValue("not-a-color")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.modal != modalEditText || m.modalErr == "" {
		t.Fatalf("expected validation error in modal, modal=%d err=%q", m.modal, m.modalErr)
	}
}

func TestVideoViewRendersInsideApp(t *testing.T) {
	m := testModel(t)
	_ = queue.SetNowPlaying(track.Track{
		Title:  "Video Song",
		Artist: "Video Artist",
		Query:  "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		Video:  true,
	})
	m.reloadAll()
	m.video = &video.Session{}
	m.videoTitle = "Video Song — Video Artist"
	m.videoState = player.StatePlaying
	m.videoPos = 30_000_000_000
	m.videoDur = 180_000_000_000
	m.tab = tabNow
	out := m.View()
	if !strings.Contains(out, "VIDEO PLAYING IN MPV") {
		t.Fatalf("video view header missing:\n%s", out)
	}
	if !strings.Contains(out, "video: space pause") {
		t.Fatalf("video footer controls missing:\n%s", out)
	}
	assertLinesFitWidth(t, m, "video view")
	m.video = nil
}

func TestSearchSourceCycles(t *testing.T) {
	m := testModel(t)
	m.tab = tabSearch
	before := m.searchSource
	m.cycleSearchSource()
	if m.searchSource == before {
		t.Fatalf("search source did not cycle from %q", before)
	}
}
