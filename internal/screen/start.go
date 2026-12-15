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

// The name, on a field of falling characters; a # is a solid cell.
var logo = []string{
	"                                  ",
	"    ###  ###  ######  ###  ###    ",
	"    ### ###    ####   ###  ###    ",
	"    ######     ####   ###  ###    ",
	"    ### ###    ####   ########    ",
	"    ###  ###  ######   ######     ",
	"                                  ",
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

// drawLogo is one frame of the animation.
func drawLogo(frame int) []string {
	solid := lipgloss.NewStyle().Foreground(colLogo).Render("█")
	var out []string
	for y, row := range logo {
		var line strings.Builder
		for x := range row {
			// A drop falls in each column, with its own start and pause.
			period := len(logo) + len(rainColors) + x*7%5
			behind := (frame+x*x*5+x*3)%period - y // cells behind the head
			switch {
			case row[x] == '#':
				line.WriteString(solid)
			case behind < 0 || behind >= len(rainColors),
				x > 0 && row[x-1] == '#' || x < len(row)-1 && row[x+1] == '#': // keeps the letters sharp
				line.WriteByte(' ')
			default:
				glyph := rainGlyphs[(x*31+y*17+frame/3*(x%3))%len(rainGlyphs)]
				line.WriteString(lipgloss.NewStyle().Foreground(rainColors[behind]).Render(string(glyph)))
			}
		}
		out = append(out, line.String())
	}
	label := lipgloss.NewStyle().Foreground(colLogo).Render(by)
	return append(out, lipgloss.PlaceHorizontal(len(logo[0]), lipgloss.Center, label))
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
	logoW, art := len(logo[0]), drawLogo(m.frame)
	const gap, labelW = 2, 11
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
