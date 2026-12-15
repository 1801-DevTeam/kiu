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

// Chicks in a queue, as "kiu" sounds, one on each letter. A letter here is a pixel
// and two rows make a line of text; the eye is a hole.
var logo = []string{
	"...YYY........YYY........YYY....",
	"..YYYYY......YYYYY......YYYYY...",
	"..YYY.YOO....YYY.YOO....YYY.YOO.",
	"..YYYYYO.....YYYYYO.....YYYYYO..",
	"Y.YYYYY....Y.YYYYY....Y.YYYYY...",
	"YYYYYYYY...YYYYYYYY...YYYYYYYY..",
	".YYYYYY.....YYYYYY.....YYYYYY...",
	"..O..O.......O..O.......O..O....",
	"PPP..PPP...BBBBBBBB...TTT..TTT..",
	"PPP.PPP....BBBBBBBB...TTT..TTT..",
	"PPPPPP.......BBBB.....TTT..TTT..",
	"PPPPP........BBBB.....TTT..TTT..",
	"PPPPPP.......BBBB.....TTT..TTT..",
	"PPP.PPP....BBBBBBBB...TTTTTTTT..",
	"PPP..PPP...BBBBBBBB....TTTTTT...",
	"................................",
}

var logoColors = map[byte]lipgloss.TerminalColor{
	'Y': lipgloss.AdaptiveColor{Light: "#E0A800", Dark: "#FFD54A"},
	'O': lipgloss.AdaptiveColor{Light: "#D9600A", Dark: "#FF8A3D"},
	'P': colPurple, 'B': colRunning, 'T': colTeal,
}

// drawLogo turns the pixels into half blocks.
func drawLogo() []string {
	var out []string
	for y := 0; y < len(logo); y += 2 {
		var line strings.Builder
		for x := range logo[y] {
			up, down := logo[y][x], logo[y+1][x]
			style := lipgloss.NewStyle()
			switch {
			case up == '.' && down == '.':
				line.WriteByte(' ')
			case up == '.':
				line.WriteString(style.Foreground(logoColors[down]).Render("▄"))
			case down == '.':
				line.WriteString(style.Foreground(logoColors[up]).Render("▀"))
			case up == down:
				line.WriteString(style.Foreground(logoColors[up]).Render("█"))
			default:
				line.WriteString(style.Foreground(logoColors[up]).Background(logoColors[down]).Render("▀"))
			}
		}
		out = append(out, line.String())
	}
	return out
}

// startTimers end the start screen.
func startTimers() tea.Cmd {
	after := func(d time.Duration, last bool) tea.Cmd {
		return tea.Tick(d, func(time.Time) tea.Msg { return startMsg{last} })
	}
	return tea.Batch(after(startMin, false), after(startMax, true))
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
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, body)
}
