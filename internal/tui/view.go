package tui

import (
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"juke/internal/history"
	"juke/internal/lyrics"
	"juke/internal/player"
	"juke/internal/resolver"
	"juke/internal/track"
)

// --- Themes ----------------------------------------------------------------
//
// Themes live in Model.theme so the Setup dashboard can switch palettes live.
// "mono" uses reverse-video selection and no colors; the rest are built for
// high contrast on dark terminals. "retro" is a CRT/VHS palette.

type themeStyles struct {
	Name        string
	Brand       lipgloss.Style
	TabActive   lipgloss.Style
	TabInactive lipgloss.Style
	Now         lipgloss.Style
	Dim         lipgloss.Style
	Accent      lipgloss.Style
	Amber       lipgloss.Style
	Green       lipgloss.Style
	Pink        lipgloss.Style
	Selected    lipgloss.Style
	Divider     lipgloss.Style
	Border      lipgloss.Color
	Colors      []lipgloss.Color
	Mono        bool
}

func newTheme(name string) themeStyles {
	var accent, amber, green, pink, ink, muted string
	var colors []lipgloss.Color
	mono := false

	switch strings.ToLower(strings.TrimSpace(name)) {
	case "ocean":
		accent, amber, green, pink = "#00D7FF", "#FFD166", "#38F2B0", "#FF7AB6"
		ink, muted = "#001018", "#6C8A99"
		colors = []lipgloss.Color{"#005F8F", "#00A8C6", "#00D7FF", "#7AE7FF"}
	case "sunset":
		accent, amber, green, pink = "#FF8C42", "#FFD166", "#FFE66D", "#FF5E7E"
		ink, muted = "#1A0F0A", "#9A7B6C"
		colors = []lipgloss.Color{"#FF5E7E", "#FF8C42", "#FFD166", "#FFE66D"}
	case "matrix":
		accent, amber, green, pink = "#39FF14", "#C6FF00", "#39FF14", "#9CFF57"
		ink, muted = "#001A00", "#3F7F4F"
		colors = []lipgloss.Color{"#1E7A1E", "#39FF14", "#9CFF57", "#C6FF00"}
	case "retro":
		accent, amber, green, pink = "#FFB000", "#FFD75E", "#33FF66", "#FF3B6B"
		ink, muted = "#0A0A0A", "#7A8F5A"
		colors = []lipgloss.Color{"#33FF66", "#FFB000", "#FF3B6B", "#00E5FF"}
	case "dracula":
		accent, amber, green, pink = "#BD93F9", "#F1FA8C", "#50FA7B", "#FF79C6"
		ink, muted = "#1E1F29", "#6272A4"
		colors = []lipgloss.Color{"#BD93F9", "#FF79C6", "#50FA7B", "#8BE9FD"}
	case "gruvbox":
		accent, amber, green, pink = "#FABD2F", "#FE8019", "#B8BB26", "#FB4934"
		ink, muted = "#1D2021", "#928374"
		colors = []lipgloss.Color{"#FE8019", "#FABD2F", "#B8BB26", "#FB4934"}
	case "nord":
		accent, amber, green, pink = "#88C0D0", "#EBCB8B", "#A3BE8C", "#BF616A"
		ink, muted = "#2E3440", "#7B88A1"
		colors = []lipgloss.Color{"#88C0D0", "#81A1C1", "#A3BE8C", "#EBCB8B"}
	case "mono":
		accent, amber, green, pink = "#FFFFFF", "#FFFFFF", "#FFFFFF", "#FFFFFF"
		ink, muted = "#000000", "#A0A0A0"
		mono = true
	default: // neon
		accent, amber, green, pink = "#00E5FF", "#FFC857", "#5FFF87", "#FF4F81"
		ink, muted = "#000000", "#8C8C8C"
		colors = []lipgloss.Color{"#00E5FF", "#5FFF87", "#FFC857", "#FF4F81"}
	}

	selected := lipgloss.NewStyle().Bold(true)
	tabActive := lipgloss.NewStyle().Bold(true)
	if mono {
		selected = selected.Reverse(true)
		tabActive = tabActive.Reverse(true)
	} else {
		selected = selected.Foreground(lipgloss.Color(ink)).Background(lipgloss.Color(accent))
		tabActive = tabActive.Foreground(lipgloss.Color(ink)).Background(lipgloss.Color(accent))
	}

	return themeStyles{
		Name:        strings.ToLower(strings.TrimSpace(name)),
		Brand:       lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(accent)),
		TabActive:   tabActive,
		TabInactive: lipgloss.NewStyle().Foreground(lipgloss.Color(muted)),
		Now:         lipgloss.NewStyle().Bold(true),
		Dim:         lipgloss.NewStyle().Foreground(lipgloss.Color(muted)),
		Accent:      lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(accent)),
		Amber:       lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(amber)),
		Green:       lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(green)),
		Pink:        lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(pink)),
		Selected:    selected,
		Divider:     lipgloss.NewStyle().Foreground(lipgloss.Color(muted)),
		Border:      lipgloss.Color(accent),
		Colors:      colors,
		Mono:        mono,
	}
}

// --- Width / layout helpers ------------------------------------------------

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

// padDisplay pads an ANSI-styled string with spaces to width terminal cells.
func padDisplay(s string, width int) string {
	if width <= 0 {
		return ""
	}
	diff := width - lipgloss.Width(s)
	if diff > 0 {
		return s + strings.Repeat(" ", diff)
	}
	return s
}

// centerLine centers an ANSI-styled line using its display width.
func centerLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	sw := lipgloss.Width(s)
	if sw >= width {
		return s
	}
	return strings.Repeat(" ", (width-sw)/2) + s
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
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

// View renders the tab bar, the main body (single view or side-by-side panes),
// and a compact footer. The big player only lives on the Now view — there is
// no duplicated now-playing bar or visualizer strip on top of every screen.
func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return " juke ♪ loading..."
	}
	w, h := m.width, m.height

	top := m.renderTopBar(w)
	separator := m.theme.Divider.Render(strings.Repeat("─", maxInt(1, w)))
	// top(1) + sep(1) + body + sep(1) + notice(1) + keys(1) = body + 5.
	bodyHeight := h - 5
	if bodyHeight < 1 {
		bodyHeight = 1
	}

	var body string
	if m.modal != modalNone {
		body = m.renderModalBody(w, bodyHeight)
	} else {
		body = m.renderMainBody(w, bodyHeight)
	}
	notice := m.renderNotice(w)
	keys := m.theme.Dim.Render(truncate(m.keyHints(), maxInt(1, w)))
	return strings.Join([]string{top, separator, body, separator, notice, keys}, "\n")
}

func (m *Model) renderTopBar(w int) string {
	styledParts := []string{m.theme.Brand.Render(" juke ♪ ")}
	plainParts := []string{" juke ♪ "}
	for i := 0; i < tabCount; i++ {
		label := fmt.Sprintf(" %d %s ", i+1, tabNames[i])
		plainParts = append(plainParts, label)
		if i == m.tab {
			styledParts = append(styledParts, m.theme.TabActive.Render(label))
		} else {
			styledParts = append(styledParts, m.theme.TabInactive.Render(label))
		}
	}
	styled := strings.Join(styledParts, " ")
	if lipgloss.Width(styled) > w {
		return m.theme.Brand.Render(truncate(strings.Join(plainParts, " "), w))
	}
	return styled
}

// renderMainBody renders one view full-width, or two panes side by side when
// split mode is on. The focused view is always m.tab; its visual position is
// controlled by focusPane.
func (m *Model) renderMainBody(w, h int) string {
	if !m.split || w < 48 {
		return strings.Join(padLines(m.renderViewTab(m.tab, w, h), h), "\n")
	}
	leftTab, rightTab := m.tab, m.splitTab
	leftFocused := true
	if m.focusPane == 1 {
		leftTab, rightTab = m.splitTab, m.tab
		leftFocused = false
	}
	leftW := (w - 3) / 2
	rightW := w - leftW - 3
	leftLines := m.renderPane(leftTab, leftW, h, leftFocused)
	rightLines := m.renderPane(rightTab, rightW, h, !leftFocused)
	divider := m.theme.Divider.Render(" │ ")
	out := make([]string, h)
	for i := 0; i < h; i++ {
		out[i] = padDisplay(leftLines[i], leftW) + divider + padDisplay(rightLines[i], rightW)
	}
	return strings.Join(out, "\n")
}

func (m *Model) renderPane(tab, w, h int, focused bool) []string {
	headerText := " " + tabNames[tab] + " "
	header := m.theme.Dim.Render(headerText)
	if focused {
		header = m.theme.TabActive.Render(headerText)
	}
	lines := make([]string, 0, maxInt(1, h))
	lines = append(lines, header)
	if h > 1 {
		lines = append(lines, padLines(m.renderViewTab(tab, w, h-1), h-1)...)
	}
	return lines
}

func (m *Model) renderViewTab(tab, w, h int) []string {
	switch tab {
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
	case tabLyrics:
		return m.viewLyrics(w, h)
	case tabSettings:
		return m.viewSettings(w, h)
	default:
		return nil
	}
}

// --- Animated player pieces ------------------------------------------------

// videoFeelActive reports whether the retro VHS/CRT panel should render for the
// current track. "auto" triggers for tracks flagged as video (YouTube,
// YouTube Music, Vimeo, or yt-dlp formats with video), with a URL fallback.
func (m *Model) videoFeelActive() bool {
	switch strings.ToLower(strings.TrimSpace(m.cfg.VideoFeel)) {
	case "off":
		return false
	case "on":
		return true
	}
	if m.nowPlaying == nil {
		return false
	}
	if m.nowPlaying.Video {
		return true
	}
	q := strings.ToLower(m.nowPlaying.Query)
	return strings.Contains(q, "youtube.com/watch") ||
		strings.Contains(q, "youtu.be/") ||
		strings.Contains(q, "music.youtube.com/watch") ||
		strings.Contains(q, "vimeo.com/") ||
		strings.Contains(q, "/video/")
}

func spinnerFrames(style string) []string {
	switch style {
	case "dots":
		return []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	case "tape":
		return []string{"◴", "◷", "◶", "◵"}
	case "off":
		return []string{"▶"}
	default: // vinyl
		return []string{"◐", "◓", "◑", "◒"}
	}
}

func (m *Model) artGlyph() string {
	if m.state == player.StatePaused {
		return "⏸"
	}
	if m.state != player.StatePlaying {
		return "◉"
	}
	if m.cfg.Spinner == "off" {
		return "♪"
	}
	frames := spinnerFrames(m.cfg.Spinner)
	if len(frames) == 0 {
		return "▶"
	}
	return frames[m.animFrame%len(frames)]
}

func (m *Model) previewSpinnerGlyph() string {
	if m.cfg.Spinner == "off" {
		return "♪"
	}
	frames := spinnerFrames(m.cfg.Spinner)
	if len(frames) == 0 {
		return "♪"
	}
	return frames[m.tickCount%len(frames)]
}

// trackingNoise returns a shifting VHS-style tracking artifact pattern.
func trackingNoise(frame, width int) string {
	if width <= 0 {
		return ""
	}
	pattern := []rune("░▒▓█▓▒")
	var b strings.Builder
	offset := frame % len(pattern)
	if offset < 0 {
		offset += len(pattern)
	}
	for i := 0; i < width; i++ {
		b.WriteRune(pattern[(i+offset)%len(pattern)])
	}
	return b.String()
}

// marquee horizontally scrolls text that is wider than maxWidth, looping with
// a separator gap. Short text is returned unchanged.
func marquee(text string, maxWidth, frame int) string {
	if maxWidth <= 0 {
		return ""
	}
	if runewidth.StringWidth(text) <= maxWidth {
		return text
	}
	const gap = "   •   "
	runes := []rune(text + gap)
	total := len(runes)
	if total == 0 {
		return ""
	}
	offset := (frame / 3) % total
	var b strings.Builder
	width := 0
	for i := 0; i < total; i++ {
		r := runes[(offset+i)%total]
		rw := runewidth.RuneWidth(r)
		if width+rw > maxWidth {
			break
		}
		b.WriteRune(r)
		width += rw
	}
	return strings.TrimRight(b.String(), " ")
}

func (m *Model) bigRecordArtLines() []string {
	g := m.artGlyph()
	a, d := m.theme.Accent, m.theme.Dim
	return []string{
		a.Render("  .-═══════-.  "),
		a.Render(".'  ") + d.Render("╭─────╮") + a.Render("  '."),
		a.Render("/   ") + d.Render("│  ") + m.theme.Amber.Render(g) + d.Render("  │") + a.Render("   \\"),
		a.Render("\\   ") + d.Render("│  ") + m.theme.Pink.Render("◉") + d.Render("  │") + a.Render("   /"),
		a.Render("'.  ") + d.Render("╰─────╯") + a.Render("  '."),
		a.Render("  '-═══════-'  "),
	}
}

func (m *Model) compactRecordArtLines() []string {
	g := m.artGlyph()
	a := m.theme.Accent
	return []string{
		a.Render("╭─────────╮"),
		a.Render("│  ") + m.theme.Amber.Render(g) + a.Render("   ◉  │"),
		a.Render("╰─────────╯"),
	}
}

// styledProgressBar draws a moving playhead: filled bars up to the current
// position, an amber knob, then dim remaining bars.
func (m *Model) styledProgressBar(width int, pos, dur time.Duration) string {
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
	return m.theme.Green.Render(strings.Repeat("█", filled)) +
		m.theme.Amber.Render("●") +
		m.theme.Dim.Render(strings.Repeat("░", empty))
}

// --- Visualizer ------------------------------------------------------------

// visualizerLevelsFor computes animated equalizer heights (0..8) for count
// bars. The motion is deterministic from the frame counter and track identity,
// so each song gets its own rhythm while staying animated.
func (m *Model) visualizerLevelsFor(frame, count int, active bool) []int {
	levels := make([]int, count)
	if count <= 0 || !active {
		return levels
	}
	seed := uint32(1)
	if m.nowPlaying != nil {
		h := fnv.New32a()
		_, _ = h.Write([]byte(m.nowPlaying.Identity()))
		seed = h.Sum32()
	}
	t := float64(frame) * 0.36
	phase := float64(seed%97) / 17.0
	for i := 0; i < count; i++ {
		x := float64(i)
		v := 0.50 +
			0.24*math.Sin(t*1.9+x*0.55+phase) +
			0.16*math.Sin(t*3.1-x*0.85+phase*0.5) +
			0.12*math.Sin(t*0.9+x*0.21)
		beat := math.Max(0, math.Sin(t*0.8+x*0.15+phase))
		v += 0.16 * beat
		if v < 0 {
			v = 0
		} else if v > 1 {
			v = 1
		}
		lvl := int(v * 8)
		if lvl < 1 {
			lvl = 1
		}
		if lvl > 8 {
			lvl = 8
		}
		levels[i] = lvl
	}
	return levels
}

func (m *Model) vizCell(i int, cell string, dim bool) string {
	if cell == "" || cell == " " {
		return cell
	}
	if dim {
		return m.theme.Dim.Render(cell)
	}
	if len(m.theme.Colors) > 0 {
		st := lipgloss.NewStyle().Foreground(m.theme.Colors[i%len(m.theme.Colors)])
		return st.Render(cell)
	}
	return cell
}

// renderVisualizerLines renders the single selected visualization style.
func (m *Model) renderVisualizerLines(style string, cols, rows, frame int, active bool) []string {
	if style == "off" || cols <= 0 || rows <= 0 {
		return nil
	}
	if cols < 4 {
		cols = 4
	}
	if rows < 1 {
		rows = 1
	}
	switch style {
	case "wave":
		return m.waveLines(cols, rows, frame, active)
	case "dots":
		levels := m.visualizerLevelsFor(frame, cols, active)
		return m.dotsLines(levels, rows, active)
	case "blocks":
		return m.blockLines(cols, rows, frame, active)
	case "spectrum":
		half := (cols + 1) / 2
		halfLevels := m.visualizerLevelsFor(frame, half, active)
		levels := make([]int, cols)
		for i := 0; i < cols; i++ {
			idx := i
			if i >= half {
				idx = cols - 1 - i
			}
			if idx < 0 {
				idx = 0
			}
			if idx >= len(halfLevels) {
				idx = len(halfLevels) - 1
			}
			levels[i] = halfLevels[idx]
		}
		return m.barLinesFromLevels(levels, rows, active)
	default: // bars
		levels := m.visualizerLevelsFor(frame, cols, active)
		return m.barLinesFromLevels(levels, rows, active)
	}
}

func (m *Model) barLinesFromLevels(levels []int, rows int, active bool) []string {
	total := rows * 2
	out := make([]string, rows)
	for r := 0; r < rows; r++ {
		bottom := (rows - 1 - r) * 2
		var b strings.Builder
		for i, lvl := range levels {
			if lvl > total {
				lvl = total
			}
			cell := " "
			switch {
			case lvl >= bottom+2:
				cell = "█"
			case lvl == bottom+1:
				cell = "▄"
			}
			if cell == " " {
				b.WriteByte(' ')
				continue
			}
			b.WriteString(m.vizCell(i, cell, !active))
		}
		out[r] = b.String()
	}
	return out
}

func (m *Model) blockLines(cols, rows, frame int, active bool) []string {
	bars := cols / 3
	if bars < 1 {
		bars = 1
	}
	levels := m.visualizerLevelsFor(frame, bars, active)
	out := make([]string, rows)
	for r := 0; r < rows; r++ {
		cellsNeeded := rows - 1 - r
		var b strings.Builder
		for i, lvl := range levels {
			filled := int(math.Ceil(float64(lvl) / 8.0 * float64(rows)))
			if i > 0 {
				b.WriteByte(' ')
			}
			if active && filled > cellsNeeded {
				b.WriteString(m.vizCell(i, "██", false))
			} else {
				b.WriteString("  ")
			}
		}
		out[r] = b.String()
	}
	return out
}

func (m *Model) dotsLines(levels []int, rows int, active bool) []string {
	out := make([]string, rows)
	for r := 0; r < rows; r++ {
		cellsNeeded := rows - 1 - r
		var b strings.Builder
		for i, lvl := range levels {
			filled := int(math.Ceil(float64(lvl) / 8.0 * float64(rows)))
			switch {
			case !active:
				b.WriteString(m.theme.Dim.Render("·"))
			case filled > cellsNeeded:
				b.WriteString(m.vizCell(i, "●", false))
			default:
				b.WriteByte(' ')
			}
		}
		out[r] = b.String()
	}
	return out
}

func (m *Model) waveLines(cols, rows, frame int, active bool) []string {
	grid := make([][]string, rows)
	for r := range grid {
		grid[r] = make([]string, cols)
		for c := range grid[r] {
			grid[r][c] = " "
		}
	}
	if !active {
		mid := rows / 2
		for x := 0; x < cols; x++ {
			grid[mid][x] = m.theme.Dim.Render("·")
		}
	} else {
		phase := float64(frame) * 0.42
		for x := 0; x < cols; x++ {
			v := 0.5 +
				0.33*math.Sin(float64(x)*0.33+phase) +
				0.17*math.Sin(float64(x)*0.79-phase*1.7)
			if v < 0 {
				v = 0
			} else if v > 1 {
				v = 1
			}
			row := int(math.Round((1 - v) * float64(rows-1)))
			if row < 0 {
				row = 0
			}
			if row >= rows {
				row = rows - 1
			}
			grid[row][x] = m.vizCell(x, "●", false)
		}
	}
	out := make([]string, rows)
	for r := range grid {
		out[r] = strings.Join(grid[r], "")
	}
	return out
}

// renderVHSFrame wraps the selected visualization (or a tracking-noise screen
// when visualizer is off) in a retro CRT/VHS panel with OSD and timecode.
func (m *Model) renderVHSFrame(w int, style string, active bool) []string {
	innerW := w - 4
	if innerW > 56 {
		innerW = 56
	}
	if innerW < 16 {
		innerW = 16
	}
	top := m.theme.Accent.Render("╔" + strings.Repeat("═", innerW) + "╗")
	bottom := m.theme.Accent.Render("╚" + strings.Repeat("═", innerW) + "╝")
	lines := []string{top}

	osd := " ▶ PLAY SP"
	switch m.state {
	case player.StatePaused:
		osd = " ⏸ PAUSE SP"
	case player.StateIdle, player.StateNotRunning:
		osd = " ■ STOP SP"
	}
	noise := trackingNoise(m.animFrame, 5)
	rightOSD := noise + " "
	gap := innerW - runewidth.StringWidth(osd) - runewidth.StringWidth(rightOSD)
	if gap < 1 {
		gap = 1
	}
	if runewidth.StringWidth(osd)+gap+runewidth.StringWidth(rightOSD) > innerW {
		lines = append(lines, m.theme.Accent.Render("║")+m.theme.Green.Render(truncate(osd, innerW))+m.theme.Accent.Render("║"))
	} else {
		inner := m.theme.Green.Render(osd) + strings.Repeat(" ", gap) + m.theme.Amber.Render(rightOSD)
		lines = append(lines, m.theme.Accent.Render("║")+inner+m.theme.Accent.Render("║"))
	}

	cols := innerW - 2
	var viz []string
	if style == "off" {
		for r := 0; r < 3; r++ {
			viz = append(viz, m.theme.Dim.Render(trackingNoise(m.animFrame+r*3, cols)))
		}
	} else {
		viz = m.renderVisualizerLines(style, cols, 3, m.animFrame, active)
		for len(viz) < 3 {
			viz = append(viz, strings.Repeat(" ", cols))
		}
	}
	for _, v := range viz {
		lines = append(lines, m.theme.Accent.Render("║")+" "+padDisplay(v, cols)+" "+m.theme.Accent.Render("║"))
	}

	timecode := " " + track.FormatDuration(m.position) + " / " + track.FormatDuration(m.duration)
	rightTC := "SP  "
	gap = innerW - runewidth.StringWidth(timecode) - runewidth.StringWidth(rightTC)
	if gap < 1 {
		gap = 1
	}
	if runewidth.StringWidth(timecode)+gap+runewidth.StringWidth(rightTC) > innerW {
		lines = append(lines, m.theme.Accent.Render("║")+m.theme.Dim.Render(truncate(timecode, innerW))+m.theme.Accent.Render("║"))
	} else {
		innerTC := m.theme.Dim.Render(timecode) + strings.Repeat(" ", gap) + m.theme.Amber.Render(rightTC)
		lines = append(lines, m.theme.Accent.Render("║")+innerTC+m.theme.Accent.Render("║"))
	}
	lines = append(lines, bottom)
	return lines
}

// --- Footer ----------------------------------------------------------------

func (m *Model) renderNotice(w int) string {
	if m.busy {
		label := m.busyLabel
		if label == "" {
			label = "Working"
		}
		return m.theme.Amber.Render(truncate("● "+label+"…", maxInt(1, w)))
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
			return "enter search · esc leave input · ctrl+s source · ctrl+c quit"
		}
		return "↑/↓ select · enter play · a queue · l like · P playlist · D download · S source · / edit · q quit"
	case tabQueue:
		return "↑/↓ select · enter play · d remove · c clear · l like · P playlist · D download · q quit"
	case tabLibrary:
		if m.libraryPane == 1 {
			return "tab back · ↑/↓ select · enter play · x remove track · P add · l like · D download · q quit"
		}
		return "tab pane · ↑/↓ select · enter play · N new · x delete playlist · P add · l like · D download · q quit"
	case tabHistory:
		return "↑/↓ select · enter replay · c clear · l like · P playlist · D download · q quit"
	case tabLyrics:
		return "↑/↓ scroll · r refetch · space pause · n/p next/prev · q quit"
	case tabSettings:
		return "↑/↓ option · ←/→ change · enter edit folder · m repeat · z shuffle · q quit"
	default:
		return "space pause · n/p next/prev · [ ] seek · l like · P playlist · D download · V video · \\ split · w pane · q quit"
	}
}

// --- Main Now Playing screen ----------------------------------------------

// viewNow is the big player screen. It shows only the single chosen
// visualization (or a VHS panel for video tracks) and no duplicated strips.
func (m *Model) viewNow(w, h int) []string {
	if w < 1 {
		return nil
	}
	active := m.state == player.StatePlaying || m.state == player.StatePaused

	if m.nowPlaying == nil && !active {
		lines := []string{"", ""}
		if h >= 12 {
			for _, a := range m.compactRecordArtLines() {
				lines = append(lines, centerLine(a, w))
			}
			lines = append(lines, "")
		}
		lines = append(lines,
			centerLine(m.theme.Accent.Render("♪  JUKE"), w),
			"",
			centerLine(m.theme.Dim.Render("Nothing playing yet"), w),
		)
		return centerVertically(lines, h)
	}

	np := track.Track{}
	if m.nowPlaying != nil {
		np = *m.nowPlaying
	}

	lines := make([]string, 0, h)

	useBigArt := h >= 19 && w >= 24
	var art []string
	if useBigArt {
		art = m.bigRecordArtLines()
	} else {
		art = m.compactRecordArtLines()
	}
	if h >= len(art)+10 {
		lines = append(lines, "")
	}
	for _, a := range art {
		lines = append(lines, centerLine(a, w))
	}
	lines = append(lines, "")

	// Moving marquee title.
	titlePlain := strings.TrimSpace(np.Title)
	if titlePlain == "" {
		titlePlain = strings.TrimSpace(np.DisplayName())
	}
	if titlePlain == "" {
		titlePlain = "Unknown track"
	}
	titleMax := w - 4
	if titleMax > 58 {
		titleMax = 58
	}
	if titleMax < 8 {
		titleMax = maxInt(1, w-1)
	}
	lines = append(lines, centerLine(m.theme.Accent.Render(marquee(titlePlain, titleMax, m.animFrame)), w))

	if artist := strings.TrimSpace(np.Artist); artist != "" {
		artistMax := w - 4
		if artistMax > 52 {
			artistMax = 52
		}
		if artistMax < 4 {
			artistMax = maxInt(1, w-1)
		}
		lines = append(lines, centerLine(m.theme.Amber.Render(truncate(artist, artistMax)), w))
	}

	// Status badges.
	badges := make([]string, 0, 5)
	switch m.state {
	case player.StatePlaying:
		badges = append(badges, m.theme.Green.Render("▶ playing"))
	case player.StatePaused:
		badges = append(badges, m.theme.Amber.Render("⏸ paused"))
	case player.StateNotRunning:
		badges = append(badges, m.theme.Dim.Render("■ mpv off"))
	default:
		badges = append(badges, m.theme.Dim.Render("■ idle"))
	}
	if m.isLiked(np) {
		badges = append(badges, m.theme.Pink.Render("♥ liked"))
	}
	if m.cfg.Repeat != "off" {
		badges = append(badges, m.theme.Amber.Render("repeat "+m.cfg.Repeat))
	}
	if m.cfg.Shuffle {
		badges = append(badges, m.theme.Amber.Render("shuffle"))
	}
	if m.videoFeelActive() {
		badges = append(badges, m.theme.Green.Render("VHS"))
	}
	lines = append(lines, centerLine(strings.Join(badges, m.theme.Divider.Render(" · ")), w))

	// Progress bar.
	dur := m.duration
	if dur <= 0 {
		dur = np.Duration
	}
	if dur > 0 {
		barW := 40
		if w-16 < barW {
			barW = w - 16
		}
		if barW < 8 {
			barW = 8
		}
		bar := m.styledProgressBar(barW, m.position, dur)
		timeText := track.FormatDuration(m.position) + " / " + track.FormatDuration(dur)
		lines = append(lines, "", centerLine(bar, w), centerLine(m.theme.Dim.Render(timeText), w))
	}

	// The single visualization for this track.
	vizStyle := m.cfg.Visualizer
	if m.videoFeelActive() {
		lines = append(lines, "")
		vhs := m.renderVHSFrame(w, vizStyle, active)
		for _, l := range vhs {
			lines = append(lines, centerLine(l, w))
		}
	} else if vizStyle != "off" {
		cols := w - 4
		if cols > 48 {
			cols = 48
		}
		if cols < 8 {
			cols = 8
		}
		rows := 4
		if h < 20 || w < 44 {
			rows = 3
		}
		vizLines := m.renderVisualizerLines(vizStyle, cols, rows, m.animFrame, active)
		if len(vizLines) > 0 {
			lines = append(lines, "")
			for _, l := range vizLines {
				lines = append(lines, centerLine(l, w))
			}
		}
	}

	if np.Query != "" && h >= 16 {
		srcMax := w - 6
		if srcMax > 64 {
			srcMax = 64
		}
		if srcMax > 8 {
			lines = append(lines, "", centerLine(m.theme.Dim.Render(truncate("♪ "+np.Query, srcMax)), w))
		}
	}
	return centerVertically(lines, h)
}

// centerVertically adds a little top breathing room so the big player sits
// balanced instead of hugging the tab bar.
func centerVertically(lines []string, h int) []string {
	extra := h - len(lines)
	if extra <= 0 {
		return lines
	}
	topPad := extra / 3
	if topPad <= 0 {
		return lines
	}
	out := make([]string, 0, len(lines)+topPad)
	for i := 0; i < topPad; i++ {
		out = append(out, "")
	}
	out = append(out, lines...)
	return out
}

// --- Search view -----------------------------------------------------------

func (m *Model) viewSearch(w, h int) []string {
	lines := make([]string, 0, h)
	if m.searchInputFocused {
		lines = append(lines, m.theme.Accent.Render("Search ")+m.searchInput.View())
	} else {
		q := strings.TrimSpace(m.searchInput.Value())
		if q == "" {
			q = "(empty)"
		}
		lines = append(lines, m.theme.Accent.Render("Search ")+m.theme.Now.Render(truncate(q, maxInt(1, w-14)))+m.theme.Dim.Render("  / to edit"))
	}
	sourceLine := m.theme.Amber.Render("Source: " + resolver.SourceLabel(m.searchSource))
	lines = append(lines, truncate(sourceLine, maxInt(1, w-1)))

	if m.searching {
		lines = append(lines, "", m.theme.Amber.Render("Searching "+resolver.SourceLabel(m.searchSource)+"…"))
		return lines
	}
	if len(m.searchResults) == 0 {
		lines = append(lines, "",
			m.theme.Dim.Render("No suggestions yet."),
			m.theme.Dim.Render("Sources: YouTube Music, YouTube, SoundCloud, or Auto fallback."),
		)
		return lines
	}

	header := fmt.Sprintf("%d suggestion", len(m.searchResults))
	if len(m.searchResults) != 1 {
		header += "s"
	}
	header += " · " + resolver.SourceLabel(m.searchSource)
	lines = append(lines, m.theme.Green.Render(truncate(header, maxInt(1, w-1))))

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

// --- Queue view ------------------------------------------------------------

func (m *Model) viewQueue(w, h int) []string {
	lines := make([]string, 0, h)
	title := fmt.Sprintf("Queue · %d track", len(m.queueState.Items))
	if len(m.queueState.Items) != 1 {
		title += "s"
	}
	if m.queueState.Index >= 0 && m.queueState.Index < len(m.queueState.Items) {
		title += fmt.Sprintf(" · playing %d/%d", m.queueState.Index+1, len(m.queueState.Items))
	}
	lines = append(lines, m.theme.Accent.Render(truncate(title, maxInt(1, w-1))))

	if len(m.queueState.Items) == 0 {
		lines = append(lines, "",
			m.theme.Dim.Render("Queue is empty."),
			m.theme.Dim.Render("Add tracks with: juke queue add <query or URL>"),
			m.theme.Dim.Render("Or search in the TUI (2) and press a on a suggestion."),
		)
		return lines
	}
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

// --- History view ----------------------------------------------------------

func (m *Model) viewHistory(w, h int) []string {
	lines := make([]string, 0, h)
	title := fmt.Sprintf("History · %d track", len(m.historyEntries))
	if len(m.historyEntries) != 1 {
		title += "s"
	}
	lines = append(lines, m.theme.Accent.Render(truncate(title, maxInt(1, w-1))))

	if len(m.historyEntries) == 0 {
		lines = append(lines, "", m.theme.Dim.Render("No history yet. Played tracks are logged automatically."))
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

// --- Lyrics view -----------------------------------------------------------

func (m *Model) viewLyrics(w, h int) []string {
	lines := []string{}
	title := "LYRICS"
	if m.nowPlaying != nil {
		title += " · " + m.nowPlaying.DisplayName()
	}
	lines = append(lines, m.theme.Accent.Render(truncate(title, maxInt(1, w-1))))

	if m.nowPlaying == nil {
		lines = append(lines, "", m.theme.Dim.Render("Nothing playing. Start a track and its lyrics will load here."))
		return lines
	}
	if m.lyricsLoading {
		lines = append(lines, "", m.theme.Amber.Render("Fetching lyrics from LRCLIB…"))
		return lines
	}
	if m.lyricsErr != "" {
		lines = append(lines, "",
			m.theme.Pink.Render(truncate("Lyrics unavailable: "+m.lyricsErr, maxInt(1, w-1))),
		)
		return lines
	}
	if m.lyricsResult == nil {
		lines = append(lines, "", m.theme.Dim.Render("No lyrics loaded."))
		return lines
	}

	res := *m.lyricsResult
	if res.Empty() {
		lines = append(lines, "", m.theme.Dim.Render("No lyrics returned for this track."))
		return lines
	}
	if res.Instrumental && len(res.Lines) == 0 && strings.TrimSpace(res.PlainLyrics) == "" {
		lines = append(lines, "", m.theme.Amber.Render("Instrumental track — no lyrics."))
		return lines
	}

	rows := h - len(lines)
	if rows <= 0 {
		return lines
	}

	if len(res.Lines) > 0 {
		cur := -1
		if m.state == player.StatePlaying || m.state == player.StatePaused {
			cur = lyrics.LineIndex(res.Lines, m.position)
		}
		start := 0
		if cur >= 0 {
			start = cur - rows/2
			if start < 0 {
				start = 0
			}
			if start+rows > len(res.Lines) {
				start = len(res.Lines) - rows
			}
			if start < 0 {
				start = 0
			}
		} else {
			start = m.lyricsScroll
			if start > len(res.Lines)-rows {
				start = len(res.Lines) - rows
			}
			if start < 0 {
				start = 0
			}
		}
		for i := start; i < len(res.Lines) && len(lines) < h; i++ {
			text := strings.TrimSpace(res.Lines[i].Text)
			if text == "" {
				text = "♪"
			}
			text = truncate(text, maxInt(1, w-3))
			switch {
			case i == cur:
				lines = append(lines, m.theme.Accent.Render("▸ "+text))
			case cur >= 0 && i < cur:
				lines = append(lines, m.theme.Dim.Render("  "+text))
			default:
				lines = append(lines, "  "+text)
			}
		}
		return lines
	}

	plain := plainLyricLines(res)
	if len(plain) == 0 {
		lines = append(lines, "", m.theme.Dim.Render("No lyric text available."))
		return lines
	}
	start := m.lyricsScroll
	if start > len(plain)-rows {
		start = len(plain) - rows
	}
	if start < 0 {
		start = 0
	}
	for i := start; i < len(plain) && len(lines) < h; i++ {
		lines = append(lines, "  "+truncate(plain[i], maxInt(1, w-3)))
	}
	return lines
}

func plainLyricLines(res lyrics.Result) []string {
	text := res.PlainLyrics
	if strings.TrimSpace(text) == "" && len(res.Lines) > 0 {
		out := make([]string, len(res.Lines))
		for i, l := range res.Lines {
			out[i] = strings.TrimSpace(l.Text)
		}
		return out
	}
	raw := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(raw))
	for _, l := range raw {
		out = append(out, strings.TrimSpace(l))
	}
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// --- Setup dashboard -------------------------------------------------------

func (m *Model) viewSettings(w, h int) []string {
	lines := []string{
		m.theme.Accent.Render("SETUP DASHBOARD"),
		m.theme.Dim.Render("Changes save to config.json immediately."),
	}

	// Preview block: spinning glyph, chosen visualizer and palette swatches.
	previewCols := minInt(34, maxInt(8, w-8))
	var preview []string
	preview = append(preview, "", m.theme.Dim.Render("Preview"))
	preview = append(preview, " "+m.theme.Amber.Render(m.previewSpinnerGlyph())+"  "+m.theme.Now.Render("juke preview"))
	if m.cfg.Visualizer == "off" {
		preview = append(preview, " "+m.theme.Dim.Render("visualizer off"))
	} else {
		for _, vl := range m.renderVisualizerLines(m.cfg.Visualizer, previewCols, 3, m.tickCount, true) {
			preview = append(preview, " "+vl)
		}
	}
	swatches := ""
	if len(m.theme.Colors) > 0 {
		names := []string{"accent", "green", "amber", "pink"}
		for i, c := range m.theme.Colors {
			label := " " + names[i%len(names)] + " "
			swatches += lipgloss.NewStyle().Bold(true).
				Foreground(lipgloss.Color("#000000")).
				Background(c).
				Render(label)
		}
	} else {
		swatches = m.theme.Dim.Render("monochrome theme")
	}
	preview = append(preview, " "+truncate(swatches, maxInt(1, w-2)))

	if len(preview) > h-len(lines)-4 {
		preview = nil
	}

	listRows := h - len(lines)
	if preview != nil {
		listRows -= len(preview)
	}
	if listRows < 1 {
		listRows = 1
	}

	rowW := maxInt(4, w)
	labelW := 18
	if w < 44 {
		labelW = 12
	}
	valW := w - labelW - 6
	if valW < 6 {
		valW = 6
	}

	start, end := listWindow(m.settingsCursor, settingsCount, listRows)
	for i := start; i < end; i++ {
		label := settingLabels[i]
		value := m.settingValue(i)
		plain := fmt.Sprintf("  %s  %s", padRight(label, labelW), padRight(truncate(value, valW), valW))
		plain = padRight(truncate(plain, rowW), rowW)
		if i == m.settingsCursor {
			lines = append(lines, m.theme.Selected.Render("▸"+plain[1:]))
		} else {
			lines = append(lines, plain)
		}
	}
	lines = append(lines, preview...)
	return lines
}

// --- Modal overlay ---------------------------------------------------------

func (m *Model) renderModalBody(w, h int) string {
	box := m.modalBox(w)
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}

func (m *Model) playlistChoiceLabels() []string {
	labels := []string{fmt.Sprintf("♥ Liked (%d)", len(m.liked))}
	for _, pl := range m.playlists {
		labels = append(labels, fmt.Sprintf("♪ %s (%d)", pl.Name, len(pl.Tracks)))
	}
	labels = append(labels, "+ New playlist…")
	return labels
}

func (m *Model) modalBox(w int) string {
	boxW := 50
	if w-6 < boxW {
		boxW = w - 6
	}
	if boxW < 24 {
		boxW = 24
	}
	innerW := boxW - 6
	var lines []string

	switch m.modal {
	case modalPickPlaylist:
		lines = append(lines, m.theme.Accent.Render(truncate("Add to playlist: "+m.modalTrack.DisplayName(), innerW)))
		lines = append(lines, "")
		for i, label := range m.playlistChoiceLabels() {
			line := padRight(truncate(" "+label, innerW), innerW)
			if i == m.modalCursor {
				lines = append(lines, m.theme.Selected.Render(line))
			} else {
				lines = append(lines, line)
			}
		}
		if m.modalErr != "" {
			lines = append(lines, "", m.theme.Pink.Render(truncate(m.modalErr, innerW)))
		}
		lines = append(lines, "", m.theme.Dim.Render(truncate("↑/↓ select · enter confirm · esc cancel", innerW)))

	case modalNewPlaylist:
		title := "New playlist"
		if strings.TrimSpace(m.modalTrack.Query) != "" || m.modalTrack.Title != "" {
			title = "New playlist · add " + m.modalTrack.DisplayName()
		}
		lines = append(lines,
			m.theme.Accent.Render(truncate(title, innerW)),
			"",
			m.modalInput.View(),
		)
		if m.modalErr != "" {
			lines = append(lines, "", m.theme.Pink.Render(truncate(m.modalErr, innerW)))
		}
		lines = append(lines, "", m.theme.Dim.Render(truncate("enter create · esc cancel", innerW)))

	case modalConfirmDelete:
		lines = append(lines,
			m.theme.Pink.Render(truncate("Delete playlist?", innerW)),
			"",
			truncate(fmt.Sprintf("Remove %q and its saved tracks?", m.modalTarget), innerW),
			"",
			m.theme.Dim.Render(truncate("y / enter confirm · n / esc cancel", innerW)),
		)

	case modalEditText:
		title := "Edit " + m.modalField
		if m.modalField == "download_dir" {
			title = "Download folder"
		}
		lines = append(lines,
			m.theme.Accent.Render(truncate(title, innerW)),
			"",
			m.modalInput.View(),
		)
		if m.modalErr != "" {
			lines = append(lines, "", m.theme.Pink.Render(truncate(m.modalErr, innerW)))
		}
		lines = append(lines, "", m.theme.Dim.Render(truncate("enter save · esc cancel", innerW)))
	}

	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.theme.Border).
		Padding(1, 2)
	return boxStyle.Render(strings.Join(lines, "\n"))
}

// --- Track / row rendering -------------------------------------------------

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
		return m.theme.Selected.Render(row)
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
		return m.theme.Selected.Render(row)
	}
	return row
}

// --- Library view ----------------------------------------------------------

func collectionIcon(c collection) string {
	switch {
	case c.liked:
		return "♥"
	case c.downloads:
		return "↓"
	default:
		return "♪"
	}
}

func (m *Model) viewLibrary(w, h int) []string {
	if len(m.libraryCollections) == 0 {
		return []string{m.theme.Accent.Render("Library"), "", m.theme.Dim.Render("No collections available.")}
	}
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

	leftHeader := padRight("Collections", leftW)
	if m.libraryPane == 0 {
		leftHeader = m.theme.Accent.Render(leftHeader)
	} else {
		leftHeader = m.theme.Dim.Render(leftHeader)
	}
	rightHeaderPlain := fmt.Sprintf("%s · %d", col.name, len(col.tracks))
	rightHeader := padRight(truncate(rightHeaderPlain, rightW), rightW)
	if m.libraryPane == 1 {
		rightHeader = m.theme.Accent.Render(rightHeader)
	} else {
		rightHeader = m.theme.Amber.Render(rightHeader)
	}
	lines := []string{leftHeader + m.theme.Divider.Render(" │ ") + rightHeader}

	rows := h - 1
	if rows <= 0 {
		return lines
	}

	leftStart, leftEnd := listWindow(m.libraryCollectionIdx, len(m.libraryCollections), rows)
	rightStart, rightEnd := listWindow(m.libraryTrackCursor, len(m.libraryTracks), rows)

	for r := 0; r < rows; r++ {
		leftIdx := leftStart + r
		leftCell := strings.Repeat(" ", leftW)
		if leftIdx < leftEnd {
			c := m.libraryCollections[leftIdx]
			plain := fmt.Sprintf("%s %s (%d)", collectionIcon(c), c.name, len(c.tracks))
			plain = padRight(truncate(plain, leftW), leftW)
			switch {
			case leftIdx == m.libraryCollectionIdx && m.libraryPane == 0:
				leftCell = m.theme.Selected.Render(plain)
			case leftIdx == m.libraryCollectionIdx:
				leftCell = m.theme.Amber.Render(plain)
			default:
				leftCell = plain
			}
		}

		rightCell := strings.Repeat(" ", rightW)
		if len(m.libraryTracks) == 0 {
			if r == 0 {
				rightCell = m.theme.Dim.Render(padRight("  (empty)", rightW))
			}
		} else {
			rightIdx := rightStart + r
			if rightIdx < rightEnd {
				selected := rightIdx == m.libraryTrackCursor && m.libraryPane == 1
				rightCell = m.renderTrackRow(rightIdx, m.libraryTracks[rightIdx], selected, "", rightW)
			}
		}

		lines = append(lines, leftCell+m.theme.Divider.Render(" │ ")+rightCell)
	}
	return lines
}

func (m *Model) viewLibrarySinglePane(w, h int) []string {
	m.clampListCursor(&m.libraryCollectionIdx, len(m.libraryCollections))
	col := m.libraryCollections[m.libraryCollectionIdx]
	lines := []string{}
	if m.libraryPane == 0 {
		lines = append(lines, m.theme.Accent.Render(truncate("Collections", maxInt(1, w-1))))
		rows := h - len(lines)
		start, end := listWindow(m.libraryCollectionIdx, len(m.libraryCollections), rows)
		for i := start; i < end; i++ {
			c := m.libraryCollections[i]
			plain := fmt.Sprintf("%s %s (%d)", collectionIcon(c), c.name, len(c.tracks))
			plain = padRight(truncate(plain, w), w)
			if i == m.libraryCollectionIdx {
				lines = append(lines, m.theme.Selected.Render(plain))
			} else {
				lines = append(lines, plain)
			}
		}
		return lines
	}

	lines = append(lines, m.theme.Accent.Render(truncate(col.name, maxInt(1, w-1))))
	if len(m.libraryTracks) == 0 {
		return append(lines, m.theme.Dim.Render("  (empty)"))
	}
	rows := h - len(lines)
	start, end := listWindow(m.libraryTrackCursor, len(m.libraryTracks), rows)
	for i := start; i < end; i++ {
		lines = append(lines, m.renderTrackRow(i, m.libraryTracks[i], i == m.libraryTrackCursor, "", w))
	}
	return lines
}

// --- Misc ------------------------------------------------------------------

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
