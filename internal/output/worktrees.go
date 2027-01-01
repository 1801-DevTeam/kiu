package output

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/1801-DevTeam/kiu/internal/model"
	"github.com/charmbracelet/x/ansi"
)

// idleAfter is how long without a commit a copy is called idle.
const idleAfter = 7 * 24 * time.Hour

// worktreeRows lists the worktrees and repeated clones, the biggest first, copies
// of one repository together under a line with their total. While they are
// still measured the order is by repository and folder, so rows do not move.
// kiu only reports: it never says a copy can go, it says what would be lost.
func worktreeRows(s model.Snapshot, now time.Time) []Row {
	if s.Worktrees == nil {
		if s.WorktreesPartial {
			return []Row{{Section: SecWorktrees, Tone: Dim, Title: "looking for worktrees and copies…"}}
		}
		return nil
	}
	type group struct {
		items   []model.Worktree
		bytes   int64
		partial bool // a size in it is at least
	}
	var groups []*group
	at := map[string]*group{}
	for _, w := range s.Worktrees {
		g := at[w.Group]
		if g == nil {
			g = &group{}
			at[w.Group] = g
			groups = append(groups, g)
		}
		g.items = append(g.items, w)
		g.bytes += max(w.Bytes, 0)
		g.partial = g.partial || w.SizePartial
	}
	if !s.WorktreesPartial {
		for _, g := range groups {
			slices.SortStableFunc(g.items, func(a, b model.Worktree) int { return cmp.Compare(b.Bytes, a.Bytes) })
		}
		slices.SortStableFunc(groups, func(a, b *group) int { return cmp.Compare(b.bytes, a.bytes) })
	}
	used := inUse(s.Worktrees, s.Agents)
	home, _ := os.UserHomeDir()
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real // paths are real ones, as git writes them
	}
	var out []Row
	for _, g := range groups {
		if len(g.items) > 1 {
			text := fmt.Sprintf("%s: %d copies", Sanitize(g.items[0].Repo), len(g.items))
			if !slices.ContainsFunc(g.items, func(w model.Worktree) bool { return w.Bytes < 0 }) {
				text += ", " + map[bool]string{true: "≥"}[g.partial] + Size(g.bytes)
			}
			out = append(out, Row{Section: SecWorktrees, Tone: Dim, Title: text})
		}
		for _, w := range g.items {
			out = append(out, worktreeRow(w, used[w.Path], home, now))
		}
	}
	if len(out) == 0 && !s.WorktreesPartial {
		out = append(out, Row{Section: SecWorktrees, Tone: Dim, Title: "no worktrees or repeated clones found"})
	}
	return out
}

func worktreeRow(w model.Worktree, agent, home string, now time.Time) Row {
	name := Sanitize(w.Repo)
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:] // the owner is on the group line
	}
	branch := Sanitize(w.Branch)
	if branch == "" {
		branch = "-"
	}
	row := Row{Section: SecWorktrees, Ref: name, Title: branch + "  " + shortPath(w.Path, home),
		Size: Size(w.Bytes), Bytes: w.Bytes, Key: w.Path}
	if w.SizePartial {
		row.Size = "≥" + row.Size // some folders could not be read
	}
	if !w.LastCommit.IsZero() {
		row.Age = age(w.LastCommit, now)
	}
	if !w.Linked {
		row.Title = branch + "  " + shortPath(w.Path, home) + "  (clone)"
	}
	lost := wouldLose(w)
	switch {
	case !w.Inspected:
		row.Status, row.Tone = "checking", Dim
	case w.Error != "":
		row.Status, row.Tone, row.Reason = "unknown", Warn, "git: "+Sanitize(w.Error)
	case agent != "":
		row.Status, row.Tone, row.Reason = "in use", Running, strings.Join(lost, ", ")
		if row.Reason == "" {
			row.Reason = agent + " works here"
		}
	case w.Changes > 0 || w.LocalCommits > 0 || w.Stash:
		row.Status, row.Tone, row.Reason = "unpublished", Warn, strings.Join(lost, ", ")
	case w.Submodules && len(lost) == 0:
		row.Status, row.Tone, row.Reason = "unknown", Warn, "has submodules: changes inside them are not checked"
	case len(w.Ignored) > 0:
		row.Status, row.Tone, row.Reason = "local files", Warn, strings.Join(lost, ", ")+" (ignored by git)"
	case !w.LastCommit.IsZero() && now.Sub(w.LastCommit) >= idleAfter:
		row.Status, row.Tone, row.Reason = "idle", Dim, "no commit for "+age(w.LastCommit, now)+", nothing unpublished"
	default:
		row.Status, row.Reason = "clean", "nothing unpublished"
	}
	return row
}

// wouldLose lists what exists only in this copy.
func wouldLose(w model.Worktree) []string {
	var out []string
	if w.Changes > 0 {
		out = append(out, fmt.Sprintf("%d change%s", w.Changes, plural(w.Changes)))
	}
	if w.LocalCommits > 0 {
		out = append(out, fmt.Sprintf("%d local commit%s", w.LocalCommits, plural(w.LocalCommits)))
	}
	if w.Stash {
		out = append(out, "stash")
	}
	if w.Submodules && (w.Changes > 0 || w.LocalCommits > 0 || w.Stash || len(w.Ignored) > 0) {
		out = append(out, "submodules not checked")
	}
	for i, f := range w.Ignored {
		if i == 2 {
			out = append(out, fmt.Sprintf("+%d files", len(w.Ignored)-2))
			break
		}
		out = append(out, Sanitize(f))
	}
	return out
}

// inUse maps each copy with a live agent session in it to the agent's name. A
// session in a worktree nested in a clone counts for the worktree.
func inUse(list []model.Worktree, agents []model.Agent) map[string]string {
	out := map[string]string{}
	for _, a := range agents {
		if a.Stale || a.Disconnected || a.CWD == "" {
			continue
		}
		cwd := a.CWD
		if real, err := filepath.EvalSymlinks(cwd); err == nil {
			cwd = real // the copies have real paths
		}
		best := ""
		for _, w := range list {
			if (cwd == w.Path || strings.HasPrefix(cwd, w.Path+string(filepath.Separator))) && len(w.Path) > len(best) {
				best = w.Path
			}
		}
		if best != "" {
			out[best] = agentName(a.Agent)
		}
	}
	return out
}

// shortPath writes the home folder as ~ and cuts the middle of long paths.
func shortPath(p, home string) string {
	if home != "" && (p == home || strings.HasPrefix(p, home+string(filepath.Separator))) {
		p = "~" + p[len(home):]
	}
	p = Sanitize(p)
	if ansi.StringWidth(p) <= 40 {
		return p
	}
	parts := strings.Split(p, string(filepath.Separator))
	if len(parts) <= 4 {
		return p
	}
	return strings.Join(append([]string{parts[0], "…"}, parts[len(parts)-2:]...), string(filepath.Separator))
}

// Size writes a number of bytes as 812 MB or 4.2 GB; "…" while not measured.
func Size(b int64) string {
	if b < 0 {
		return "…"
	}
	f, unit := float64(b), "B"
	for _, u := range []string{"KB", "MB", "GB", "TB"} {
		if f < 1000 {
			break
		}
		f, unit = f/1000, u
	}
	if unit == "B" || f >= 10 {
		return fmt.Sprintf("%.0f %s", f, unit)
	}
	return fmt.Sprintf("%.1f %s", f, unit)
}

// WorktreeCount says how many copies a section lists and their total space
// ("24 · 4.2 GB"), or "" for other sections.
func WorktreeCount(rows []Row) string {
	n, total, measured, atLeast := 0, int64(0), true, ""
	for _, r := range rows {
		if r.Section != SecWorktrees || r.Status == "" {
			continue
		}
		n++
		total += max(r.Bytes, 0)
		measured = measured && r.Bytes >= 0
		if strings.HasPrefix(r.Size, "≥") {
			atLeast = "≥"
		}
	}
	switch {
	case n == 0:
		return ""
	case !measured:
		return fmt.Sprintf("%d · measuring", n)
	}
	return fmt.Sprintf("%d · %s%s", n, atLeast, Size(total))
}
