package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"juke/internal/player"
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

	// Visualizer and VHS helpers should render non-empty content while playing.
	if got := m.renderVisualizerLine(80); got == "" {
		t.Fatal("visualizer line empty")
	}
	if len(m.renderVHSFrame(80)) == 0 {
		t.Fatal("VHS frame empty")
	}
	for _, style := range []string{"bars", "blocks", "wave", "off"} {
		m.cfg.Visualizer = style
		if m.showVizLine() && m.renderVisualizerLine(80) == "" {
			t.Fatalf("visualizer line empty for style %q", style)
		}
	}

	// Lyrics tab renders without a fetch having completed.
	m.tab = tabLyrics
	if out := m.View(); !strings.Contains(out, "LYRICS") {
		t.Fatalf("lyrics view missing header:\n%s", out)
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
