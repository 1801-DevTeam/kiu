// Package screen is kiu's live full-screen view, built on Bubble Tea.
package screen

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/1801-DevTeam/kiucli/internal/github"
	"github.com/1801-DevTeam/kiucli/internal/model"
	"github.com/1801-DevTeam/kiucli/internal/output"
)

const (
	minWidth  = 40
	minHeight = 10
	wideMin   = 100 // below this, boxes stack
	minBox    = 3   // border + one row
	tickEvery = 2 * time.Second
)

// Deps is what the model needs from outside; main wires GitHub and the
// agents directory, tests wire fakes.
type Deps struct {
	// Refresh reads GitHub. It runs in the background, one at a time.
	Refresh func(ctx context.Context, progress func(github.Progress)) model.Snapshot
	// Interval is the delay after a refresh before the next one.
	Interval func() time.Duration
	Agents   func(now time.Time) ([]model.Agent, string)
	Now      func() time.Time
	// Send delivers messages from the background refresh (Program.Send).
	Send func(tea.Msg)
}

type (
	tickMsg     time.Time
	progressMsg github.Progress
	resultMsg   struct {
		snap model.Snapshot
		err  string // a panic in the refresh
	}
)

// box is one titled panel showing the rows of some sections.
type box struct {
	title    string
	sections []string
	offset   int
}

// Model is the Bubble Tea model of the screen.
type Model struct {
	d   Deps
	ctx context.Context

	width, height int
	snap          model.Snapshot // last complete refresh
	partial       *model.Snapshot
	progress      github.Progress
	refreshing    bool
	refreshErr    string
	refreshedAt   time.Time
	next          time.Time
	agents        []model.Agent
	agentsErr     string

	boxes     []box
	focus     int
	filter    string
	filtering bool
	help      bool
}

// New returns the model; ctx cancels a running refresh when the screen closes.
func New(ctx context.Context, d Deps) *Model {
	m := &Model{d: d, ctx: ctx, boxes: []box{
		{title: "Agents", sections: []string{output.SecNotice, output.SecAgents}},
		{title: "Ready to merge", sections: []string{output.SecReady}},
		{title: "Pull requests", sections: []string{output.SecPRs}},
		{title: "Actions", sections: []string{output.SecActions}},
		{title: "Runners", sections: []string{output.SecRunners}},
		{title: "Deploys", sections: []string{output.SecDeploys}},
	}}
	m.agents, m.agentsErr = d.Agents(d.Now())
	return m
}

// Init starts the first refresh and the 2-second tick.
func (m *Model) Init() tea.Cmd { return tea.Batch(m.start(), tick()) }

func tick() tea.Cmd {
	return tea.Tick(tickEvery, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// start runs a refresh in the background unless one is running.
func (m *Model) start() tea.Cmd {
	if m.refreshing {
		return nil
	}
	m.refreshing, m.partial, m.progress = true, nil, github.Progress{}
	ctx, refresh, send := m.ctx, m.d.Refresh, m.d.Send
	return func() (msg tea.Msg) {
		defer func() {
			if p := recover(); p != nil {
				msg = resultMsg{err: fmt.Sprintf("refresh failed: %v", p)}
			}
		}()
		return resultMsg{snap: refresh(ctx, func(p github.Progress) { send(progressMsg(p)) })}
	}
}

// Update handles one message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyMsg:
		return m, m.key(msg)
	case tickMsg:
		m.agents, m.agentsErr = m.d.Agents(m.d.Now())
		cmds := []tea.Cmd{tick()}
		if !m.refreshing && !m.d.Now().Before(m.next) {
			cmds = append(cmds, m.start())
		}
		return m, tea.Batch(cmds...)
	case progressMsg:
		if m.refreshing {
			m.progress = github.Progress(msg)
			if msg.Partial != nil {
				m.partial = msg.Partial
			}
		}
	case resultMsg:
		m.refreshing, m.partial, m.refreshErr = false, nil, msg.err
		if msg.err == "" {
			m.snap, m.refreshedAt = msg.snap, m.d.Now()
		}
		m.next = m.d.Now().Add(m.d.Interval())
	}
	return m, nil
}

func (m *Model) key(k tea.KeyMsg) tea.Cmd {
	if m.filtering {
		switch k.Type {
		case tea.KeyEnter:
			m.filtering = false
		case tea.KeyEsc:
			m.filtering, m.filter = false, ""
		case tea.KeyBackspace:
			if r := []rune(m.filter); len(r) > 0 {
				m.filter = string(r[:len(r)-1])
			}
		case tea.KeyCtrlC:
			return tea.Quit
		case tea.KeyRunes, tea.KeySpace:
			m.filter += output.Sanitize(string(k.Runes))
		}
		m.resetOffsets()
		return nil
	}
	b := &m.boxes[m.focus]
	switch k.String() {
	case "q", "ctrl+c":
		return tea.Quit
	case "r":
		return m.start()
	case "tab":
		m.focus = (m.focus + 1) % len(m.boxes)
	case "shift+tab":
		m.focus = (m.focus + len(m.boxes) - 1) % len(m.boxes)
	case "down", "j":
		b.offset++
	case "up", "k":
		b.offset--
	case "pgdown":
		b.offset += 10
	case "pgup":
		b.offset -= 10
	case "g", "home":
		b.offset = 0
	case "G", "end":
		b.offset = 1 << 30
	case "/":
		m.filtering = true
	case "esc":
		m.filter = ""
		m.resetOffsets()
	case "?":
		m.help = !m.help
	}
	return nil // offsets are clamped in View
}

func (m *Model) resetOffsets() {
	for i := range m.boxes {
		m.boxes[i].offset = 0
	}
}

// Palette: GitHub Primer colours, readable on light and dark backgrounds.
var (
	colAlert   = lipgloss.AdaptiveColor{Light: "#cf222e", Dark: "#f85149"}
	colWarn    = lipgloss.AdaptiveColor{Light: "#9a6700", Dark: "#d29922"}
	colGood    = lipgloss.AdaptiveColor{Light: "#1a7f37", Dark: "#3fb950"}
	colRunning = lipgloss.AdaptiveColor{Light: "#0969da", Dark: "#58a6ff"}
	colDim     = lipgloss.AdaptiveColor{Light: "#59636e", Dark: "#9198a1"}
	colBorder  = lipgloss.AdaptiveColor{Light: "#afb8c1", Dark: "#3d444d"}
	colFocus   = lipgloss.AdaptiveColor{Light: "#0969da", Dark: "#58a6ff"}

	toneColor = map[output.Tone]lipgloss.TerminalColor{
		output.Alert: colAlert, output.Warn: colWarn, output.Good: colGood,
		output.Running: colRunning, output.Dim: colDim,
	}
	bold = lipgloss.NewStyle().Bold(true)
)

// View draws the whole screen, exactly width × height cells.
func (m *Model) View() string {
	w, h := m.width, m.height
	if w == 0 || h == 0 {
		return "" // before the first WindowSizeMsg
	}
	if w < minWidth || h < minHeight {
		return ansi.Truncate("terminal too small", w, "…")
	}

	s := m.snap
	if m.partial != nil {
		s = *m.partial
	}
	s.Agents, s.AgentsError = m.agents, m.agentsErr
	now := m.d.Now()
	rows := output.Rows(s, now)
	if m.refreshErr != "" {
		rows = append([]output.Row{{Section: output.SecNotice, Tone: output.Alert, Title: output.Sanitize(m.refreshErr)}}, rows...)
	}
	if m.filter != "" {
		f := strings.ToLower(m.filter)
		kept := rows[:0:0]
		for _, r := range rows {
			if strings.Contains(strings.ToLower(r.Status+" "+r.Ref+" "+r.Title+" "+r.Reason), f) {
				kept = append(kept, r)
			}
		}
		rows = kept
	}

	header := m.header(s, now, w)
	help := m.helpLine(w)
	bodyH := h - 1 - lipgloss.Height(help)

	// Rows of boxes: [Agents, Ready] [Pull requests] [Actions, Runners, Deploys];
	// every box on its own row when narrow.
	layout := [][]int{{0, 1}, {2}, {3, 4, 5}}
	if w < wideMin {
		layout = [][]int{{0}, {1}, {2}, {3}, {4}, {5}}
	}
	content := make([][]output.Row, len(m.boxes))
	for i, b := range m.boxes {
		for _, r := range rows {
			for _, sec := range b.sections {
				if r.Section == sec {
					content[i] = append(content[i], r)
				}
			}
		}
	}
	heights := make([]int, len(layout))
	for i, line := range layout {
		for _, bi := range line {
			heights[i] = max(heights[i], len(content[bi])+2)
		}
		heights[i] = max(heights[i], minBox)
	}
	fit(heights, bodyH, 1) // the pull request row takes what is left

	var out []string
	out = append(out, header)
	for i, line := range layout {
		if heights[i] == 0 {
			continue
		}
		widths := split(w, len(line))
		var cells []string
		for j, bi := range line {
			cells = append(cells, m.box(bi, content[bi], widths[j], heights[i]))
		}
		out = append(out, lipgloss.JoinHorizontal(lipgloss.Top, cells...))
	}
	out = append(out, help)
	return strings.Join(out, "\n")
}

// fit makes the heights add up to total: it shrinks the tallest rows down to
// minBox, then gives any space left to row grow. Rows that still do not fit
// get height 0 and are not drawn.
func fit(heights []int, total, grow int) {
	sum := func() int {
		n := 0
		for _, x := range heights {
			n += x
		}
		return n
	}
	for sum() > total {
		tallest := 0
		for i, x := range heights {
			if x > heights[tallest] {
				tallest = i
			}
		}
		if heights[tallest] <= minBox {
			// Every row is at its minimum: drop rows from the bottom.
			for i := len(heights) - 1; i >= 0 && sum() > total; i-- {
				heights[i] = 0
			}
			break
		}
		heights[tallest]--
	}
	if grow >= len(heights) {
		grow = len(heights) - 1
	}
	if d := total - sum(); d > 0 {
		heights[grow] += d
	}
}

// split divides width into n columns that add up to width.
func split(width, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = width / n
	}
	out[n-1] += width - (width/n)*n
	return out
}

func (m *Model) header(s model.Snapshot, now time.Time, w int) string {
	sum := output.Summarise(s)
	parts := []string{
		bold.Render("kiu"),
		count(sum.Waiting, "agents waiting", colAlert),
		count(sum.Ready, "ready to merge", colGood),
		count(sum.Blocked, "blocked", colWarn),
		count(sum.Running, "running", colRunning),
	}
	state := ""
	switch {
	case m.refreshing && m.progress.Stage == "owners":
		state = fmt.Sprintf("reading pull requests %d/%d", m.progress.Done, m.progress.Total)
	case m.refreshing && m.progress.Stage == "repositories":
		state = fmt.Sprintf("reading Actions %d/%d", m.progress.Done, m.progress.Total)
	case m.refreshing:
		state = "refreshing…"
	case !m.refreshedAt.IsZero():
		state = "refreshed " + ago(now.Sub(m.refreshedAt)) + " ago"
	}
	right := strings.TrimPrefix(strings.Join([]string{output.Quota(s), state}, " · "), " · ")
	left := strings.Join(parts, "   ")
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 2 {
		return ansi.Truncate(left+"  "+right, w, "…")
	}
	return left + strings.Repeat(" ", gap) + lipgloss.NewStyle().Foreground(colDim).Render(right)
}

func count(n int, label string, c lipgloss.TerminalColor) string {
	st := lipgloss.NewStyle().Foreground(colDim)
	if n > 0 {
		st = lipgloss.NewStyle().Foreground(c).Bold(true)
	}
	return st.Render(fmt.Sprintf("%d %s", n, label))
}

func (m *Model) helpLine(w int) string {
	dim := lipgloss.NewStyle().Foreground(colDim)
	if m.filtering {
		return ansi.Truncate("filter: "+m.filter+"▌   enter keep · esc clear", w, "…")
	}
	line := "q quit · r refresh · tab next box · ↑↓ scroll · / filter · ? help"
	if m.filter != "" {
		line = "filter: " + m.filter + " (esc clears) · " + line
	}
	if !m.help {
		return dim.Render(ansi.Truncate(line, w, "…"))
	}
	full := []string{
		"q, ctrl+c  quit                 r          refresh now",
		"tab        next box             shift+tab  previous box",
		"↑ ↓ j k    scroll one row       PgUp PgDn  scroll a page",
		"g G        top / bottom         /          filter every box (enter keeps, esc clears)",
		"?          hide this help       colours: green ready · amber blocked · red failing · blue running",
	}
	for i := range full {
		full[i] = ansi.Truncate(full[i], w, "…")
	}
	return dim.Render(strings.Join(full, "\n"))
}

// box draws one panel of exactly w × h cells, title in the top border and the
// scroll position in the bottom one.
func (m *Model) box(i int, rows []output.Row, w, h int) string {
	if h <= 0 {
		return ""
	}
	b := &m.boxes[i]
	inner := h - 2
	if inner < 0 {
		inner = 0
	}
	b.offset = min(max(b.offset, 0), max(len(rows)-inner, 0))
	visible := rows[b.offset:min(b.offset+inner, len(rows))]

	border := lipgloss.NewStyle().Foreground(colBorder)
	if i == m.focus {
		border = lipgloss.NewStyle().Foreground(colFocus).Bold(true)
	}
	textW := max(w-4, 1)
	lines := output.Format(visible, textW)
	var body []string
	for j, r := range visible {
		body = append(body, border.Render("│")+" "+paint(r, lines[j])+" "+border.Render("│"))
	}
	blank := border.Render("│") + strings.Repeat(" ", max(w-2, 0)) + border.Render("│")
	for len(body) < inner {
		body = append(body, blank)
	}

	items := 0
	for _, r := range rows {
		if r.Status != "" { // notes are not counted
			items++
		}
	}
	title := fmt.Sprintf(" %s %d ", b.title, items)
	top := "╭─" + ansi.Truncate(title, max(w-4, 0), "…")
	top += strings.Repeat("─", max(w-1-ansi.StringWidth(top), 0)) + "╮"
	bottom := "╰"
	if len(rows) > inner && inner > 0 {
		pos := fmt.Sprintf(" %d–%d of %d ", b.offset+1, b.offset+len(visible), len(rows))
		bottom += strings.Repeat("─", max(w-2-ansi.StringWidth(pos)-1, 0)) + pos + "─"
	}
	bottom += strings.Repeat("─", max(w-1-ansi.StringWidth(bottom), 0)) + "╯"
	if w < 2 {
		return ""
	}
	return strings.Join(append(append([]string{border.Render(top)}, body...), border.Render(bottom)), "\n")
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return fmt.Sprintf("%dh", int(d/time.Hour))
}

// paint colours a formatted row so the eye finds the state: the status word
// (bold) and the reason take the tone's colour, the rest stays plain. Dimmed
// rows are dimmed whole.
func paint(r output.Row, line string) string {
	c, ok := toneColor[r.Tone]
	if !ok {
		return line
	}
	st := lipgloss.NewStyle().Foreground(c)
	if r.Tone == output.Dim || r.Status == "" {
		return st.Render(line)
	}
	n := len(r.Status)
	if !strings.HasPrefix(line, r.Status) {
		return st.Render(line)
	}
	head, rest := line[:n], line[n:]
	out := st.Bold(true).Render(head)
	if r.Reason != "" {
		if i := strings.LastIndex(rest, r.Reason); i >= 0 {
			return out + rest[:i] + st.Render(r.Reason) + rest[i+len(r.Reason):]
		}
	}
	return out + rest
}
