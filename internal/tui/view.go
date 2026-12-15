package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"juke/internal/history"
	"juke/internal/player"
	"juke/internal/track"
)

// --- Palette and styles ----------------------------------------------------
//
// High-contrast on dark terminals: bright cyan/amber/green/pink accents with
// black-on-cyan selection bars and no heavy borders so the layout stays crisp
// and compact.

var (
	colCyan  = lipgloss.Color("#00E5FF")
	colAmber = lipgloss.Color("#FFC857")
	colPink  = lipgloss.Color("#FF4F81")
	colGreen = lipgloss.Color("#5FFF87")
	colMuted = lipgloss.Color("#8C8C8C")
	colInk   = lipgloss.Color("#000000")
)

var (
	styleBrand       = lipgloss.NewStyle().Bold(true).Foreground(colCyan)
	styleTabActive   = lipgloss.NewStyle().Bold(true).Foreground(colInk).Background(colCyan)
	styleTabInactive = lipgloss.NewStyle().Foreground(colMuted)
	styleNow         = lipgloss.NewStyle().Bold(true)
	styleDim         = lipgloss.NewStyle().Foreground(colMuted)
	styleAccent      = lipgloss.NewStyle().Bold(true).Foreground(colCyan)
	styleAmber       = lipgloss.NewStyle().Bold(true).Foreground(colAmber)
	styleGreen       = lipgloss.NewStyle().Bold(true).Foreground(colGreen)
	stylePink        = lipgloss.NewStyle().Bold(true).Foreground(colPink)
	styleSelected    = lipgloss.NewStyle().Bold(true).Foreground(colInk).Background(colCyan)
	styleDivider     = lipgloss.NewStyle().Foreground(lipgloss.Color("#3A3A3A"))
)

// --- Width helpers ---------------------------------------------------------

// truncate shortens plain text to maxWidth terminal cells, appending an ellipsis.
func truncate(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= maxWidth {
		return s
	}
	if maxWidth == 1 {
		return "…"
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if w+rw > maxWidth-1 {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	b.WriteString("…")
	return b.String()
}

// padRight truncates or right-pads plain text to exactly width cells.
func padRight(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = truncate(s, width)
	if w := runewidth.StringWidth(s); w < width {
		s += strings.Repeat(" ", width-w)
	}
	return s
}

// padLeft right-aligns plain text within width cells.
func padLeft(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) >= width {
		return truncate(s, width)
	}
	return strings.Repeat(" ", width-runewidth.StringWidth(s)) + s
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func padLines(lines []string, n int) []string {
	if n < 0 {
		n = 0
	}
	if len(lines) > n {
		return lines[:n]
	}
	for len(lines) < n {
		lines = append(lines, "")
	}
	return lines
}

// listWindow returns the visible [start, end) slice of a list that keeps cursor
// in view within maxRows.
func listWindow(cursor, total, maxRows int) (int, int) {
	if maxRows <= 0 || total <= 0 {
		return 0, 0
	}
	if total <= maxRows {
		return 0, total
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= total {
		cursor = total - 1
	}
	start := cursor - maxRows/2
	if start < 0 {
		start = 0
	}
	if start+maxRows > total {
		start = total - maxRows
	}
	return start, start + maxRows
}

// --- Top-level view --------------------------------------------------------

// View renders the full screen: top tab bar, live now-playing strip, body and
// footer. Total line count is kept within the terminal height.
func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return " juke ♪ loading..."
	}
	w, h := m.width, m.height

	top := m.renderTopBar(w)
	nowBar := m.renderNowBar(w)
	separator := styleDivider.Render(strings.Repeat("─", maxInt(1, w)))
	bodyHeight := h - 6
	if bodyHeight < 1 {
		bodyHeight = 1
	}
	body := strings.Join(padLines(m.renderBody(w, bodyHeight), bodyHeight), "\n")
	notice := m.renderNotice(w)
	keys := styleDim.Render(truncate(m.keyHints(), maxInt(1, w)))

	return strings.Join([]string{top, nowBar, separator, body, separator, notice, keys}, "\n")
}

func (m *Model) renderTopBar(w int) string {
	styledParts := []string{styleBrand.Render(" juke ♪ ")}
	plainParts := []string{" juke ♪ "}
	for i := 0; i < tabCount; i++ {
		label := fmt.Sprintf(" %d %s ", i+1, tabNames[i])
		plainParts = append(plainParts, label)
		if i == m.tab {
			styledParts = append(styledParts, styleTabActive.Render(label))
		} else {
			styledParts = append(styledParts, styleTabInactive.Render(label))
		}
	}
	styled := strings.Join(styledParts, " ")
	if lipgloss.Width(styled) > w {
		return styleBrand.Render(truncate(strings.Join(plainParts, " "), w))
	}
	return styled
}

func (m *Model) renderNowBar(w int) string {
	// Active playback: animated progress bar/playhead driven by mpv time-pos.
	if m.state == player.StatePlaying || m.state == player.StatePaused {
		icon, label, iconStyle := "▶", "PLAYING", styleGreen
		if m.state == player.StatePaused {
			icon, label, iconStyle = "⏸", "PAUSED", styleAmber
		}

		name := "Unknown track"
		liked := false
		if m.nowPlaying != nil {
			name = m.nowPlaying.DisplayName()
			liked = m.isLiked(*m.nowPlaying)
		}
		dur := m.duration
		if dur <= 0 && m.nowPlaying != nil {
			dur = m.nowPlaying.Duration
		}
		pos := m.position
		if pos < 0 {
			pos = 0
		}
		if dur > 0 && pos > dur {
			pos = dur
		}

		hasProgress := dur > 0
		barW := 16
		if w < 80 {
			barW = 10
		}

		rightPlain := ""
		rightStyled := ""
		if hasProgress {
			rightPlain = strings.Repeat(" ", barW) + " " +
				track.FormatDuration(pos) + "/" + track.FormatDuration(dur)
			rightStyled = styledProgressBar(barW, pos, dur) + " " +
				styleDim.Render(track.FormatDuration(pos)+"/"+track.FormatDuration(dur))
		} else if m.nowPlaying != nil && m.nowPlaying.Duration > 0 {
			rightPlain = " " + track.FormatDuration(m.nowPlaying.Duration)
			rightStyled = styleDim.Render(rightPlain)
		}

		rightW := runewidth.StringWidth(rightPlain)
		prefixPlain := icon + " " + label + " "
		heartPlain := ""
		if liked {
			heartPlain = " ♥"
		}
		maxName := w - runewidth.StringWidth(prefixPlain) - runewidth.StringWidth(heartPlain) - rightW - 2
		if maxName < 8 && rightPlain != "" {
			// Too narrow for both name and progress: drop the progress block.
			rightPlain = ""
			rightStyled = ""
			rightW = 0
			maxName = w - runewidth.StringWidth(prefixPlain) - runewidth.StringWidth(heartPlain) - 1
		}
		if maxName < 4 {
			maxName = 4
		}
		name = truncate(name, maxName)

		leftStyled := iconStyle.Render(icon) + " " + styleNow.Render(label) + " " + styleNow.Render(name)
		if liked {
			leftStyled += stylePink.Render(" ♥")
		}
		if rightPlain == "" {
			if lipgloss.Width(leftStyled) > w {
				return styleNow.Render(truncate(prefixPlain+name+heartPlain, w))
			}
			return leftStyled
		}
		gap := w - lipgloss.Width(leftStyled) - lipgloss.Width(rightStyled)
		if gap < 1 {
			gap = 1
		}
		line := leftStyled + strings.Repeat(" ", gap) + rightStyled
		if lipgloss.Width(line) > w {
			return truncate(prefixPlain+name+heartPlain+" "+rightPlain, w)
		}
		return line
	}

	// Idle / mpv not running.
	icon, stateText := "■", "idle"
	if m.state == player.StateNotRunning {
		stateText = "mpv off"
	}
	plain := icon + " " + stateText
	switch {
	case m.nowPlaying != nil && m.state == player.StateIdle:
		plain += " · last: " + m.nowPlaying.DisplayName()
	case m.state == player.StateNotRunning:
		plain += " · run play or / to search and start mpv"
	default:
		plain += " · press / to search YouTube Music"
	}
	return styleDim.Render(truncate(plain, w))
}

// styledProgressBar draws a moving playhead: filled bars up to the current
// position, an amber knob, then dim remaining bars.
func styledProgressBar(width int, pos, dur time.Duration) string {
	if width < 3 {
		width = 3
	}
	ratio := 0.0
	if dur > 0 {
		ratio = float64(pos) / float64(dur)
	}
	if ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	trackW := width - 1
	filled := int(ratio * float64(trackW))
	if filled < 0 {
		filled = 0
	}
	if filled > trackW {
		filled = trackW
	}
	empty := trackW - filled
	return styleGreen.Render(strings.Repeat("█", filled)) +
		styleAmber.Render("●") +
		styleDim.Render(strings.Repeat("░", empty))
}

func (m *Model) renderNotice(w int) string {
	if m.busy {
		label := m.busyLabel
		if label == "" {
			label = "Working"
		}
		return styleAmber.Render(truncate("● "+label+"…", maxInt(1, w)))
	}
	if strings.TrimSpace(m.notice) != "" {
		return truncate(m.notice, maxInt(1, w))
	}
	return " "
}

func (m *Model) keyHints() string {
	switch m.tab {
	case tabSearch:
		if m.searchInputFocused {
			return "type to search · enter search · esc leave input · ctrl+c quit"
		}
		return "↑/↓ select · enter play · a queue · l like · / edit query · 1-5 tabs · q quit"
	case tabQueue:
		return "↑/↓ select · enter play · d remove · c clear · n/p next/prev · space pause · l like · q quit"
	case tabLibrary:
		return "tab/←/→ switch pane · ↑/↓ select · enter play · l like · space pause · n/p next/prev · q quit"
	case tabHistory:
		return "↑/↓ select · enter replay · c clear · l like · space pause · 1-5 tabs · q quit"
	default:
		return "space pause · s stop · n next · p prev · [ ] seek ±5s · l like · / search · 1-5 tabs · q quit"
	}
}

// --- Body views ------------------------------------------------------------

func (m *Model) renderBody(w, h int) []string {
	switch m.tab {
	case tabNow:
		return m.viewNow(w, h)
	case tabSearch:
		return m.viewSearch(w, h)
	case tabQueue:
		return m.viewQueue(w, h)
	case tabLibrary:
		return m.viewLibrary(w, h)
	case tabHistory:
		return m.viewHistory(w, h)
	default:
		return nil
	}
}

func (m *Model) isLiked(trk track.Track) bool {
	key := trk.Identity()
	if key == "" {
		return false
	}
	for i := range m.liked {
		if m.liked[i].Identity() == key {
			return true
		}
	}
	return false
}

func (m *Model) viewNow(w, h int) []string {
	lines := []string{styleAccent.Render("NOW PLAYING"), ""}

	if m.nowPlaying == nil {
		lines = append(lines,
			styleDim.Render("Nothing playing yet."),
			styleDim.Render("Press / to search YouTube Music suggestions, or 3 to open the queue."),
		)
		return lines
	}

	np := *m.nowPlaying
	if np.Title != "" {
		lines = append(lines, styleNow.Render(truncate(np.Title, maxInt(1, w-2))))
	}
	if np.Artist != "" {
		lines = append(lines, styleAmber.Render(truncate(np.Artist, maxInt(1, w-2))))
	}

	stateText := "idle"
	switch m.state {
	case player.StatePlaying:
		stateText = "playing"
	case player.StatePaused:
		stateText = "paused"
	case player.StateNotRunning:
		stateText = "mpv not running"
	}
	likedText := ""
	if m.isLiked(np) {
		likedText = "  " + stylePink.Render("♥ Liked")
	}
	lines = append(lines, "Status: "+styleAccent.Render(stateText)+likedText)

	dur := m.duration
	if dur <= 0 {
		dur = np.Duration
	}
	if dur > 0 {
		barW := 36
		if w-20 < barW {
			barW = w - 20
		}
		if barW < 8 {
			barW = 8
		}
		bar := styledProgressBar(barW, m.position, dur)
		timeText := track.FormatDuration(m.position) + " / " + track.FormatDuration(dur)
		lines = append(lines, "", bar+"  "+styleDim.Render(timeText))
	}

	if np.Query != "" {
		lines = append(lines, "", styleDim.Render("Source: "+truncate(np.Query, maxInt(1, w-10))))
	}

	if m.queueState.Index >= 0 && m.queueState.Index < len(m.queueState.Items) {
		lines = append(lines, styleDim.Render(fmt.Sprintf("Queue position: %d / %d",
			m.queueState.Index+1, len(m.queueState.Items))))
	}

	lines = append(lines, "",
		styleDim.Render(truncate("space pause · s stop · n next · p prev · [ ] seek ±5s · l like · / search", maxInt(1, w-1))),
	)
	return lines
}

func (m *Model) viewSearch(w, h int) []string {
	lines := make([]string, 0, h)
	if m.searchInputFocused {
		lines = append(lines, styleAccent.Render("Search ")+m.searchInput.View())
	} else {
		q := strings.TrimSpace(m.searchInput.Value())
		if q == "" {
			q = "(empty)"
		}
		lines = append(lines, styleAccent.Render("Search ")+styleNow.Render(truncate(q, maxInt(1, w-14)))+styleDim.Render("  / to edit"))
	}

	hint := "type query · enter to search YouTube Music · esc to leave input"
	if !m.searchInputFocused {
		hint = "↑/↓ select · enter play · a add to queue · l like · / edit query"
	}
	lines = append(lines, styleDim.Render(truncate(hint, maxInt(1, w-1))))

	if m.searching {
		lines = append(lines, "", styleAmber.Render("Searching YouTube Music…"))
		return lines
	}
	if len(m.searchResults) == 0 {
		lines = append(lines, "",
			styleDim.Render("No suggestions yet."),
			styleDim.Render("Search a song, artist or album to get YouTube Music suggestions."),
		)
		return lines
	}

	header := fmt.Sprintf("%d YouTube Music suggestion", len(m.searchResults))
	if len(m.searchResults) != 1 {
		header += "s"
	}
	lines = append(lines, styleGreen.Render(header))

	rows := h - len(lines)
	if rows <= 0 {
		return lines
	}
	start, end := listWindow(m.searchCursor, len(m.searchResults), rows)
	for i := start; i < end; i++ {
		selected := i == m.searchCursor
		lines = append(lines, m.renderTrackRow(i, m.searchResults[i], selected, "", w))
	}
	return lines
}

func (m *Model) viewQueue(w, h int) []string {
	lines := make([]string, 0, h)
	title := fmt.Sprintf("Queue · %d track", len(m.queueState.Items))
	if len(m.queueState.Items) != 1 {
		title += "s"
	}
	if m.queueState.Index >= 0 && m.queueState.Index < len(m.queueState.Items) {
		title += fmt.Sprintf(" · playing %d/%d", m.queueState.Index+1, len(m.queueState.Items))
	}
	lines = append(lines, styleAccent.Render(truncate(title, maxInt(1, w-1))))

	if len(m.queueState.Items) == 0 {
		lines = append(lines, "",
			styleDim.Render("Queue is empty."),
			styleDim.Render("Add tracks with: juke queue add <query or URL>"),
			styleDim.Render("Or search in the TUI (2) and press a on a suggestion."),
		)
		return lines
	}
	lines = append(lines, styleDim.Render("↑/↓ select · enter play · d remove · c clear · l like"))

	rows := h - len(lines)
	if rows <= 0 {
		return lines
	}
	start, end := listWindow(m.queueCursor, len(m.queueState.Items), rows)
	for i := start; i < end; i++ {
		marker := ""
		if i == m.queueState.Index {
			marker = "▶"
		}
		selected := i == m.queueCursor
		lines = append(lines, m.renderTrackRow(i, m.queueState.Items[i], selected, marker, w))
	}
	return lines
}

func (m *Model) viewHistory(w, h int) []string {
	lines := make([]string, 0, h)
	title := fmt.Sprintf("History · %d track", len(m.historyEntries))
	if len(m.historyEntries) != 1 {
		title += "s"
	}
	lines = append(lines, styleAccent.Render(truncate(title, maxInt(1, w-1))))

	if len(m.historyEntries) == 0 {
		lines = append(lines, "", styleDim.Render("No history yet. Played tracks are logged automatically."))
		return lines
	}

	rows := h - len(lines)
	if rows <= 0 {
		return lines
	}
	start, end := listWindow(m.historyCursor, len(m.historyEntries), rows)
	for i := start; i < end; i++ {
		selected := i == m.historyCursor
		lines = append(lines, m.renderHistoryRow(i, m.historyEntries[i], selected, w))
	}
	return lines
}

func (m *Model) renderHistoryRow(index int, e history.Entry, selected bool, width int) string {
	prefix := "  "
	if selected {
		prefix = "▸ "
	}
	idx := fmt.Sprintf("%2d.", index+1)
	dur := ""
	if e.Duration > 0 {
		dur = track.FormatDuration(e.Duration)
	}
	durW := maxInt(5, runewidth.StringWidth(dur))
	tail := fmt.Sprintf("×%d %s", e.PlayCount, formatAgo(e.LastPlayed))
	tailW := runewidth.StringWidth(tail)

	fixed := runewidth.StringWidth(prefix) + 1 + runewidth.StringWidth(idx) + 1 + 1 + durW + 1 + tailW
	nameW := width - fixed
	if nameW < 4 {
		nameW = 4
	}
	row := prefix + idx + " " + padRight(truncate(e.DisplayName(), nameW), nameW) +
		" " + padLeft(dur, durW) + " " + tail
	row = padRight(row, width)
	if selected {
		return styleSelected.Render(row)
	}
	return row
}

func (m *Model) renderTrackRow(index int, trk track.Track, selected bool, marker string, width int) string {
	prefix := "  "
	if selected {
		prefix = "▸ "
	}
	markerCol := " "
	if marker != "" {
		markerCol = marker
	}
	idx := fmt.Sprintf("%2d.", index+1)
	idxW := runewidth.StringWidth(idx)

	dur := ""
	if trk.Duration > 0 {
		dur = track.FormatDuration(trk.Duration)
	}
	durW := maxInt(5, runewidth.StringWidth(dur))

	heart := " "
	if m.isLiked(trk) {
		heart = "♥"
	}

	fixed := 11 + idxW + durW
	nameW := width - fixed
	if nameW < 4 {
		nameW = 4
	}
	name := truncate(trk.DisplayName(), nameW)
	row := prefix + markerCol + " " + idx + " " +
		padRight(name, nameW) + " " + padLeft(dur, durW) + " " + heart
	row = padRight(row, width)
	if selected {
		return styleSelected.Render(row)
	}
	return row
}

func (m *Model) viewLibrary(w, h int) []string {
	if len(m.libraryCollections) == 0 {
		return []string{styleAccent.Render("Library"), "", styleDim.Render("No collections available.")}
	}

	// Very narrow terminals fall back to a single focused pane.
	if w < 32 {
		return m.viewLibrarySinglePane(w, h)
	}

	leftW := w / 3
	if leftW < 14 {
		leftW = 14
	}
	if leftW > 26 {
		leftW = 26
	}
	rightW := w - leftW - 3
	if rightW < 8 {
		rightW = 8
		leftW = w - rightW - 3
		if leftW < 6 {
			return m.viewLibrarySinglePane(w, h)
		}
	}

	m.clampListCursor(&m.libraryCollectionIdx, len(m.libraryCollections))
	col := m.libraryCollections[m.libraryCollectionIdx]

	// Pane headers.
	leftHeaderPlain := "Collections"
	leftHeader := padRight(leftHeaderPlain, leftW)
	if m.libraryPane == 0 {
		leftHeader = styleAccent.Render(leftHeader)
	} else {
		leftHeader = styleDim.Render(leftHeader)
	}
	rightHeaderPlain := fmt.Sprintf("%s · %d", col.name, len(col.tracks))
	rightHeader := padRight(truncate(rightHeaderPlain, rightW), rightW)
	if m.libraryPane == 1 {
		rightHeader = styleAccent.Render(rightHeader)
	} else {
		rightHeader = styleAmber.Render(rightHeader)
	}
	lines := []string{leftHeader + styleDivider.Render(" │ ") + rightHeader}

	rows := h - 1
	if rows <= 0 {
		return lines
	}

	leftStart, leftEnd := listWindow(m.libraryCollectionIdx, len(m.libraryCollections), rows)
	rightStart, rightEnd := listWindow(m.libraryTrackCursor, len(m.libraryTracks), rows)

	for r := 0; r < rows; r++ {
		// Left cell.
		leftIdx := leftStart + r
		leftCell := strings.Repeat(" ", leftW)
		if leftIdx < leftEnd {
			c := m.libraryCollections[leftIdx]
			plain := fmt.Sprintf("♪ %s (%d)", c.name, len(c.tracks))
			if c.liked {
				plain = fmt.Sprintf("♥ %s (%d)", c.name, len(c.tracks))
			}
			plain = padRight(truncate(plain, leftW), leftW)
			switch {
			case leftIdx == m.libraryCollectionIdx && m.libraryPane == 0:
				leftCell = styleSelected.Render(plain)
			case leftIdx == m.libraryCollectionIdx:
				leftCell = styleAmber.Render(plain)
			default:
				leftCell = plain
			}
		}

		// Right cell.
		rightCell := strings.Repeat(" ", rightW)
		if len(m.libraryTracks) == 0 {
			if r == 0 {
				rightCell = styleDim.Render(padRight("  (empty)", rightW))
			}
		} else {
			rightIdx := rightStart + r
			if rightIdx < rightEnd {
				selected := rightIdx == m.libraryTrackCursor && m.libraryPane == 1
				rightCell = m.renderTrackRow(rightIdx, m.libraryTracks[rightIdx], selected, "", rightW)
			}
		}

		lines = append(lines, leftCell+styleDivider.Render(" │ ")+rightCell)
	}
	return lines
}

func (m *Model) viewLibrarySinglePane(w, h int) []string {
	m.clampListCursor(&m.libraryCollectionIdx, len(m.libraryCollections))
	col := m.libraryCollections[m.libraryCollectionIdx]
	lines := []string{}
	if m.libraryPane == 0 {
		lines = append(lines, styleAccent.Render(truncate("Collections (tab for tracks)", maxInt(1, w-1))))
		rows := h - len(lines)
		start, end := listWindow(m.libraryCollectionIdx, len(m.libraryCollections), rows)
		for i := start; i < end; i++ {
			c := m.libraryCollections[i]
			plain := fmt.Sprintf("♪ %s (%d)", c.name, len(c.tracks))
			if c.liked {
				plain = fmt.Sprintf("♥ %s (%d)", c.name, len(c.tracks))
			}
			plain = padRight(truncate(plain, w), w)
			if i == m.libraryCollectionIdx {
				lines = append(lines, styleSelected.Render(plain))
			} else {
				lines = append(lines, plain)
			}
		}
		return lines
	}

	lines = append(lines, styleAccent.Render(truncate(fmt.Sprintf("%s (tab for collections)", col.name), maxInt(1, w-1))))
	if len(m.libraryTracks) == 0 {
		return append(lines, styleDim.Render("  (empty)"))
	}
	rows := h - len(lines)
	start, end := listWindow(m.libraryTrackCursor, len(m.libraryTracks), rows)
	for i := start; i < end; i++ {
		lines = append(lines, m.renderTrackRow(i, m.libraryTracks[i], i == m.libraryTrackCursor, "", w))
	}
	return lines
}

func formatAgo(t time.Time) string {
	if t.IsZero() {
		return "unknown"
	}
	d := time.Since(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
	default:
		return t.Local().Format("2006-01-02")
	}
}
