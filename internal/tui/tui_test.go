package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"juke/internal/player"
	"juke/internal/playlist"
	"juke/internal/queue"
	"juke/internal/track"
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

	// Every visualizer style should render content while playing, and the VHS
	// frame should wrap the chosen style without panics.
	if len(m.renderVHSFrame(80, m.cfg.Visualizer, true)) == 0 {
		t.Fatal("VHS frame empty")
	}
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

func TestSettingsDashboardShowsAllOptions(t *testing.T) {
	m := testModel(t)
	m.tab = tabSettings
	out := m.View()
	for _, label := range []string{"Theme", "Visualizer", "Spinner", "Retro video feel", "Repeat", "Shuffle", "Download folder", "Color"} {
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

func TestSearchSourceCycles(t *testing.T) {
	m := testModel(t)
	m.tab = tabSearch
	before := m.searchSource
	m.cycleSearchSource()
	if m.searchSource == before {
		t.Fatalf("search source did not cycle from %q", before)
	}
}
