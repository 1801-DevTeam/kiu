package output

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1801-DevTeam/kiu/internal/approval"
	"github.com/1801-DevTeam/kiu/internal/model"
	"github.com/charmbracelet/x/ansi"
)

func TestSanitize(t *testing.T) {
	cases := map[string]string{
		"plain":                          "plain",
		"red \x1b[31mtext\x1b[0m":        "red text",
		"title \x1b]0;pwned\x07after":    "title after",
		"osc \x1b]8;;http://x\x1b\\link": "osc link",
		"line\nbreak\ttab\rcr":           "line break tab cr",
		"bell\x07 nul\x00 del\x7f":       "bell nul del",
		"c1 \u009b31m":                   "c1 31m",
		"bidi \u202eevil\u202c":          "bidi evil",
		"unicode ok: è 日本 ✓":             "unicode ok: è 日本 ✓",
		"trailing esc \x1b":              "trailing esc ",
		"two-char \x1bc reset":           "two-char  reset",
	}
	for in, want := range cases {
		if got := Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

var now = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

func snapshot() model.Snapshot {
	return model.Snapshot{
		GeneratedAt: now,
		Agents: []model.Agent{{Agent: "claude", Project: "api\x1b]0;x\x07-server", State: "needs_permission",
			Text: "needs permission: Bash", Tool: "Bash", UpdatedAt: now.Add(-4 * time.Minute)}},
		RateLimit: model.RateLimit{Remaining: 4000, Limit: 5000},
		Owners:    []model.Owner{{Login: "acme", IsOrg: true, Status: model.Status{LastGood: now}, Notice: "showing 30 of 57 repositories"}},
		Repos: []model.Repo{{
			FullName: "acme/api", DefaultBranch: "main",
			PRStatus: model.Status{LastGood: now},
			PullRequests: []model.PullRequest{
				{Repo: "acme/api", Number: 104, Title: "Add \x1b[2Jlogin", Ready: true, Checks: approval.ChecksGreen,
					Approval: approval.Approved, Mergeable: "MERGEABLE", UpdatedAt: now.Add(-time.Hour)},
				{Repo: "acme/api", Number: 105, Title: "Refactor", Checks: approval.ChecksPending, Approval: approval.Stale,
					Mergeable: "MERGEABLE", NotReadyBecause: []string{"checks pending", "approval stale"}, UpdatedAt: now.Add(-3 * time.Hour)},
			},
			Actions: model.Status{Error: "workflow runs: HTTP 500", LastGood: now.Add(-10 * time.Minute)},
			Runs:    []model.Run{{Workflow: "CI", Branch: "main", Status: "in_progress", StartedAt: now.Add(-52 * time.Minute)}},
			Deploys: []model.Deploy{{Branch: "main", State: approval.DeployGreen, Status: model.Status{LastGood: now}, UpdatedAt: now.Add(-2 * time.Hour)}},
		}},
		Runners: []model.Runners{
			{Scope: "acme", Status: model.Status{LastGood: now}, Runners: []model.Runner{{Name: "r1", Online: true}, {Name: "r2", Online: true, Busy: true}, {Name: "r3"}}},
			{Scope: "other", Status: model.Status{LastGood: now}, NoAccess: true},
		},
	}
}

func TestText(t *testing.T) {
	var b bytes.Buffer
	s := snapshot()
	s.Owners = append(s.Owners, model.Owner{Login: "other", Status: model.Status{LastGood: now}}) // two owners: full names
	if err := Text(&b, s, 0, "all"); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"kiu — 1 agents waiting · 1 ready to merge · 1 blocked · 1 running · quota 4000/5000",
		"AGENTS\n  Claude · api-server  — waiting for your approval: Bash  4m\n",
		"READY TO MERGE\n  ready  acme/api#104  Add login  1h\n",
		"blocked  acme/api#105  Refactor  approval outdated  3h",
		"PULL REQUESTS\n  acme: showing 30 of 57 repositories\n",
		"acme: showing 30 of 57 repositories",
		"stale    acme/api  error: workflow runs: HTTP 500 (data from 10m ago)",
		"running  acme/api  CI · main ",
		"idle     acme  r1",
		"busy     acme  r2",
		"offline  acme  r3",
		"RELEASE / DEPLOY\n  deployed  api  2h",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, bad := range []string{"no access", "approval stale", "mergeable", "not_configured", "checks pending"} {
		if strings.Contains(out, bad) {
			t.Errorf("output contains internal term %q", bad)
		}
	}
	if strings.ContainsRune(out, 0x1b) {
		t.Error("escape character reached the output")
	}
}

func TestReasonPriority(t *testing.T) {
	// Each cause alone, then paired with every less important one: the first wins.
	for i, c := range causes {
		if r, st, _ := Reason([]string{concrete(c.cause)}); r != c.reason || st != c.status {
			t.Errorf("%s alone -> %s/%s", c.cause, r, st)
		}
		for _, later := range causes[i+1:] {
			if r, _, _ := Reason([]string{concrete(later.cause), concrete(c.cause)}); r != c.reason {
				t.Errorf("%s + %s -> %s, want %s", c.cause, later.cause, r, c.reason)
			}
		}
	}
	if r, st, _ := Reason([]string{"something new\x1b[31m"}); r != "something new" || st != "blocked" {
		t.Errorf("unknown cause -> %q %s", r, st)
	}
	if r, _, _ := Reason([]string{"mergeable UNKNOWN"}); r != "merge state unknown" {
		t.Errorf("UNKNOWN -> %s", r)
	}
}

func concrete(cause string) string { return strings.Replace(cause, "*", "UNKNOWN", 1) }

func TestDependabotGroupedLast(t *testing.T) {
	s := snapshot()
	r := &s.Repos[0]
	for i := range 12 {
		r.PullRequests = append(r.PullRequests, model.PullRequest{Repo: "acme/api", Number: 200 + i, Author: "dependabot",
			Title: "Bump x", Ready: i < 3, NotReadyBecause: []string{"checks pending"}})
	}
	rows := Rows(s, now)
	var prs []Row
	for _, x := range rows {
		if x.Section == SecPRs {
			prs = append(prs, x)
		}
	}
	last := prs[len(prs)-1]
	if last.Title != "12 Dependabot PRs" || last.Reason != "3 ready" || last.Ref != "api" || last.PRs != 12 {
		t.Errorf("last PR row = %+v", last)
	}
	// The header tells the real number: one other PR, notes not counted.
	if got, want := PRCount(prs), "13 PRs in 2 rows"; got != want {
		t.Errorf("PRCount = %q, want %q", got, want)
	}
	var b strings.Builder
	if err := Text(&b, s, 0, "prs"); err != nil || !strings.Contains(b.String(), "PULL REQUESTS · "+PRCount(prs)) {
		t.Errorf("text header without the count (%v):\n%s", err, b.String())
	}
	for _, x := range rows {
		if strings.Contains(x.Title, "Bump x") {
			t.Errorf("Dependabot PR listed: %+v", x)
		}
	}
	if sum := Summarise(s); sum.Ready != 1 || sum.Blocked != 1 {
		t.Errorf("Dependabot counted in summary: %+v", sum)
	}
}

func TestDependabotNoCI(t *testing.T) {
	line := func(why ...[]string) string { // the reason, and amber when some have no CI
		s := snapshot()
		s.Repos[0].PullRequests = nil
		for i, w := range why {
			s.Repos[0].PullRequests = append(s.Repos[0].PullRequests, model.PullRequest{Repo: "acme/api",
				Number: 300 + i, Author: "dependabot", Ready: w == nil, NotReadyBecause: w})
		}
		for _, x := range Rows(s, now) {
			if x.Status == "updates" {
				if (x.Tone == Warn) != strings.Contains(x.Reason, "no CI") {
					return "wrong tone: " + x.Reason
				}
				return x.Reason
			}
		}
		return "no line"
	}
	none := []string{"checks none", "approval none"}
	if got := line(none, none); got != "no CI" {
		t.Errorf("all without CI -> %q", got)
	}
	if got := line(nil, none, []string{"checks pending"}); got != "1 ready · 1 no CI" {
		t.Errorf("mixed -> %q", got)
	}
	if got := line([]string{"checks pending"}); got != "" {
		t.Errorf("with CI -> %q", got)
	}
}

func TestAgentAnswerAndBackground(t *testing.T) {
	s := model.Snapshot{GeneratedAt: now, Agents: []model.Agent{
		{Agent: "claude", ID: "a1", Project: "api", State: "needs_answer", UpdatedAt: now},
		{Agent: "claude", ID: "b1", Project: "web", State: "background", UpdatedAt: now},
	}}
	got := map[string]Row{}
	for _, r := range Rows(s, now) {
		if r.Section == SecAgents {
			got[r.Key] = r
		}
	}
	if r := got["a1"]; r.Title != "— waiting for your answer" || r.Tone != Alert {
		t.Errorf("question: %+v", r)
	}
	if r := got["b1"]; r.Title != "— working in background" || r.Tone != Running {
		t.Errorf("background: %+v", r)
	}
	if sum := Summarise(s); sum.Waiting != 1 {
		t.Errorf("a question must count as waiting: %+v", sum)
	}
}

func TestEmptyStates(t *testing.T) {
	rows := Rows(model.Snapshot{GeneratedAt: now}, now)
	var agents bool
	for _, r := range rows {
		agents = agents || (r.Section == SecAgents && strings.Contains(r.Title, "run: kiu hook install"))
		if r.Section == SecDeploys {
			t.Errorf("release/deploy must be left out when nothing is tracked: %+v", r)
		}
	}
	if !agents {
		t.Errorf("missing agents hint: %+v", rows)
	}
}

func TestDraftNotRepeated(t *testing.T) {
	s := snapshot()
	s.Repos[0].PullRequests[1].NotReadyBecause = []string{"draft", "approval none"}
	for _, r := range Rows(s, now) {
		if r.Ref == "api#105" && (r.Status != "draft" || r.Reason != "") {
			t.Errorf("draft row = %+v", r)
		}
	}
}

func TestViews(t *testing.T) {
	for view, want := range map[string][]string{
		"prs":       {"READY TO MERGE", "PULL REQUESTS"},
		"agents":    {"AGENTS"},
		"ci":        {"ACTIONS", "RUNNERS", "RELEASE / DEPLOY"},
		"worktrees": {},
	} {
		var b bytes.Buffer
		Text(&b, snapshot(), 0, view)
		out := b.String()
		for _, sec := range []string{"AGENTS", "READY TO MERGE", "PULL REQUESTS", "ACTIONS", "RUNNERS", "RELEASE / DEPLOY"} {
			if strings.Contains(out, "\n"+sec+"\n") != slices.Contains(want, sec) {
				t.Errorf("view %s, section %s:\n%s", view, sec, out)
			}
		}
	}
}

func TestTextWidth(t *testing.T) {
	s := snapshot()
	s.RateLimit.GraphQLLimit, s.RateLimit.GraphQLRemaining = 5000, 4900
	var b bytes.Buffer
	Text(&b, s, 0, "all")
	for _, width := range []int{80, 12, 2, 1} {
		b.Reset()
		Text(&b, s, width, "all")
		for _, l := range strings.Split(strings.TrimRight(b.String(), "\n"), "\n") {
			if w := ansi.StringWidth(l); w > width {
				t.Errorf("width %d: line of %d cells: %q", width, w, l)
			}
		}
	}
	b.Reset()
	Text(&b, s, 80, "all")
	if !strings.Contains(b.String(), "\nquota 4000/5000") {
		t.Errorf("quota should move to its own line:\n%s", b.String())
	}
}

func TestFormatWidth(t *testing.T) {
	rows := []Row{
		{Status: "ready", Ref: "acme/api#1", Title: "A very long title that will not fit in the space left", Age: "1h"},
		{Status: "blocked", Ref: "acme/api#22", Title: "日本語のタイトルはとても長いです", Reason: "CI running", Age: "3d"},
	}
	for _, w := range []int{30, 45, 60} {
		for _, line := range Format(rows, w) {
			if got := ansi.StringWidth(line); got != w {
				t.Errorf("width %d: line %q is %d cells", w, line, got)
			}
		}
	}
	lines := Format(rows, 60)
	if !strings.Contains(lines[0], "…") || !strings.HasPrefix(lines[1], "blocked  acme/api#22") {
		t.Errorf("columns: %q", lines)
	}
	if !strings.HasSuffix(lines[0], " 1h") || !strings.HasSuffix(lines[1], " 3d") { // same width, so aligned
		t.Errorf("ages not aligned: %q", lines)
	}
}

func TestJSONEscapes(t *testing.T) {
	var b bytes.Buffer
	if err := JSON(&b, snapshot()); err != nil {
		t.Fatal(err)
	}
	if bytes.ContainsRune(b.Bytes(), 0x1b) || !strings.Contains(b.String(), `\u001b[2J`) {
		t.Error("JSON must escape control characters")
	}
	var back model.Snapshot
	if err := json.Unmarshal(b.Bytes(), &back); err != nil || back.Repos[0].PullRequests[0].Number != 104 {
		t.Errorf("round trip: %v", err)
	}
}

func TestAge(t *testing.T) {
	for d, want := range map[time.Duration]string{12 * time.Second: "12s", 4 * time.Minute: "4m", 3 * time.Hour: "3h", 72 * time.Hour: "3d"} {
		if got := age(now.Add(-d), now); got != want {
			t.Errorf("%s = %s, want %s", d, got, want)
		}
	}
}

func TestSingleOwnerShortNames(t *testing.T) {
	var b bytes.Buffer
	if err := Text(&b, snapshot(), 0, "all"); err != nil {
		t.Fatal(err)
	}
	if out := b.String(); !strings.Contains(out, "ready  api#104") || strings.Contains(out, "acme/api") {
		t.Errorf("single owner must drop the owner prefix:\n%s", out)
	}
}

func TestAgentRows(t *testing.T) {
	s := model.Snapshot{GeneratedAt: now, Hooks: model.HooksSeen, Agents: []model.Agent{
		{Agent: "claude", ID: "aaaa1111", Project: "atlas", State: "turn_finished", UpdatedAt: now.Add(-time.Minute)},
		{Agent: "codex", ID: "bbbb", Project: "qz", State: "turn_finished", UpdatedAt: now.Add(-2 * time.Minute)},
		{Agent: "claude", ID: "cccc2222", Project: "atlas", State: "working", UpdatedAt: now},
		{Agent: "claude", ID: "dddd", Project: "kiucli", State: "needs_permission", Tool: "Bash", UpdatedAt: now.Add(-time.Minute)},
		{Agent: "claude", ID: "eeee", Project: "old", State: "needs_permission", UpdatedAt: now.Add(-time.Hour), Stale: true},
		{Agent: "codex", ID: "ffff", Project: "older", State: "working", UpdatedAt: now.Add(-2 * time.Hour), Stale: true},
		{Agent: "codex", ID: "gggg", Project: strings.Repeat("x", 40), State: "turn_finished", UpdatedAt: now.Add(-time.Hour)},
	}}
	var got []string
	for _, r := range Rows(s, now) {
		if r.Section == SecAgents {
			got = append(got, r.Ref+" "+r.Title+" "+r.Age)
		}
	}
	want := []string{
		"Claude · kiucli — waiting for your approval: Bash 1m",
		"Claude · old — waiting for your approval (no recent activity) 1h",
		"Codex · older — working (no recent activity) 2h",
		"Claude · atlas (cccc) — working 0s",
		"Claude · atlas (aaaa) — finished, your turn 1m",
		"Codex · qz — finished, your turn 2m",
		"Codex · " + strings.Repeat("x", 23) + "… — finished, your turn 1h",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	empty := Rows(model.Snapshot{GeneratedAt: now, Hooks: model.HooksSeen}, now)
	if empty[0].Section != SecAgents || empty[0].Title != "no agent waiting" {
		t.Errorf("empty with hooks: %+v", empty[0])
	}
}

func TestDisconnectedAgent(t *testing.T) {
	s := model.Snapshot{GeneratedAt: now, Agents: []model.Agent{
		{Agent: "claude", ID: "aaaa", Project: "api", State: "needs_permission", Disconnected: true, UpdatedAt: now}}}
	if row := Rows(s, now)[0]; row.Title != "— disconnected" || Summarise(s).Waiting != 0 {
		t.Errorf("%+v, waiting %d", row, Summarise(s).Waiting)
	}
}

func TestAgentsOnlyInAllAndAgents(t *testing.T) {
	for _, v := range ViewNames {
		if slices.Contains(Views[v], SecAgents) != (v == "all" || v == "agents") {
			t.Errorf("view %s: agents %v", v, Views[v])
		}
	}
}

func TestNarrowAgentRowKeepsState(t *testing.T) {
	rows := []Row{{Section: SecAgents, Ref: "Claude · " + strings.Repeat("x", 23) + "… (abcd)", Title: "— waiting for your approval: Bash", Age: "4m"}}
	for _, w := range []int{60, 50, 36, 30, 20} {
		line := Format(rows, w)[0]
		if ansi.StringWidth(line) != w || !strings.Contains(line, "— waitin") {
			t.Errorf("width %d: %q", w, line)
		}
		if w >= 50 && !strings.HasSuffix(line, "4m") {
			t.Errorf("width %d lost the age: %q", w, line)
		}
	}
}

func titledSnapshot() model.Snapshot {
	long := "Migrazione fatturazione elettronica clienti 2027"
	return model.Snapshot{GeneratedAt: now, Hooks: model.HooksSeen, Agents: []model.Agent{
		{Agent: "claude", ID: "aaaa1111", Title: "Pro Quartzharbour", Project: "quartzharbour", State: "needs_permission", Tool: "Bash", UpdatedAt: now.Add(-time.Minute)},
		{Agent: "claude", ID: "bbbb2222", Title: long, Project: "release-roadmap", State: "turn_finished", UpdatedAt: now.Add(-5 * time.Hour)},
		{Agent: "claude", ID: "cccc3333", Title: long, Project: "release-roadmap", State: "turn_finished", UpdatedAt: now.Add(-2 * time.Hour)},
		{Agent: "codex", ID: "dddd4444", Project: "web-app", State: "turn_finished", UpdatedAt: now.Add(-time.Hour)},
		{Agent: "claude", ID: "eeee5555", Project: "kiucli", State: "working", UpdatedAt: now},
	}}
}

func TestAgentTitles(t *testing.T) {
	for _, width := range []int{0, 120, 80, 62, 58, 40} {
		var b strings.Builder
		if err := Text(&b, titledSnapshot(), width, "agents"); err != nil {
			t.Fatal(err)
		}
		out := b.String()
		_, body, _ := strings.Cut(out, "AGENTS\n")
		lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
		col := -1
		last := lines[0] // "Pro Quartzharbour": what waits is first
		for _, l := range lines {
			if width > 0 && ansi.StringWidth(l) > width {
				t.Errorf("%d: too wide: %q", width, l)
			}
			at := ansi.StringWidth(l[:strings.Index(l, " — ")])
			if col >= 0 && at != col {
				t.Errorf("%d: columns not aligned:\n%s", width, body)
			}
			col = at
		}
		for _, want := range []string{"(bbbb)", "(cccc)"} { // twins stay apart unless very narrow
			if width != 40 && !strings.Contains(out, want) {
				t.Errorf("%d: no %s:\n%s", width, want, out)
			}
		}
		if width == 0 && !strings.Contains(out, "Pro Quartzharbour ") || width >= 62 && !strings.Contains(last, "Claude") {
			t.Errorf("%d: name or agent missing:\n%s", width, out)
		}
		if width != 40 && !strings.Contains(last, "waiting for your approval: Bash") {
			t.Errorf("%d: the state must not be cut:\n%s", width, out)
		}
	}
}

func TestAgentTitleInJSONAndHookStates(t *testing.T) {
	var b strings.Builder
	if err := JSON(&b, titledSnapshot()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `"title": "Pro Quartzharbour"`) || strings.Count(b.String(), `"title"`) != 3 {
		t.Errorf("JSON:\n%s", b.String())
	}
	for h, want := range map[model.Hooks]string{
		model.HooksNone: "run: kiu hook install", model.HooksInstalled: "no event yet", model.HooksSeen: "no agent waiting",
	} {
		rows := Rows(model.Snapshot{GeneratedAt: now, Hooks: h}, now)
		if !slices.ContainsFunc(rows, func(r Row) bool { return r.Section == SecAgents && strings.Contains(r.Title, want) }) {
			t.Errorf("hooks %d: no %q in %+v", h, want, rows)
		}
	}
}

func TestNamesThatLookTheSameOnceCutGetTheirID(t *testing.T) {
	s := model.Snapshot{GeneratedAt: now, Hooks: model.HooksSeen, Agents: []model.Agent{
		{Agent: "claude", ID: "aaaa1111", Title: "Migrazione fatture clienti A", Project: "x", State: "turn_finished", UpdatedAt: now},
		{Agent: "claude", ID: "bbbb2222", Title: "Migrazione fatture clienti B", Project: "x", State: "turn_finished", UpdatedAt: now},
		{Agent: "claude", ID: "cccc3333", Title: "Other", Project: "x", State: "turn_finished", UpdatedAt: now},
	}}
	for width, want := range map[int]bool{0: false, 120: false, 54: true} {
		var b strings.Builder
		if err := Text(&b, s, width, "agents"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(b.String(), "(aaaa)") && strings.Contains(b.String(), "(bbbb)"); got != want || strings.Contains(b.String(), "(cccc)") {
			t.Errorf("%d:\n%s", width, b.String())
		}
	}
}

func TestLeftoversLine(t *testing.T) {
	if LeftoversLine(model.Leftovers{}) != nil {
		t.Error("none: nothing")
	}
	yellow := LeftoversLine(model.Leftovers{Count: 3, CPU: 0.5, MemMB: 1200})
	if len(yellow) != 1 || yellow[0].Tone != Warn || yellow[0].Text != "leftovers 3 · 0.5 cpu · 1.2 GB" {
		t.Errorf("%+v", yellow)
	}
	if red := LeftoversLine(model.Leftovers{Count: 3, CPU: 5.5, MemMB: 10}); red[0].Tone != Alert {
		t.Errorf("more than a processor: red: %+v", red)
	}
	if red := LeftoversLine(model.Leftovers{Count: 11, CPU: 0.1}); red[0].Tone != Alert {
		t.Errorf("more than ten: red: %+v", red)
	}
	var b strings.Builder
	Text(&b, model.Snapshot{Leftovers: model.Leftovers{Count: 2, CPU: 1.5, MemMB: 500}}, 0, "all")
	if !strings.Contains(b.String(), "leftovers 2 · 1.5 cpu · 500 MB") {
		t.Errorf("not in the text snapshot: %s", b.String())
	}
}
