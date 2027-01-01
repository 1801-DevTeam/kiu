package screen

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/1801-DevTeam/kiu/internal/approval"
	"github.com/1801-DevTeam/kiu/internal/github"
	"github.com/1801-DevTeam/kiu/internal/model"
	"github.com/1801-DevTeam/kiu/internal/worktrees"
)

var t0 = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

func init() { lipgloss.SetColorProfile(termenv.Ascii) } // NO_COLOR: words carry the meaning

func snap(prs int) model.Snapshot {
	r := model.Repo{FullName: "acme/api", DefaultBranch: "main", PRStatus: model.Status{LastGood: t0},
		Actions: model.Status{LastGood: t0},
		Runs:    []model.Run{{Workflow: "CI", Branch: "main", Status: "in_progress", StartedAt: t0.Add(-53 * time.Minute)}},
		Deploys: []model.Deploy{{Branch: "main", State: approval.DeployGreen, Status: model.Status{LastGood: t0}, UpdatedAt: t0.Add(-time.Hour)}}}
	r.PullRequests = append(r.PullRequests, model.PullRequest{Repo: "acme/api", Number: 1, Title: "Ship the login page", Ready: true, UpdatedAt: t0})
	for i := range prs {
		r.PullRequests = append(r.PullRequests, model.PullRequest{Repo: "acme/api", Number: 100 + i,
			Title: "A blocked change with a rather long title that must be cut " + strings.Repeat("and keeps going ", 10), NotReadyBecause: []string{"mergeable CONFLICTING", "checks failed"}, UpdatedAt: t0})
	}
	return model.Snapshot{GeneratedAt: t0, Repos: []model.Repo{r},
		Runners: []model.Runners{{Scope: "acme", Status: model.Status{LastGood: t0}, Runners: []model.Runner{{Name: "r1", Online: true}}}}}
}

type fake struct {
	mu       sync.Mutex
	calls    int
	sent     []tea.Msg
	snap     model.Snapshot
	release  chan struct{} // when set, Refresh waits for it
	panicMsg string
	agents   []model.Agent
	opened   []string
	notified []string
}

func (f *fake) deps() Deps {
	return Deps{
		Refresh: func(ctx context.Context, progress func(github.Progress)) model.Snapshot {
			f.mu.Lock()
			f.calls++
			f.mu.Unlock()
			if f.panicMsg != "" {
				panic(f.panicMsg)
			}
			if f.release != nil {
				<-f.release
			}
			return f.snap
		},
		Interval: func() time.Duration { return time.Minute },
		Agents: func(time.Time) ([]model.Agent, model.Hooks, string) {
			if f.agents != nil {
				return f.agents, model.HooksSeen, ""
			}
			return []model.Agent{{Agent: "claude", Project: "api", State: "needs_permission", Tool: "Bash", UpdatedAt: t0}}, model.HooksSeen, ""
		},
		Now:     func() time.Time { return t0 },
		OpenURL: func(u string) error { f.opened = append(f.opened, u); return nil },
		Focus: func(pid int) error {
			f.opened = append(f.opened, fmt.Sprint(pid))
			return errors.New("no such terminal")
		},
		Notify: func(title, text string) error { f.notified = append(f.notified, title+" | "+text); return nil },
		Send:   func(m tea.Msg) { f.mu.Lock(); f.sent = append(f.sent, m); f.mu.Unlock() },
	}
}

func newModel(t *testing.T, f *fake, w, h int) *Model {
	t.Helper()
	m := New(context.Background(), f.deps(), "all")
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

// refresh runs the command start() returned and feeds the result back.
func refresh(m *Model, cmd tea.Cmd) {
	if cmd != nil {
		m.Update(cmd())
	}
}

func key(s string) tea.KeyMsg {
	switch s {
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "ctrl+c":
		return tea.KeyMsg{Type: tea.KeyCtrlC}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestViewFitsExactly(t *testing.T) {
	for _, size := range [][2]int{{160, 40}, {120, 30}, {100, 24}, {80, 24}, {60, 40}, {40, 10}} {
		f := &fake{snap: snap(30)}
		m := newModel(t, f, size[0], size[1])
		refresh(m, m.start())
		lines := strings.Split(m.View(), "\n")
		if len(lines) != size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%v: line %d is %d cells: %q", size, i, w, l)
			}
		}
	}
}

func TestViewContent(t *testing.T) {
	f := &fake{snap: snap(3)}
	m := newModel(t, f, 140, 40)
	refresh(m, m.start())
	v := m.View()
	for _, want := range []string{
		"1 agents waiting", "1 ready to merge", "3 blocked", "1 running",
		"╭─ Agents 1 ", "╭─ Ready to merge 1 ", "╭─ Pull requests 3 ", "╭─ Actions 1 ", "╭─ Runners 1 ", "╭─ Release / deploy 1 ",
		"Claude · api  — waiting for your approval: Bash", "ready  acme/api#1", "failing  acme/api#100", "conflicts",
		"running  acme/api  CI · main", "q quit",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "CI failed") {
		t.Error("only one reason per PR")
	}
	if !strings.Contains(v, "…") {
		t.Error("long titles must be cut with …")
	}
}

func TestNarrowStacksAndTooSmall(t *testing.T) {
	f := &fake{snap: snap(2)}
	m := newModel(t, f, 80, 60)
	refresh(m, m.start())
	v := m.View()
	// Stacked: Agents and Ready to merge are not on the same line.
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "Agents") && strings.Contains(l, "Ready to merge") {
			t.Errorf("narrow layout must stack: %q", l)
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 39, Height: 30})
	if !strings.Contains(m.View(), "terminal too small") {
		t.Error("too small not shown")
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 9})
	if !strings.Contains(m.View(), "terminal too small") {
		t.Error("too small (height) not shown")
	}
}

func TestKeys(t *testing.T) {
	f := &fake{snap: snap(40)}
	m := newModel(t, f, 120, 30)
	refresh(m, m.start())

	if !isQuit(func() tea.Cmd { _, c := m.Update(key("q")); return c }()) {
		t.Error("q must quit")
	}
	if !isQuit(func() tea.Cmd { _, c := m.Update(key("ctrl+c")); return c }()) {
		t.Error("ctrl+c must quit")
	}
	m.Update(key("x")) // ignored

	m.Update(key("tab"))
	m.Update(key("tab"))
	if m.focus != 2 {
		t.Fatalf("focus = %d", m.focus)
	}
	m.View()
	m.Update(key("down"))
	m.Update(key("j"))
	m.View()
	if m.boxes[2].cursor != 2 {
		t.Errorf("cursor = %d", m.boxes[2].cursor)
	}
	m.Update(key("G"))
	v := m.View()
	if m.boxes[2].offset == 0 || !strings.Contains(v, "of 40") {
		t.Errorf("G must scroll to the end, offset %d", m.boxes[2].offset)
	}
	m.Update(key("g"))
	m.View()
	if m.boxes[2].offset != 0 {
		t.Error("g must go to the top")
	}

	// Filter.
	m.Update(key("/"))
	for _, r := range "#105" {
		m.Update(key(string(r)))
	}
	m.Update(key("enter"))
	v = m.View()
	if !strings.Contains(v, "acme/api#105") || strings.Contains(v, "acme/api#104") || !strings.Contains(v, "filter: #105") {
		t.Errorf("filter not applied:\n%s", v)
	}
	if !isQuit(func() tea.Cmd { _, c := m.Update(key("q")); return c }()) {
		t.Error("q quits after the filter is kept")
	}
	m.Update(key("esc"))
	if strings.Contains(m.View(), "filter:") {
		t.Error("esc must clear the filter")
	}

	m.Update(key("?"))
	if !strings.Contains(m.View(), "PgUp PgDn page") {
		t.Error("? must show the full help")
	}
}

func TestRefreshInBackground(t *testing.T) {
	f := &fake{snap: snap(1), release: make(chan struct{})}
	m := newModel(t, f, 120, 30)
	cmd := m.start()
	done := make(chan tea.Msg)
	go func() { done <- cmd() }()

	// While the refresh is running, keys still work and r starts nothing new.
	if _, c := m.Update(key("r")); c != nil {
		t.Error("second r during a refresh must not start another")
	}
	m.Update(key("tab"))
	if m.focus != 1 || !strings.Contains(m.View(), "refreshing") {
		t.Error("keys must work during a refresh")
	}
	// A partial snapshot is shown while reading.
	part := snap(1)
	part.Partial = true
	m.Update(progressMsg{Stage: "repositories", Done: 2, Total: 5, Partial: &part})
	if v := m.View(); !strings.Contains(v, "checking") || !strings.Contains(v, "reading Actions 2/5") {
		t.Errorf("partial view:\n%s", v)
	}

	close(f.release)
	m.Update(<-done)
	if f.calls != 1 || m.refreshing || !strings.Contains(m.View(), "refreshed 0s ago") {
		t.Errorf("calls %d refreshing %v", f.calls, m.refreshing)
	}

	// The next refresh starts on a tick once the interval has passed.
	m.next = t0.Add(-time.Second)
	_, c := m.Update(tickMsg(t0))
	if c == nil || !m.refreshing {
		t.Error("tick after the interval must start a refresh")
	}
}

func TestPanickingRefreshKeepsData(t *testing.T) {
	f := &fake{snap: snap(1)}
	m := newModel(t, f, 120, 30)
	refresh(m, m.start())
	f.panicMsg = "boom"
	refresh(m, m.start())
	v := m.View()
	if !strings.Contains(v, "refresh failed: boom") || !strings.Contains(v, "acme/api#1") {
		t.Errorf("panic must keep data and show the error:\n%s", v)
	}
	if m.refreshing {
		t.Error("refresh flag left on")
	}
}

func TestProgressAfterResultIgnored(t *testing.T) {
	f := &fake{snap: snap(1)}
	m := newModel(t, f, 120, 30)
	refresh(m, m.start())
	part := snap(1)
	part.Partial = true
	m.Update(progressMsg{Stage: "repositories", Partial: &part})
	if strings.Contains(m.View(), "checking") {
		t.Error("a late progress message must not replace complete data")
	}
}

// boxTops returns the lines where a box starts or ends.
func boxTops(v string) string {
	var out []string
	for i, l := range strings.Split(v, "\n") {
		if strings.ContainsAny(l, "╭╰") {
			out = append(out, fmt.Sprint(i))
		}
	}
	return strings.Join(out, " ")
}

// runCmd executes a command, batches included, and feeds the messages back.
func runCmd(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			runCmd(m, c)
		}
		return
	}
	m.Update(msg)
}

func TestEnterOpens(t *testing.T) {
	sn := snap(3)
	for i := range sn.Repos[0].PullRequests {
		p := &sn.Repos[0].PullRequests[i]
		p.URL = fmt.Sprintf("https://github.com/acme/api/pull/%d", p.Number)
	}
	f := &fake{snap: sn, agents: []model.Agent{{Agent: "claude", ID: "aaaa1111", Project: "api", State: "working", PID: 42, UpdatedAt: t0}}}
	m := newModel(t, f, 140, 40)
	refresh(m, m.start())
	m.View()
	runCmd(m, m.key(key("enter"))) // the agent
	if v := m.View(); !strings.Contains(v, "no such terminal") {
		t.Errorf("the reason must be shown:\n%s", v)
	}
	m.focus = 2
	m.Update(key("down"))
	m.View()
	// A pull request that appears above must not move the cursor to another one.
	sn.Repos[0].PullRequests = slices.Insert(slices.Clone(sn.Repos[0].PullRequests), 1,
		model.PullRequest{Repo: "acme/api", Number: 99, URL: "https://github.com/acme/api/pull/99", UpdatedAt: t0, NotReadyBecause: []string{"draft"}})
	m.Update(resultMsg{snap: sn})
	if v := m.View(); !strings.Contains(v, "›failing  acme/api#101") {
		t.Errorf("cursor:\n%s", v)
	}
	runCmd(m, m.key(key("enter")))
	m.focus = 4 // runners have no page
	m.View()
	runCmd(m, m.key(key("enter")))
	if got, want := strings.Join(f.opened, " "), "42 https://github.com/acme/api/pull/101"; got != want {
		t.Errorf("opened %q, want %q", got, want)
	}
	if v := m.View(); !strings.Contains(v, "nothing to open") {
		t.Errorf("runners:\n%s", v)
	}
}

func TestNotifyOncePerRequest(t *testing.T) {
	agent := func(id, state string) model.Agent {
		return model.Agent{Agent: "claude", ID: id, Title: "Billing " + id, State: state, Tool: "Bash", UpdatedAt: t0}
	}
	f := &fake{snap: snap(1), agents: []model.Agent{agent("a", "needs_permission"), agent("b", "working")}}
	m := newModel(t, f, 140, 40)
	refresh(m, m.start())
	step := func(list ...model.Agent) {
		before := m.agents
		m.agents = list
		runCmd(m, m.notify(before))
	}
	gone := agent("c", "needs_permission")
	gone.Disconnected = true
	step(agent("a", "needs_permission"), agent("b", "needs_permission"), gone) // only b is new
	step(agent("a", "needs_permission"), agent("b", "needs_permission"))       // nothing new
	if got := strings.Join(f.notified, "; "); got != "kiu: Billing b | waiting for your approval: Bash" {
		t.Errorf("notified %q", got)
	}
	again := agent("b", "needs_permission") // granted, and a new request within the same tick
	again.AskedAt = t0.Add(time.Second)
	step(agent("a", "needs_permission"), again)
	if len(f.notified) != 2 {
		t.Errorf("a new request must be notified: %q", f.notified)
	}
}

func TestBoxesKeepTheirSize(t *testing.T) {
	for _, size := range [][2]int{{140, 40}, {80, 40}, {80, 19}} {
		f := &fake{snap: snap(1)}
		m := newModel(t, f, size[0], size[1])
		first := boxTops(m.View())
		m.Update(resultMsg{snap: model.Snapshot{GeneratedAt: t0}}) // GitHub could not be read
		if got := boxTops(m.View()); got != first {
			t.Errorf("%v: a failed first refresh moved the boxes: %s, want %s", size, got, first)
		}
		refresh(m, m.start())
		want, body := boxTops(m.View()), strings.SplitN(m.View(), "\n", 2)[1]
		if first != want {
			t.Errorf("%v: the first refresh moved the boxes: %s, want %s", size, want, first)
		}

		// Later refreshes show the complete data until the new one is ready.
		m.start()
		part := model.Snapshot{GeneratedAt: t0, Partial: true}
		m.Update(progressMsg{Stage: "owners", Done: 1, Total: 2, Partial: &part})
		if got := strings.SplitN(m.View(), "\n", 2)[1]; got != body {
			t.Errorf("%v: the boxes changed during a refresh:\n%s", size, got)
		}
		m.Update(resultMsg{snap: snap(60)})
		if got := boxTops(m.View()); got != want {
			t.Errorf("%v: more rows moved the boxes: %s, want %s", size, got, want)
		}
		m.filter = "nothing matches this"
		if got := boxTops(m.View()); got != want {
			t.Errorf("%v: the filter moved the boxes: %s, want %s", size, got, want)
		}
	}
}

func TestNoRepositoriesIsCompleteData(t *testing.T) {
	f := &fake{snap: model.Snapshot{GeneratedAt: t0, Owners: []model.Owner{{Login: "acme", Status: model.Status{LastGood: t0}}}}}
	m := newModel(t, f, 140, 40)
	refresh(m, m.start())
	if v := m.View(); strings.Contains(v, "Runners") || strings.Contains(v, "Release / deploy") {
		t.Errorf("empty boxes must go once GitHub was read:\n%s", v)
	}
}

func TestViewKeys(t *testing.T) {
	f := &fake{snap: snap(2)}
	m := newModel(t, f, 140, 40)
	refresh(m, m.start())
	for key_, want := range map[string][]string{
		"2": {"Agents"},
		"3": {"Actions", "Runners", "Release / deploy"},
		"4": {"Ready to merge", "Pull requests"},
		"5": {"Worktrees"},
		"1": {"Agents", "Ready to merge", "Pull requests", "Actions", "Runners", "Release / deploy"},
	} {
		m.Update(key(key_))
		v := m.View()
		for _, title := range []string{"Agents", "Ready to merge", "Pull requests", "Actions", "Runners", "Release / deploy", "Worktrees"} {
			if strings.Contains(v, "╭─ "+title+" ") != slices.Contains(want, title) {
				t.Errorf("view %s, box %s:\n%s", key_, title, v)
			}
		}
		if key_ == "4" { // ready to merge takes the whole width
			for _, l := range strings.Split(v, "\n") {
				if strings.Contains(l, "╭─ Ready to merge") && strings.Count(l, "╭") != 1 {
					t.Errorf("ready to merge shares its row:\n%s", v)
				}
			}
		}
		// tab only visits boxes on screen
		for range 8 {
			m.Update(key("tab"))
			if !slices.Contains(m.visible, m.focus) {
				t.Errorf("view %s: focus %d not visible", key_, m.focus)
			}
		}
	}
}

func TestNoDeployBoxWhenNothingTracked(t *testing.T) {
	sn := snap(1)
	sn.Repos[0].Deploys = nil
	f := &fake{snap: sn}
	m := newModel(t, f, 140, 40)
	refresh(m, m.start())
	if strings.Contains(m.View(), "Release / deploy") {
		t.Error("the release/deploy box must be hidden when empty")
	}
}

func TestSmallScreenShowsAgentsAndFocusedBox(t *testing.T) {
	f := &fake{snap: snap(5)}
	m := newModel(t, f, 80, 19) // narrow: 6 stacked boxes need 18 rows plus header and help
	refresh(m, m.start())
	m.focus = 5
	v := m.View()
	lines := strings.Split(v, "\n")
	if len(lines) != 19 || !strings.Contains(v, "Release / deploy") || !strings.Contains(v, "Agents 1") || strings.Contains(v, "Actions") {
		t.Errorf("want the agents box and the focused box:\n%s", v)
	}
	m.Update(key("?"))
	m.refreshErr = "GitHub: the GitHub CLI (gh) was not found"
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	v = m.View()
	if n := len(strings.Split(v, "\n")); n != 10 || !strings.Contains(v, "╭─") || strings.Contains(v, "too small") {
		t.Errorf("40x10 with help and an error must still show a box:\n%s", v)
	}
}

func TestHeaderKeepsStateWhenNarrow(t *testing.T) {
	f := &fake{snap: snap(1)}
	m := newModel(t, f, 80, 30)
	refresh(m, m.start())
	m.snap.RateLimit = model.RateLimit{Remaining: 4000, Limit: 5000, GraphQLRemaining: 4900, GraphQLLimit: 5000}
	head := strings.Split(m.View(), "\n")[0]
	if !strings.Contains(head, "refreshed") || !strings.Contains(head, "1 running") {
		t.Errorf("header at 80 columns: %q", head)
	}
}

func TestNoRunnersBoxWithoutSelfHosted(t *testing.T) {
	sn := snap(1)
	sn.Runners = []model.Runners{{Scope: "acme", Status: model.Status{LastGood: t0}, NoAccess: true}}
	f := &fake{snap: sn}
	m := newModel(t, f, 140, 40)
	refresh(m, m.start())
	if v := m.View(); strings.Contains(v, "Runners") || !strings.Contains(v, "Actions") {
		t.Errorf("runners box must be hidden without self-hosted runners:\n%s", v)
	}
}

func TestWorktreesView(t *testing.T) {
	f := &fake{snap: snap(1)}
	clock := t0
	scans := 0
	var opened []string
	d := f.deps()
	d.Now = func() time.Time { return clock }
	d.Worktrees = func(ctx context.Context, progress func(worktrees.Progress)) []model.Worktree {
		scans++
		list := []model.Worktree{{Path: "/w/api-fix", Repo: "acme/api", Group: "g", Linked: true, Branch: "fix", Bytes: -1}}
		progress(worktrees.Progress{Total: 1, Partial: slices.Clone(list)})
		list[0].Bytes, list[0].Inspected, list[0].Changes = 5e6, true, 3
		return list
	}
	d.OpenDir = func(p string) error { opened = append(opened, p); return nil }
	m := New(context.Background(), d, "all")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	refresh(m, m.start())
	if cmd := m.scanIfDue(); cmd != nil || scans != 0 {
		t.Fatal("the disk is read only for the worktrees view")
	}

	cmd := m.key(key("5"))
	if cmd == nil || m.view != "worktrees" {
		t.Fatalf("key 5: view %s, scan %v", m.view, cmd != nil)
	}
	done := cmd()
	for _, msg := range f.sent { // the progress, as Program.Send would deliver it
		m.Update(msg)
	}
	if v := m.View(); !strings.Contains(v, "measuring 0/1 copies") || !strings.Contains(v, "checking") {
		t.Errorf("while measuring:\n%s", v)
	}
	m.Update(done)
	v := m.View()
	for _, want := range []string{"╭─ Worktrees 1 · 5.0 MB ", "unpublished", "3 changes"} {
		if !strings.Contains(v, want) {
			t.Errorf("worktrees view lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "╭─ Agents") {
		t.Errorf("the agents box is not in this view:\n%s", v)
	}
	if lines := strings.Split(v, "\n"); len(lines) != 30 {
		t.Errorf("%d lines", len(lines))
	}

	// Enter shows the folder: the worktrees box has the focus in its view.
	if m.focus != worktreesBox {
		t.Errorf("focus = %d", m.focus)
	}
	if cmd := m.open(); cmd != nil {
		m.Update(cmd())
	}
	if !slices.Equal(opened, []string{"/w/api-fix"}) {
		t.Errorf("opened %q", opened)
	}

	// Ticks do not read the disk again until 10 minutes have passed; r does.
	clock = t0.Add(9 * time.Minute)
	if m.scanIfDue() != nil {
		t.Error("rescanned too soon")
	}
	if cmd := m.key(key("r")); cmd == nil || !m.wtScanning {
		t.Error("r rescans in the worktrees view")
	}
	m.Update(wtDoneMsg(nil))
	clock = clock.Add(11 * time.Minute)
	if m.scanIfDue() == nil {
		t.Error("no rescan after 10 minutes in the view")
	}
}

// The count of leftovers is read in the background, once a minute, and shown under the header;
// with none, nothing is shown.
func TestLeftoversShownAndCounted(t *testing.T) {
	f := &fake{snap: snap(1)}
	calls := 0
	d := f.deps()
	d.Leftovers = func() model.Leftovers { calls++; return model.Leftovers{Count: 3, CPU: 5.5, MemMB: 1200} }
	m := New(context.Background(), d, "all")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	refresh(m, m.start())
	m.Update(tickMsg{})
	deadline := time.Now().Add(2 * time.Second)
	for {
		f.mu.Lock()
		var got tea.Msg
		for _, s := range f.sent {
			if _, ok := s.(leftoversMsg); ok {
				got = s
			}
		}
		f.mu.Unlock()
		if got != nil {
			m.Update(got)
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no answer")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if v := m.View(); !strings.Contains(v, "leftovers 3 · 5.5 cpu · 1.2 GB") || len(strings.Split(v, "\n")) != 30 {
		t.Errorf("not shown, or the screen does not fit:\n%s", v)
	}
	m.Update(tickMsg{}) // the same minute: not asked again
	if calls != 1 {
		t.Errorf("asked %d times", calls)
	}
	m.Update(leftoversMsg(model.Leftovers{}))
	if strings.Contains(m.View(), "leftovers") {
		t.Error("none: nothing shown")
	}
}

// When a more urgent agent appears above it, the cursor stays on the agent it was on.
func TestAgentCursorFollowsTheRow(t *testing.T) {
	ag := func(id, project, state string) model.Agent {
		return model.Agent{Agent: "claude", ID: id, Project: project, State: state, UpdatedAt: t0}
	}
	f := &fake{snap: snap(0), agents: []model.Agent{ag("a1", "one", "needs_answer"), ag("b2", "two", "working"), ag("c3", "three", "working")}}
	m := newModel(t, f, 140, 40)
	refresh(m, m.start())
	m.View()
	m.Update(key("down"))
	m.Update(key("down"))
	m.View()
	if m.boxes[0].key != "b2" { // one waits, then three and two at work, by name
		t.Fatalf("cursor on %q", m.boxes[0].key)
	}
	f.agents = append([]model.Agent{ag("d4", "four", "needs_permission")}, f.agents...)
	m.Update(tickMsg(t0))
	m.View()
	if m.boxes[0].key != "b2" || m.boxes[0].cursor != 3 {
		t.Errorf("cursor %d on %q, want 3 on b2", m.boxes[0].cursor, m.boxes[0].key)
	}
}

// Reaching a box with tab highlights its row, so the cursor follows it like after a key.
func TestTabMakesTheNewBoxFollowItsRow(t *testing.T) {
	m := newModel(t, &fake{snap: snap(0)}, 140, 40)
	refresh(m, m.start())
	m.View()
	from := m.focus
	m.Update(key("tab"))
	if m.focus == from || !m.boxes[m.focus].touched {
		t.Errorf("focus %d -> %d, touched %v", from, m.focus, m.boxes[m.focus].touched)
	}
}

// Untouched, the cursor stays at the top; once the user has pressed a key in the box it follows
// its row, and Enter opens what was highlighted at that moment.
func TestCursorAtTopFollowsOnlyAfterAKey(t *testing.T) {
	ag := func(id, project, state string) model.Agent {
		return model.Agent{Agent: "claude", ID: id, Project: project, State: state, UpdatedAt: t0}
	}
	for _, pressed := range []bool{false, true} {
		f := &fake{snap: snap(0), agents: []model.Agent{ag("a1", "one", "needs_answer"), ag("b2", "two", "working")}}
		m := newModel(t, f, 140, 40)
		refresh(m, m.start())
		m.View()
		if pressed {
			m.Update(key("down"))
			m.Update(key("k")) // back to the first row
			m.View()
		}
		f.agents = append([]model.Agent{ag("d4", "four", "needs_permission")}, f.agents...)
		m.Update(tickMsg(t0))
		m.View()
		want := "d4" // untouched: the top row, now the new one
		if pressed {
			want = "a1"
		}
		if m.boxes[0].key != want {
			t.Errorf("pressed %v: cursor on %q, want %q", pressed, m.boxes[0].key, want)
		}
	}
}
