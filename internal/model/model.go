// Package model holds the snapshot kiu shows: what is waiting and its state.
package model

import (
	"time"

	"github.com/1801-DevTeam/kiu/internal/approval"
)

// Status tells whether a piece of data comes from the latest refresh. When the
// latest attempt failed or was skipped, the previous data is kept and LastGood
// says how old it is; data that was never fetched has a zero LastGood.
type Status struct {
	Error        string    `json:"error,omitempty"`
	NotRefreshed bool      `json:"not_refreshed,omitempty"` // skipped by the request budget or back-off
	LastGood     time.Time `json:"last_good,omitzero"`
}

// Fresh reports whether the latest refresh succeeded.
func (s Status) Fresh() bool { return s.Error == "" && !s.NotRefreshed }

// Snapshot is one refresh of everything kiu shows.
type Snapshot struct {
	GeneratedAt time.Time `json:"generated_at"`
	Agents      []Agent   `json:"agents"`
	AgentsError string    `json:"agents_error,omitempty"`
	Hooks       Hooks     `json:"-"`
	GitHubError string    `json:"github_error,omitempty"` // gh missing or logged out
	// Partial marks a snapshot shown while Actions and deploys are still read.
	Partial   bool       `json:"-"`
	RateLimit RateLimit  `json:"rate_limit"`
	Owners    []Owner    `json:"owners"`
	Repos     []Repo     `json:"repos"`
	Runners   []Runners  `json:"runners"`
	AILimits  []AILimits `json:"ai_limits,omitempty"`
	// Leftovers is what tests left running: hidden browsers, tmux servers, orphan programs.
	Leftovers Leftovers `json:"leftovers,omitzero"`
	// Worktrees are the git worktrees and repeated clones on this computer, read
	// only for the worktrees view. WorktreesPartial: still being measured.
	Worktrees        []Worktree `json:"worktrees,omitempty"`
	WorktreesPartial bool       `json:"-"`
}

// Worktree is a git worktree, or a clone of a repository that has more than one
// on this computer.
type Worktree struct {
	Path   string `json:"path"`
	Repo   string `json:"repo"`   // owner/name from the remote, or the folder name
	Group  string `json:"-"`      // copies of the same repository share it
	Linked bool   `json:"linked"` // a git worktree; false: a full clone
	Branch string `json:"branch,omitempty"`
	Bytes  int64  `json:"bytes"` // disk space; -1: not measured yet
	// SizePartial: some folders could not be read, so it takes at least Bytes.
	SizePartial bool `json:"size_partial,omitempty"`
	// Inspected: git has been read. Error says why it could not be.
	Inspected    bool      `json:"-"`
	Error        string    `json:"error,omitempty"`
	LastCommit   time.Time `json:"last_commit,omitzero"`
	Changes      int       `json:"changes"`           // modified and untracked files
	LocalCommits int       `json:"local_commits"`     // commits on no remote
	Stash        bool      `json:"stash"`             // of a clone; a worktree shares its repository's
	Submodules   bool      `json:"submodules"`        // changes inside them are not checked
	Ignored      []string  `json:"ignored,omitempty"` // ignored files that matter: .env, local databases
}

// AILimits is how much of an AI subscription is used, as its agent last said.
type AILimits struct {
	Name      string     `json:"name"` // "Claude", "Codex work"
	Windows   []AIWindow `json:"windows"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// AIWindow is one limit, such as five hours or a week.
type AIWindow struct {
	Minutes int       `json:"window_minutes"`
	Used    float64   `json:"used_percent"`
	Reset   time.Time `json:"resets_at,omitzero"`
}

// Hooks tells whether the agents are connected to kiu.
type Hooks int

const (
	HooksNone      Hooks = iota // not in the agents' settings
	HooksInstalled              // in the settings, but no event has arrived yet
	HooksSeen                   // a hook has recorded something on this machine
)

// Agent is an AI agent session, as recorded by `kiu hook`.
type Agent struct {
	Agent     string    `json:"agent"`
	ID        string    `json:"-"`               // hash of the session id: tells sessions apart on screen
	Title     string    `json:"title,omitempty"` // the name the user gave the session
	Project   string    `json:"project"`         // base name of the session's directory
	CWD       string    `json:"-"`               // the session's directory
	State     string    `json:"state"`
	Text      string    `json:"text"` // synthesised by kiu, never agent text
	Tool      string    `json:"tool,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
	Stale     bool      `json:"stale"`
	PID       int       `json:"-"`
	AskedAt   time.Time `json:"-"` // when the current permission request or question came
	// Disconnected: the agent ended without saying so (terminal closed, crash).
	Disconnected bool `json:"disconnected"`
}

// RateLimit is the REST quota seen in the latest responses, and the back-off.
type RateLimit struct {
	Remaining int       `json:"remaining"`
	Limit     int       `json:"limit"`
	Reset     time.Time `json:"reset,omitzero"`
	// GraphQL has its own quota.
	GraphQLRemaining int           `json:"graphql_remaining"`
	GraphQLLimit     int           `json:"graphql_limit"`
	BackoffUntil     time.Time     `json:"backoff_until,omitzero"`
	Interval         time.Duration `json:"interval_ns"`
}

// Owner is a user or organisation whose repositories are watched.
type Owner struct {
	Login  string `json:"login"`
	IsOrg  bool   `json:"is_org"`
	Status Status `json:"status"`
	Notice string `json:"notice,omitempty"` // e.g. "showing 30 of 57 repositories"
}

// Repo is one watched repository.
type Repo struct {
	FullName        string        `json:"full_name"`
	DefaultBranch   string        `json:"default_branch"`
	PushedAt        time.Time     `json:"pushed_at,omitzero"`
	PRStatus        Status        `json:"pr_status"`
	PRNotice        string        `json:"pr_notice,omitempty"` // "showing 20 of 57"
	PullRequests    []PullRequest `json:"pull_requests"`
	Actions         Status        `json:"actions"`
	Runs            []Run         `json:"runs"`
	MayBeIncomplete bool          `json:"may_be_incomplete,omitempty"`
	Deploys         []Deploy      `json:"deploys"`
	DeployWorkflow  string        `json:"deploy_workflow,omitempty"`
	DeployBranch    string        `json:"deploy_branch,omitempty"` // the branch whose deploy is shown; "*": any branch or tag
	DeployOwn       bool          `json:"-"`                       // has its own entry in deploy_repos
}

// PullRequest is an open pull request and its evaluated state.
type PullRequest struct {
	Repo            string          `json:"repo"`
	Number          int             `json:"number"`
	Title           string          `json:"title"`
	URL             string          `json:"url"`
	Author          string          `json:"author"`
	Draft           bool            `json:"draft"`
	HeadSHA         string          `json:"head_sha"`
	BaseBranch      string          `json:"base_branch"`
	Mergeable       string          `json:"mergeable"`
	MergeState      string          `json:"-"` // shown through NotReadyBecause
	ReviewDecision  string          `json:"-"`
	Checks          approval.Checks `json:"checks"`
	Approval        approval.State  `json:"approval"`
	Ready           bool            `json:"ready"`
	NotReadyBecause []string        `json:"not_ready_because,omitempty"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// Run is a queued or running workflow run.
type Run struct {
	Workflow  string    `json:"workflow"`
	Branch    string    `json:"branch"`
	Status    string    `json:"status"` // queued, in_progress, waiting, ...
	StartedAt time.Time `json:"started_at"`
	URL       string    `json:"url"`
}

// Deploy is the latest deploy run of one branch.
type Deploy struct {
	Branch    string          `json:"branch"`
	Ref       string          `json:"ref,omitempty"`   // the branch or tag of the run
	Title     string          `json:"title,omitempty"` // what was deployed: the commit or pull request title
	State     approval.Deploy `json:"state"`
	Status    Status          `json:"status"`
	UpdatedAt time.Time       `json:"updated_at,omitzero"`
	URL       string          `json:"url,omitempty"`
}

// Runners are the self-hosted runners of an organisation or repository.
type Runners struct {
	Scope    string   `json:"scope"` // "org/name" or "owner/repo"
	Status   Status   `json:"status"`
	NoAccess bool     `json:"no_access,omitempty"`
	Notice   string   `json:"notice,omitempty"` // "showing 100 of 130"
	Runners  []Runner `json:"runners"`
}

// Runner is one self-hosted runner.
type Runner struct {
	Name   string `json:"name"`
	Online bool   `json:"online"`
	Busy   bool   `json:"busy"`
}

// Leftovers is the sum of what tests left running, for the screen: how many, the processors
// they use (1 is one full processor) and their memory.
type Leftovers struct {
	Count int     `json:"count"`
	CPU   float64 `json:"cpu"`
	MemMB float64 `json:"memory_mb"`
}
