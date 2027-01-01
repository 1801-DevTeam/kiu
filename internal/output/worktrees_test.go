package output

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1801-DevTeam/kiu/internal/model"
)

func worktreeSnap(partial bool) model.Snapshot {
	day := 24 * time.Hour
	return model.Snapshot{GeneratedAt: now, WorktreesPartial: partial,
		Agents: []model.Agent{
			{Agent: "claude", ID: "a1", Project: "fix", CWD: "/w/api/.claude/worktrees/fix/src", State: "working", UpdatedAt: now},
			{Agent: "codex", ID: "a2", Project: "web", CWD: "/w/web", State: "working", UpdatedAt: now, Stale: true},
		},
		Worktrees: []model.Worktree{
			{Path: "/w/api", Repo: "acme/api", Group: "g/api", Branch: "main", Bytes: 300e6, Inspected: true, LastCommit: now.Add(-30 * day)},
			{Path: "/w/api/.claude/worktrees/fix", Repo: "acme/api", Group: "g/api", Linked: true, Branch: "fix", Bytes: 50e6, Inspected: true, LastCommit: now.Add(-time.Hour), Changes: 2},
			{Path: "/w/old-api", Repo: "acme/api", Group: "g/api", Branch: "main", Bytes: 900e6, Inspected: true, LastCommit: now.Add(-40 * day), Stash: true},
			{Path: "/w/web", Repo: "acme/web", Group: "g/web", Linked: true, Branch: "feat", Bytes: 2e9, Inspected: true, LastCommit: now.Add(-2 * day), Ignored: []string{".env", "app.sqlite", "x.db"}},
			{Path: "/w/tool", Repo: "tool", Group: "/w/tool-main", Linked: true, Branch: "main", Bytes: 1e6, Inspected: true, LastCommit: now.Add(-day)},
			{Path: "/w/broken", Repo: "acme/broken", Group: "g/broken", Linked: true, Bytes: 5e6, Inspected: true, Error: "detected dubious ownership"},
		}}
}

func lines(rows []Row) []string {
	var out []string
	for _, r := range rows {
		if r.Section == SecWorktrees {
			out = append(out, strings.TrimSpace(strings.Join([]string{r.Status, r.Ref, r.Reason, r.Size}, " | ")))
		}
	}
	return out
}

func TestWorktreeRowsBiggestFirstWithWhatWouldBeLost(t *testing.T) {
	got := lines(Rows(worktreeSnap(false), now))
	want := []string{
		"|  |  |", // the group line: acme/api, 3 copies
		"unpublished | api | stash | 900 MB",
		"in use | api | 2 changes | 50 MB",
		"idle | api | no commit for 30d, nothing unpublished | 300 MB",
		"local files | web | .env, app.sqlite, +1 files (ignored by git) | 2.0 GB",
		"unknown | broken | git: detected dubious ownership | 5.0 MB",
		"clean | tool | nothing unpublished | 1.0 MB",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, r := range Rows(worktreeSnap(false), now) {
		if r.Section == SecWorktrees && r.Status == "" && r.Title != "acme/api: 3 copies, 1.2 GB" {
			t.Errorf("group line = %q", r.Title)
		}
		if strings.Contains(strings.ToLower(r.Title+r.Reason), "delete") {
			t.Errorf("kiu must never suggest deleting: %+v", r)
		}
	}
	if n := WorktreeCount(Rows(worktreeSnap(false), now)); n != "6 · 3.3 GB" {
		t.Errorf("count = %q", n)
	}
}

func TestWorktreeRowsKeepTheirPlaceWhileMeasured(t *testing.T) {
	s := worktreeSnap(true)
	s.Worktrees[0].Bytes, s.Worktrees[0].Inspected = -1, false
	got := lines(Rows(s, now))
	if got[1] != "checking | api |  | …" || got[3] != "unpublished | api | stash | 900 MB" {
		t.Errorf("partial rows keep the scan order:\n%s", strings.Join(got, "\n"))
	}
	if n := WorktreeCount(Rows(s, now)); n != "6 · measuring" {
		t.Errorf("count = %q", n)
	}
	for _, r := range Rows(s, now) {
		if r.Status == "" && r.Section == SecWorktrees && r.Title != "acme/api: 3 copies" {
			t.Errorf("group line while measuring = %q", r.Title)
		}
	}
	if got := Rows(model.Snapshot{WorktreesPartial: true}, now); len(got) == 0 || !strings.Contains(got[len(got)-1].Title, "looking for") {
		t.Errorf("before the first result: %+v", got)
	}
}

func TestWorktreesText(t *testing.T) {
	var b bytes.Buffer
	if err := Text(&b, worktreeSnap(false), 0, "worktrees"); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"kiu — 0 agents waiting\n", "\nWORKTREES · 6 · 3.3 GB\n", "  acme/api: 3 copies, 1.2 GB\n", "feat  /w/web", "main  /w/api  (clone)"} {
		if !strings.Contains(out, want) {
			t.Errorf("text lacks %q:\n%s", want, out)
		}
	}
	b.Reset()
	Text(&b, worktreeSnap(false), 0, "all")
	if strings.Contains(b.String(), "WORKTREES") {
		t.Error("worktrees only in their own view")
	}
}

func TestSizeAndShortPath(t *testing.T) {
	for b, want := range map[int64]string{-1: "…", 0: "0 B", 999: "999 B", 4_200_000_000: "4.2 GB", 812_000_000: "812 MB", 12_345: "12 KB"} {
		if got := Size(b); got != want {
			t.Errorf("Size(%d) = %q, want %q", b, got, want)
		}
	}
	w := model.Worktree{Path: "/p", Repo: "r", Bytes: 2e9, SizePartial: true, Inspected: true}
	if r := worktreeRow(w, "", "", now); r.Size != "≥2.0 GB" {
		t.Errorf("partial size = %q", r.Size)
	}
	part := worktreeSnap(false)
	part.Worktrees[2].SizePartial = true
	rows := Rows(part, now)
	if n := WorktreeCount(rows); n != "6 · ≥3.3 GB" {
		t.Errorf("a partial size makes the total at least: %q", n)
	}
	if !slices.ContainsFunc(rows, func(r Row) bool { return r.Title == "acme/api: 3 copies, ≥1.2 GB" }) {
		t.Error("the group total must say at least")
	}
	w.Submodules = true
	if r := worktreeRow(w, "", "", now); r.Status != "unknown" || !strings.Contains(r.Reason, "submodules") {
		t.Errorf("submodules only = %+v", r)
	}
	w.Changes = 1
	if r := worktreeRow(w, "", "", now); r.Status != "unpublished" || r.Reason != "1 change, submodules not checked" {
		t.Errorf("submodules and changes = %+v", r)
	}
	if got := shortPath("/home/u/code/a", "/home/u"); got != "~/code/a" {
		t.Errorf("shortPath = %q", got)
	}
	if got := shortPath("/home/u/very/long/path/that/goes/on/and/on/project", "/home/u"); got != "~/…/on/project" {
		t.Errorf("long shortPath = %q", got)
	}
	if got := shortPath("/home/user2/x", "/home/u"); got != "/home/user2/x" {
		t.Errorf("a sibling of home = %q", got)
	}
}

// A small repository with something unpublished comes before a bigger one with nothing to lose;
// in a group, unpublished first, then in use, then the rest, the biggest first among equals.
func TestWorktreeOrderUnpublishedFirst(t *testing.T) {
	s := model.Snapshot{GeneratedAt: now, Worktrees: []model.Worktree{
		{Path: "/w/big", Repo: "acme/big", Group: "big", Branch: "main", Bytes: 9e9, Inspected: true, LastCommit: now},
		{Path: "/w/small", Repo: "acme/small", Group: "small", Branch: "main", Bytes: 1e6, Inspected: true, LastCommit: now, Changes: 1},
		{Path: "/w/two", Repo: "acme/two", Group: "two", Branch: "a", Bytes: 5e6, Inspected: true, LastCommit: now},
		{Path: "/w/two-b", Repo: "acme/two", Group: "two", Branch: "b", Bytes: 2e6, Inspected: true, LastCommit: now},
	}}
	var got []string
	for _, r := range Rows(s, now) {
		if r.Section == SecWorktrees {
			got = append(got, r.Ref+" "+r.Status)
		}
	}
	want := []string{"small unpublished", "big clean", " ", "two clean", "two clean"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Unpublished work comes before local files even when smaller, in a group and among groups; a copy
// an agent uses, with changes, puts its repository among those with unpublished work.
func TestWorktreeOrderUnpublishedBeforeLocalFiles(t *testing.T) {
	s := model.Snapshot{GeneratedAt: now,
		Agents: []model.Agent{{Agent: "claude", ID: "a", CWD: "/w/busy", State: "working", UpdatedAt: now}},
		Worktrees: []model.Worktree{
			{Path: "/w/files", Repo: "acme/files", Group: "files", Bytes: 9e9, Inspected: true, LastCommit: now, Ignored: []string{".env"}},
			{Path: "/w/small", Repo: "acme/small", Group: "small", Bytes: 1e6, Inspected: true, LastCommit: now, LocalCommits: 1},
			{Path: "/w/clean", Repo: "acme/clean", Group: "clean", Bytes: 20e9, Inspected: true, LastCommit: now},
			{Path: "/w/busy", Repo: "acme/busy", Group: "busy", Bytes: 2e6, Inspected: true, LastCommit: now, Changes: 3},
		}}
	var got []string
	for _, r := range Rows(s, now) {
		if r.Section == SecWorktrees {
			got = append(got, r.Ref+" "+r.Status)
		}
	}
	// unpublished work first, even in a copy in use; then local files; then the rest.
	if !slices.Equal(got, []string{"busy in use", "small unpublished", "files local files", "clean clean"}) {
		t.Errorf("got %q", got)
	}
}

func TestWorktreeGroupOrderInsideGroup(t *testing.T) {
	s := model.Snapshot{GeneratedAt: now, Worktrees: []model.Worktree{
		{Path: "/w/a", Repo: "acme/x", Group: "x", Bytes: 9e9, Inspected: true, LastCommit: now, Ignored: []string{".env"}},
		{Path: "/w/b", Repo: "acme/x", Group: "x", Bytes: 1e6, Inspected: true, LastCommit: now, Stash: true},
	}}
	var got []string
	for _, r := range Rows(s, now) {
		if r.Status != "" {
			got = append(got, r.Status)
		}
	}
	if !slices.Equal(got, []string{"unpublished", "local files"}) {
		t.Errorf("got %q", got)
	}
}
