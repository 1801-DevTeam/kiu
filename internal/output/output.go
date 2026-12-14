// Package output prints a snapshot as plain text or JSON.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/1801-DevTeam/kiucli/internal/model"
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
	SecDeploys = "DEPLOYS"
)

// Row is one row of a section, already sanitised. Status, Ref, Reason and Age
// are aligned columns; Title takes the remaining width and is cut with "…".
type Row struct {
	Section string
	Status  string
	Tone    Tone
	Ref     string
	Title   string
	Reason  string
	Age     string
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
		if !a.Stale && a.State != "working" {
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

// Header is the first line of --once.
func Header(s model.Snapshot) string {
	sum := Summarise(s)
	h := fmt.Sprintf("kiu — %d agents waiting · %d ready to merge · %d blocked · %d running",
		sum.Waiting, sum.Ready, sum.Blocked, sum.Running)
	if q := Quota(s); q != "" {
		h += " · " + q
	}
	return h
}

// Text writes a plain-text snapshot: the header, then each section with its
// rows in aligned columns. width cuts titles to fit; 0 means no limit.
func Text(w io.Writer, s model.Snapshot, width int) error {
	var b strings.Builder
	b.WriteString(Header(s) + "\n")
	rows := Rows(s, s.GeneratedAt)
	for _, sec := range []string{SecNotice, SecAgents, SecReady, SecPRs, SecActions, SecRunners, SecDeploys} {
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
			b.WriteString("\n" + sec + "\n")
			indent = "  "
		}
		inner := 0
		if width > 0 {
			inner = max(width-len(indent), 1)
		}
		for _, line := range Format(in, inner) {
			b.WriteString(indent + strings.TrimRight(line, " ") + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Format lays rows out in aligned columns. With width > 0 every line is at
// most width cells and titles are cut with "…"; with 0 nothing is cut.
func Format(rows []Row, width int) []string {
	var ws, wr, wn, wa, wt int
	for _, r := range rows {
		if r.Status != "" || r.Ref != "" {
			wt = max(wt, ansi.StringWidth(r.Title))
		}
		ws = max(ws, ansi.StringWidth(r.Status))
		wr = max(wr, ansi.StringWidth(r.Ref))
		wn = max(wn, ansi.StringWidth(r.Reason))
		wa = max(wa, ansi.StringWidth(r.Age))
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.Status == "" && r.Ref == "" { // a note: free text, not columns
			line := r.Title
			if width > 0 {
				line = pad(ansi.Truncate(line, width, "…"), width)
			}
			out = append(out, line)
			continue
		}
		var cols []string
		if ws > 0 {
			cols = append(cols, pad(r.Status, ws))
		}
		if wr > 0 {
			cols = append(cols, pad(r.Ref, wr))
		}
		fixed := strings.Join(cols, "  ")
		tail := ""
		if wn > 0 {
			tail += "  " + pad(r.Reason, wn)
		}
		if wa > 0 {
			tail += "  " + padLeft(r.Age, wa)
		}
		title := r.Title
		sep := ""
		if fixed != "" {
			sep = "  "
		}
		if width > 0 {
			room := width - ansi.StringWidth(fixed) - len(sep) - ansi.StringWidth(tail)
			if room < 8 { // too narrow for columns: drop the right ones
				tail, room = "", width-ansi.StringWidth(fixed)-len(sep)
			}
			title = pad(ansi.Truncate(title, max(room, 0), "…"), max(room, 0))
		} else if tail != "" {
			title = pad(title, wt) // no width limit: align the right columns anyway
		}
		line := fixed + sep + title + tail
		if width > 0 {
			line = ansi.Truncate(line, width, "…")
		}
		out = append(out, line)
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
	{"base deploy failed", "deploy failed", "failing", Alert},
	{"draft", "draft", "draft", Dim},
	{"approval none", "needs approval", "blocked", Warn},
	{"approval stale", "approval outdated", "blocked", Warn},
	{"checks pending", "CI running", "blocked", Warn},
	{"base deploy running", "deploy running", "blocked", Warn},
	{"base deploy cancelled", "deploy cancelled", "blocked", Warn},
	{"checks none", "no CI", "blocked", Warn},
	{"base deploy none", "never deployed", "blocked", Warn},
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
	if s.AgentsError != "" {
		note(SecAgents, Warn, "error: "+Sanitize(s.AgentsError))
	}
	for _, a := range s.Agents {
		row := Row{Section: SecAgents, Ref: Sanitize(a.Agent), Age: age(a.UpdatedAt, now)}
		row.Title = Sanitize(a.Project)
		if row.Title == "" {
			row.Title = "-"
		}
		switch a.State {
		case "needs_permission":
			row.Status, row.Tone = "needs permission", Alert
			if a.Tool != "" {
				row.Reason = Sanitize(a.Tool)
			}
		case "waiting_input":
			row.Status, row.Tone = "waiting", Warn
		case "turn_finished":
			row.Status, row.Tone = "finished", Warn
		default:
			row.Status, row.Tone = "working", Running
		}
		if a.Stale {
			row.Status, row.Tone = row.Status+" (stale)", Dim
		}
		out = append(out, row)
	}
	if len(s.Agents) == 0 && s.AgentsError == "" {
		note(SecAgents, Dim, "no agent sessions — set up the hooks described in the README")
	}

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
		count, ready := 0, 0
		for _, p := range r.PullRequests {
			if isDependabot(p.Author) {
				count++
				if p.Ready && !s.Partial {
					ready++
				}
				continue
			}
			row := Row{Section: SecPRs, Ref: fmt.Sprintf("%s#%d", short(p.Repo), p.Number),
				Title: Sanitize(p.Title), Age: age(p.UpdatedAt, now)}
			switch {
			case s.Partial:
				row.Status, row.Tone = "checking", Dim
			case p.Ready:
				row.Section, row.Status, row.Tone = SecReady, "ready", Good
			default:
				row.Reason, row.Status, row.Tone = Reason(p.NotReadyBecause)
			}
			out = append(out, row)
		}
		if count > 0 {
			bot := Row{Section: SecPRs, Status: "updates", Tone: Dim, Ref: repo,
				Title: fmt.Sprintf("%d Dependabot update%s", count, plural(count))}
			if ready > 0 && !s.Partial {
				bot.Reason = fmt.Sprintf("%d ready", ready)
			}
			bots = append(bots, bot)
		}
		if r.PRNotice != "" {
			note(SecPRs, Dim, repo+": "+r.PRNotice+" open pull requests")
		}
	}
	// Dependabot last, one row per repository, so it does not bury the rest.
	out = append(out, bots...)

	// Actions.
	for _, r := range s.Repos {
		repo := short(r.FullName)
		if line := statusLine(r.Actions, now); line != "" && !s.Partial {
			out = append(out, Row{Section: SecActions, Status: "stale", Tone: Warn, Ref: repo, Title: line})
		}
		for _, run := range r.Runs {
			row := Row{Section: SecActions, Status: "running", Tone: Running, Ref: repo,
				Title: Sanitize(run.Workflow) + " · " + Sanitize(run.Branch), Age: age(run.StartedAt, now)}
			if run.Status != "in_progress" {
				row.Status, row.Tone = Sanitize(strings.ReplaceAll(run.Status, "_", " ")), Dim
			}
			out = append(out, row)
		}
		if r.MayBeIncomplete {
			note(SecActions, Dim, repo+": more runs than shown")
		}
	}

	// Runners.
	for _, g := range s.Runners {
		scope := short(g.Scope)
		if len(s.Owners) == 1 && strings.EqualFold(g.Scope, s.Owners[0].Login) {
			scope = "" // the only owner: nothing to tell apart
		}
		switch {
		case g.NoAccess:
			out = append(out, Row{Section: SecRunners, Status: "no access", Tone: Dim, Ref: scope})
		case len(g.Runners) == 0:
			out = append(out, Row{Section: SecRunners, Status: "none", Tone: Dim, Ref: scope})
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

	// Deploys.
	shown := false
	for _, r := range s.Repos {
		for _, d := range r.Deploys {
			if d.State == "not_configured" {
				continue
			}
			shown = true
			row := Row{Section: SecDeploys, Ref: short(r.FullName), Title: Sanitize(d.Branch)}
			if !d.UpdatedAt.IsZero() {
				row.Age = age(d.UpdatedAt, now)
			}
			switch d.State {
			case "green":
				row.Status, row.Tone = "deployed", Good
			case "failed":
				row.Status, row.Tone = "failed", Alert
			case "running":
				row.Status, row.Tone = "running", Running
			case "cancelled":
				row.Status, row.Tone = "cancelled", Warn
			case "none":
				row.Status, row.Tone = "never", Dim
			default:
				row.Status, row.Tone = "unknown", Dim
			}
			if line := statusLine(d.Status, now); line != "" && !s.Partial {
				row.Reason, row.Tone = line, Warn
			}
			out = append(out, row)
		}
	}
	if !shown {
		note(SecDeploys, Dim, "no deploys tracked — set deploy_workflow (a file such as deploy.yml) in config.toml")
	}
	return out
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
