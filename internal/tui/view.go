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
// Themes are stored as lipgloss styles in Model.theme so the customization
// dashboard can switch palettes instantly. "mono" uses reverse-video
// selection and no colors; the other themes are high-contrast on dark
// terminals. "retro" is a CRT/VHS amber-green-magenta palette.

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

// View renders the full screen: top tab bar, live now-playing strip, optional
// visualizer/VHS line, body and footer. Total line count is kept within the
// terminal height.
func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return " juke ♪ loading..."
	}
	w, h := m.width, m.height

	topLines := []string{m.renderTopBar(w), m.renderNowBar(w)}
	hasVizLine := m.showVizLine()
	if hasVizLine {
		topLines = append(topLines, m.renderVisualizerLine(w))
	}
	separator := m.theme.Divider.Render(strings.Repeat("─", maxInt(1, w)))
	topLines = append(topLines, separator)

	// Footer: separator + notice + key hints = 3 lines.
	bodyHeight := h - len(topLines) - 3
	if bodyHeight < 1 {
		bodyHeight = 1
	}

	var body string
	if m.modal != modalNone {
		body = m.renderModalBody(w, bodyHeight)
	} else {
		body = strings.Join(padLines(m.renderBody(w, bodyHeight), bodyHeight), "\n")
	}
	notice := m.renderNotice(w)
	keys := m.theme.Dim.Render(truncate(m.keyHints(), maxInt(1, w)))

	parts := append(topLines, body, separator, notice, keys)
	return strings.Join(parts, "\n")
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

// videoFeelActive reports whether the retro VHS/CRT overlay should render for
// the current track. "auto" triggers for tracks whose durable reference is a
// video page (YouTube/YouTube Music watch URLs, Vimeo, etc.).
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
	// Fallback for older saved tracks that predate the Video flag.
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
	case "off":
		return []string{"▶"}
	default: // vinyl
		return []string{"◐", "◓", "◑", "◒"}
	}
}

func (m *Model) spinnerGlyph() string {
	if m.state == player.StatePaused {
		return "⏸"
	}
	if m.state == player.StatePlaying {
		if m.cfg.Spinner == "off" {
			return "▶"
		}
		frames := spinnerFrames(m.cfg.Spinner)
		return frames[m.animFrame%len(frames)]
	}
	return "■"
}

func (m *Model) previewSpinnerGlyph() string {
	if m.cfg.Spinner == "off" {
		return "♪"
	}
	frames := spinnerFrames(m.cfg.Spinner)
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

func (m *Model) showVizLine() bool {
	return m.cfg.Visualizer != "off" || m.videoFeelActive()
}

func (m *Model) renderNowBar(w int) string {
	// Active playback: animated record/spinner, title, and progress playhead.
	if m.state == player.StatePlaying || m.state == player.StatePaused {
		icon := m.spinnerGlyph()
		label := "PLAYING"
		iconStyle := m.theme.Green
		if m.state == player.StatePaused {
			label = "PAUSED"
			iconStyle = m.theme.Amber
		} else if m.videoFeelActive() {
			label = "PLAY"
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
			rightStyled = m.styledProgressBar(barW, pos, dur) + " " +
				m.theme.Dim.Render(track.FormatDuration(pos)+"/"+track.FormatDuration(dur))
		} else if m.nowPlaying != nil && m.nowPlaying.Duration > 0 {
			rightPlain = " " + track.FormatDuration(m.nowPlaying.Duration)
			rightStyled = m.theme.Dim.Render(rightPlain)
		}

		rightW := runewidth.StringWidth(rightPlain)
		prefixPlain := icon + " " + label + " "
		heartPlain := ""
		if liked {
			heartPlain = " ♥"
		}
		maxName := w - runewidth.StringWidth(prefixPlain) - runewidth.StringWidth(heartPlain) - rightW - 2
		if maxName < 8 && rightPlain != "" {
			rightPlain = ""
			rightStyled = ""
			maxName = w - runewidth.StringWidth(prefixPlain) - runewidth.StringWidth(heartPlain) - 1
		}
		if maxName < 4 {
			maxName = 4
		}
		name = truncate(name, maxName)

		leftStyled := iconStyle.Render(icon) + " " + m.theme.Now.Render(label) + " " + m.theme.Now.Render(name)
		if liked {
			leftStyled += m.theme.Pink.Render(" ♥")
		}
		if rightPlain == "" {
			if lipgloss.Width(leftStyled) > w {
				return m.theme.Now.Render(truncate(prefixPlain+name+heartPlain, w))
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
	if m.videoFeelActive() && m.nowPlaying != nil {
		plain = "■ STOP SP"
	}
	switch {
	case m.nowPlaying != nil && m.state == player.StateIdle:
		plain += " · last: " + m.nowPlaying.DisplayName()
	case m.state == player.StateNotRunning:
		plain += " · run play or / to search and start mpv"
	default:
		plain += " · press / to search YouTube Music"
	}
	return m.theme.Dim.Render(truncate(plain, w))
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
// bars. The motion is deterministic from the frame counter and the track
// identity, giving each song its own rhythm pattern while staying lively.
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

func (m *Model) visualizerLevels(count int) []int {
	active := m.state == player.StatePlaying || m.state == player.StatePaused
	return m.visualizerLevelsFor(m.animFrame, count, active)
}

func (m *Model) compactBars(levels []int, idle bool) string {
	glyphs := []rune(" ▁▂▃▄▅▆▇█")
	var b strings.Builder
	for i, lvl := range levels {
		if idle {
			b.WriteString(m.theme.Dim.Render("·"))
			continue
		}
		if lvl < 0 {
			lvl = 0
		}
		if lvl > 8 {
			lvl = 8
		}
		ch := string(glyphs[lvl])
		if len(m.theme.Colors) > 0 {
			st := lipgloss.NewStyle().Foreground(m.theme.Colors[i%len(m.theme.Colors)])
			b.WriteString(st.Render(ch))
		} else {
			b.WriteString(ch)
		}
	}
	return b.String()
}

// bigVisualizerLines draws a multi-row block equalizer using half blocks for
// smooth vertical levels.
func (m *Model) bigVisualizerLines(cols, rows int) []string {
	if cols > 40 {
		cols = 40
	}
	if cols < 8 {
		cols = 8
	}
	if rows < 1 {
		rows = 1
	}
	levels := m.visualizerLevels(cols)
	total := rows * 2
	out := make([]string, rows)
	for r := 0; r < rows; r++ {
		var b strings.Builder
		bottom := (rows - 1 - r) * 2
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
			if len(m.theme.Colors) > 0 {
				st := lipgloss.NewStyle().Foreground(m.theme.Colors[(i/2)%len(m.theme.Colors)])
				b.WriteString(st.Render(cell))
			} else {
				b.WriteString(cell)
			}
		}
		out[r] = b.String()
	}
	return out
}

// renderVisualizerLine is the always-visible strip under the now-playing bar.
func (m *Model) renderVisualizerLine(w int) string {
	videoFeel := m.videoFeelActive()
	prefixPlain, prefixStyled := "", ""
	suffixPlain, suffixStyled := "", ""
	if videoFeel {
		osd := "▶ PLAY SP"
		switch m.state {
		case player.StatePaused:
			osd = "⏸ PAUSE SP"
		case player.StateIdle, player.StateNotRunning:
			osd = "■ STOP SP"
		}
		prefixPlain = osd + " "
		prefixStyled = m.theme.Green.Render(osd) + " "
		noise := trackingNoise(m.animFrame, 5)
		suffixPlain = " " + noise
		suffixStyled = " " + m.theme.Amber.Render(noise)
	}

	prefixW := runewidth.StringWidth(prefixPlain)
	suffixW := runewidth.StringWidth(suffixPlain)
	bars := w - prefixW - suffixW - 2
	if bars > 40 {
		bars = 40
	}
	if bars < 4 {
		bars = 4
	}
	if prefixW+suffixW+bars+2 > w && suffixPlain != "" {
		suffixPlain, suffixStyled, suffixW = "", "", 0
		bars = w - prefixW - 2
		if bars < 4 {
			bars = 4
		}
	}
	if prefixW+bars > w {
		prefixPlain, prefixStyled, prefixW = "", "", 0
		bars = w - 2
		if bars < 4 {
			bars = 4
		}
	}

	barStyled := ""
	if m.cfg.Visualizer == "off" {
		barStyled = m.theme.Dim.Render(trackingNoise(m.animFrame, bars))
	} else {
		levels := m.visualizerLevels(bars)
		active := m.state == player.StatePlaying || m.state == player.StatePaused
		barStyled = m.compactBars(levels, !active)
	}
	line := " " + prefixStyled + barStyled + suffixStyled
	plain := " " + prefixPlain + strings.Repeat(" ", bars) + suffixPlain
	if lipgloss.Width(line) > w {
		return truncate(plain, w)
	}
	return line
}

// renderVHSFrame draws a framed retro CRT/VHS panel with the large equalizer,
// play/pause OSD, shifting tracking noise and a tape timecode.
func (m *Model) renderVHSFrame(w int) []string {
	innerW := w - 4
	if innerW > 50 {
		innerW = 50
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
	if cols < 8 {
		cols = 8
	}
	var viz []string
	if m.cfg.Visualizer == "off" {
		for r := 0; r < 3; r++ {
			viz = append(viz, m.theme.Dim.Render(trackingNoise(m.animFrame+r*3, cols)))
		}
	} else {
		viz = m.bigVisualizerLines(cols, 3)
	}
	for _, v := range viz {
		lines = append(lines, m.theme.Accent.Render("║")+" "+v+" "+m.theme.Accent.Render("║"))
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
			return "type query · enter search · ctrl+s source · esc leave input · ctrl+c quit"
		}
		return "↑/↓ select · enter play · a queue · l like · P playlist · S source · / edit · q quit"
	case tabQueue:
		return "↑/↓ select · enter play · d remove · c clear · n/p next/prev · space pause · l like · P playlist · q quit"
	case tabLibrary:
		return "tab switch pane · ↑/↓ select · enter play · N new · x delete · P add · l like · q quit"
	case tabHistory:
		return "↑/↓ select · enter replay · c clear · l like · P playlist · space pause · q quit"
	case tabLyrics:
		return "↑/↓ scroll plain lyrics · r refetch · space pause · n/p next/prev · l like · 6/7 tabs · q quit"
	case tabSettings:
		return "↑/↓ option · ←/→ or enter change · m repeat · z shuffle · r reload · q quit"
	default:
		return "space pause · s stop · n/p next/prev · [ ] seek · l like · P playlist · t theme · v visuals · m repeat · z shuffle · 6/7 tabs · q quit"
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
	case tabLyrics:
		return m.viewLyrics(w, h)
	case tabSettings:
		return m.viewSettings(w, h)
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

func (m *Model) recordArtLines() []string {
	glyph := m.spinnerGlyph()
	if m.state != player.StatePlaying && m.state != player.StatePaused {
		glyph = "◉"
	}
	if m.cfg.Spinner == "off" && m.state == player.StatePlaying {
		glyph = "♪"
	}
	if m.videoFeelActive() {
		top := m.theme.Accent.Render(" ╔═══════════╗")
		mid := m.theme.Accent.Render(" ║") + "  " + m.theme.Amber.Render(glyph) + m.theme.Accent.Render("  ▶  ◉  ║")
		bot := m.theme.Accent.Render(" ╚═══════════╝")
		return []string{top, mid, bot}
	}
	top := m.theme.Accent.Render(" ╭─────────╮")
	mid := m.theme.Accent.Render(" │") + "  " + m.theme.Amber.Render(glyph) + m.theme.Accent.Render("  ◉   │")
	bot := m.theme.Accent.Render(" ╰─────────╯")
	return []string{top, mid, bot}
}

func (m *Model) viewNow(w, h int) []string {
	lines := []string{m.theme.Accent.Render("NOW PLAYING"), ""}

	if m.nowPlaying == nil {
		lines = append(lines,
			m.theme.Dim.Render("Nothing playing yet."),
			m.theme.Dim.Render("Press / to search, or 7 for the customization dashboard."),
		)
		return lines
	}

	np := *m.nowPlaying
	art := m.recordArtLines()
	artW := 12
	if m.videoFeelActive() {
		artW = 14
	}
	maxRight := w - artW - 2
	if maxRight < 4 {
		maxRight = 4
	}

	titlePlain := np.Title
	if strings.TrimSpace(titlePlain) == "" {
		titlePlain = np.DisplayName()
	}
	if strings.TrimSpace(titlePlain) == "" {
		titlePlain = "Unknown track"
	}
	titleLine := m.theme.Now.Render(truncate(titlePlain, maxRight))
	artistPlain := np.Artist
	if strings.TrimSpace(artistPlain) == "" {
		artistPlain = " "
	}
	artistLine := m.theme.Amber.Render(truncate(artistPlain, maxRight))

	stateText := "idle"
	switch m.state {
	case player.StatePlaying:
		stateText = "playing"
	case player.StatePaused:
		stateText = "paused"
	case player.StateNotRunning:
		stateText = "mpv not running"
	}
	statusLine := "Status: " + m.theme.Accent.Render(stateText)
	if m.isLiked(np) {
		statusLine += "  " + m.theme.Pink.Render("♥ Liked")
	}
	right := []string{titleLine, artistLine, statusLine}
	for i := 0; i < 3; i++ {
		lines = append(lines, art[i]+"  "+right[i])
	}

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
		bar := m.styledProgressBar(barW, m.position, dur)
		timeText := track.FormatDuration(m.position) + " / " + track.FormatDuration(dur)
		lines = append(lines, "", " "+bar+"  "+m.theme.Dim.Render(timeText))
	}

	if np.Query != "" {
		lines = append(lines, m.theme.Dim.Render(" Source: "+truncate(np.Query, maxInt(1, w-10))))
	}
	if m.queueState.Index >= 0 && m.queueState.Index < len(m.queueState.Items) {
		lines = append(lines, m.theme.Dim.Render(fmt.Sprintf(" Queue position: %d / %d",
			m.queueState.Index+1, len(m.queueState.Items))))
	}

	if m.videoFeelActive() {
		lines = append(lines, "")
		lines = append(lines, m.renderVHSFrame(w)...)
	} else if m.cfg.Visualizer != "off" {
		lines = append(lines, "", m.theme.Dim.Render(" Visualizer ("+m.cfg.Visualizer+")"))
		cols := minInt(32, maxInt(8, w-4))
		lines = append(lines, m.bigVisualizerLines(cols, 3)...)
	}

	lines = append(lines, "",
		m.theme.Dim.Render(truncate("space pause · s stop · n/p next/prev · [ ] seek · l like · P playlist · t theme · v visuals · m repeat · z shuffle · 6 lyrics · 7 setup", maxInt(1, w-1))),
	)
	return lines
}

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
	sourceLine := m.theme.Amber.Render("Source: "+resolver.SourceLabel(m.searchSource)) +
		m.theme.Dim.Render("  (S / ctrl+s to cycle)")
	lines = append(lines, truncate(sourceLine, maxInt(1, w-1)))

	hint := "type query · enter to search · ctrl+s switches source"
	if !m.searchInputFocused {
		hint = "↑/↓ select · enter play · a add to queue · l like · P add to playlist · S switch source"
	}
	lines = append(lines, m.theme.Dim.Render(truncate(hint, maxInt(1, w-1))))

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
	lines = append(lines, m.theme.Dim.Render("↑/↓ select · enter play · d remove · c clear · l like · P playlist"))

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
			m.theme.Dim.Render("Press r to retry."),
		)
		return lines
	}
	if m.lyricsResult == nil {
		lines = append(lines, "", m.theme.Dim.Render("Press r to fetch lyrics."))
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

// --- Settings dashboard ----------------------------------------------------

func (m *Model) viewSettings(w, h int) []string {
	lines := []string{
		m.theme.Accent.Render("SETUP DASHBOARD"),
		m.theme.Dim.Render("Changes save to config.json immediately (juke config get/set for CLI)."),
	}

	previewH := 5
	rowsAvail := h - len(lines)
	listRows := rowsAvail - previewH
	if listRows < 4 {
		listRows = rowsAvail
		previewH = 0
	}
	if listRows < 1 {
		return lines
	}
	start, end := listWindow(m.settingsCursor, settingsCount, listRows)
	labelW := 18
	if w < 44 {
		labelW = 12
	}
	valW := w - labelW - 6
	if valW < 6 {
		valW = 6
	}
	for i := start; i < end; i++ {
		label := settingLabels[i]
		value := m.settingValue(i)
		plain := fmt.Sprintf("  %s  %s", padRight(label, labelW), padRight(truncate(value, valW), valW))
		plain = padRight(truncate(plain, w), w)
		if i == m.settingsCursor {
			lines = append(lines, m.theme.Selected.Render("▸"+plain[1:]))
		} else {
			lines = append(lines, plain)
		}
	}

	if previewH > 0 && len(lines) < h {
		lines = append(lines, "", m.theme.Dim.Render("Preview"))
		// Animated spinner + equalizer + palette swatches even while idle.
		glyph := m.previewSpinnerGlyph()
		bars := m.compactBars(m.visualizerLevelsFor(m.tickCount, minInt(24, maxInt(8, w-16)), true), false)
		lines = append(lines, " "+m.theme.Amber.Render(glyph)+"  "+bars)
		swatches := ""
		if len(m.theme.Colors) > 0 {
			for i, c := range m.theme.Colors {
				label := " " + []string{"accent", "green", "amber", "pink"}[i%4] + " "
				swatches += lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#000000")).Background(c).Render(label)
			}
		} else {
			swatches = m.theme.Dim.Render("monochrome theme")
		}
		lines = append(lines, " "+truncate(swatches, maxInt(1, w-2)))
	}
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

// --- Track/row rendering ---------------------------------------------------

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

	leftHeaderPlain := "Collections"
	leftHeader := padRight(leftHeaderPlain, leftW)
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
		lines = append(lines, m.theme.Accent.Render(truncate("Collections (tab for tracks)", maxInt(1, w-1))))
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

	lines = append(lines, m.theme.Accent.Render(truncate(fmt.Sprintf("%s (tab for collections)", col.name), maxInt(1, w-1))))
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
