package screen

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/1801-DevTeam/kiu/internal/output"
)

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
	glyphs      = []rune("ｱｲｳｴｵｶｷｸｹｺｻｼｽｾｿﾀﾁﾂﾃﾄ0123456789") // all one cell wide
	glyphColors = []lipgloss.AdaptiveColor{
		{Light: "#14532D", Dark: "#D1FFD6"},
		{Light: "#15803D", Dark: "#22C55E"},
		{Light: "#4ADE80", Dark: "#15803D"},
		{Light: "#86EFAC", Dark: "#14532D"},
	}
	logoColors = []lipgloss.AdaptiveColor{ // one for each row
		{Light: "#052E16", Dark: "#FFFFFF"},
		{Light: "#14532D", Dark: "#D1FFD6"},
		{Light: "#166534", Dark: "#86EFAC"},
		{Light: "#15803D", Dark: "#39FF6A"},
		{Light: "#16A34A", Dark: "#22C55E"},
	}
	colLogo = lipgloss.AdaptiveColor{Light: "#15803D", Dark: "#39FF6A"}
)

type glyphMsg struct{}

func nextGlyphs() tea.Cmd {
	return tea.Tick(90*time.Millisecond, func(time.Time) tea.Msg { return glyphMsg{} })
}

// settled is how many cells on each side of the line under the name have stopped.
func (m *Model) settled() int {
	if !m.loaded {
		return 0
	}
	return (m.frame - m.loadedAt) * 2 / 3
}

// byline is characters that change while the data loads, then stop from the sides
// to the middle and leave who makes kiu.
func (m *Model) byline() string {
	width := len(strings.TrimSpace(logo[0]))
	end := []rune(lipgloss.PlaceHorizontal(width, lipgloss.Center, by))
	var out strings.Builder
	for x, r := range end {
		color := colLogo
		if min(x, width-1-x) >= m.settled() {
			n := x*x*31 + x*17 + m.frame/2*(x%5+3)
			r, color = glyphs[n%len(glyphs)], glyphColors[(x*7+m.frame/2)%len(glyphColors)]
		}
		out.WriteString(lipgloss.NewStyle().Foreground(color).Render(string(r)))
	}
	return out.String()
}

// drawLogo is the name with the line under it.
func (m *Model) drawLogo() []string {
	var out []string
	for i, row := range logo {
		out = append(out, lipgloss.NewStyle().Foreground(logoColors[i]).Render(strings.ReplaceAll(row, "#", "█")))
	}
	return append(out, "", lipgloss.PlaceHorizontal(len(logo[0]), lipgloss.Center, m.byline()))
}

// startView draws the logo with the main settings beside it, or below on narrow screens.
func (m *Model) startView(w, h int) string {
	label := lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#166534", Dark: "#86EFAC"})
	text := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#000000", Dark: "#FFFFFF"})
	frame := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colLogo).Padding(1, 2)
	fw, fh := frame.GetFrameSize()
	logoW, art := len(logo[0]), m.drawLogo()
	const gap, labelW = 3, 11
	rows := max(len(m.d.Start)+1, len(art)) // with the version
	beside := w >= logoW+gap+labelW+23+fw && h >= rows+2
	room := w - 2 - fw
	if beside {
		room = w - logoW - gap - 2 - fw
	}
	settings := []string{text.Render("kiu " + output.Sanitize(m.d.Version))}
	for _, f := range m.d.Start {
		pad := strings.Repeat(" ", max(labelW-len(f[0]), 1))
		settings = append(settings, ansi.Truncate(label.Render(f[0]+pad)+text.Render(output.Sanitize(f[1])), room, "…"))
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
	state += " · o options · any key to skip"
	if m.loaded {
		state = "Ready · press any key · o options"
	}
	foot := min(58, w-2) // fixed, so that the frame does not change size
	body = lipgloss.JoinVertical(lipgloss.Center, body, "", lipgloss.PlaceHorizontal(foot, lipgloss.Center, text.Render(ansi.Truncate(state, foot, "…"))))
	if lipgloss.Width(body)+fw <= w && lipgloss.Height(body)+fh <= h {
		body = frame.Render(body)
	}
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, body)
}
