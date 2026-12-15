package screen

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/1801-DevTeam/kiu/internal/machine"
	"github.com/1801-DevTeam/kiu/internal/output"
)

// The start screen stays until the first pull requests arrive, between these two
// limits: long enough to be read, short enough not to hide an agent that waits.
const (
	startMin = 2 * time.Second
	startMax = 5 * time.Second
)

type startMsg struct{ last bool }

var logo = strings.Split(strings.Trim(`
██╗  ██╗ ██╗ ██╗   ██╗
██║ ██╔╝ ██║ ██║   ██║
█████╔╝  ██║ ██║   ██║
██╔═██╗  ██║ ██║   ██║
██║  ██╗ ██║ ╚██████╔╝
╚═╝  ╚═╝ ╚═╝  ╚═════╝ `, "\n"), "\n")

var logoColors = []lipgloss.AdaptiveColor{colPurple, colPurple, colRunning, colRunning, colTeal, colTeal}

// startTimers end the start screen.
func startTimers() tea.Cmd {
	after := func(d time.Duration, last bool) tea.Cmd {
		return tea.Tick(d, func(time.Time) tea.Msg { return startMsg{last} })
	}
	return tea.Batch(after(startMin, false), after(startMax, true))
}

// startView draws the logo with the facts beside it, or below on narrow screens.
func (m *Model) startView(w, h int) string {
	dim := lipgloss.NewStyle().Foreground(colDim)
	logoW := lipgloss.Width(logo[0])
	var art []string
	for i, l := range logo {
		art = append(art, lipgloss.NewStyle().Foreground(logoColors[i]).Bold(true).Render(l))
	}
	const gap, labelW = 4, 10
	rows := len(m.d.Facts) + 2 // with the version and what is watched
	beside := w >= logoW+gap+labelW+24 && h >= rows+2
	room := w - 2
	if beside {
		room = w - logoW - gap - 2
	}
	facts := []string{bold.Render("kiu " + output.Sanitize(m.d.Version))}
	for _, f := range append(m.d.Facts, machine.Fact{Label: "Watching", Value: m.d.Watching}) {
		pad := strings.Repeat(" ", max(labelW-len(f.Label), 1))
		facts = append(facts, ansi.Truncate(dim.Render(f.Label+pad)+output.Sanitize(f.Value), room, "…"))
	}
	var body string
	switch {
	case beside:
		blank := strings.Repeat("\n", max((len(facts)-len(art))/2, 0)) // the logo halfway down
		body = lipgloss.JoinHorizontal(lipgloss.Top, blank+strings.Join(art, "\n"), strings.Repeat(" ", gap), strings.Join(facts, "\n"))
	case h >= len(art)+len(facts)+4:
		// The facts are padded to one block, so that centring keeps their columns.
		body = lipgloss.JoinVertical(lipgloss.Center, strings.Join(art, "\n"), "", lipgloss.JoinVertical(lipgloss.Left, facts...))
	default:
		body = strings.Join(art, "\n")
	}
	state := "reading GitHub…"
	if p := m.progressText(); p != "" {
		state = p
	}
	body = lipgloss.JoinVertical(lipgloss.Center, body, "", dim.Render(ansi.Truncate(state+" · any key to skip", w-2, "…")))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, body)
}
