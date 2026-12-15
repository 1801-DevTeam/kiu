// Package github gathers the snapshot kiu shows, through the gh package.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/1801-DevTeam/kiu/internal/approval"
	"github.com/1801-DevTeam/kiu/internal/config"
	"github.com/1801-DevTeam/kiu/internal/gh"
	"github.com/1801-DevTeam/kiu/internal/model"
)

// MaxBackoff caps the refresh interval while GitHub is rate limiting.
const MaxBackoff = 15 * time.Minute

// notConfiguredTTL is how long a repository without the deploy workflow is
// remembered before kiu checks again.
const notConfiguredTTL = time.Hour

var errSkipped = errors.New("not refreshed")

// Fetcher builds snapshots. It keeps the previous snapshot so that data whose
// latest refresh failed is still shown, marked with its age.
type Fetcher struct {
	gh  *gh.Client
	cfg config.Config
	now func() time.Time

	owners        []string
	prev          model.Snapshot
	interval      time.Duration
	backoffUntil  time.Time
	rate          model.RateLimit
	notConfigured map[string]time.Time

	// Progress, when set, is called as a refresh advances, from any goroutine
	// but never concurrently.
	Progress func(Progress)

	workers int // repository jobs run at once; tests set 1 for a fixed order

	mu sync.Mutex // guards the cycle, rate and notConfigured during a refresh
}

// Progress reports how far a refresh is.
type Progress struct {
	Stage string // "owners" or "repositories"
	Done  int
	Total int
	// Partial, once the pull requests are read, is a snapshot whose Actions and
	// deploy data are still being read. It is a copy owned by the receiver.
	Partial *model.Snapshot
}

// NewFetcher returns a fetcher; now may be nil for time.Now.
func NewFetcher(c *gh.Client, cfg config.Config, now func() time.Time) *Fetcher {
	if now == nil {
		now = time.Now
	}
	return &Fetcher{gh: c, cfg: cfg, now: now, owners: cfg.Owners, interval: cfg.Refresh, notConfigured: map[string]time.Time{}, workers: gh.MaxParallel}
}

// Interval is the delay before the next refresh (longer while backing off).
func (f *Fetcher) Interval() time.Duration { return f.interval }

// cycle is the state of one refresh.
type cycle struct {
	left        int  // REST calls left in the budget
	rateLimited bool // GitHub refused or the quota fell below 10 %
}

// Refresh fetches a new snapshot.
func (f *Fetcher) Refresh(ctx context.Context) model.Snapshot {
	now := f.now()
	cy := &cycle{left: f.cfg.RequestBudget}
	if now.Before(f.backoffUntil) {
		cy.left = 0
		cy.rateLimited = true
	}
	snap := model.Snapshot{GeneratedAt: now}

	if len(f.owners) == 0 && !cy.rateLimited {
		owners, err := f.defaultOwners(ctx, cy)
		if err != nil {
			snap.Owners = []model.Owner{{Login: "(default owners)", Status: model.Status{Error: err.Error()}}}
		}
		f.owners = owners
	}

	// Progress is counted and reported under one lock, so reports arrive in order.
	var progressMu sync.Mutex
	report := func(p Progress) {
		if f.Progress != nil {
			f.Progress(p)
		}
	}
	step := func(stage string, done *int, total int) {
		progressMu.Lock()
		defer progressMu.Unlock()
		*done++
		report(Progress{Stage: stage, Done: *done, Total: total})
	}

	// Owners in parallel; the gh client limits how many processes run at once.
	type ownerResult struct {
		owner model.Owner
		repos []model.Repo
	}
	results := make([]ownerResult, len(f.owners))
	ownerDone := make([]bool, len(f.owners))
	var wg sync.WaitGroup
	var doneOwners int
	// A panic in a worker would kill the process; it is caught and raised
	// again in this goroutine once the workers stop, so callers can recover it.
	var panicked any
	var panicOnce sync.Once
	guard := func(fn func()) {
		defer func() {
			if p := recover(); p != nil {
				panicOnce.Do(func() { panicked = p })
			}
		}()
		fn()
	}
	report(Progress{Stage: "owners", Total: len(f.owners)})
	for i, login := range f.owners {
		wg.Add(1)
		go func() {
			defer wg.Done()
			guard(func() {
				o, rs := f.refreshOwner(ctx, cy, login, now)
				progressMu.Lock()
				defer progressMu.Unlock()
				results[i], ownerDone[i] = ownerResult{o, rs}, true
				doneOwners++
				// Pull requests of the owners read so far, shown while the rest arrives.
				partial := model.Snapshot{GeneratedAt: now, Partial: true, Runners: f.prev.Runners, RateLimit: f.rateSnapshot()}
				var done []*model.Repo
				for j := range results {
					if ownerDone[j] {
						partial.Owners = append(partial.Owners, results[j].owner)
						for k := range results[j].repos {
							if f.cfg.Wants(results[j].repos[k].FullName) {
								done = append(done, &results[j].repos[k])
							}
						}
					}
				}
				partial.Repos = copyRepos(done)
				report(Progress{Stage: "owners", Done: doneOwners, Total: len(f.owners), Partial: &partial})
			})
		}()
	}
	wg.Wait()
	if panicked != nil {
		panic(panicked)
	}

	repoByName := map[string]*model.Repo{}
	var repos []*model.Repo
	for _, res := range results {
		snap.Owners = append(snap.Owners, res.owner)
		for i := range res.repos {
			r := &res.repos[i]
			if _, dup := repoByName[r.FullName]; dup || !f.cfg.Wants(r.FullName) {
				continue
			}
			repoByName[r.FullName] = r
			repos = append(repos, r)
		}
	}

	// Priority: repositories with open pull requests first, then other active
	// ones, most recently pushed first; runners right after the PR repositories.
	sort.SliceStable(repos, func(i, j int) bool {
		pi, pj := len(repos[i].PullRequests) > 0, len(repos[j].PullRequests) > 0
		if pi != pj {
			return pi
		}
		return repos[i].PushedAt.After(repos[j].PushedAt)
	})
	activeSince := now.Add(-time.Duration(f.cfg.ActiveDays) * 24 * time.Hour)

	partial := snap
	partial.Partial = true
	partial.Repos = copyRepos(repos)
	partial.Runners = f.prev.Runners
	partial.RateLimit = f.rateSnapshot()

	// Jobs run in priority order on MaxParallel workers.
	var jobs []func()
	runnersQueued := false
	queueRunners := func() {
		jobs = append(jobs, func() { snap.Runners = f.refreshRunners(ctx, cy, snap.Owners, now) })
		runnersQueued = true
	}
	for _, r := range repos {
		if len(r.PullRequests) == 0 && !runnersQueued {
			queueRunners()
		}
		if len(r.PullRequests) > 0 || r.DeployOwn || r.PushedAt.After(activeSince) {
			jobs = append(jobs, func() { f.refreshActions(ctx, cy, r, now) })
		} else {
			// Inactive: its Actions and deploys are not watched.
			r.Actions, r.Runs, r.Deploys, r.MayBeIncomplete = model.Status{}, nil, nil, false
		}
	}
	if !runnersQueued {
		queueRunners()
	}
	report(Progress{Stage: "repositories", Total: len(jobs), Partial: &partial})
	queue := make(chan func())
	var doneJobs int
	// Calls already running when GitHub starts refusing still finish; later
	// ones are skipped. A panicking job does not stop its worker, so the queue
	// always drains.
	for range f.workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range queue {
				guard(job)
				step("repositories", &doneJobs, len(jobs))
			}
		}()
	}
	for _, job := range jobs {
		queue <- job
	}
	close(queue)
	wg.Wait()
	if panicked != nil {
		panic(panicked)
	}

	snap.Repos = []model.Repo{}
	for _, r := range repos {
		evaluateReady(r, !f.cfg.RequireApproval)
		// Empty lists, not null, in --json output.
		r.PullRequests = nonNil(r.PullRequests)
		r.Runs = nonNil(r.Runs)
		r.Deploys = nonNil(r.Deploys)
		snap.Repos = append(snap.Repos, *r)
	}
	snap.Owners = nonNil(snap.Owners)
	snap.Runners = nonNil(snap.Runners)
	for i := range snap.Runners {
		snap.Runners[i].Runners = nonNil(snap.Runners[i].Runners)
	}

	if cy.rateLimited {
		if now.Before(f.backoffUntil) {
			// Still waiting: keep the current interval.
		} else {
			f.interval = min(2*f.interval, MaxBackoff)
			f.backoffUntil = now.Add(f.interval)
		}
	} else {
		f.interval = f.cfg.Refresh
		f.backoffUntil = time.Time{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rate.Interval = f.interval
	f.rate.BackoffUntil = f.backoffUntil
	snap.RateLimit = f.rate
	f.prev = snap
	return snap
}

// get makes one budgeted REST call. It returns errSkipped when the budget is
// spent or GitHub is rate limiting.
func (f *Fetcher) get(ctx context.Context, cy *cycle, e gh.Endpoint) (gh.Response, error) {
	f.mu.Lock()
	if cy.rateLimited || cy.left <= 0 {
		f.mu.Unlock()
		return gh.Response{}, errSkipped
	}
	cy.left--
	f.mu.Unlock()
	resp, err := f.gh.Get(ctx, e)
	if err != nil {
		return resp, err
	}
	if f.observe(cy, resp) {
		return resp, errRateLimited{resp}
	}
	return resp, nil
}

// observe records the quota headers of a REST or GraphQL response and starts the
// back-off when GitHub refused the call or the quota fell below 10 %. It
// reports whether the call itself was refused.
func (f *Fetcher) observe(cy *cycle, resp gh.Response) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if rem, lim, reset, ok := resp.RateLimit(); ok {
		low := lim > 0 && rem*10 < lim
		if resp.Header["x-ratelimit-resource"] == "graphql" {
			f.rate.GraphQLRemaining, f.rate.GraphQLLimit = rem, lim
		} else {
			f.rate.Remaining, f.rate.Limit = rem, lim
		}
		// The displayed reset is the core quota's, or the one that is running out.
		if !reset.IsZero() && (resp.Header["x-ratelimit-resource"] != "graphql" || low || resp.RateLimited()) {
			f.rate.Reset = reset
		}
		if low {
			cy.rateLimited = true
		}
	}
	if resp.RateLimited() {
		cy.rateLimited = true
		return true
	}
	return false
}

func (f *Fetcher) defaultOwners(ctx context.Context, cy *cycle) ([]string, error) {
	resp, err := f.get(ctx, cy, gh.UserEndpoint())
	if err != nil {
		return nil, err
	}
	if resp.Status != 200 {
		return nil, fmt.Errorf("GET user: HTTP %d", resp.Status)
	}
	var u login
	if err := json.Unmarshal(resp.Body, &u); err != nil || !gh.ValidOwner(u.Login) {
		return nil, errors.New("GET user: unexpected response")
	}
	owners := []string{u.Login}
	resp, err = f.get(ctx, cy, gh.UserOrgsEndpoint())
	if err != nil {
		return nil, err
	}
	if resp.Status != 200 {
		return nil, fmt.Errorf("GET user/orgs: HTTP %d", resp.Status)
	}
	var orgs []login
	if err := json.Unmarshal(resp.Body, &orgs); err != nil {
		return nil, errors.New("GET user/orgs: unexpected response")
	}
	for _, o := range orgs {
		if gh.ValidOwner(o.Login) {
			owners = append(owners, o.Login)
		}
	}
	return owners, nil
}

// refreshOwner runs the PR query; on failure it returns the previous data of
// that owner, marked with the error.
func (f *Fetcher) refreshOwner(ctx context.Context, cy *cycle, login string, now time.Time) (model.Owner, []model.Repo) {
	prev := f.prevOwner(login)
	var data ownerRepos
	err := errSkipped
	if !f.limited(cy) {
		data, err = fetchOwner(ctx, f.gh, login, f.cfg.RepoLimit, f.cfg.ApprovalRule.Enabled,
			func(r gh.Response) (bool, bool) { refused := f.observe(cy, r); return refused, f.limited(cy) })
		var rl errRateLimited
		if errors.As(err, &rl) {
			f.mu.Lock()
			cy.rateLimited = true
			f.mu.Unlock()
		}
	}
	if err != nil {
		st := failed(err, prev.Status.LastGood)
		owner := prev
		owner.Login, owner.Status = login, st
		var repos []model.Repo
		for _, r := range f.prev.Repos {
			if ownerOf(r.FullName) == strings.ToLower(login) {
				r = cloneRepo(r) // the previous snapshot may be on screen: never change it
				r.PRStatus = failed(err, r.PRStatus.LastGood)
				repos = append(repos, r)
			}
		}
		return owner, repos
	}

	owner := model.Owner{Login: login, IsOrg: data.IsOrg, Status: model.Status{LastGood: now}}
	if data.TotalRepos > len(data.Repos) {
		owner.Notice = fmt.Sprintf("showing %d of %d repositories", len(data.Repos), data.TotalRepos)
	}
	rule := approval.CommentRule(f.cfg.ApprovalRule)
	var repos []model.Repo
	for _, n := range data.Repos {
		if n.IsArchived {
			continue
		}
		r := model.Repo{FullName: n.NameWithOwner, PushedAt: n.PushedAt, PRStatus: model.Status{LastGood: now}}
		if n.DefaultBranchRef != nil {
			r.DefaultBranch = n.DefaultBranchRef.Name
		}
		if n.PullRequests.TotalCount > len(n.PullRequests.Nodes) {
			r.PRNotice = fmt.Sprintf("showing %d of %d", len(n.PullRequests.Nodes), n.PullRequests.TotalCount)
		}
		for _, p := range n.PullRequests.Nodes {
			pr := model.PullRequest{
				Repo: n.NameWithOwner, Number: p.Number, Title: p.Title, URL: p.URL, Draft: p.IsDraft,
				HeadSHA: p.HeadRefOid, BaseBranch: p.BaseRefName, Mergeable: p.Mergeable, UpdatedAt: p.UpdatedAt,
				MergeState: p.MergeState, ReviewDecision: p.Decision,
				Checks:   approval.ChecksFromRollup(rollupState(p)),
				Approval: approval.Evaluate(approvalInput(p, rule)),
			}
			if p.Author != nil {
				pr.Author = p.Author.Login
			}
			r.PullRequests = append(r.PullRequests, pr)
		}
		r.DeployWorkflow, r.DeployBranch, r.DeployOwn = f.cfg.Deploy(r.FullName)
		if r.DeployBranch == "" {
			r.DeployBranch = r.DefaultBranch
		}
		// Actions and deploys start as "not refreshed" with the previous data;
		// refreshActions replaces them when it runs.
		if pr, ok := f.prevRepo(r.FullName); ok {
			r.Runs, r.Deploys, r.MayBeIncomplete = pr.Runs, pr.Deploys, pr.MayBeIncomplete
			r.Actions = skipped(pr.Actions.LastGood)
			for i := range r.Deploys {
				r.Deploys[i].Status = skipped(r.Deploys[i].Status.LastGood)
			}
		} else {
			r.Actions = model.Status{NotRefreshed: true}
		}
		repos = append(repos, r)
	}
	return owner, repos
}

// refreshActions fetches the runs page of a repository and its deploy states.
func (f *Fetcher) refreshActions(ctx context.Context, cy *cycle, r *model.Repo, now time.Time) {
	owner, name, _ := strings.Cut(r.FullName, "/")
	e, err := gh.RunsEndpoint(owner, name, runsPerPage)
	var page runsJSON
	if err == nil {
		var resp gh.Response
		resp, err = f.get(ctx, cy, e)
		if err == nil && resp.Status != 200 {
			err = fmt.Errorf("workflow runs: HTTP %d", resp.Status)
		}
		if err == nil {
			page, err = parseRuns(resp.Body)
		}
	}
	if err != nil {
		r.Actions = failed(err, r.Actions.LastGood)
		f.markDeploys(r, err)
		return
	}
	r.Actions = model.Status{LastGood: now}
	r.Runs, r.MayBeIncomplete = activeRuns(page)

	var branches []string
	if r.DefaultBranch != "" {
		branches = append(branches, r.DefaultBranch)
	}
	if r.DeployBranch != "" && !contains(branches, r.DeployBranch) {
		branches = append(branches, r.DeployBranch)
	}
	for _, p := range r.PullRequests {
		if p.BaseBranch != "" && !contains(branches, p.BaseBranch) {
			branches = append(branches, p.BaseBranch)
		}
	}
	// A run of the deploy workflow on any branch proves the repository has it.
	for _, run := range page.WorkflowRuns {
		if r.DeployWorkflow != "" && isWorkflow(run, r.DeployWorkflow) {
			f.mu.Lock()
			delete(f.notConfigured, r.FullName)
			f.mu.Unlock()
			break
		}
	}
	if r.DeployBranch == "*" { // one deploy for every branch
		branches = []string{"*"}
	}
	prev := r.Deploys
	r.Deploys = nil
	for _, b := range branches {
		r.Deploys = append(r.Deploys, f.deploy(ctx, cy, r, owner, name, b, page, prev, now))
	}
}

func (f *Fetcher) deploy(ctx context.Context, cy *cycle, r *model.Repo, owner, name, branch string, page runsJSON, prev []model.Deploy, now time.Time) model.Deploy {
	file := r.DeployWorkflow
	// A repository that deploys from one other branch deploys nothing from the rest.
	if file == "" || r.DeployBranch != r.DefaultBranch && branch != r.DeployBranch {
		return model.Deploy{Branch: branch, State: approval.DeployNotConfigured, Status: model.Status{LastGood: now}}
	}
	if run, ok := latestDeploy(page, file, branch); ok {
		return deployFromRun(branch, run, now)
	}
	f.mu.Lock()
	at, ok := f.notConfigured[r.FullName]
	f.mu.Unlock()
	if ok && now.Sub(at) < notConfiguredTTL {
		return model.Deploy{Branch: branch, State: approval.DeployNotConfigured, Status: model.Status{LastGood: at}}
	}
	old := model.Deploy{Branch: branch, State: approval.DeployUnknown}
	for _, d := range prev {
		if d.Branch == branch {
			old = d
		}
	}
	e, err := gh.WorkflowRunsEndpoint(owner, name, file, branch)
	if err != nil {
		return model.Deploy{Branch: branch, State: approval.DeployUnknown, Status: model.Status{Error: err.Error()}}
	}
	resp, err := f.get(ctx, cy, e)
	switch {
	case err != nil:
	case resp.Status == 404:
		f.mu.Lock()
		f.notConfigured[r.FullName] = now
		f.mu.Unlock()
		return model.Deploy{Branch: branch, State: approval.DeployNotConfigured, Status: model.Status{LastGood: now}}
	case resp.Status != 200:
		err = fmt.Errorf("deploy runs: HTTP %d", resp.Status)
	default:
		var runs runsJSON
		if runs, err = parseRuns(resp.Body); err == nil {
			if len(runs.WorkflowRuns) == 0 {
				return model.Deploy{Branch: branch, State: approval.DeployNone, Status: model.Status{LastGood: now}}
			}
			return deployFromRun(branch, runs.WorkflowRuns[0], now)
		}
	}
	old.Status = failed(err, old.Status.LastGood)
	return old
}

// markDeploys marks every deploy of r as failed or skipped, keeping old states.
func (f *Fetcher) markDeploys(r *model.Repo, err error) {
	for i := range r.Deploys {
		r.Deploys[i].Status = failed(err, r.Deploys[i].Status.LastGood)
	}
}

// refreshRunners fetches organisation runners and the configured repository runners.
func (f *Fetcher) refreshRunners(ctx context.Context, cy *cycle, owners []model.Owner, now time.Time) []model.Runners {
	var out []model.Runners
	if !f.cfg.Runners {
		return out
	}
	for _, o := range owners {
		if !o.IsOrg {
			continue
		}
		e, err := gh.OrgRunnersEndpoint(o.Login)
		out = append(out, f.runners(ctx, cy, o.Login, e, err, now))
	}
	for _, full := range f.cfg.RunnerRepos {
		owner, name, _ := strings.Cut(full, "/")
		e, err := gh.RepoRunnersEndpoint(owner, name)
		out = append(out, f.runners(ctx, cy, full, e, err, now))
	}
	return out
}

func (f *Fetcher) runners(ctx context.Context, cy *cycle, scope string, e gh.Endpoint, err error, now time.Time) model.Runners {
	prev := model.Runners{Scope: scope}
	for _, p := range f.prev.Runners {
		if p.Scope == scope {
			prev = p
		}
	}
	var resp gh.Response
	if err == nil {
		resp, err = f.get(ctx, cy, e)
	}
	if err == nil {
		switch resp.Status {
		case 200:
			list, notice, perr := parseRunners(resp.Body)
			if perr == nil {
				return model.Runners{Scope: scope, Status: model.Status{LastGood: now}, Notice: notice, Runners: list}
			}
			err = perr
		case 403, 404:
			return model.Runners{Scope: scope, Status: model.Status{LastGood: now}, NoAccess: true}
		default:
			err = fmt.Errorf("runners: HTTP %d", resp.Status)
		}
	}
	prev.Status = failed(err, prev.Status.LastGood)
	return prev
}

// evaluateReady sets Ready on every pull request of r.
func evaluateReady(r *model.Repo, approvalOptional bool) {
	for i := range r.PullRequests {
		p := &r.PullRequests[i]
		in := approval.ReadyInput{
			Draft: p.Draft, Checks: p.Checks, Approval: p.Approval, ApprovalOptional: approvalOptional, Mergeable: p.Mergeable,
			MergeState: p.MergeState, ReviewDecision: p.ReviewDecision,
			Deploy: approval.DeployUnknown, Fresh: r.PRStatus.Fresh(),
		}
		found := false
		for _, d := range r.Deploys {
			if d.Branch == p.BaseBranch || d.Branch == "*" {
				found = true
				in.Deploy = d.State
				if !d.Status.Fresh() {
					in.Fresh = false
				}
			}
		}
		if !found {
			in.Fresh = false
		}
		p.Ready, p.NotReadyBecause = approval.Ready(in)
	}
}

func (f *Fetcher) prevOwner(login string) model.Owner {
	for _, o := range f.prev.Owners {
		if strings.EqualFold(o.Login, login) {
			return o
		}
	}
	return model.Owner{Login: login}
}

// prevRepo returns a copy of the previous data of a repository, safe to change.
func (f *Fetcher) prevRepo(full string) (model.Repo, bool) {
	for _, r := range f.prev.Repos {
		if strings.EqualFold(r.FullName, full) {
			return cloneRepo(r), true
		}
	}
	return model.Repo{}, false
}

func failed(err error, lastGood time.Time) model.Status {
	if errors.Is(err, errSkipped) {
		return skipped(lastGood)
	}
	return model.Status{Error: err.Error(), LastGood: lastGood}
}

func skipped(lastGood time.Time) model.Status {
	return model.Status{NotRefreshed: true, LastGood: lastGood}
}

func ownerOf(full string) string {
	o, _, _ := strings.Cut(full, "/")
	return strings.ToLower(o)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// limited reports whether the cycle stopped calling GitHub.
func (f *Fetcher) limited(cy *cycle) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return cy.rateLimited
}

func (f *Fetcher) rateSnapshot() model.RateLimit {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rate
}

// copyRepos deep-copies the slices the refresh keeps changing.
func copyRepos(repos []*model.Repo) []model.Repo {
	out := make([]model.Repo, 0, len(repos))
	for _, r := range repos {
		out = append(out, cloneRepo(*r))
	}
	return out
}

func cloneRepo(r model.Repo) model.Repo {
	r.PullRequests = append([]model.PullRequest(nil), r.PullRequests...)
	for i := range r.PullRequests {
		r.PullRequests[i].NotReadyBecause = append([]string(nil), r.PullRequests[i].NotReadyBecause...)
	}
	r.Runs = append([]model.Run(nil), r.Runs...)
	r.Deploys = append([]model.Deploy(nil), r.Deploys...)
	return r
}
