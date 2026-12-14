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
)

// JSON writes the snapshot as indented JSON. encoding/json escapes control
// characters, so text from GitHub cannot reach the terminal raw.
func JSON(w io.Writer, s model.Snapshot) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(s)
}

// Text writes a plain-text snapshot. Every string that comes from GitHub passes
// through Sanitize.
func Text(w io.Writer, s model.Snapshot) error {
	now := s.GeneratedAt
	var b strings.Builder
	ready, blocked, running := 0, 0, 0
	for _, r := range s.Repos {
		for _, p := range r.PullRequests {
			if p.Ready {
				ready++
			} else {
				blocked++
			}
		}
		running += len(r.Runs)
	}
	waiting := 0
	for _, a := range s.Agents {
		if !a.Stale && a.State != "working" {
			waiting++
		}
	}
	fmt.Fprintf(&b, "kiu — %d agents waiting · %d ready · %d blocked · %d running", waiting, ready, blocked, running)
	if s.RateLimit.Limit > 0 {
		fmt.Fprintf(&b, " · quota %d/%d", s.RateLimit.Remaining, s.RateLimit.Limit)
	}
	if s.RateLimit.GraphQLLimit > 0 {
		fmt.Fprintf(&b, " · GraphQL %d/%d", s.RateLimit.GraphQLRemaining, s.RateLimit.GraphQLLimit)
	}
	if now.Before(s.RateLimit.BackoffUntil) {
		fmt.Fprintf(&b, " · rate limited, next try in %s", age(s.RateLimit.BackoffUntil, now))
		if !s.RateLimit.Reset.IsZero() {
			fmt.Fprintf(&b, " (quota resets %s)", s.RateLimit.Reset.Local().Format("15:04"))
		}
	}
	b.WriteString("\n")

	if s.GitHubError != "" {
		fmt.Fprintf(&b, "! GitHub: %s\n", Sanitize(s.GitHubError))
	}

	section(&b, "AGENTS")
	if s.AgentsError != "" {
		fmt.Fprintf(&b, "  error: %s\n", Sanitize(s.AgentsError))
	}
	for _, a := range s.Agents {
		project := a.Project
		if project == "" {
			project = "-"
		}
		fmt.Fprintf(&b, "  %-6s  %s  %s  %s", Sanitize(a.Agent), Sanitize(project), Sanitize(a.Text), age(a.UpdatedAt, now))
		if a.Stale {
			b.WriteString("  (stale)")
		}
		b.WriteString("\n")
	}

	section(&b, "PULL REQUESTS")
	for _, o := range s.Owners {
		if line := statusLine(o.Status, now); line != "" {
			fmt.Fprintf(&b, "! %s: %s\n", Sanitize(o.Login), line)
		}
		if o.Notice != "" {
			fmt.Fprintf(&b, "  %s: %s\n", Sanitize(o.Login), o.Notice)
		}
	}

	for _, r := range s.Repos {
		if line := statusLine(r.PRStatus, now); line != "" && len(r.PullRequests) > 0 {
			fmt.Fprintf(&b, "  %s: %s\n", Sanitize(r.FullName), line)
		}
		for _, p := range r.PullRequests {
			state := "ready"
			if !p.Ready {
				state = "blocked"
			}
			fmt.Fprintf(&b, "  %s#%d  %-7s  checks %s · approval %s · %s", Sanitize(p.Repo), p.Number, state,
				p.Checks, p.Approval, strings.ToLower(Sanitize(p.Mergeable)))
			if !p.Ready {
				fmt.Fprintf(&b, " · %s", strings.Join(p.NotReadyBecause, ", "))
			}
			fmt.Fprintf(&b, "  %s  %s\n", age(p.UpdatedAt, now), Sanitize(p.Title))
		}
		if r.PRNotice != "" {
			fmt.Fprintf(&b, "  %s: %s open pull requests\n", Sanitize(r.FullName), r.PRNotice)
		}
	}

	section(&b, "ACTIONS")
	for _, r := range s.Repos {
		if line := statusLine(r.Actions, now); line != "" {
			fmt.Fprintf(&b, "  %s: %s\n", Sanitize(r.FullName), line)
		}
		for _, run := range r.Runs {
			fmt.Fprintf(&b, "  %s  %s  %s  %s  %s\n", Sanitize(r.FullName), Sanitize(run.Workflow),
				Sanitize(run.Status), Sanitize(run.Branch), age(run.StartedAt, now))
		}
		if r.MayBeIncomplete {
			fmt.Fprintf(&b, "  %s: may be incomplete\n", Sanitize(r.FullName))
		}
	}

	section(&b, "RUNNERS")
	for _, g := range s.Runners {
		fmt.Fprintf(&b, "  %s: ", Sanitize(g.Scope))
		switch {
		case g.NoAccess:
			b.WriteString("no access")
		case len(g.Runners) == 0 && g.Status.LastGood.IsZero():
			b.WriteString("unknown")
		case len(g.Runners) == 0:
			b.WriteString("no runners")
		default:
			parts := make([]string, 0, len(g.Runners))
			for _, x := range g.Runners {
				st := "offline"
				if x.Online && x.Busy {
					st = "busy"
				} else if x.Online {
					st = "idle"
				}
				parts = append(parts, Sanitize(x.Name)+" "+st)
			}
			sort.Strings(parts)
			b.WriteString(strings.Join(parts, " · "))
		}
		if g.Notice != "" {
			b.WriteString(" (" + g.Notice + ")")
		}
		if line := statusLine(g.Status, now); line != "" {
			b.WriteString(" — " + line)
		}
		b.WriteString("\n")
	}

	section(&b, "DEPLOYS")
	for _, r := range s.Repos {
		for _, d := range r.Deploys {
			if d.State == "not_configured" {
				continue
			}
			fmt.Fprintf(&b, "  %s %s %s", Sanitize(r.FullName), Sanitize(d.Branch), d.State)
			if !d.UpdatedAt.IsZero() {
				fmt.Fprintf(&b, " %s ago", age(d.UpdatedAt, now))
			}
			if line := statusLine(d.Status, now); line != "" {
				b.WriteString(" — " + line)
			}
			b.WriteString("\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func section(b *strings.Builder, name string) { fmt.Fprintf(b, "%s\n", name) }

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
