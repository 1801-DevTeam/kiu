package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1801-DevTeam/kiu/internal/approval"
	"github.com/1801-DevTeam/kiu/internal/config"
	"github.com/1801-DevTeam/kiu/internal/gh"
	"github.com/1801-DevTeam/kiu/internal/model"
)

// fakeGH answers gh calls from recorded responses in testdata, keyed by the REST
// path or "graphql". It never starts a process.
type fakeGH struct {
	t      *testing.T
	routes map[string]string // key -> testdata file
	delay  time.Duration     // makes concurrent calls overlap

	mu                sync.Mutex
	calls             []string
	inFlight, maxSeen int
}

func (f *fakeGH) LookPath(string) (string, error) { return "/usr/bin/gh", nil }

func (f *fakeGH) Run(_ context.Context, _ string, args, _ []string) ([]byte, []byte, error) {
	if args[0] == "auth" {
		return nil, nil, nil
	}
	key := args[len(args)-1]
	if args[1] == "graphql" {
		key = "graphql"
	}
	f.mu.Lock()
	f.calls = append(f.calls, key)
	f.inFlight++
	f.maxSeen = max(f.maxSeen, f.inFlight)
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.inFlight--; f.mu.Unlock() }()
	time.Sleep(f.delay)
	file, ok := f.routes[key]
	if !ok {
		f.t.Errorf("unexpected gh call %q", key) // Errorf: may run off the test goroutine
		return nil, nil, errors.New("unexpected call")
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join("testdata", file)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		f.t.Error(err)
	}
	return data, nil, nil
}

var now = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

func baseRoutes() map[string]string {
	return map[string]string{
		"graphql": "graphql_owner.http",
		"repos/acme/api/actions/runs?per_page=30":                                    "runs_api.http",
		"repos/acme/web/actions/runs?per_page=30":                                    "runs_web.http",
		"repos/acme/api/actions/workflows/deploy.yml/runs?branch=release&per_page=1": "deploy_release.http",
		"repos/acme/web/actions/workflows/deploy.yml/runs?branch=main&per_page=1":    "not_found.http",
		"orgs/acme/actions/runners?per_page=100":                                     "runners_org.http",
	}
}

func newFetcher(t *testing.T, routes map[string]string, mod func(*config.Config)) (*Fetcher, *fakeGH) {
	t.Helper()
	cfg := config.Default()
	cfg.Owners = []string{"acme"}
	cfg.DeployWorkflow = "deploy.yml"
	if mod != nil {
		mod(&cfg)
	}
	fake := &fakeGH{t: t, routes: routes}
	c := gh.New(fake, time.Second)
	if err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	f := NewFetcher(c, cfg, func() time.Time { return now })
	f.workers = 1 // fixed call order; TestParallelRefresh covers the default
	return f, fake
}

func TestParallelRefresh(t *testing.T) {
	seq, _ := newFetcher(t, baseRoutes(), nil)
	want := seq.Refresh(context.Background())

	routes := baseRoutes()
	routes["orgs/acme2/actions/runners?per_page=100"] = "runners_org.http"
	f, fake := newFetcher(t, routes, func(c *config.Config) { c.Owners = []string{"acme", "acme2"} })
	f.workers = gh.MaxParallel
	fake.delay = 20 * time.Millisecond
	var stages []Progress
	f.Progress = func(p Progress) { stages = append(stages, p) }
	got := f.Refresh(context.Background())

	if fake.maxSeen > gh.MaxParallel || fake.maxSeen < 2 {
		t.Errorf("gh calls at once = %d, want 2..%d", fake.maxSeen, gh.MaxParallel)
	}
	if repo(t, got, "acme/api").PullRequests[0].Ready != repo(t, want, "acme/api").PullRequests[0].Ready ||
		len(got.Runners) != 2 || len(got.Repos) != len(want.Repos) {
		t.Errorf("parallel snapshot differs:\n%+v\n%+v", got, want)
	}
	var partial *Progress
	last := stages[len(stages)-1]
	for i := range stages {
		if stages[i].Partial != nil {
			partial = &stages[i]
		}
	}
	if partial == nil || !partial.Partial.Partial || len(partial.Partial.Repos) == 0 {
		t.Errorf("no partial snapshot in %+v", stages)
	}
	if last.Stage != "repositories" || last.Done != last.Total || last.Total == 0 {
		t.Errorf("last progress = %+v", last)
	}
}

func TestBudgetNeverExceededInParallel(t *testing.T) {
	f, fake := newFetcher(t, baseRoutes(), func(c *config.Config) { c.RequestBudget = 3 })
	f.workers = gh.MaxParallel
	fake.delay = 5 * time.Millisecond
	f.Refresh(context.Background())
	rest := 0
	for _, c := range fake.calls {
		if c != "graphql" {
			rest++
		}
	}
	if rest > 3 {
		t.Errorf("%d REST calls with a budget of 3: %v", rest, fake.calls)
	}
}

func repo(t *testing.T, s model.Snapshot, name string) model.Repo {
	t.Helper()
	for _, r := range s.Repos {
		if r.FullName == name {
			return r
		}
	}
	t.Fatalf("repo %s not in snapshot", name)
	return model.Repo{}
}

func TestReadyWithoutApproval(t *testing.T) {
	f, _ := newFetcher(t, baseRoutes(), func(c *config.Config) { c.RequireApproval = false })
	api := repo(t, f.Refresh(context.Background()), "acme/api")
	for _, why := range api.PullRequests[1].NotReadyBecause { // #105 has an outdated approval
		if strings.HasPrefix(why, "approval") {
			t.Errorf("#105 must not wait for an approval: %v", api.PullRequests[1].NotReadyBecause)
		}
	}
}

func TestRefreshFullCycle(t *testing.T) {
	f, fake := newFetcher(t, baseRoutes(), nil)
	s := f.Refresh(context.Background())

	if len(s.Repos) != 2 {
		t.Fatalf("archived repo must be skipped, got %d repos", len(s.Repos))
	}
	api := repo(t, s, "acme/api")
	if api.PRNotice != "showing 2 of 25" {
		t.Errorf("PR notice = %q", api.PRNotice)
	}
	p104, p105 := api.PullRequests[0], api.PullRequests[1]
	if !p104.Ready || p104.Approval != approval.Approved {
		t.Errorf("#104 should be ready: %+v", p104)
	}
	if p105.Ready || p105.Approval != approval.Stale {
		t.Errorf("#105 should be blocked with stale approval: %+v", p105)
	}
	if len(api.Runs) != 1 || api.Runs[0].Status != "in_progress" {
		t.Errorf("runs = %+v", api.Runs)
	}
	want := map[string]approval.Deploy{"main": approval.DeployGreen, "release": approval.DeployFailed}
	for _, d := range api.Deploys {
		if want[d.Branch] != d.State {
			t.Errorf("deploy %s = %s, want %s", d.Branch, d.State, want[d.Branch])
		}
	}
	web := repo(t, s, "acme/web")
	if len(web.Deploys) != 1 || web.Deploys[0].State != approval.DeployNotConfigured {
		t.Errorf("web deploy = %+v", web.Deploys)
	}
	if len(s.Runners) != 1 || s.Runners[0].Notice != "showing 3 of 120" || len(s.Runners[0].Runners) != 3 {
		t.Errorf("runners = %+v", s.Runners)
	}
	if s.RateLimit.Remaining == 0 || s.RateLimit.Limit != 5000 {
		t.Errorf("rate limit = %+v", s.RateLimit)
	}
	// Priority: the repo with open PRs first, runners right after it.
	wantOrder := []string{"graphql", "repos/acme/api/actions/runs?per_page=30",
		"repos/acme/api/actions/workflows/deploy.yml/runs?branch=release&per_page=1",
		"orgs/acme/actions/runners?per_page=100", "repos/acme/web/actions/runs?per_page=30",
		"repos/acme/web/actions/workflows/deploy.yml/runs?branch=main&per_page=1"}
	if strings.Join(fake.calls, "\n") != strings.Join(wantOrder, "\n") {
		t.Errorf("calls:\n%s", strings.Join(fake.calls, "\n"))
	}

	// The repository without the deploy workflow is remembered: no second 404 call.
	fake.calls = nil
	f.Refresh(context.Background())
	for _, c := range fake.calls {
		if strings.Contains(c, "acme/web/actions/workflows") {
			t.Errorf("not-configured deploy checked again: %s", c)
		}
	}
}

func TestRunnersNoAccess(t *testing.T) {
	r := baseRoutes()
	r["orgs/acme/actions/runners?per_page=100"] = "forbidden.http"
	f, _ := newFetcher(t, r, nil)
	s := f.Refresh(context.Background())
	if !s.Runners[0].NoAccess || len(s.Runners[0].Runners) != 0 {
		t.Errorf("want no access, got %+v", s.Runners[0])
	}
}

func TestBudgetExhausted(t *testing.T) {
	f, fake := newFetcher(t, baseRoutes(), func(c *config.Config) { c.RequestBudget = 1 }) // below the config minimum, to test the cap
	s := f.Refresh(context.Background())
	api := repo(t, s, "acme/api")
	if !api.Actions.Fresh() {
		t.Errorf("first repo should be refreshed")
	}
	var release model.Deploy
	for _, d := range api.Deploys {
		if d.Branch == "release" {
			release = d
		}
	}
	if !release.Status.NotRefreshed || release.State != approval.DeployUnknown {
		t.Errorf("release deploy should be unknown and not refreshed: %+v", release)
	}
	if api.PullRequests[1].Ready {
		t.Error("PR whose base deploy was skipped must not be ready")
	}
	if web := repo(t, s, "acme/web"); !web.Actions.NotRefreshed {
		t.Errorf("web should be not refreshed: %+v", web.Actions)
	}
	if !s.Runners[0].Status.NotRefreshed {
		t.Error("runners should be not refreshed")
	}
	if len(fake.calls) != 2 { // graphql + one REST call
		t.Errorf("calls = %v", fake.calls)
	}
}

func TestRateLimitBackoff(t *testing.T) {
	for _, file := range []string{"rate_limited_403.http", "rate_limited_429.http"} {
		t.Run(file, func(t *testing.T) {
			r := baseRoutes()
			r["repos/acme/api/actions/runs?per_page=30"] = file
			f, fake := newFetcher(t, r, nil)
			s := f.Refresh(context.Background())
			api := repo(t, s, "acme/api")
			if api.Actions.Error == "" {
				t.Errorf("want an error on api actions")
			}
			if api.PullRequests[0].Ready {
				t.Error("PR must not be ready when its deploy data failed")
			}
			if web := repo(t, s, "acme/web"); !web.Actions.NotRefreshed {
				t.Error("calls after the rate limit must be skipped")
			}
			if f.Interval() != 2*time.Minute || !s.RateLimit.BackoffUntil.Equal(now.Add(2*time.Minute)) {
				t.Errorf("interval %s, backoff until %s", f.Interval(), s.RateLimit.BackoffUntil)
			}
			// While backing off, no call is made at all.
			fake.calls = nil
			f.Refresh(context.Background())
			if len(fake.calls) != 0 {
				t.Errorf("calls during back-off: %v", fake.calls)
			}
		})
	}
}

func TestBackoffDoublesUpToCap(t *testing.T) {
	r := baseRoutes()
	r["repos/acme/api/actions/runs?per_page=30"] = "rate_limited_429.http"
	cur := now
	f, _ := newFetcher(t, r, nil)
	f.now = func() time.Time { return cur }
	var got []time.Duration
	for range 6 {
		f.Refresh(context.Background())
		got = append(got, f.Interval())
		cur = f.backoffUntil // wait until the back-off ends
	}
	want := []time.Duration{2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute, 15 * time.Minute}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("intervals = %v, want %v", got, want)
		}
	}
}

func TestLowQuotaBacksOff(t *testing.T) {
	r := baseRoutes()
	dir := t.TempDir()
	data, _ := os.ReadFile(filepath.Join("testdata", "runs_api.http"))
	low := strings.Replace(string(data), "X-Ratelimit-Remaining: 4989", "X-Ratelimit-Remaining: 400", 1)
	if err := os.WriteFile(filepath.Join(dir, "low.http"), []byte(low), 0o600); err != nil {
		t.Fatal(err)
	}
	r["repos/acme/api/actions/runs?per_page=30"] = filepath.Join(dir, "low.http")
	f, _ := newFetcher(t, r, nil)
	s := f.Refresh(context.Background())
	if !repo(t, s, "acme/api").Actions.Fresh() {
		t.Error("the response under 10 % quota is still used")
	}
	if s.RateLimit.BackoffUntil.IsZero() {
		t.Error("quota under 10 % must start the back-off")
	}
}

func TestFailedRefreshKeepsLastGoodData(t *testing.T) {
	r := baseRoutes()
	f, fake := newFetcher(t, r, nil)
	first := f.Refresh(context.Background())
	later := now.Add(5 * time.Minute)
	f.now = func() time.Time { return later }
	fake.routes["graphql"] = "forbidden.http"
	s := f.Refresh(context.Background())
	api := repo(t, s, "acme/api")
	if api.PRStatus.Error == "" || !api.PRStatus.LastGood.Equal(now) {
		t.Errorf("PR status = %+v", api.PRStatus)
	}
	if len(api.PullRequests) != len(repo(t, first, "acme/api").PullRequests) {
		t.Error("previous PRs must still be shown")
	}
	for _, p := range api.PullRequests {
		if p.Ready {
			t.Errorf("#%d must not be ready on stale data", p.Number)
		}
	}
	if s.Owners[0].Status.Error == "" {
		t.Error("owner should carry the error")
	}
}

func TestMayBeIncomplete(t *testing.T) {
	// A finished run closes the page, yet an older run may still wait.
	runs := []runJSON{{Status: "completed"}}
	if _, inc := activeRuns(runsJSON{TotalCount: 2, WorkflowRuns: runs}); !inc {
		t.Error("more runs than read must be incomplete")
	}
	if _, inc := activeRuns(runsJSON{TotalCount: 1, WorkflowRuns: runs}); inc {
		t.Error("every run was read")
	}
}

func TestGitHubMergeRulesAndTruncationReachTheRule(t *testing.T) {
	var p prNode
	body := `{"mergeStateStatus":"BLOCKED","reviewDecision":"REVIEW_REQUIRED","comments":{"totalCount":21,"nodes":[{"body":"x"}]}}`
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatal(err)
	}
	if p.MergeState != "BLOCKED" || p.Decision != "REVIEW_REQUIRED" || !approvalInput(p, approval.CommentRule{}).CommentsTruncated {
		t.Errorf("decoded %+v", p)
	}
	r := model.Repo{PullRequests: []model.PullRequest{{MergeState: p.MergeState, ReviewDecision: p.Decision}}}
	evaluateReady(&r, false)
	why := strings.Join(r.PullRequests[0].NotReadyBecause, ",")
	if !strings.Contains(why, "github REVIEW_REQUIRED") || !strings.Contains(why, "github BLOCKED") {
		t.Errorf("why = %s", why)
	}
}

func TestDeployState(t *testing.T) {
	cases := map[[2]string]approval.Deploy{
		{"in_progress", ""}:        approval.DeployRunning,
		{"queued", ""}:             approval.DeployRunning,
		{"completed", "success"}:   approval.DeployGreen,
		{"completed", "failure"}:   approval.DeployFailed,
		{"completed", "timed_out"}: approval.DeployFailed,
		{"completed", "cancelled"}: approval.DeployCancelled,
		{"completed", "skipped"}:   approval.DeployUnknown,
		{"weird", ""}:              approval.DeployUnknown,
	}
	for in, want := range cases {
		if got := deployState(runJSON{Status: in[0], Conclusion: in[1]}); got != want {
			t.Errorf("%v = %s, want %s", in, got, want)
		}
	}
}

func TestWorkflowPathMatch(t *testing.T) {
	if !isWorkflow(runJSON{Path: ".github/workflows/deploy.yml@refs/heads/main"}, "deploy.yml") {
		t.Error("path with @ref should match")
	}
	if isWorkflow(runJSON{Path: ".github/workflows/predeploy.yml"}, "deploy.yml") {
		t.Error("suffix match must not count")
	}
}

func TestGraphQLLowQuotaBacksOff(t *testing.T) {
	data, _ := os.ReadFile(filepath.Join("testdata", "graphql_owner.http"))
	low := strings.Replace(string(data), "X-Ratelimit-Remaining: 4990", "X-Ratelimit-Remaining: 100", 1)
	p := filepath.Join(t.TempDir(), "low.http")
	if err := os.WriteFile(p, []byte(low), 0o600); err != nil {
		t.Fatal(err)
	}
	r := baseRoutes()
	r["graphql"] = p
	f, fake := newFetcher(t, r, nil)
	s := f.Refresh(context.Background())
	if s.RateLimit.GraphQLRemaining != 100 || s.RateLimit.BackoffUntil.IsZero() {
		t.Errorf("rate limit = %+v", s.RateLimit)
	}
	if len(fake.calls) != 1 {
		t.Errorf("no REST call after a low GraphQL quota, got %v", fake.calls)
	}
}

func TestDefaultOwnersCountInBudget(t *testing.T) {
	r := baseRoutes()
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("HTTP/2.0 200 OK\nX-Ratelimit-Limit: 5000\nX-Ratelimit-Remaining: 4000\n\n"+body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	r["user"] = write("user.http", `{"login":"acme"}`)
	r["user/orgs?per_page=100"] = write("orgs.http", `[]`)
	f, fake := newFetcher(t, r, func(c *config.Config) { c.Owners = nil; c.RequestBudget = 3 })
	s := f.Refresh(context.Background())
	if len(s.Owners) != 1 || s.Owners[0].Login != "acme" {
		t.Fatalf("owners = %+v", s.Owners)
	}
	rest := 0
	for _, c := range fake.calls {
		if c != "graphql" {
			rest++
		}
	}
	if rest != 3 {
		t.Errorf("REST calls = %d (%v), want the budget of 3", rest, fake.calls)
	}
}

func TestNewRunsOverrideNotConfiguredMemory(t *testing.T) {
	f, fake := newFetcher(t, baseRoutes(), nil)
	f.Refresh(context.Background()) // acme/web: deploy.yml 404 -> remembered
	fake.routes["repos/acme/web/actions/runs?per_page=30"] = "runs_web_deploy_failed.http"
	s := f.Refresh(context.Background())
	web := repo(t, s, "acme/web")
	if len(web.Deploys) != 1 || web.Deploys[0].State != approval.DeployFailed {
		t.Errorf("a deploy run in the page must win over the cache: %+v", web.Deploys)
	}
	if _, ok := f.notConfigured["acme/web"]; ok {
		t.Error("cache entry must be dropped")
	}
}

func TestGraphQLPaginationStopsOnLowQuota(t *testing.T) {
	data, _ := os.ReadFile(filepath.Join("testdata", "graphql_owner.http"))
	low := strings.Replace(string(data), "X-Ratelimit-Remaining: 4990", "X-Ratelimit-Remaining: 100", 1)
	low = strings.Replace(low, `"hasNextPage":false`, `"hasNextPage":true`, 1)
	p := filepath.Join(t.TempDir(), "low.http")
	if err := os.WriteFile(p, []byte(low), 0o600); err != nil {
		t.Fatal(err)
	}
	r := baseRoutes()
	r["graphql"] = p
	f, fake := newFetcher(t, r, func(c *config.Config) { c.RepoLimit = 100 })
	f.Refresh(context.Background())
	if len(fake.calls) != 1 {
		t.Errorf("pagination must stop under 10 %% quota, calls %v", fake.calls)
	}
}

func TestDeployOnOtherBranchDropsNotConfiguredMemory(t *testing.T) {
	f, fake := newFetcher(t, baseRoutes(), nil)
	f.Refresh(context.Background()) // acme/web: deploy.yml 404 -> remembered
	fake.routes["repos/acme/web/actions/runs?per_page=30"] = "runs_web_deploy_other_branch.http"
	fake.routes["repos/acme/web/actions/workflows/deploy.yml/runs?branch=main&per_page=1"] = "runs_web.http"
	fake.calls = nil
	s := f.Refresh(context.Background())
	web := repo(t, s, "acme/web")
	if len(web.Deploys) != 1 || web.Deploys[0].State != approval.DeployNone {
		t.Errorf("main must be checked again once the workflow is seen: %+v", web.Deploys)
	}
	if !slices.Contains(fake.calls, "repos/acme/web/actions/workflows/deploy.yml/runs?branch=main&per_page=1") {
		t.Errorf("want the fallback call for main, calls %v", fake.calls)
	}
}

func TestPreviousSnapshotNeverChanged(t *testing.T) {
	f, fake := newFetcher(t, baseRoutes(), nil)
	first := f.Refresh(context.Background())
	before := fmt.Sprintf("%+v", first)
	// Every REST call now fails: the new snapshot marks old data, the old one stays.
	fake.mu.Lock()
	for k := range fake.routes {
		if k != "graphql" {
			fake.routes[k] = "forbidden.http"
		}
	}
	fake.mu.Unlock()
	f.Refresh(context.Background())
	if after := fmt.Sprintf("%+v", first); after != before {
		t.Errorf("previous snapshot changed:\n%s\n%s", before, after)
	}
}

type panicGH struct{ *fakeGH }

func (p panicGH) Run(ctx context.Context, bin string, args, env []string) ([]byte, []byte, error) {
	if strings.Contains(args[len(args)-1], "runners") {
		panic("boom")
	}
	return p.fakeGH.Run(ctx, bin, args, env)
}

func TestWorkerPanicReachesCaller(t *testing.T) {
	fake := &fakeGH{t: t, routes: baseRoutes()}
	c := gh.New(panicGH{fake}, time.Second)
	if err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Owners, cfg.DeployWorkflow = []string{"acme"}, "deploy.yml"
	f := NewFetcher(c, cfg, func() time.Time { return now })
	defer func() {
		if p := recover(); p != "boom" {
			t.Errorf("recovered %v, want boom", p)
		}
	}()
	f.Refresh(context.Background())
	t.Error("Refresh must panic in the caller")
}

func TestRunnersOffMakesNoCall(t *testing.T) {
	f, fake := newFetcher(t, baseRoutes(), func(c *config.Config) { c.Runners = false })
	s := f.Refresh(context.Background())
	for _, c := range fake.calls {
		if strings.Contains(c, "runners") {
			t.Errorf("runner call with runners = false: %s", c)
		}
	}
	if len(s.Runners) != 0 {
		t.Errorf("runners = %+v", s.Runners)
	}
}

// A repository with its own entry: its workflow, its branch, and no hold on the
// pull requests into the branches that deploy nothing.
func TestDeployPerRepository(t *testing.T) {
	routes := baseRoutes()
	routes["repos/acme/web/actions/workflows/ship.yml/runs?per_page=1"] = "not_found.http"
	f, _ := newFetcher(t, routes, func(c *config.Config) {
		c.DeployRepos = []string{"acme/api: deploy.yml@release", "acme/web: ship.yml@*"}
		c.ActiveDays = 1
	})
	s := f.Refresh(context.Background())
	api := repo(t, s, "acme/api")
	got := map[string]approval.Deploy{}
	for _, d := range api.Deploys {
		got[d.Branch] = d.State
	}
	if api.DeployBranch != "release" || got["release"] != approval.DeployFailed || got["main"] != approval.DeployNotConfigured {
		t.Errorf("api: branch %q, deploys %v", api.DeployBranch, got)
	}
	web := repo(t, s, "acme/web")
	if !web.DeployOwn || len(web.Deploys) != 1 || web.Deploys[0].Branch != "*" {
		t.Errorf("web: %+v", web.Deploys)
	}
}

func TestRunTitle(t *testing.T) {
	merge := "Merge pull request #12 from acme/fix"
	for msg, want := range map[string]string{merge + "\n\nFix the form\n\nmore": "Fix the form (#12)", merge: merge, "": merge} {
		r := runJSON{Title: merge}
		r.HeadCommit.Message = msg
		if got := runTitle(r); got != want {
			t.Errorf("%q: %q, want %q", msg, got, want)
		}
	}
	if got := runTitle(runJSON{Title: "Plain commit"}); got != "Plain commit" {
		t.Errorf("plain: %q", got)
	}
}

// The deploy of any branch or tag holds the pull requests into every branch.
func TestDeployOfAnyBranchHoldsPullRequests(t *testing.T) {
	for state, ready := range map[approval.Deploy]bool{approval.DeployFailed: false, approval.DeployGreen: true} {
		fresh := model.Status{LastGood: now}
		r := model.Repo{DefaultBranch: "main", DeployBranch: "*", PRStatus: fresh,
			Deploys: []model.Deploy{{Branch: "*", State: state, Status: fresh}},
			PullRequests: []model.PullRequest{{BaseBranch: "main", Checks: approval.ChecksGreen, Approval: approval.Approved,
				Mergeable: "MERGEABLE", MergeState: "CLEAN"}}}
		evaluateReady(&r, false)
		if p := r.PullRequests[0]; p.Ready != ready {
			t.Errorf("%s: ready %v, because %v", state, p.Ready, p.NotReadyBecause)
		}
	}
}
