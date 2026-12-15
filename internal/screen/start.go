package screen

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/1801-DevTeam/kiu/internal/output"
)

// The start screen stays until the first pull requests arrive, between these two
// limits: long enough to be read, short enough not to hide an agent that waits.
const (
	startMin = 2 * time.Second
	startMax = 5 * time.Second
)

type startMsg struct{ last bool }

// The name; a # is a solid cell.
var logo = []string{
	"    ###  ###  ######  ###  ###    ",
	"    ### ###    ####   ###  ###    ",
	"    ######     ####   ###  ###    ",
	"    ### ###    ####   ########    ",
	"    ###  ###  ######   ######     ",
}

const by = "by 1801"

var (
	rainGlyphs = []rune("ｱｲｳｴｵｶｷｸｹｺｻｼｽｾｿﾀﾁﾂﾃﾄ0123456789") // all one cell wide
	// From the head of a drop to the end of its tail.
	rainColors = []lipgloss.AdaptiveColor{
		{Light: "#14532D", Dark: "#D1FFD6"},
		{Light: "#15803D", Dark: "#22C55E"},
		{Light: "#4ADE80", Dark: "#15803D"},
		{Light: "#86EFAC", Dark: "#14532D"},
		{Light: "#BBF7D0", Dark: "#0F3D22"},
	}
	colLogo = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#39FF6A"}
)

type rainMsg struct{}

func rain() tea.Cmd {
	return tea.Tick(90*time.Millisecond, func(time.Time) tea.Msg { return rainMsg{} })
}

// drawLogo is the name with who makes it.
func drawLogo() []string {
	green := lipgloss.NewStyle().Foreground(colLogo)
	var out []string
	for _, row := range logo {
		out = append(out, green.Render(strings.ReplaceAll(row, "#", "█")))
	}
	return append(out, "", lipgloss.PlaceHorizontal(len(logo[0]), lipgloss.Center, green.Render(by)))
}

// drop is the character falling at a cell, or a space.
func drop(x, y, frame int) string {
	seed := x*x*31 + x*17
	period := 16 + seed%11 // rows from one drop to the next in this column
	behind := ((frame+seed-y)%period + period) % period
	color := (behind + 1) / 2 // the head is one cell, each shade of the tail two
	if color >= len(rainColors) {
		return " "
	}
	glyph := rainGlyphs[(seed+y*13+frame/4*(x%3))%len(rainGlyphs)]
	return lipgloss.NewStyle().Foreground(rainColors[color]).Render(string(glyph))
}

// overRain puts the falling characters behind text, but not next to a word nor in
// a short gap between two: "Runners 9 shown" would read as a value.
func overRain(text string, frame int) string {
	lines := strings.Split(text, "\n")
	for y, line := range lines {
		var full []bool // by cell
		for i, word := range strings.Split(ansi.Strip(line), " ") {
			if i > 0 {
				full = append(full, false)
			}
			for range ansi.StringWidth(word) { // whole words: an emoji can be many runes
				full = append(full, true)
			}
		}
		last := -1 // the last cell with text
		for x := range full {
			if !full[x] {
				continue
			}
			if last >= 0 && x-last <= 6 {
				for i := last; i < x; i++ {
					full[i] = true
				}
			}
			last = x
		}
		free := func(x int) bool {
			return !full[x] && (x == 0 || !full[x-1]) && (x == len(full)-1 || !full[x+1])
		}
		var out strings.Builder
		for x := 0; x < len(full); {
			if free(x) {
				out.WriteString(drop(x, y, frame))
				x++
				continue
			}
			from := x
			for x < len(full) && !free(x) {
				x++
			}
			out.WriteString(ansi.Cut(line, from, x))
		}
		lines[y] = out.String()
	}
	return strings.Join(lines, "\n")
}

// startTimers end the start screen.
func startTimers() tea.Cmd {
	after := func(d time.Duration, last bool) tea.Cmd {
		return tea.Tick(d, func(time.Time) tea.Msg { return startMsg{last} })
	}
	return tea.Batch(after(startMin, false), after(startMax, true), rain())
}

// startView draws the logo with the main settings beside it, or below on narrow screens.
func (m *Model) startView(w, h int) string {
	dim := lipgloss.NewStyle().Foreground(colDim)
	logoW, art := len(logo[0]), drawLogo()
	const gap, labelW = 3, 11
	rows := max(len(m.d.Start)+1, len(art)) // with the version
	beside := w >= logoW+gap+labelW+24 && h >= rows+2
	room := w - 2
	if beside {
		room = w - logoW - gap - 2
	}
	settings := []string{bold.Render("kiu " + output.Sanitize(m.d.Version))}
	for _, f := range m.d.Start {
		pad := strings.Repeat(" ", max(labelW-len(f[0]), 1))
		settings = append(settings, ansi.Truncate(dim.Render(f[0]+pad)+output.Sanitize(f[1]), room, "…"))
	}
	var body string
	switch {
	case beside:
		blank := strings.Repeat("\n", max((len(settings)-len(art))/2, 0)) // the logo halfway down
		body = lipgloss.JoinHorizontal(lipgloss.Top, blank+strings.Join(art, "\n"), strings.Repeat(" ", gap), strings.Join(settings, "\n"))
	case h >= len(art)+len(settings)+4:
		// The settings are padded to one block, so that centring keeps their columns.
		body = lipgloss.JoinVertical(lipgloss.Center, strings.Join(art, "\n"), "", lipgloss.JoinVertical(lipgloss.Left, settings...))
	default:
		body = strings.Join(art, "\n")
	}
	state := "reading GitHub…"
	if p := m.progressText(); p != "" {
		state = p
	}
	body = lipgloss.JoinVertical(lipgloss.Center, body, "", dim.Render(ansi.Truncate(state+" · o options · any key to skip", w-2, "…")))
	return overRain(lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, body), m.frame)
}
