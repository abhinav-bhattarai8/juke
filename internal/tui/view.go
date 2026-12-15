package tui

import (
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"

	"juke/internal/config"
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
// high contrast on dark terminals. "retro" is an amber/green retro palette.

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

type themePalette struct {
	accent, amber, green, pink, ink, muted string
	colors                                 []string
	mono                                   bool
}

func themePaletteFor(name string) themePalette {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "ocean":
		return themePalette{"#00D7FF", "#FFD166", "#38F2B0", "#FF7AB6", "#001018", "#6C8A99",
			[]string{"#005F8F", "#00A8C6", "#00D7FF", "#7AE7FF"}, false}
	case "sunset":
		return themePalette{"#FF8C42", "#FFD166", "#FFE66D", "#FF5E7E", "#1A0F0A", "#9A7B6C",
			[]string{"#FF5E7E", "#FF8C42", "#FFD166", "#FFE66D"}, false}
	case "matrix":
		return themePalette{"#39FF14", "#C6FF00", "#39FF14", "#9CFF57", "#001A00", "#3F7F4F",
			[]string{"#1E7A1E", "#39FF14", "#9CFF57", "#C6FF00"}, false}
	case "retro":
		return themePalette{"#FFB000", "#FFD75E", "#33FF66", "#FF3B6B", "#0A0A0A", "#7A8F5A",
			[]string{"#33FF66", "#FFB000", "#FF3B6B", "#00E5FF"}, false}
	case "dracula":
		return themePalette{"#BD93F9", "#F1FA8C", "#50FA7B", "#FF79C6", "#1E1F29", "#6272A4",
			[]string{"#BD93F9", "#FF79C6", "#50FA7B", "#8BE9FD"}, false}
	case "gruvbox":
		return themePalette{"#FABD2F", "#FE8019", "#B8BB26", "#FB4934", "#1D2021", "#928374",
			[]string{"#FE8019", "#FABD2F", "#B8BB26", "#FB4934"}, false}
	case "nord":
		return themePalette{"#88C0D0", "#EBCB8B", "#A3BE8C", "#BF616A", "#2E3440", "#7B88A1",
			[]string{"#88C0D0", "#81A1C1", "#A3BE8C", "#EBCB8B"}, false}
	case "midnight":
		return themePalette{"#8B9CFF", "#F2C879", "#7EE0C3", "#F28DB2", "#0B1024", "#6B7A99",
			[]string{"#8B9CFF", "#7C5CFF", "#F2C879", "#7EE0C3"}, false}
	case "sakura":
		return themePalette{"#FF8FB1", "#FFC857", "#B8E0D2", "#FF5C8A", "#1E1015", "#A0848F",
			[]string{"#FF8FB1", "#FFC857", "#B8E0D2", "#FF5C8A"}, false}
	case "ember":
		return themePalette{"#FF9F43", "#FFD166", "#A3D977", "#FF6B6B", "#1A0F0A", "#9A7B6C",
			[]string{"#FF9F43", "#FFD166", "#A3D977", "#FF6B6B"}, false}
	case "mono":
		return themePalette{"#FFFFFF", "#FFFFFF", "#FFFFFF", "#FFFFFF", "#000000", "#A0A0A0", nil, true}
	default: // neon
		return themePalette{"#00E5FF", "#FFC857", "#5FFF87", "#FF4F81", "#000000", "#8C8C8C",
			[]string{"#00E5FF", "#5FFF87", "#FFC857", "#FF4F81"}, false}
	}
}

func newThemeFromPalette(name string, p themePalette) themeStyles {
	colors := make([]lipgloss.Color, len(p.colors))
	for i, c := range p.colors {
		colors[i] = lipgloss.Color(c)
	}
	selected := lipgloss.NewStyle().Bold(true)
	tabActive := lipgloss.NewStyle().Bold(true)
	if p.mono {
		selected = selected.Reverse(true)
		tabActive = tabActive.Reverse(true)
	} else {
		selected = selected.Foreground(lipgloss.Color(p.ink)).Background(lipgloss.Color(p.accent))
		tabActive = tabActive.Foreground(lipgloss.Color(p.ink)).Background(lipgloss.Color(p.accent))
	}
	return themeStyles{
		Name:        strings.ToLower(strings.TrimSpace(name)),
		Brand:       lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(p.accent)),
		TabActive:   tabActive,
		TabInactive: lipgloss.NewStyle().Foreground(lipgloss.Color(p.muted)),
		Now:         lipgloss.NewStyle().Bold(true),
		Dim:         lipgloss.NewStyle().Foreground(lipgloss.Color(p.muted)),
		Accent:      lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(p.accent)),
		Amber:       lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(p.amber)),
		Green:       lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(p.green)),
		Pink:        lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(p.pink)),
		Selected:    selected,
		Divider:     lipgloss.NewStyle().Foreground(lipgloss.Color(p.muted)),
		Border:      lipgloss.Color(p.accent),
		Colors:      colors,
		Mono:        p.mono,
	}
}

func newTheme(name string) themeStyles {
	return newThemeFromPalette(name, themePaletteFor(name))
}

// buildTheme resolves the configured theme, monochrome override, custom accent
// and hue/saturation/brightness sliders into the runtime style set.
func buildTheme(cfg config.Config) themeStyles {
	name := cfg.Theme
	if !cfg.Color {
		name = "mono"
	}
	pal := themePaletteFor(name)
	if !pal.mono {
		transform := cfg.HueShift != 0 || cfg.Saturation != 100 || cfg.Brightness != 100
		adjust := func(hex string) string {
			if !transform {
				return hex
			}
			return transformHex(hex, cfg.HueShift, cfg.Saturation, cfg.Brightness)
		}
		if transform {
			pal.accent = adjust(pal.accent)
			pal.amber = adjust(pal.amber)
			pal.green = adjust(pal.green)
			pal.pink = adjust(pal.pink)
			pal.muted = adjust(pal.muted)
			for i := range pal.colors {
				pal.colors[i] = adjust(pal.colors[i])
			}
		}
		if acc := strings.TrimSpace(cfg.Accent); acc != "" {
			acc = adjust(acc)
			pal.accent = acc
			if len(pal.colors) > 0 {
				pal.colors[0] = acc
			} else {
				pal.colors = []string{acc}
			}
		}
	}
	return newThemeFromPalette(name, pal)
}

func parseHexRGB(hex string) (r, g, b float64, ok bool) {
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(h) != 6 {
		return 0, 0, 0, false
	}
	var vals [3]float64
	for i := 0; i < 3; i++ {
		var v int
		if _, err := fmt.Sscanf(h[i*2:i*2+2], "%02x", &v); err != nil {
			return 0, 0, 0, false
		}
		vals[i] = float64(v) / 255.0
	}
	return vals[0], vals[1], vals[2], true
}

func rgbToHSL(r, g, b float64) (h, s, l float64) {
	maxv := math.Max(r, math.Max(g, b))
	minv := math.Min(r, math.Min(g, b))
	l = (maxv + minv) / 2
	if maxv == minv {
		return 0, 0, l
	}
	d := maxv - minv
	if l > 0.5 {
		s = d / (2 - maxv - minv)
	} else {
		s = d / (maxv + minv)
	}
	switch maxv {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	h *= 60
	return h, s, l
}

func hue2rgb(p, q, t float64) float64 {
	if t < 0 {
		t += 1
	}
	if t > 1 {
		t -= 1
	}
	switch {
	case t < 1.0/6.0:
		return p + (q-p)*6*t
	case t < 0.5:
		return q
	case t < 2.0/3.0:
		return p + (q-p)*(2.0/3.0-t)*6
	default:
		return p
	}
}

func hslToRGB(h, s, l float64) (r, g, b float64) {
	if s == 0 {
		return l, l, l
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	hn := math.Mod(h, 360)
	if hn < 0 {
		hn += 360
	}
	hn /= 360
	return hue2rgb(p, q, hn+1.0/3.0),
		hue2rgb(p, q, hn),
		hue2rgb(p, q, hn-1.0/3.0)
}

// transformHex rotates hue and scales saturation/brightness in HSL space.
func transformHex(hex string, hueShift, satPct, brightPct int) string {
	r, g, b, ok := parseHexRGB(hex)
	if !ok {
		return hex
	}
	h, sat, light := rgbToHSL(r, g, b)
	h = math.Mod(h+float64(hueShift), 360)
	if h < 0 {
		h += 360
	}
	sat = math.Max(0, math.Min(1, sat*float64(satPct)/100.0))
	light = math.Max(0, math.Min(1, light*float64(brightPct)/100.0))
	r, g, b = hslToRGB(h, sat, light)
	toByte := func(v float64) int {
		n := int(math.Round(v * 255))
		if n < 0 {
			return 0
		}
		if n > 255 {
			return 255
		}
		return n
	}
	return fmt.Sprintf("#%02X%02X%02X", toByte(r), toByte(g), toByte(b))
}

// --- Width / layout helpers ------------------------------------------------

// sanitizeText removes control characters (tabs/newlines/escapes) that would
// break terminal cell width calculations or inject terminal escape sequences.
func sanitizeText(s string) string {
	needsWork := false
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == 0x2028 || r == 0x2029 {
			needsWork = true
			break
		}
	}
	if !needsWork {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029:
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f:
			// drop other control characters (including ESC)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// truncate shortens plain text to maxWidth terminal cells, appending an ellipsis.
func truncate(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	s = sanitizeText(s)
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

// truncateStyled cuts an ANSI-styled string to width terminal cells without
// corrupting escape sequences. Use this instead of truncate for styled text.
func truncateStyled(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	return ansi.Truncate(s, width, "…")
}

// padDisplay truncates if needed and pads an ANSI-styled string with spaces to
// exactly width terminal cells. Keeping every rendered line within the pane
// width is what prevents terminal wrapping/flicker in split view.
func padDisplay(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) > width {
		s = ansi.Truncate(s, width, "")
	}
	diff := width - lipgloss.Width(s)
	if diff > 0 {
		return s + strings.Repeat(" ", diff)
	}
	return s
}

// centerLine centers an ANSI-styled line using its display width, truncating
// safely if it is wider than the available space.
func centerLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	sw := lipgloss.Width(s)
	if sw > width {
		s = ansi.Truncate(s, width, "…")
		sw = lipgloss.Width(s)
	}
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

	// Render every line at exactly bodyW = w-2 cells: two spare columns so
	// ambiguous-width glyphs can never trigger auto-wrap on the last column,
	// and fixed-width padding so shorter lines never leave stale characters
	// behind between frames (the usual source of flicker/ghosting in split view).
	bodyW := w - 2
	if bodyW < 1 {
		bodyW = w
	}
	if bodyW < 1 {
		bodyW = 1
	}
	top := m.renderTopBar(bodyW)
	separator := m.theme.Divider.Render(strings.Repeat("─", bodyW))
	minimal := m.cfg.UiStyle == "minimal"
	// classic/glass/double: top + sep + body + sep + notice + keys = body + 5.
	// minimal: top + body + notice + keys = body + 3.
	bodyHeight := h - 5
	if minimal {
		bodyHeight = h - 3
	}
	if bodyHeight < 1 {
		bodyHeight = 1
	}

	// Keep the search text input inside its single/split pane width.
	inputPaneW := bodyW
	if m.split && bodyW >= 48 {
		inputPaneW = (bodyW - 3) / 2
	}
	inputW := inputPaneW - 12
	if inputW < 8 {
		inputW = 8
	}
	if inputW > 70 {
		inputW = 70
	}
	m.searchInput.Width = inputW

	var body string
	switch {
	case m.modal != modalNone:
		body = m.renderModalBody(bodyW, bodyHeight)
	case m.backgroundActive(bodyW, bodyHeight):
		body = m.renderNowWithBackground(bodyW, bodyHeight)
	case (m.cfg.UiStyle == "glass" || m.cfg.UiStyle == "double") && bodyW >= 6 && bodyHeight >= 4:
		body = m.renderFramedBody(bodyW, bodyHeight, m.cfg.UiStyle)
	default:
		body = m.renderMainBody(bodyW, bodyHeight)
	}
	notice := m.renderNotice(bodyW)
	keys := m.theme.Dim.Render(truncate(m.keyHints(), maxInt(1, bodyW)))

	bodyLines := padLines(strings.Split(body, "\n"), bodyHeight)
	out := make([]string, 0, h)
	out = append(out, padDisplay(top, bodyW))
	if !minimal {
		out = append(out, padDisplay(separator, bodyW))
	}
	for _, l := range bodyLines {
		out = append(out, padDisplay(l, bodyW))
	}
	if !minimal {
		out = append(out, padDisplay(separator, bodyW))
	}
	out = append(out, padDisplay(notice, bodyW))
	out = append(out, padDisplay(keys, bodyW))
	return strings.Join(out, "\n")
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
		lines := padLines(m.renderViewTab(m.tab, w, h), h)
		// Defensive ANSI-safe clamp: no view can ever emit an over-wide line.
		for i := range lines {
			lines[i] = truncateStyled(lines[i], w)
		}
		return strings.Join(lines, "\n")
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
	divider := m.theme.Divider.Render(" | ")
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

// marquee horizontally scrolls text that is wider than maxWidth, looping with
// a separator gap. Short text is returned unchanged.
func marquee(text string, maxWidth, frame int) string {
	if maxWidth <= 0 {
		return ""
	}
	text = sanitizeText(text)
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
	if m.video != nil {
		return "video: space pause · [ ] seek ±5s · V/Esc close window · q quit"
	}
	switch m.tab {
	case tabSearch:
		if m.searchInputFocused {
			return "enter search · esc leave input · ctrl+s source · ctrl+c quit"
		}
		return "↑/↓ select · enter play · V video · a queue · l like · P playlist · D download · S source · / edit · q quit"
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
// visualization and no duplicated strips.
func (m *Model) viewNow(w, h int) []string {
	return centerVertically(m.viewNowContent(w, h), h)
}

func (m *Model) viewNowContent(w, h int) []string {
	if w < 1 {
		return nil
	}
	if m.video != nil {
		return m.viewVideo(w, h)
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
		return lines
	}

	np := track.Track{}
	if m.nowPlaying != nil {
		np = *m.nowPlaying
	}

	lines := make([]string, 0, h)

	useBigArt := h >= 19 && w >= 17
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
	if np.Video {
		badges = append(badges, m.theme.Dim.Render("video"))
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
	if vizStyle != "off" {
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
	return lines
}

// backgroundActive reports whether the animated background should render
// behind the Now player card.
func (m *Model) backgroundActive(w, h int) bool {
	return m.modal == modalNone &&
		m.tab == tabNow &&
		!m.split &&
		m.cfg.Background != "off" &&
		w >= 36 && h >= 12
}

func frameChars(style string) (tl, tr, bl, br, h, v string) {
	if style == "double" {
		return "╔", "╗", "╚", "╝", "═", "║"
	}
	return "╭", "╮", "╰", "╯", "─", "│"
}

// renderFramedBody wraps the body content in a colored panel border (rounded
// for glass, double-line for double).
func (m *Model) renderFramedBody(w, h int, style string) string {
	innerW := w - 2
	innerH := h - 2
	if innerW < 1 || innerH < 1 {
		return m.renderMainBody(w, h)
	}
	lines := padLines(strings.Split(m.renderMainBody(innerW, innerH), "\n"), innerH)
	border := lipgloss.NewStyle().Bold(true).Foreground(m.theme.Border)
	if m.theme.Mono {
		border = m.theme.Dim
	}
	tl, tr, bl, br, hc, vc := frameChars(style)
	out := make([]string, 0, h)
	out = append(out, border.Render(tl+strings.Repeat(hc, innerW)+tr))
	for _, l := range lines {
		out = append(out, border.Render(vc)+padDisplay(l, innerW)+border.Render(vc))
	}
	out = append(out, border.Render(bl+strings.Repeat(hc, innerW)+br))
	return strings.Join(out, "\n")
}

// renderNowWithBackground draws the chosen animated background across the full
// body and places the Now player (optionally in a glass card) in the center.
func (m *Model) renderNowWithBackground(w, h int) string {
	framed := m.cfg.UiStyle == "glass" || m.cfg.UiStyle == "double"
	borderX, borderY := 0, 0
	if framed {
		borderX, borderY = 2, 2
	}
	cardW := w - 10
	if cardW > 74 {
		cardW = 74
	}
	if cardW < 28 {
		cardW = w - 2
	}
	if cardW < 12 {
		cardW = w
	}
	innerW := cardW - borderX
	if innerW < 8 {
		innerW = cardW
		framed = false
	}
	maxContentH := h - borderY
	if maxContentH < 1 {
		maxContentH = 1
	}
	content := trimBlankLines(m.viewNowContent(innerW, maxContentH))
	if len(content) > maxContentH {
		content = content[:maxContentH]
	}
	cardLines := make([]string, 0, len(content)+borderY)
	if framed {
		border := lipgloss.NewStyle().Bold(true).Foreground(m.theme.Border)
		if m.theme.Mono {
			border = m.theme.Dim
		}
		tl, tr, bl, br, hc, vc := frameChars(m.cfg.UiStyle)
		cardLines = append(cardLines, border.Render(tl+strings.Repeat(hc, innerW)+tr))
		for _, l := range content {
			cardLines = append(cardLines, border.Render(vc)+padDisplay(l, innerW)+border.Render(vc))
		}
		cardLines = append(cardLines, border.Render(bl+strings.Repeat(hc, innerW)+br))
	} else {
		for _, l := range content {
			cardLines = append(cardLines, padDisplay(l, innerW))
		}
		cardW = innerW
	}
	if len(cardLines) > h {
		cardLines = cardLines[:h]
	}
	left := (w - cardW) / 2
	if left < 0 {
		left = 0
	}
	top := (h - len(cardLines)) / 2
	if top < 0 {
		top = 0
	}
	grid := m.renderBackgroundGrid(w, h)
	rows := make([]string, h)
	for r := 0; r < h; r++ {
		var b strings.Builder
		leftEnd := minInt(left, w)
		for c := 0; c < leftEnd; c++ {
			b.WriteString(grid[r][c])
		}
		if r >= top && r < top+len(cardLines) {
			b.WriteString(padDisplay(cardLines[r-top], cardW))
		} else {
			rightStart := minInt(left+cardW, w)
			for c := leftEnd; c < rightStart; c++ {
				b.WriteString(grid[r][c])
			}
		}
		startRight := minInt(left+cardW, w)
		for c := startRight; c < w; c++ {
			b.WriteString(grid[r][c])
		}
		rows[r] = b.String()
	}
	return strings.Join(rows, "\n")
}

// trimBlankLines removes empty/whitespace-only lines from both ends.
func trimBlankLines(lines []string) []string {
	isBlank := func(s string) bool {
		return strings.TrimSpace(ansi.Strip(s)) == ""
	}
	start := 0
	for start < len(lines) && isBlank(lines[start]) {
		start++
	}
	end := len(lines)
	for end > start && isBlank(lines[end-1]) {
		end--
	}
	return lines[start:end]
}

func hash3(x, y, z int) uint32 {
	h := uint32(x)*374761393 + uint32(y)*668265263 + uint32(z)*2654435761
	h = (h ^ (h >> 13)) * 1274126177
	return h ^ (h >> 16)
}

// renderBackgroundGrid renders an animated, ASCII-cell background. Each cell is
// a single-width (possibly styled) string so the player card can be overlaid
// cleanly without breaking ANSI sequences or width calculations.
func (m *Model) renderBackgroundGrid(w, h int) [][]string {
	grid := make([][]string, h)
	for r := range grid {
		grid[r] = make([]string, w)
		for c := range grid[r] {
			grid[r][c] = " "
		}
	}
	if w <= 0 || h <= 0 {
		return grid
	}
	palette := m.theme.Colors
	styled := func(ch string, ci int) string {
		if ch == "" || ch == " " {
			return " "
		}
		if m.theme.Mono || len(palette) == 0 {
			return m.theme.Dim.Render(ch)
		}
		st := lipgloss.NewStyle().Foreground(palette[ci%len(palette)])
		return st.Render(ch)
	}
	frame := m.tickCount

	switch m.cfg.Background {
	case "stars":
		for r := 0; r < h; r++ {
			for c := 0; c < w; c++ {
				hv := hash3(c/2, r, 3)
				if hv%29 != 0 {
					continue
				}
				if (frame/6+int(hv))%8 == 0 {
					continue
				}
				ch := "."
				if hv%3 == 0 {
					ch = "*"
				}
				grid[r][c] = styled(ch, int(hv))
			}
		}
	case "rain":
		for c := 0; c < w; c++ {
			hv := hash3(c, 0, 7)
			if hv%3 == 0 {
				continue
			}
			speed := 1 + int(hv%3)
			length := 3 + int((hv/7)%5)
			head := (frame*speed/2 + int(hv)) % (h + length)
			for k := 0; k < length; k++ {
				r := head - k
				if r < 0 || r >= h {
					continue
				}
				ch, ci := ".", 2
				switch {
				case k == 0:
					ch, ci = "|", 0
				case k == 1:
					ch, ci = "|", 1
				case k < 4:
					ch, ci = ":", 2
				}
				grid[r][c] = styled(ch, ci)
			}
		}
	case "matrix":
		cols := w/2 + 1
		for c := 0; c < cols; c++ {
			x := c * 2
			if x >= w {
				break
			}
			hv := hash3(c, 0, 13)
			head := (frame/2 + int(hv)) % (h + 4)
			for k := 0; k < 5; k++ {
				r := head - k
				if r < 0 || r >= h {
					continue
				}
				if (hv+uint32(k)+uint32(frame/4))%5 == 0 {
					continue
				}
				ch := "0"
				if (int(hv)+k+frame/3)%2 == 0 {
					ch = "1"
				}
				ci := 2
				if k == 0 {
					ci = 0
				} else if k < 3 {
					ci = 1
				}
				grid[r][x] = styled(ch, ci)
			}
		}
	case "aurora":
		for c := 0; c < w; c++ {
			x := float64(c) * 0.08
			t := float64(frame) * 0.05
			for band := 0; band < 3; band++ {
				y := float64(h)*0.35 +
					math.Sin(x*1.3+t+float64(band)*1.4)*float64(h)*0.18 +
					(float64(band)-1)*float64(h)*0.12
				r := int(math.Round(y))
				for dr := -1; dr <= 1; dr++ {
					rr := r + dr
					if rr < 0 || rr >= h {
						continue
					}
					if dr != 0 && hash3(c, rr, band)%3 == 0 {
						continue
					}
					ch := "~"
					if dr != 0 {
						ch = "."
					}
					grid[rr][c] = styled(ch, band)
				}
			}
		}
	case "plasma":
		for r := 0; r < h; r++ {
			for c := 0; c < w; c++ {
				v := math.Sin(float64(c)*0.16+float64(frame)*0.11) +
					math.Sin(float64(r)*0.28-float64(frame)*0.07) +
					math.Sin(float64(c+r)*0.09+float64(frame)*0.05)
				if v < 0.9 {
					continue
				}
				ch := "+"
				if v > 1.5 {
					ch = "*"
				}
				ci := int((float64(c)+float64(r)+float64(frame)*0.5)/4) % maxInt(1, len(palette))
				grid[r][c] = styled(ch, ci)
			}
		}
	case "synthwave":
		horizon := h * 2 / 5
		if horizon < 1 {
			horizon = 1
		}
		// Star field above the horizon.
		for r := 0; r < horizon && r < h; r++ {
			for c := 0; c < w; c++ {
				hv := hash3(c, r, 21)
				if hv%43 != 0 {
					continue
				}
				if (frame/6+int(hv))%7 == 0 {
					continue
				}
				grid[r][c] = styled("*", int(hv))
			}
		}
		// Bright horizon line.
		if horizon < h {
			for c := 0; c < w; c++ {
				ch := "="
				if c%2 == 0 {
					grid[horizon][c] = styled(ch, 0)
				} else {
					grid[horizon][c] = styled(ch, 1)
				}
			}
		}
		// Perspective grid below the horizon.
		center := w / 2
		for r := horizon + 1; r < h; r++ {
			depth := r - horizon
			if (depth+frame/4)%3 == 0 {
				for c := 0; c < w; c++ {
					if c%2 == 0 {
						grid[r][c] = styled("-", 2)
					}
				}
			}
			spacing := 6 + depth/2
			for x := center; x < w; x += spacing {
				if x >= 0 && x < w {
					grid[r][x] = styled("|", 1)
				}
				left := center - (x - center)
				if left >= 0 && left < w {
					grid[r][left] = styled("|", 1)
				}
			}
		}
	case "snow":
		flakes := w/4 + 1
		for i := 0; i < flakes; i++ {
			hv := hash3(i, 0, 31)
			speed := 1 + int((hv/7)%2)
			y := (frame*speed/3 + int(hv)) % h
			drift := int(math.Round(math.Sin(float64(frame)/18.0+float64(i)) * 2))
			x := (int(hv) + drift) % w
			if x < 0 {
				x += w
			}
			ch := "*"
			if hv%3 == 0 {
				ch = "."
			}
			grid[y][x] = styled(ch, int(hv))
		}
	case "fireflies":
		count := w/5 + 1
		for i := 0; i < count; i++ {
			hv := hash3(i, 0, 41)
			phase := float64(hv%100) / 100.0 * 2 * math.Pi
			t := float64(frame) * 0.06
			cx := int((float64(hv%uint32(maxInt(1, w))) + math.Sin(t+phase)*3 + float64(w))) % w
			cy := int((math.Abs(math.Cos(t*0.8+phase)) * float64(h)) + float64(hv%uint32(maxInt(1, h))/2))
			cx = ((cx % w) + w) % w
			cy = ((cy % h) + h) % h
			ch := "."
			if (frame+int(hv))%5 == 0 {
				ch = "*"
			}
			grid[cy][cx] = styled(ch, int(hv))
		}
	case "nebula":
		for r := 0; r < h; r++ {
			for c := 0; c < w; c++ {
				t := float64(frame) * 0.018
				v := math.Sin(float64(c)*0.11+t) + math.Sin(float64(r)*0.21-t*0.7) +
					math.Sin(float64(c+r)*0.07+t*0.4)
				if v < 1.15 {
					continue
				}
				ch := ":"
				if v > 1.75 {
					ch = "+"
				}
				if v > 2.1 {
					ch = "*"
				}
				ci := int((float64(c)*0.05 + float64(r)*0.07 + float64(frame)*0.01)) % maxInt(1, len(palette))
				grid[r][c] = styled(ch, ci)
			}
		}
	}
	return grid
}

// viewVideo is the Now screen while the managed mpv video window is open.
func (m *Model) viewVideo(w, h int) []string {
	lines := []string{
		centerLine(m.theme.Accent.Render(truncate("VIDEO PLAYING IN MPV", maxInt(1, w-2))), w),
		"",
	}
	title := strings.TrimSpace(m.videoTitle)
	if title == "" {
		title = "Video"
	}
	titleMax := w - 4
	if titleMax > 58 {
		titleMax = 58
	}
	if titleMax < 8 {
		titleMax = maxInt(1, w-1)
	}
	lines = append(lines, centerLine(m.theme.Now.Render(marquee(title, titleMax, m.animFrame)), w))

	stateText, stateStyle := "▶ playing", m.theme.Green
	switch m.videoState {
	case player.StatePaused:
		stateText, stateStyle = "⏸ paused", m.theme.Amber
	case player.StateNotRunning:
		stateText, stateStyle = "■ stopped", m.theme.Dim
	default:
		if m.videoState == "" {
			stateText, stateStyle = "▶ playing", m.theme.Green
		}
	}
	lines = append(lines, "", centerLine(stateStyle.Render(stateText), w), "")

	dur := m.videoDur
	if dur > 0 || m.videoPos > 0 {
		barW := 40
		if w-16 < barW {
			barW = w - 16
		}
		if barW < 8 {
			barW = 8
		}
		bar := m.styledProgressBar(barW, m.videoPos, dur)
		timeText := track.FormatDuration(m.videoPos) + " / " + track.FormatDuration(dur)
		lines = append(lines, centerLine(bar, w), centerLine(m.theme.Dim.Render(timeText), w), "")
	}
	lines = append(lines,
		centerLine(m.theme.Dim.Render(truncate("mpv video window · TUI stays active", maxInt(1, w-2))), w),
	)
	return lines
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
		qMax := w - 7 - 11 // "Search " + "  / to edit"
		if qMax < 1 {
			qMax = 1
		}
		lines = append(lines, m.theme.Accent.Render("Search ")+m.theme.Now.Render(truncate(q, qMax))+m.theme.Dim.Render("  / to edit"))
	}
	sourcePlain := truncate("Source: "+resolver.SourceLabel(m.searchSource), maxInt(1, w-1))
	lines = append(lines, m.theme.Amber.Render(sourcePlain))

	if m.searching {
		msg := truncate("Searching "+resolver.SourceLabel(m.searchSource)+"…", maxInt(1, w-1))
		lines = append(lines, "", m.theme.Amber.Render(msg))
		return lines
	}
	if len(m.searchResults) == 0 {
		lines = append(lines, "",
			m.theme.Dim.Render(truncate("No suggestions yet.", maxInt(1, w-1))),
			m.theme.Dim.Render(truncate("Sources: YouTube Music, YouTube, SoundCloud, or Auto fallback.", maxInt(1, w-1))),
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
			m.theme.Dim.Render(truncate("Queue is empty.", maxInt(1, w-1))),
			m.theme.Dim.Render(truncate("Add tracks with: juke queue add <query or URL>", maxInt(1, w-1))),
			m.theme.Dim.Render(truncate("Or search in the TUI (2) and press a on a suggestion.", maxInt(1, w-1))),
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
			marker = ">"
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
		lines = append(lines, "", m.theme.Dim.Render(truncate("No history yet. Played tracks are logged automatically.", maxInt(1, w-1))))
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
		lines = append(lines, "", m.theme.Dim.Render(truncate("Nothing playing. Start a track and its lyrics will load here.", maxInt(1, w-1))))
		return lines
	}
	if m.lyricsLoading {
		lines = append(lines, "", m.theme.Amber.Render(truncate("Fetching lyrics from LRCLIB…", maxInt(1, w-1))))
		return lines
	}
	if m.lyricsErr != "" {
		lines = append(lines, "",
			m.theme.Pink.Render(truncate("Lyrics unavailable: "+m.lyricsErr, maxInt(1, w-1))),
		)
		return lines
	}
	if m.lyricsResult == nil {
		lines = append(lines, "", m.theme.Dim.Render(truncate("No lyrics loaded.", maxInt(1, w-1))))
		return lines
	}

	res := *m.lyricsResult
	if res.Empty() {
		lines = append(lines, "", m.theme.Dim.Render(truncate("No lyrics returned for this track.", maxInt(1, w-1))))
		return lines
	}
	if res.Instrumental && len(res.Lines) == 0 && strings.TrimSpace(res.PlainLyrics) == "" {
		lines = append(lines, "", m.theme.Amber.Render(truncate("Instrumental track — no lyrics.", maxInt(1, w-1))))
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
				lines = append(lines, m.theme.Accent.Render("> "+text))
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
		lines = append(lines, "", m.theme.Dim.Render(truncate("No lyric text available.", maxInt(1, w-1))))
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
		m.theme.Accent.Render(truncate("SETUP DASHBOARD", maxInt(1, w-1))),
		m.theme.Dim.Render(truncate("Changes save to config.json immediately.", maxInt(1, w-1))),
	}

	// Preview block: spinning glyph, chosen visualizer and palette swatches.
	previewCols := minInt(34, maxInt(8, w-8))
	var preview []string
	preview = append(preview, "", m.theme.Dim.Render(truncate("Preview · "+m.cfg.UiStyle+" · bg "+m.cfg.Background, maxInt(1, w-2))))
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
	preview = append(preview, " "+truncateStyled(swatches, maxInt(1, w-2)))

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
			truncateStyled(m.modalInput.View(), innerW),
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
		if m.modalField == "accent" {
			title = "Accent color (hex, or default)"
		}
		lines = append(lines,
			m.theme.Accent.Render(truncate(title, innerW)),
			"",
			truncateStyled(m.modalInput.View(), innerW),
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
		prefix = "> "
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
		prefix = "> "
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
		return []string{
			m.theme.Accent.Render(truncate("Library", maxInt(1, w-1))),
			"",
			m.theme.Dim.Render(truncate("No collections available.", maxInt(1, w-1))),
		}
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
	lines := []string{leftHeader + m.theme.Divider.Render(" | ") + rightHeader}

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

		lines = append(lines, leftCell+m.theme.Divider.Render(" | ")+rightCell)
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
