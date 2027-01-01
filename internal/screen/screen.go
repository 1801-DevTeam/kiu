// Package screen is kiu's live full-screen view, built on Bubble Tea.
package screen

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/1801-DevTeam/kiu/internal/github"
	"github.com/1801-DevTeam/kiu/internal/model"
	"github.com/1801-DevTeam/kiu/internal/output"
	"github.com/1801-DevTeam/kiu/internal/worktrees"
)

const (
	minWidth  = 40
	minHeight = 10
	wideMin   = 100 // below this, boxes stack
	minBox    = 3   // border + one row
	tickEvery = 2 * time.Second
	// rescanEvery: the worktrees are measured again while their view is open.
	rescanEvery  = 10 * time.Minute
	worktreesBox = 6 // index in Model.boxes
)

// Deps is what the model needs from outside; main wires GitHub and the
// agents directory, tests wire fakes.
type Deps struct {
	// Refresh reads GitHub. It runs in the background, one at a time.
	Refresh func(ctx context.Context, progress func(github.Progress)) model.Snapshot
	// Interval is the delay after a refresh before the next one.
	Interval func() time.Duration
	Agents   func(now time.Time) ([]model.Agent, model.Hooks, string) // sessions, hooks, error
	Limits   func() []model.AILimits                                  // nil: not shown
	// Leftovers counts what tests left running; it is asked at most once a minute. nil: not shown.
	Leftovers func() model.Leftovers
	Now       func() time.Time
	// OpenURL opens a GitHub page, Focus the terminal of an agent process.
	OpenURL func(url string) error
	Focus   func(pid int) error
	Notify  func(title, text string) error // nil: notifications are off
	// ReadConfig returns the text of the config file, SaveConfig replaces it.
	ReadConfig func() (string, error)
	SaveConfig func(string) error
	Message    string // shown until the first key
	// Start is what the start screen says, as label and value; nil: no start screen.
	Start   [][2]string
	Version string
	// Send delivers messages from the background refresh (Program.Send).
	Send func(tea.Msg)
	// Worktrees finds and measures the worktrees and repeated clones; slow, so it
	// runs in the background, only for the worktrees view. OpenDir shows a folder.
	Worktrees func(ctx context.Context, progress func(worktrees.Progress)) []model.Worktree
	OpenDir   func(path string) error
}

type (
	tickMsg     time.Time
	progressMsg github.Progress
	resultMsg   struct {
		snap model.Snapshot
		err  string // a panic in the refresh
	}
	openedMsg struct{ err error }
	wtStepMsg worktrees.Progress
	wtDoneMsg []model.Worktree
)

// box is one titled panel showing the rows of some sections.
type box struct {
	title    string
	sections []string
	accent   lipgloss.AdaptiveColor
	weight   int // share of the screen height
	offset   int
	cursor   int
	key      string       // of the row under the cursor, to follow it when rows move
	touched  bool         // a key was pressed here: the cursor follows its row
	rows     []output.Row // as last drawn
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
	hooks         model.Hooks
	limits        []model.AILimits
	leftovers     model.Leftovers
	leftoversAt   time.Time
	leftoversBusy bool
	limitsAt      time.Time // when they were last read

	wt         []model.Worktree // last complete scan; nil: none yet
	wtStep     worktrees.Progress
	wtScanning bool
	wtAt       time.Time // when the last scan ended

	boxes     []box
	focus     int
	filter    string
	filtering bool
	help      bool
	message   string // result of the last Enter, until the next key
	view      string
	visible   []int // boxes on screen in the current view, in focus order

	starting bool // the start screen is shown
	loaded   bool // the first refresh is over, well or badly
	frame    int  // of its animation
	loadedAt int  // the frame when it was loaded

	options *options // the options screen, when open
	reload  bool     // the options were saved: start again with the new ones
}

// Reload reports whether the screen closed to start again with new options, and
// in which view.
func (m *Model) Reload() (view string, yes bool) { return m.view, m.reload }

// New returns the model; ctx cancels a running refresh when the screen closes.
func New(ctx context.Context, d Deps, view string) *Model {
	if _, ok := output.Views[view]; !ok {
		view = "all"
	}
	m := &Model{d: d, ctx: ctx, view: view, message: d.Message, starting: d.Start != nil, boxes: []box{
		{title: "Agents", sections: []string{output.SecAgents}, accent: colPurple, weight: 2},
		{title: "Ready to merge", sections: []string{output.SecReady}, accent: colGood, weight: 2},
		{title: "Pull requests", sections: []string{output.SecPRs}, accent: colRunning, weight: 3},
		{title: "Actions", sections: []string{output.SecActions}, accent: colOrange, weight: 2},
		{title: "Runners", sections: []string{output.SecRunners}, accent: colTeal, weight: 1},
		{title: "Release / deploy", sections: []string{output.SecDeploys}, accent: colPink, weight: 1},
		{title: "Worktrees", sections: []string{output.SecWorktrees}, accent: colTeal, weight: 4},
	}}
	m.visible = []int{0, 1, 2, 3, 4, 5, 6} // until the first View
	if view == "worktrees" {
		m.focus = worktreesBox
	}
	m.agents, m.hooks, m.agentsErr = d.Agents(d.Now())
	m.readLimits()
	return m
}

// readLimits reads the AI limits, at most every 30 seconds.
func (m *Model) readLimits() {
	if now := m.d.Now(); m.d.Limits != nil && now.Sub(m.limitsAt) >= 30*time.Second {
		m.limits, m.limitsAt = m.d.Limits(), now
	}
}

// readLeftovers counts the leftovers, at most every minute.
func (m *Model) readLeftovers() {
	now := m.d.Now()
	if m.d.Leftovers == nil || m.leftoversBusy || now.Sub(m.leftoversAt) < time.Minute {
		return
	}
	m.leftoversAt = now
	if m.d.Send == nil { // tests: in place
		m.leftovers = m.d.Leftovers()
		return
	}
	m.leftoversBusy = true // the count takes a moment: in the background
	read, send := m.d.Leftovers, m.d.Send
	go func() { send(leftoversMsg(read())) }()
}

// leftoversMsg is the answer of the background count.
type leftoversMsg model.Leftovers

// Init starts the first refresh and the 2-second tick.
func (m *Model) Init() tea.Cmd {
	if m.starting {
		return tea.Batch(m.start(), tick(), nextGlyphs(), m.scanIfDue())
	}
	return tea.Batch(m.start(), tick(), m.scanIfDue())
}

// scanIfDue measures the worktrees when their view is open and the last scan is
// missing or old; never at every refresh.
func (m *Model) scanIfDue() tea.Cmd {
	if m.view != "worktrees" || m.wtScanning || m.wt != nil && m.d.Now().Sub(m.wtAt) < rescanEvery {
		return nil
	}
	return m.scan()
}

// scan runs a worktrees scan in the background unless one is running.
func (m *Model) scan() tea.Cmd {
	if m.wtScanning || m.d.Worktrees == nil {
		return nil
	}
	m.wtScanning, m.wtStep = true, worktrees.Progress{}
	ctx, scan, send := m.ctx, m.d.Worktrees, m.d.Send
	return func() tea.Msg {
		return wtDoneMsg(scan(ctx, func(p worktrees.Progress) { send(wtStepMsg(p)) }))
	}
}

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
	case leftoversMsg:
		m.leftovers, m.leftoversBusy = model.Leftovers(msg), false
	case tickMsg:
		before := m.agents
		m.agents, m.hooks, m.agentsErr = m.d.Agents(m.d.Now())
		m.readLimits()
		m.readLeftovers()
		cmds := []tea.Cmd{tick(), m.notify(before), m.scanIfDue()}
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
	case glyphMsg:
		if !m.starting {
			return m, nil // nothing left to animate
		}
		m.frame++
		if m.settled() > len(logo[0]) { // it has come to rest
			return m, nil
		}
		return m, nextGlyphs()
	case wtStepMsg:
		if m.wtScanning {
			m.wtStep = worktrees.Progress(msg)
		}
	case wtDoneMsg:
		m.wtScanning, m.wtStep = false, worktrees.Progress{}
		if m.ctx.Err() == nil { // a cancelled scan is incomplete
			m.wt, m.wtAt = []model.Worktree(msg), m.d.Now()
			if m.wt == nil {
				m.wt = []model.Worktree{}
			}
		}
	case openedMsg:
		if msg.err != nil {
			m.message = output.Sanitize(msg.err.Error())
		}
	case resultMsg:
		m.refreshing, m.partial, m.refreshErr = false, nil, msg.err
		if !m.loaded {
			m.loaded, m.loadedAt = true, m.frame
		}
		if msg.err == "" {
			m.snap, m.refreshedAt = msg.snap, m.d.Now()
		}
		m.next = m.d.Now().Add(m.d.Interval())
	}
	return m, nil
}

func (m *Model) key(k tea.KeyMsg) tea.Cmd {
	if m.starting && k.String() != "q" && k.Type != tea.KeyCtrlC {
		m.starting = false
		if k.String() != "o" { // the settings it shows can be changed at once
			return nil
		}
	}
	if m.options != nil {
		return m.optionsKey(k)
	}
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
	m.message = ""
	b := &m.boxes[m.focus]
	b.touched = true
	if k.Type == tea.KeyRunes && len(k.Runes) == 1 && k.Runes[0] >= '1' && int(k.Runes[0]-'1') < len(output.ViewNames) {
		m.view = output.ViewNames[k.Runes[0]-'1']
		m.resetOffsets()
		if m.view == "worktrees" { // Enter goes straight to the folders
			m.focus = worktreesBox
		}
		return m.scanIfDue() // otherwise the focus moves to a visible box in View
	}
	switch k.String() {
	case "q", "ctrl+c":
		return tea.Quit
	case "r":
		if m.view == "worktrees" {
			return tea.Batch(m.start(), m.scan())
		}
		return m.start()
	case "tab":
		m.moveFocus(1)
	case "shift+tab":
		m.moveFocus(-1)
	case "enter":
		return m.open()
	case "down", "j":
		b.move(b.cursor + 1)
	case "up", "k":
		b.move(b.cursor - 1)
	case "pgdown":
		b.move(b.cursor + 10)
	case "pgup":
		b.move(b.cursor - 10)
	case "g", "home":
		b.move(0)
	case "G", "end":
		b.move(len(b.rows) - 1)
	case "/":
		m.filtering = true
	case "esc":
		m.filter = ""
		m.resetOffsets()
	case "?":
		m.help = !m.help
	case "o":
		m.openOptions()
	}
	return nil
}

// move puts the cursor on a row, within the rows last drawn.
func (b *box) move(to int) { b.cursor, b.key = max(min(to, len(b.rows)-1), 0), "" }

// open opens what the cursor is on: a GitHub page or the terminal of an agent.
func (m *Model) open() tea.Cmd {
	b := m.boxes[m.focus]
	if b.cursor >= len(b.rows) || b.rows[b.cursor].Key == "" {
		m.message = "nothing to open on this line"
		return nil
	}
	row := b.rows[b.cursor]
	if row.Section == output.SecWorktrees {
		open := m.d.OpenDir
		return func() tea.Msg { return openedMsg{open(row.Key)} }
	}
	if row.Section != output.SecAgents {
		open := m.d.OpenURL
		return func() tea.Msg { return openedMsg{open(row.Key)} }
	}
	for _, a := range m.agents {
		if a.ID == row.Key {
			focus := m.d.Focus
			return func() tea.Msg { return openedMsg{focus(a.PID)} }
		}
	}
	return nil
}

// notify tells about the agents that started waiting for a permission or an answer since the
// last tick. The sessions already waiting when kiu starts are on screen.
func (m *Model) notify(before []model.Agent) tea.Cmd {
	if m.d.Notify == nil {
		return nil
	}
	waiting := func(a model.Agent) bool { return output.Waiting(a.State) && !a.Stale && !a.Disconnected }
	told := map[string]time.Time{}
	for _, a := range before {
		if waiting(a) {
			told[a.ID] = a.AskedAt
		}
	}
	var cmds []tea.Cmd
	send := m.d.Notify
	for _, r := range output.Rows(model.Snapshot{Agents: m.agents}, m.d.Now()) {
		for _, a := range m.agents {
			if r.Section != output.SecAgents || r.Key != a.ID || !waiting(a) {
				continue
			}
			if at, ok := told[a.ID]; !ok || !at.Equal(a.AskedAt) {
				title, text := "kiu: "+r.Ref, strings.TrimPrefix(r.Title, "— ")
				cmds = append(cmds, func() tea.Msg { return openedMsg{send(title, text)} })
			}
		}
	}
	return tea.Batch(cmds...)
}

// moveFocus moves to the next or previous box on screen.
func (m *Model) moveFocus(step int) {
	if len(m.visible) == 0 {
		return
	}
	at := 0
	for i, b := range m.visible {
		if b == m.focus {
			at = i
		}
	}
	m.focus = m.visible[(at+step+len(m.visible))%len(m.visible)]
	m.boxes[m.focus].touched = true // its row is highlighted now: Enter must open that one
}

func (m *Model) resetOffsets() {
	for i := range m.boxes {
		m.boxes[i].offset, m.boxes[i].cursor, m.boxes[i].key, m.boxes[i].touched = 0, 0, "", false
	}
}

// Palette: GitHub Primer colours, readable on light and dark backgrounds.
var (
	colAlert   = lipgloss.AdaptiveColor{Light: "#cf222e", Dark: "#f85149"}
	colWarn    = lipgloss.AdaptiveColor{Light: "#9a6700", Dark: "#d29922"}
	colGood    = lipgloss.AdaptiveColor{Light: "#1a7f37", Dark: "#3fb950"}
	colRunning = lipgloss.AdaptiveColor{Light: "#0969da", Dark: "#58a6ff"}
	colDim     = lipgloss.AdaptiveColor{Light: "#59636e", Dark: "#9198a1"}
	colPurple  = lipgloss.AdaptiveColor{Light: "#8250df", Dark: "#bc8cff"}
	colOrange  = lipgloss.AdaptiveColor{Light: "#bc4c00", Dark: "#f0883e"}
	colTeal    = lipgloss.AdaptiveColor{Light: "#1b7c83", Dark: "#39c5cf"}
	colPink    = lipgloss.AdaptiveColor{Light: "#bf3989", Dark: "#f778ba"}
	colOnTitle = lipgloss.AdaptiveColor{Light: "#ffffff", Dark: "#0d1117"} // text on an accent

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
	if m.starting {
		return m.startView(w, h)
	}
	if m.options != nil {
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, m.options.view(min(w, 96), h))
	}

	s := m.snap
	// Nothing read yet, or the first refresh failed. No repositories after a good
	// read is a complete answer, not loading.
	loading := len(m.snap.Repos) == 0 &&
		!slices.ContainsFunc(m.snap.Owners, func(o model.Owner) bool { return !o.Status.LastGood.IsZero() })
	if m.partial != nil && loading { // later refreshes keep the complete data until the new one is
		s = *m.partial
	}
	s.Agents, s.Hooks, s.AgentsError = m.agents, m.hooks, m.agentsErr
	if m.view == "worktrees" {
		// The last complete scan; the first one fills in as it goes.
		s.Worktrees, s.WorktreesPartial = m.wt, false
		if m.wt == nil {
			s.Worktrees, s.WorktreesPartial = m.wtStep.Partial, true
		}
	}
	now := m.d.Now()
	rows := output.Rows(s, now)
	if m.refreshErr != "" {
		rows = append([]output.Row{{Section: output.SecNotice, Tone: output.Alert, Title: output.Sanitize(m.refreshErr)}}, rows...)
	}
	filled := map[string]bool{} // before the filter, so that typing does not hide boxes
	if loading {                // not known yet: keep their place
		filled[output.SecRunners], filled[output.SecDeploys] = true, true
	}
	for _, r := range rows {
		filled[r.Section] = true
	}
	if m.filter != "" {
		f := strings.ToLower(m.filter)
		kept := rows[:0:0]
		for _, r := range rows {
			if r.Section == output.SecNotice ||
				strings.Contains(strings.ToLower(r.Status+" "+r.Ref+" "+r.Title+" "+r.Reason+" "+r.Where), f) {
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	content := make([][]output.Row, len(m.boxes))
	var notices []output.Row
	for _, r := range rows {
		if r.Section == output.SecNotice {
			notices = append(notices, r)
			continue
		}
		for i, b := range m.boxes {
			for _, sec := range b.sections {
				if r.Section == sec {
					content[i] = append(content[i], r)
				}
			}
		}
	}

	// Fixed parts: header, AI limits, notices (at most 2 lines), help.
	top := []string{m.header(s, now, w)}
	if ai := output.Limits(m.limits, now, w); len(ai) > 0 {
		line := ""
		for _, sp := range ai {
			line += lipgloss.NewStyle().Foreground(toneColor[sp.Tone]).Bold(sp.Tone != output.Dim).Render(sp.Text)
		}
		top = append(top, ansi.Truncate(line, w, "…"))
	}
	if lo := output.LeftoversLine(m.leftovers); len(lo) > 0 {
		top = append(top, lipgloss.NewStyle().Foreground(toneColor[lo[0].Tone]).Bold(true).Render(ansi.Truncate(lo[0].Text, w, "…")))
	}
	for i, n := range notices {
		if i == 2 {
			break
		}
		top = append(top, paintCells(n, output.FormatCells([]output.Row{n}, w)[0]))
	}
	help := m.helpLine(w)
	bodyH := h - len(top) - lipgloss.Height(help)
	if bodyH < minBox && m.help { // the full help gives way to the boxes
		help = strings.Split(help, "\n")[lipgloss.Height(help)-1]
		bodyH = h - len(top) - 1
	}
	for bodyH < minBox && len(top) > 1 { // then the notices, last first
		top = top[:len(top)-1]
		bodyH++
	}
	if bodyH < minBox {
		return strings.Join(append(top[:1], ansi.Truncate("terminal too small", w, "…")), "\n")
	}

	layout := m.layout(w, filled)
	m.visible = m.visible[:0]
	for _, line := range layout {
		m.visible = append(m.visible, line...)
	}
	if !contains(m.visible, m.focus) {
		m.focus = m.visible[0]
	}

	if len(layout)*minBox > bodyH {
		// Not every box fits even at its minimum: show the focused one, under
		// the agents box when there is room for both, since agents stay in sight.
		layout = [][]int{{m.focus}}
		if m.view == "all" && m.focus != 0 && bodyH >= 2*minBox {
			layout = [][]int{{0}, {m.focus}}
		}
	}
	heights := m.heights(layout, bodyH)

	out := top
	for i, line := range layout {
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

// layout returns the rows of boxes for the current view and width. The
// runners and release/deploy boxes are left out when they have nothing to show.
func (m *Model) layout(w int, filled map[string]bool) [][]int {
	var layout [][]int
	switch m.view {
	case "prs":
		layout = [][]int{{1}, {2}}
	case "agents":
		layout = [][]int{{0}}
	case "ci":
		layout = [][]int{{3}, {4, 5}}
	case "worktrees":
		layout = [][]int{{worktreesBox}}
	default:
		layout = [][]int{{0, 1}, {2}, {3, 4, 5}}
	}
	if w < wideMin { // narrow: every box on its own row
		var flat [][]int
		for _, line := range layout {
			for _, b := range line {
				flat = append(flat, []int{b})
			}
		}
		layout = flat
	}
	var out [][]int
	for _, line := range layout {
		var kept []int
		for _, b := range line {
			if (b == 4 || b == 5) && !filled[m.boxes[b].sections[0]] { // runners, release/deploy
				continue
			}
			kept = append(kept, b)
		}
		if len(kept) > 0 {
			out = append(out, kept)
		}
	}
	return out
}

func contains(list []int, x int) bool {
	for _, v := range list {
		if v == x {
			return true
		}
	}
	return false
}

// heights shares total among the rows of boxes by weight. It ignores how many
// lines the boxes hold, so that they keep their size when the data changes. The
// caller checks that len(layout)*minBox <= total.
func (m *Model) heights(layout [][]int, total int) []int {
	weights := make([]int, len(layout))
	sum, heaviest := 0, 0
	for i, line := range layout {
		for _, b := range line {
			weights[i] = max(weights[i], m.boxes[b].weight)
		}
		sum += weights[i]
		if weights[i] > weights[heaviest] {
			heaviest = i
		}
	}
	out := make([]int, len(layout))
	spare := total - len(layout)*minBox
	left := spare
	for i, w := range weights {
		out[i] = minBox + spare*w/sum
		left -= spare * w / sum
	}
	out[heaviest] += left
	return out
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

// progressText says how far the running refresh is, or "".
func (m *Model) progressText() string {
	switch {
	case m.wtScanning && m.view == "worktrees" && m.wtStep.Total > 0:
		return fmt.Sprintf("measuring %d/%d copies", m.wtStep.Done, m.wtStep.Total)
	case m.wtScanning && m.view == "worktrees":
		return "looking for worktrees"
	case m.refreshing && m.progress.Stage == "owners":
		return fmt.Sprintf("reading pull requests %d/%d", m.progress.Done, m.progress.Total)
	case m.refreshing && m.progress.Stage == "repositories":
		return fmt.Sprintf("reading Actions %d/%d", m.progress.Done, m.progress.Total)
	}
	return ""
}

// header shows the totals on the left and quota and refresh state on the
// right. When the line is too narrow it drops, in order: the quota, the long
// labels, the refresh state.
func (m *Model) header(s model.Snapshot, now time.Time, w int) string {
	sum := output.Summarise(s)
	state := ""
	switch {
	case m.progressText() != "":
		state = m.progressText()
	case m.refreshing:
		state = "refreshing…"
	case !m.refreshedAt.IsZero():
		state = "refreshed " + ago(now.Sub(m.refreshedAt)) + " ago"
	}
	long := []string{"agents waiting", "ready to merge", "blocked", "running"}
	short := []string{"waiting", "ready", "blocked", "running"}
	quota := output.Quota(s)
	for _, try := range []struct {
		labels []string
		right  string
	}{
		{long, strings.TrimPrefix(quota+" · "+state, " · ")},
		{long, state},
		{short, state},
		{short, ""},
	} {
		left := bold.Render("kiu") + "  " + strings.Join([]string{
			count(sum.Waiting, try.labels[0], colAlert),
			count(sum.Ready, try.labels[1], colGood),
			count(sum.Blocked, try.labels[2], colWarn),
			count(sum.Running, try.labels[3], colRunning),
		}, "  ")
		right := strings.TrimSuffix(try.right, " · ")
		gap := w - lipgloss.Width(left) - lipgloss.Width(right)
		if gap >= 2 {
			return left + strings.Repeat(" ", gap) + lipgloss.NewStyle().Foreground(colDim).Render(right)
		}
	}
	return ansi.Truncate(fmt.Sprintf("kiu %d/%d/%d/%d", sum.Waiting, sum.Ready, sum.Blocked, sum.Running), w, "…")
}

func count(n int, label string, c lipgloss.TerminalColor) string {
	st := lipgloss.NewStyle().Foreground(colDim)
	if n > 0 {
		st = lipgloss.NewStyle().Foreground(c).Bold(true)
	}
	return st.Render(fmt.Sprintf("%d %s", n, label))
}

// helpLine shows the views (the current one highlighted) and the keys.
func (m *Model) helpLine(w int) string {
	dim := lipgloss.NewStyle().Foreground(colDim)
	if m.filtering {
		return ansi.Truncate("filter: "+m.filter+"▌   enter keep · esc clear", w, "…")
	}
	if m.message != "" && !m.help {
		return ansi.Truncate(m.message, w, "…")
	}
	var tabs []string
	for i, v := range output.ViewNames {
		label := fmt.Sprintf(" %d %s ", i+1, v)
		if v == m.view {
			tabs = append(tabs, lipgloss.NewStyle().Bold(true).Reverse(true).Render(label))
		} else {
			tabs = append(tabs, dim.Render(label))
		}
	}
	keys := "q quit · r refresh · tab box · ↑↓ move · enter open · / filter · o options · ? help"
	if m.filter != "" {
		keys = "filter: " + m.filter + " (esc clears) · " + keys
	}
	line := strings.Join(tabs, "") + "  " + dim.Render(keys)
	if lipgloss.Width(line) > w {
		line = ansi.Truncate(line, w, "…")
	}
	if !m.help {
		return line
	}
	full := []string{
		"1 2 3 4 5  view: all, agents, CI, pull requests, worktrees (also: kiu prs, kiu worktrees, ...)",
		"q, ctrl+c  quit · r refresh now · tab / shift+tab next / previous box",
		"enter      open the page on GitHub, the terminal of the agent, or the folder",
		"↑ ↓ j k    move · PgUp PgDn page · g G top / bottom · / filter (enter keeps, esc clears)",
		"o          options: what to watch, approvals, notifications, refresh",
		"colours    green ready · amber blocked · red failing · blue running · grey low priority",
		"release / deploy shows the last run of the workflow that deploys; set it in the options",
		"worktrees  measured in the background when the view opens, again with r or after 10 minutes",
	}
	for i := range full {
		full[i] = dim.Render(ansi.Truncate(full[i], w, "…"))
	}
	return strings.Join(append(full, line), "\n")
}

// box draws one panel of exactly w × h cells, the title in the top border
// and the scroll position in the bottom one.
func (m *Model) box(i int, rows []output.Row, w, h int) string {
	b := &m.boxes[i]
	inner := max(h-2, 0)
	b.rows = rows
	// The cursor stays on its row once the user has pressed a key in this box, and always on a
	// copy, so that Enter never opens what was not highlighted; untouched, it stays at the top.
	if (b.touched || i == worktreesBox) && b.key != "" {
		if at := slices.IndexFunc(rows, func(r output.Row) bool { return r.Key == b.key }); at >= 0 {
			b.cursor = at
		}
	}
	b.cursor = max(min(b.cursor, len(rows)-1), 0)
	if b.cursor < len(rows) {
		b.key = rows[b.cursor].Key
	}
	b.offset = min(max(b.offset, b.cursor-inner+1, 0), b.cursor, max(len(rows)-inner, 0))
	visible := rows[b.offset:min(b.offset+inner, len(rows))]

	focused := i == m.focus
	border := lipgloss.NewStyle().Foreground(b.accent)
	if !focused {
		border = border.Faint(true)
	}
	edge := border.Render("│")
	textW := max(w-4, 1)
	var body []string
	for j, cells := range output.FormatCells(visible, textW) {
		mark := " "
		if focused && b.offset+j == b.cursor && b.key != "" {
			mark = lipgloss.NewStyle().Foreground(b.accent).Bold(true).Render("›")
		}
		body = append(body, edge+mark+paintCells(visible[j], cells)+" "+edge)
	}
	blank := edge + strings.Repeat(" ", max(w-2, 0)) + edge
	for len(body) < inner {
		body = append(body, blank)
	}

	items := 0
	for _, r := range rows {
		if r.Status != "" || r.Ref != "" { // notes are not counted
			items++
		}
	}
	count := fmt.Sprint(items)
	if n := output.PRCount(rows); n != "" {
		count = n
	}
	if n := output.WorktreeCount(rows); n != "" {
		count = n
	}
	title := ansi.Truncate(fmt.Sprintf(" %s %s ", b.title, count), max(w-4, 0), "…")
	titleStyle := lipgloss.NewStyle().Foreground(b.accent).Bold(true)
	if focused {
		titleStyle = lipgloss.NewStyle().Background(b.accent).Foreground(colOnTitle).Bold(true)
	}
	top := border.Render("╭─") + titleStyle.Render(title) +
		border.Render(strings.Repeat("─", max(w-3-ansi.StringWidth(title), 0))+"╮")
	pos := ""
	if len(rows) > inner && inner > 0 {
		pos = fmt.Sprintf(" %d–%d of %d ", b.offset+1, b.offset+len(visible), len(rows))
	}
	fill := max(w-3-ansi.StringWidth(pos), 0)
	bottom := border.Render("╰"+strings.Repeat("─", fill)) + lipgloss.NewStyle().Foreground(b.accent).Render(pos) + border.Render("─╯")
	if pos == "" {
		bottom = border.Render("╰" + strings.Repeat("─", max(w-2, 0)) + "╯")
	}
	return strings.Join(append(append([]string{top}, body...), bottom), "\n")
}

// paintCells colours a formatted row so the eye finds the state: the status
// word (bold) and the reason in the tone's colour, the reference bold, the
// age and the folder dimmed, the title plain. Dimmed rows are dimmed whole.
func paintCells(r output.Row, cells []output.Cell) string {
	tone, hasTone := toneColor[r.Tone]
	dim := lipgloss.NewStyle().Foreground(colDim)
	parts := make([]string, len(cells))
	for i, c := range cells {
		st := lipgloss.NewStyle()
		switch {
		case r.Tone == output.Dim:
			st = dim
		case c.Kind == output.KStatus && hasTone:
			st = st.Foreground(tone).Bold(true)
		case (c.Kind == output.KReason || c.Kind == output.KNote || (c.Kind == output.KTitle && r.Section == output.SecAgents)) && hasTone:
			if r.Tone == output.Alert { // a permission request is the strongest signal on screen
				st = st.Bold(true)
			}
			st = st.Foreground(tone)
		case c.Kind == output.KRef || c.Kind == output.KSize:
			st = st.Bold(true)
		case c.Kind == output.KAge || c.Kind == output.KWhere:
			st = dim
		}
		parts[i] = st.Render(c.Text)
	}
	return strings.Join(parts, "  ")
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
