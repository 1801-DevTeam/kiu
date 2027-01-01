package output

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1801-DevTeam/kiu/internal/model"
)

func section(s model.Snapshot, sec string, cols func(Row) string) []string {
	var out []string
	for _, r := range Rows(s, now) {
		if r.Section == sec {
			out = append(out, cols(r))
		}
	}
	return out
}

// Agents: what waits for you (the longest first), then lost or silent, then at work (by name,
// so that rows do not move), then finished (the latest first).
func TestAgentOrderByNeed(t *testing.T) {
	a := func(id, project, state string, ago time.Duration, f func(*model.Agent)) model.Agent {
		x := model.Agent{Agent: "claude", ID: id, Project: project, State: state, UpdatedAt: now.Add(-ago)}
		if f != nil {
			f(&x)
		}
		return x
	}
	s := model.Snapshot{GeneratedAt: now, Hooks: model.HooksSeen, Agents: []model.Agent{
		a("1", "done-old", "turn_finished", 3*time.Hour, nil),
		a("2", "zeta", "working", time.Second, nil),
		a("3", "waits-new", "needs_answer", time.Minute, func(x *model.Agent) { x.AskedAt = now.Add(-time.Minute) }),
		a("4", "alpha", "background", time.Hour, nil),
		a("5", "lost-old", "working", 2*time.Hour, func(x *model.Agent) { x.Disconnected = true }),
		a("8", "lost-new", "working", time.Minute, func(x *model.Agent) { x.Stale = true }),
		a("6", "waits-old", "needs_permission", time.Second, func(x *model.Agent) { x.AskedAt = now.Add(-time.Hour) }),
		a("7", "done-new", "turn_finished", time.Minute, nil),
	}}
	want := []string{"waits-old", "waits-new", "lost-new", "lost-old", "alpha", "zeta", "done-new", "done-old"}
	for range 2 { // the same whatever the order they arrive in
		got := section(s, SecAgents, func(r Row) string { return strings.TrimPrefix(r.Ref, "Claude · ") })
		if !slices.Equal(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
		slices.Reverse(s.Agents)
	}
	s.Agents[0].UpdatedAt = now // an event does not move a working agent
	if got := section(s, SecAgents, func(r Row) string { return strings.TrimPrefix(r.Ref, "Claude · ") }); !slices.Equal(got[4:6], []string{"alpha", "zeta"}) {
		t.Errorf("rows moved: %q", got)
	}
}

func pr(n int, title string, ago time.Duration, why ...string) model.PullRequest {
	return model.PullRequest{Repo: "acme/api", Number: n, Title: title, UpdatedAt: now.Add(-ago), Ready: len(why) == 0, NotReadyBecause: why}
}

func TestPullRequestOrder(t *testing.T) {
	s := model.Snapshot{GeneratedAt: now, Repos: []model.Repo{
		{FullName: "acme/api", PRStatus: model.Status{LastGood: now}, PullRequests: []model.PullRequest{
			pr(1, "draft", time.Hour, "draft"),
			pr(2, "blocked", time.Hour, "approval none"),
			pr(3, "conflicts", time.Hour, "mergeable CONFLICTING"),
			pr(4, "ready new", time.Hour),
			pr(5, "ci failed old", 5*time.Hour, "checks failed"),
			pr(6, "ci failed new", time.Hour, "checks failed"),
			pr(7, "ready old", 9*time.Hour),
			{Repo: "acme/api", Number: 8, Title: "bump", Author: "dependabot[bot]", NotReadyBecause: []string{"approval none"}},
		}}}}
	title := func(r Row) string { return r.Title }
	if got, want := section(s, SecPRs, title), []string{"ci failed new", "ci failed old", "conflicts", "blocked", "draft", "1 Dependabot PR"}; !slices.Equal(got, want) {
		t.Errorf("pull requests %q, want %q", got, want)
	}
	if got, want := section(s, SecReady, title), []string{"ready old", "ready new"}; !slices.Equal(got, want) {
		t.Errorf("ready to merge %q, want %q", got, want)
	}
}

func TestActionsRunnersOrder(t *testing.T) {
	s := model.Snapshot{GeneratedAt: now, Repos: []model.Repo{{FullName: "acme/api", Runs: []model.Run{
		{Workflow: "queued-new", Status: "queued", StartedAt: now.Add(-time.Minute)},
		{Workflow: "queued-old", Status: "queued", StartedAt: now.Add(-time.Hour)},
		{Workflow: "old", Status: "in_progress", StartedAt: now.Add(-time.Hour)},
		{Workflow: "new", Status: "in_progress", StartedAt: now.Add(-time.Minute)},
	}}}, Runners: []model.Runners{{Scope: "acme", Status: model.Status{LastGood: now}, Runners: []model.Runner{
		{Name: "a", Online: true}, {Name: "b", Online: true, Busy: true}, {Name: "c"}}}}}
	if got, want := section(s, SecActions, func(r Row) string { return r.Title }), []string{"new · ", "old · ", "queued-old · ", "queued-new · "}; !slices.Equal(got, want) {
		t.Errorf("actions %q, want %q", got, want)
	}
	if got, want := section(s, SecRunners, func(r Row) string { return r.Title }), []string{"c", "b", "a"}; !slices.Equal(got, want) {
		t.Errorf("runners %q, want %q", got, want)
	}
}
