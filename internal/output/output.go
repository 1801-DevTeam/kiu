// Package output prints a snapshot as plain text or JSON.
package output

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/1801-DevTeam/kiu/internal/model"
	"github.com/charmbracelet/x/ansi"
)

// JSON writes the snapshot as indented JSON. encoding/json escapes control
// characters, so text from GitHub cannot reach the terminal raw.
func JSON(w io.Writer, s model.Snapshot) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(s)
}

// Tone is how a row should stand out on the live screen.
type Tone int

const (
	Normal  Tone = iota
	Alert        // failing, needs permission, GitHub error
	Warn         // blocked, not refreshed
	Good         // ready, green
	Running      // in progress
	Dim          // stale, hints, grouped or low-priority items
)

// Section names, in screen and --once order.
const (
	SecNotice  = ""
	SecAgents  = "AGENTS"
	SecReady   = "READY TO MERGE"
	SecPRs     = "PULL REQUESTS"
	SecActions = "ACTIONS"
	SecRunners = "RUNNERS"
	SecDeploys = "RELEASE / DEPLOY"
	// SecWorktrees is only in its own view: it reads the disk, not GitHub.
	SecWorktrees = "WORKTREES"
)

// Views name the sections each view shows. "all" is the default.
var Views = map[string][]string{
	"all":       {SecNotice, SecAgents, SecReady, SecPRs, SecActions, SecRunners, SecDeploys},
	"agents":    {SecNotice, SecAgents}, // the agents are only here and in "all": the header counts who waits
	"ci":        {SecNotice, SecActions, SecRunners, SecDeploys},
	"prs":       {SecNotice, SecReady, SecPRs},
	"worktrees": {SecNotice, SecWorktrees},
}

// ViewNames lists the views in key order (1, 2, 3, 4, 5).
var ViewNames = []string{"all", "agents", "ci", "prs", "worktrees"}

// Row is one row of a section, already sanitised. Status, Ref, Reason and Age
// are aligned columns; Title takes the remaining width and is cut with "…".
// Where, dimmed at the end, is the first to give way.
type Row struct {
	Section string
	Status  string
	Tone    Tone
	Ref     string
	Title   string
	Reason  string
	Age     string
	ID      string    // short session id, added to Ref when names look the same
	Key     string    // what Enter opens: a GitHub address, or the session id of an agent
	Where   string    // "Claude · folder", for a session that has a name
	PRs     int       // pull requests the row stands for: 1, or more for a Dependabot line
	Size    string    // disk space, right-aligned before the age
	Bytes   int64     // the same as a number, for the total
	At      time.Time // when it happened, to order rows of the same kind; not shown
}

// Tally counts a section's rows that stand for pull requests and how many pull
// requests they hold, so a header can say "21 PRs in 10 rows".
func Tally(rows []Row) (lines, prs int) {
	for _, r := range rows {
		if r.PRs > 0 {
			lines++
			prs += r.PRs
		}
	}
	return lines, prs
}

// PRCount says how many pull requests a section holds when some rows group
// several ("21 PRs in 10 rows"), or "" when every row is one pull request.
func PRCount(rows []Row) string {
	lines, prs := Tally(rows)
	if prs == lines {
		return ""
	}
	return fmt.Sprintf("%d PRs in %d rows", prs, lines)
}

// Summary holds the counts shown in the header.
type Summary struct{ Waiting, Ready, Blocked, Running int }

// Summarise counts what the header shows.
func Summarise(s model.Snapshot) Summary {
	var sum Summary
	for _, r := range s.Repos {
		for _, p := range r.PullRequests {
			switch {
			case s.Partial || isDependabot(p.Author):
			case p.Ready:
				sum.Ready++
			default:
				sum.Blocked++
			}
		}
		for _, run := range r.Runs {
			if run.Status == "in_progress" {
				sum.Running++
			}
		}
	}
	for _, a := range s.Agents {
		if !a.Stale && !a.Disconnected && Waiting(a.State) {
			sum.Waiting++
		}
	}
	return sum
}

// Quota describes the GitHub quota and any back-off, or "".
func Quota(s model.Snapshot) string {
	var parts []string
	if s.RateLimit.Limit > 0 {
		parts = append(parts, fmt.Sprintf("quota %d/%d", s.RateLimit.Remaining, s.RateLimit.Limit))
	}
	if s.RateLimit.GraphQLLimit > 0 {
		parts = append(parts, fmt.Sprintf("GraphQL %d/%d", s.RateLimit.GraphQLRemaining, s.RateLimit.GraphQLLimit))
	}
	if now := s.GeneratedAt; now.Before(s.RateLimit.BackoffUntil) {
		b := "rate limited, next try in " + age(s.RateLimit.BackoffUntil, now)
		if !s.RateLimit.Reset.IsZero() {
			b += " (quota resets " + s.RateLimit.Reset.Local().Format("15:04") + ")"
		}
		parts = append(parts, b)
	}
	return strings.Join(parts, " · ")
}

// Text writes a plain-text snapshot: the header, then each section with its
// rows in aligned columns. width cuts titles to fit; 0 means no limit.
func Text(w io.Writer, s model.Snapshot, width int, view string) error {
	var b strings.Builder
	sum := Summarise(s)
	head := fmt.Sprintf("kiu — %d agents waiting · %d ready to merge · %d blocked · %d running",
		sum.Waiting, sum.Ready, sum.Blocked, sum.Running)
	if view == "worktrees" { // GitHub is not read for it
		head = fmt.Sprintf("kiu — %d agents waiting", sum.Waiting)
	} else if q := Quota(s); q != "" {
		if width > 0 && ansi.StringWidth(head+" · "+q) > width {
			head += "\n" + q // keep both readable instead of wrapping mid-word
		} else {
			head += " · " + q
		}
	}
	if width > 0 {
		lines := strings.Split(head, "\n")
		for i := range lines {
			lines[i] = ansi.Truncate(lines[i], width, "…")
		}
		head = strings.Join(lines, "\n")
	}
	if ai := Limits(s.AILimits, s.GeneratedAt, width); len(ai) > 0 {
		line := Plain(ai)
		if width > 0 {
			line = ansi.Truncate(line, width, "…")
		}
		head += "\n" + line
	}
	if lo := LeftoversLine(s.Leftovers); len(lo) > 0 {
		head += "\n" + Plain(lo)
	}
	b.WriteString(head + "\n")
	rows := Rows(s, s.GeneratedAt)
	sections, ok := Views[view]
	if !ok {
		sections = Views["all"]
	}
	for _, sec := range sections {
		var in []Row
		for _, r := range rows {
			if r.Section == sec {
				in = append(in, r)
			}
		}
		if len(in) == 0 {
			continue
		}
		indent := ""
		if sec != SecNotice {
			title := sec
			if n := PRCount(in); n != "" {
				title += " · " + n
			}
			if n := WorktreeCount(in); n != "" {
				title += " · " + n
			}
			if width > 0 {
				title = ansi.Truncate(title, width, "…")
			}
			b.WriteString("\n" + title + "\n")
			indent = "  "
		}
		inner := 0
		if width > 0 {
			if width <= len(indent) {
				indent = ""
			}
			inner = width - len(indent)
		}
		for _, line := range Format(in, inner) {
			b.WriteString(indent + strings.TrimRight(line, " ") + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Kind tells which column a cell is.
type Kind int

const (
	KStatus Kind = iota
	KRef
	KTitle
	KReason
	KAge
	KWhere
	KNote // a free-text row
	KSize
)

// Cell is one padded column of a formatted row; cells are joined by two spaces.
type Cell struct {
	Kind Kind
	Text string
}

// Line joins the cells of a row.
func Line(cells []Cell) string {
	parts := make([]string, len(cells))
	for i, c := range cells {
		parts[i] = c.Text
	}
	return strings.Join(parts, "  ")
}

// Format lays rows out in aligned columns. With width > 0 every line is
// exactly width cells and titles are cut with "…"; with 0 nothing is cut.
func Format(rows []Row, width int) []string {
	out := make([]string, 0, len(rows))
	for _, c := range FormatCells(rows, width) {
		out = append(out, Line(c))
	}
	return out
}

// FormatCells is Format, keeping the columns apart so they can be coloured.
// Sessions whose names look the same once cut to the width get their id.
func FormatCells(rows []Row, width int) [][]Cell {
	out := formatCells(rows, width)
	shown := func(i int) string {
		for _, c := range out[i] {
			if c.Kind == KRef {
				return c.Text
			}
		}
		return ""
	}
	same := map[string]int{}
	for i, r := range rows {
		if r.ID != "" {
			same[shown(i)]++
		}
	}
	twins := false
	rows = slices.Clone(rows)
	for i, r := range rows {
		if r.ID != "" && same[shown(i)] > 1 && !strings.HasSuffix(r.Ref, idMark(r.ID)) {
			rows[i].Ref += idMark(r.ID)
			twins = true
		}
	}
	if !twins {
		return out
	}
	return formatCells(rows, width)
}

func idMark(id string) string { return " (" + id + ")" }

func formatCells(rows []Row, width int) [][]Cell {
	var ws, wr, wn, wz, wa, wt, ww, wwMin int
	for _, r := range rows {
		if r.Status == "" && r.Ref == "" {
			continue
		}
		wt = max(wt, ansi.StringWidth(r.Title))
		ws = max(ws, ansi.StringWidth(r.Status))
		wr = max(wr, ansi.StringWidth(r.Ref))
		wn = max(wn, ansi.StringWidth(r.Reason))
		wa = max(wa, ansi.StringWidth(r.Age))
		wz = max(wz, ansi.StringWidth(r.Size))
		ww = max(ww, ansi.StringWidth(r.Where))
		wwMin = max(wwMin, ansi.StringWidth(whereText(r.Where, 1)))
	}
	if width > 0 && ww > 0 { // the folder goes first, then the agent's name
		room := width - ws - wr - wt - wn - wz - wa - 2*6
		ww = min(ww, max(room, wwMin))
		if width < 60 {
			ww = 0
		}
	}
	out := make([][]Cell, 0, len(rows))
	for _, r := range rows {
		if r.Status == "" && r.Ref == "" { // a note: free text, not columns
			line := r.Title
			if width > 0 {
				line = pad(ansi.Truncate(line, width, "…"), width)
			}
			out = append(out, []Cell{{KNote, line}})
			continue
		}
		var left, right []Cell
		if ws > 0 {
			left = append(left, Cell{KStatus, pad(r.Status, ws)})
		}
		if wr > 0 {
			left = append(left, Cell{KRef, pad(r.Ref, wr)})
		}
		if wn > 0 {
			right = append(right, Cell{KReason, pad(r.Reason, wn)})
		}
		if wz > 0 {
			right = append(right, Cell{KSize, padLeft(r.Size, wz)})
		}
		if wa > 0 {
			right = append(right, Cell{KAge, padLeft(r.Age, wa)})
		}
		if ww > 0 {
			right = append(right, Cell{KWhere, pad(whereText(r.Where, ww), ww)})
		}
		title := r.Title
		if width > 0 {
			roomFor := func() int { return width - cellsWidth(left) - cellsWidth(right) - 2*(len(left)+len(right)) }
			// Rows without a status word (agents) say what happens in the title:
			// the reference is cut so the title keeps 24 to 34 cells ("— waiting for
			// your approval: Bash"), the same on every row to keep the columns aligned.
			want := min(wt, max(24, min(34, width*3/5)))
			cutRef := func() {
				if room := roomFor(); ws == 0 && room < want && len(left) > 0 {
					last := &left[len(left)-1]
					keep := max(ansi.StringWidth(last.Text)-(want-room), 1)
					last.Text = pad(cutName(strings.TrimRight(last.Text, " "), keep), keep)
				}
			}
			cutRef()
			if roomFor() < 8 { // too narrow for columns: drop the right ones
				right = nil
				cutRef()
			}
			room := roomFor()
			title = pad(ansi.Truncate(title, max(room, 0), "…"), max(room, 0))
		} else if len(right) > 0 {
			title = pad(title, wt) // no width limit: align the right columns anyway
		}
		cells := append(left, Cell{KTitle, title})
		if wt == 0 && width == 0 { // no titles in this list: no empty column
			cells = left
		}
		cells = append(cells, right...)
		if width > 0 {
			cells = fitCells(cells, width)
		}
		out = append(out, cells)
	}
	return out
}

// whereText fits "Claude · folder" in w cells: the folder is cut, then dropped.
func whereText(where string, w int) string {
	agent, folder, ok := strings.Cut(where, " · ")
	if room := w - ansi.StringWidth(agent) - 3; ok && room >= 4 {
		return agent + " · " + ansi.Truncate(folder, room, "…")
	}
	return agent
}

var idSuffix = regexp.MustCompile(` \([0-9a-f]{4}\)$`)

// cutName cuts a session's name but keeps the id that tells it from its twin.
func cutName(s string, w int) string {
	id := idSuffix.FindString(s)
	if ansi.StringWidth(s) <= w || w < len(id)+4 {
		return ansi.Truncate(s, w, "…")
	}
	return ansi.Truncate(strings.TrimSuffix(s, id), w-len(id), "…") + id
}

func cellsWidth(cells []Cell) int {
	n := 0
	for _, c := range cells {
		n += ansi.StringWidth(c.Text)
	}
	return n
}

// fitCells cuts cells from the left so the joined line is exactly width cells.
func fitCells(cells []Cell, width int) []Cell {
	left := width
	var out []Cell
	for i, c := range cells {
		if i > 0 {
			if left < 2 {
				break
			}
			left -= 2
		}
		t := ansi.Truncate(c.Text, left, "")
		left -= ansi.StringWidth(t)
		out = append(out, Cell{c.Kind, t})
		if left <= 0 {
			break
		}
	}
	if left > 0 { // pad the last cell up to the width
		out[len(out)-1].Text += strings.Repeat(" ", left)
	}
	return out
}

func pad(s string, w int) string {
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

func padLeft(s string, w int) string {
	return strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)) + s
}

// isDependabot reports whether a pull request was opened by Dependabot.
func isDependabot(author string) bool {
	switch strings.ToLower(author) {
	case "dependabot", "dependabot[bot]", "app/dependabot":
		return true
	}
	return false
}

// causes maps the ready rule's not-ready causes to one plain reason and a
// status, most important first.
var causes = []struct {
	cause, reason, status string
	tone                  Tone
}{
	{"mergeable CONFLICTING", "conflicts", "failing", Alert},
	{"checks failed", "CI failed", "failing", Alert},
	{"approval changes_requested", "changes requested", "failing", Alert},
	{"github CHANGES_REQUESTED", "changes requested", "failing", Alert},
	{"base deploy failed", "deploy failed", "failing", Alert},
	{"draft", "draft", "draft", Dim},
	// No checks at all: the ready rule never passes, whatever the approval.
	{"checks none", "no CI", "blocked", Warn},
	{"approval none", "needs approval", "blocked", Warn},
	{"approval stale", "approval outdated", "blocked", Warn},
	{"github REVIEW_REQUIRED", "GitHub review required", "blocked", Warn},
	{"checks pending", "CI running", "blocked", Warn},
	{"base deploy running", "deploy running", "blocked", Warn},
	{"base deploy cancelled", "deploy cancelled", "blocked", Warn},
	{"base deploy none", "never deployed", "blocked", Warn},
	{"github BEHIND", "behind base branch", "blocked", Warn},
	{"github BLOCKED", "blocked by GitHub rules", "blocked", Warn},
	{"merge state UNKNOWN", "merge state unknown", "blocked", Warn},
	{"mergeable *", "merge state unknown", "blocked", Warn},
	{"checks unknown", "CI unknown", "blocked", Warn},
	{"approval unknown", "approval unknown", "blocked", Warn},
	{"base deploy unknown", "deploy unknown", "blocked", Warn},
	{"data not refreshed", "data not refreshed", "blocked", Warn},
}

// Reason picks the single most important cause a PR is not ready.
func Reason(why []string) (reason, status string, tone Tone) {
	for _, c := range causes {
		for _, w := range why {
			if w == c.cause || (strings.HasSuffix(c.cause, " *") && strings.HasPrefix(w, strings.TrimSuffix(c.cause, "*"))) {
				return c.reason, c.status, c.tone
			}
		}
	}
	if len(why) > 0 { // a cause added to the rule later: shown as it is
		return Sanitize(why[0]), "blocked", Warn
	}
	return "", "blocked", Warn
}

// Rows builds the snapshot's rows, ordered by urgency. Every string that comes
// from GitHub or from agent hooks passes through Sanitize.
func Rows(s model.Snapshot, now time.Time) []Row {
	var out []Row
	// With a single owner, "owner/" adds nothing: show repository names alone.
	short := func(full string) string { return Sanitize(full) }
	if len(s.Owners) == 1 {
		prefix := strings.ToLower(s.Owners[0].Login) + "/"
		short = func(full string) string {
			if strings.HasPrefix(strings.ToLower(full), prefix) {
				full = full[len(prefix):]
			}
			return Sanitize(full)
		}
	}
	note := func(sec string, tone Tone, text string) {
		out = append(out, Row{Section: sec, Tone: tone, Title: text})
	}
	if s.GitHubError != "" {
		note(SecNotice, Alert, "GitHub: "+Sanitize(s.GitHubError))
	}

	// Agents.
	out = append(out, agentRows(s, now)...)

	// Pull requests.
	for _, o := range s.Owners {
		if line := statusLine(o.Status, now); line != "" {
			out = append(out, Row{Section: SecPRs, Status: "stale", Tone: Warn, Ref: Sanitize(o.Login), Title: line})
		}
		if o.Notice != "" {
			note(SecPRs, Dim, Sanitize(o.Login)+": "+o.Notice)
		}
	}
	var bots []Row
	for _, r := range s.Repos {
		repo := short(r.FullName)
		if line := statusLine(r.PRStatus, now); line != "" && len(r.PullRequests) > 0 {
			out = append(out, Row{Section: SecPRs, Status: "stale", Tone: Warn, Ref: repo, Title: line})
		}
		count, ready, noCI := 0, 0, 0
		for _, p := range r.PullRequests {
			if isDependabot(p.Author) {
				count++
				if p.Ready && !s.Partial {
					ready++
				}
				if slices.Contains(p.NotReadyBecause, "checks none") {
					noCI++
				}
				continue
			}
			row := Row{Section: SecPRs, Ref: fmt.Sprintf("%s#%d", short(p.Repo), p.Number),
				Title: Sanitize(p.Title), Age: age(p.UpdatedAt, now), Key: p.URL, PRs: 1, At: p.UpdatedAt}
			switch {
			case s.Partial:
				row.Status, row.Tone = "checking", Dim
			case p.Ready:
				row.Section, row.Status, row.Tone = SecReady, "ready", Good
			default:
				row.Reason, row.Status, row.Tone = Reason(p.NotReadyBecause)
				if row.Reason == row.Status { // "draft draft"
					row.Reason = ""
				}
			}
			out = append(out, row)
		}
		if count > 0 {
			bot := Row{Section: SecPRs, Status: "updates", Tone: Dim, Ref: repo, PRs: count,
				Title: fmt.Sprintf("%d Dependabot PR%s", count, plural(count)),
				Key:   "https://github.com/" + r.FullName + "/pulls/app%2Fdependabot"}
			var why []string
			if !s.Partial && ready > 0 {
				why = append(why, fmt.Sprintf("%d ready", ready))
			}
			switch {
			case s.Partial || noCI == 0:
			case noCI == count:
				why, bot.Tone = append(why, "no CI"), Warn // not low priority: they can never be ready
			default:
				why, bot.Tone = append(why, fmt.Sprintf("%d no CI", noCI)), Warn
			}
			bot.Reason = strings.Join(why, " · ")
			bots = append(bots, bot)
		}
		if r.PRNotice != "" {
			note(SecPRs, Dim, repo+": "+r.PRNotice+" open pull requests")
		}
	}
	// Dependabot last, one row per repository, so it does not bury the rest.
	out = append(out, bots...)
	if !s.Partial && s.GitHubError == "" && !slices.ContainsFunc(out, func(r Row) bool { return r.Section == SecReady }) {
		note(SecReady, Dim, "nothing ready to merge")
	}

	// Actions.
	older := 0 // one line for all: most repositories have more runs than one page
	for _, r := range s.Repos {
		repo := short(r.FullName)
		if line := statusLine(r.Actions, now); line != "" && !s.Partial {
			out = append(out, Row{Section: SecActions, Status: "stale", Tone: Warn, Ref: repo, Title: line})
		}
		for _, run := range r.Runs {
			row := Row{Section: SecActions, Status: "running", Tone: Running, Ref: repo,
				Title: Sanitize(run.Workflow) + " · " + Sanitize(run.Branch), Age: age(run.StartedAt, now), Key: run.URL, At: run.StartedAt}
			if run.Status != "in_progress" {
				row.Status, row.Tone = Sanitize(strings.ReplaceAll(run.Status, "_", " ")), Dim
			}
			out = append(out, row)
		}
		if r.MayBeIncomplete {
			older++
		}
	}
	if older > 0 {
		note(SecActions, Dim, fmt.Sprintf("older runs not checked in %d repositories", older))
	}

	// Runners.
	// Only self-hosted runners can be listed (and only with admin access), so
	// the section shows groups that have at least one; the rest is left out.
	for _, g := range s.Runners {
		if len(g.Runners) == 0 {
			continue
		}
		scope := short(g.Scope)
		if len(s.Owners) == 1 && strings.EqualFold(g.Scope, s.Owners[0].Login) {
			scope = "" // the only owner: nothing to tell apart
		}
		list := append([]model.Runner(nil), g.Runners...)
		sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
		for _, x := range list {
			row := Row{Section: SecRunners, Status: "offline", Tone: Warn, Ref: scope, Title: Sanitize(x.Name)}
			if x.Online && x.Busy {
				row.Status, row.Tone = "busy", Running
			} else if x.Online {
				row.Status, row.Tone = "idle", Good
			}
			out = append(out, row)
		}
		if g.Notice != "" {
			note(SecRunners, Dim, scope+": "+g.Notice)
		}
		if line := statusLine(g.Status, now); line != "" && !s.Partial {
			out = append(out, Row{Section: SecRunners, Status: "stale", Tone: Warn, Ref: scope, Title: line})
		}
	}

	// Release / deploy: the latest run of each repository's deploy workflow, on the
	// branch it deploys from. With no workflow set the section is left out.
	// Only the name of the repository, to leave room for what went out, unless two
	// owners have one with the same name.
	repoName := func(full string) string { return full[strings.IndexByte(full, '/')+1:] }
	names := map[string]int{}
	for _, r := range s.Repos {
		names[strings.ToLower(repoName(r.FullName))]++
	}
	for _, r := range s.Repos {
		ref := r.FullName
		if names[strings.ToLower(repoName(ref))] == 1 {
			ref = repoName(ref)
		}
		for _, d := range r.Deploys {
			shown := r.DeployBranch
			if shown == "" {
				shown = r.DefaultBranch
			}
			// A missing workflow matters only where the user said it is there.
			if d.State == "not_configured" && !r.DeployOwn || shown != "" && d.Branch != shown {
				continue
			}
			row := Row{Section: SecDeploys, Ref: short(ref), Title: Sanitize(d.Title), Key: d.URL, At: d.UpdatedAt}
			if d.Ref != r.DefaultBranch { // the usual branch is not repeated
				row.Where = Sanitize(d.Ref)
			}
			file := r.DeployWorkflow
			if !d.UpdatedAt.IsZero() {
				row.Age = age(d.UpdatedAt, now)
			}
			switch d.State {
			case "green":
				row.Status, row.Tone = "deployed", Good
				if strings.Contains(strings.ToLower(file), "release") { // a program, not a site
					row.Status = "released"
				}
			case "failed":
				row.Status, row.Tone = "failed", Alert
			case "running":
				row.Status, row.Tone = "deploying", Running
				if strings.Contains(strings.ToLower(file), "release") {
					row.Status = "releasing"
				}
			case "cancelled":
				row.Status, row.Tone = "cancelled", Warn
			case "none":
				row.Status, row.Tone = "never", Dim
				row.Title = strings.TrimSpace(file + " has never run on " + shown)
			case "not_configured":
				row.Status, row.Tone = "missing", Warn
				row.Title = "no " + file + " here: check deploy_repos in the options"
			default:
				row.Status, row.Tone = "unknown", Dim
			}
			if line := statusLine(d.Status, now); line != "" && !s.Partial {
				row.Reason, row.Tone = line, Warn
			}
			out = append(out, row)
		}
	}
	orderRows(out)
	return append(out, worktreeRows(s, now)...)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// statusLine describes a failed or skipped refresh, or returns "".
func statusLine(s model.Status, now time.Time) string {
	if s.Fresh() {
		return ""
	}
	msg := "not refreshed"
	if s.Error != "" {
		msg = "error: " + Sanitize(s.Error)
	}
	if s.LastGood.IsZero() {
		return msg + " (no data yet)"
	}
	return msg + " (data from " + age(s.LastGood, now) + " ago)"
}

// age formats the time since t as 12s, 4m, 3h or 2d.
func age(t, now time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := now.Sub(t)
	if d < 0 {
		d = -d
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

// Sanitize makes text safe to print on a terminal: escape sequences, control
// characters and bidirectional overrides are removed; newlines and tabs become
// spaces.
func Sanitize(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == 0x1b:
			i = skipEscape(rs, i)
		case r == '\n' || r == '\t' || r == '\r':
			b.WriteRune(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f:
		case !unicode.IsPrint(r) && r != ' ':
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// skipEscape returns the index of the last rune of the escape sequence at i.
func skipEscape(rs []rune, i int) int {
	if i+1 >= len(rs) {
		return i
	}
	switch rs[i+1] {
	case '[': // CSI: parameters, then a final byte 0x40–0x7e
		for j := i + 2; j < len(rs); j++ {
			if rs[j] >= 0x40 && rs[j] <= 0x7e {
				return j
			}
		}
		return len(rs) - 1
	case ']', 'P', '_', '^', 'X': // OSC, DCS, APC, PM, SOS: until BEL or ESC \
		for j := i + 2; j < len(rs); j++ {
			if rs[j] == 0x07 {
				return j
			}
			if rs[j] == 0x1b && j+1 < len(rs) && rs[j+1] == '\\' {
				return j + 1
			}
		}
		return len(rs) - 1
	}
	return i + 1 // two-character sequence
}

// agentRows reads like sentences, "Claude · kiucli  — waiting for your approval:
// Bash  4m", ordered by what needs you (see agentRank) and then by name, so that each one keeps its place. A session with a name shows the name first and the agent and folder last.
func agentRows(s model.Snapshot, now time.Time) []Row {
	names := func(a model.Agent) (name, where string) {
		project := ansi.Truncate(Sanitize(a.Project), 24, "…") // a long folder name must not push the state off the line
		if project == "" {
			project = "-"
		}
		where = agentName(a.Agent) + " · " + project
		if title := ansi.Truncate(Sanitize(a.Title), 32, "…"); title != "" {
			return title, where
		}
		return where, ""
	}
	list := slices.Clone(s.Agents)
	slices.SortFunc(list, func(a, b model.Agent) int {
		if c := cmp.Compare(agentRank(a), agentRank(b)); c != 0 {
			return c
		}
		switch agentRank(a) {
		case 0: // the one that has waited longest
			if c := asked(a).Compare(asked(b)); c != 0 {
				return c
			}
		case 1, 3: // the latest to go silent, the latest to finish
			if c := b.UpdatedAt.Compare(a.UpdatedAt); c != 0 {
				return c
			}
		}
		na, _ := names(a) // the rest by name, so that rows do not move at every event
		nb, _ := names(b)
		return cmp.Or(strings.Compare(strings.ToLower(na), strings.ToLower(nb)), strings.Compare(a.ID, b.ID))
	})
	same := map[string]int{}
	for _, a := range list {
		name, _ := names(a)
		same[name]++
	}
	var out []Row
	for _, a := range list {
		name, where := names(a)
		id := Sanitize(a.ID[:min(4, len(a.ID))])
		if same[name] > 1 && id != "" { // same name, or several sessions in one folder
			name += idMark(id)
		}
		row := Row{Section: SecAgents, Ref: name, Age: age(a.UpdatedAt, now), ID: id, Key: a.ID, Where: where}
		switch a.State {
		case "needs_permission":
			row.Title, row.Tone = "— waiting for your approval", Alert
			if a.Tool != "" {
				row.Title += ": " + Sanitize(a.Tool)
			}
		case "needs_answer":
			row.Title, row.Tone = "— waiting for your answer", Alert
		case "background":
			row.Title, row.Tone = "— working in background", Running
		case "turn_finished":
			row.Title, row.Tone = "— finished, your turn", Good
		default:
			row.Title, row.Tone = "— working", Running
		}
		if a.Disconnected {
			row.Title, row.Tone = "— disconnected", Dim
		} else if a.Stale {
			row.Title, row.Tone = row.Title+" (no recent activity)", Dim
		}
		out = append(out, row)
	}
	switch {
	case s.AgentsError != "":
		out = append([]Row{{Section: SecAgents, Tone: Warn, Title: "error: " + Sanitize(s.AgentsError)}}, out...)
	case len(out) == 0 && s.Hooks == model.HooksSeen:
		out = append(out, Row{Section: SecAgents, Tone: Dim, Title: "no agent waiting"})
	case len(out) == 0 && s.Hooks == model.HooksInstalled:
		out = append(out, Row{Section: SecAgents, Tone: Dim,
			Title: "agents connected, no event yet — restart open sessions and send a prompt"})
	case len(out) == 0:
		out = append(out, Row{Section: SecAgents, Tone: Dim,
			Title: "agents not connected yet — run: kiu hook install"})
	}
	return out
}

// Waiting reports whether an agent state waits on the user: a permission or a question.
func Waiting(state string) bool { return state == "needs_permission" || state == "needs_answer" }

func agentName(a string) string {
	switch a {
	case "claude":
		return "Claude"
	case "codex":
		return "Codex"
	}
	return Sanitize(a)
}
