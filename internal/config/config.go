// Package config loads kiu's configuration file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/1801-DevTeam/kiu/internal/gh"
)

// MinRefresh is the shortest refresh interval kiu accepts.
const MinRefresh = 30 * time.Second

// CommentRule is the optional rule that lets a PR comment count as an approval.
type CommentRule struct {
	Enabled bool
	// Authors allowed to approve by comment. Empty means any author whose
	// association is OWNER, MEMBER or COLLABORATOR.
	Authors []string
	// SHAPattern must appear in the comment with {sha} replaced by the full head SHA.
	SHAPattern string
	Approve    string
	Reject     string
}

// Config is kiu's configuration. Zero values are never used directly: Load fills
// in defaults.
type Config struct {
	Owners          []string // empty: the gh user plus their orgs
	Include         []string // "owner/repo" glob patterns; empty means all
	Exclude         []string
	DeployWorkflow  string   // workflow file name, e.g. "deploy.yml"; empty disables deploys
	DeployRepos     []string // "owner/repo: file.yml@branch", the exceptions to DeployWorkflow
	RunnerRepos     []string
	Runners         bool // read self-hosted runners; false skips them entirely
	Refresh         time.Duration
	StaleAfter      time.Duration
	RequestBudget   int
	ActiveDays      int
	RepoLimit       int
	StartScreen     bool // logo and main settings while the first data arrives
	AILimits        bool // show how much of the AI subscriptions is used
	RequireApproval bool // false: ready without an approval, for who works alone
	Notifications   bool // desktop notification when an agent asks for permission or an answer
	ApprovalRule    CommentRule
	WorktreeRoots   []string // folders searched for worktrees; empty: the home folder
}

// Default returns the configuration used when no file exists.
func Default() Config {
	return Config{
		Runners:         true,
		Refresh:         60 * time.Second,
		StaleAfter:      12 * time.Hour,
		RequestBudget:   60,
		ActiveDays:      3,
		RepoLimit:       30,
		RequireApproval: true,
		AILimits:        true,
		StartScreen:     true,
		ApprovalRule: CommentRule{
			SHAPattern: "commit: {sha}",
			Approve:    "APPROVED: yes",
			Reject:     "APPROVED: no",
		},
	}
}

// DefaultPath is $XDG_CONFIG_HOME/kiu/config.toml, or ~/.config/kiu/config.toml.
func DefaultPath() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" && filepath.IsAbs(dir) {
		return filepath.Join(dir, "kiu", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "kiu", "config.toml"), nil
}

// Load reads the file at p. A missing file yields the defaults.
func Load(p string) (Config, error) {
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, err
	}
	c, err := Parse(string(data))
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", p, err)
	}
	return c, nil
}

// Parse builds a Config from TOML text, on top of the defaults.
func Parse(src string) (Config, error) {
	kv, err := parseTOML(src)
	if err != nil {
		return Config{}, err
	}
	c := Default()
	for k, v := range kv {
		if err := c.set(k, v); err != nil {
			return Config{}, fmt.Errorf("%s: %w", k, err)
		}
	}
	return c, c.validate()
}

func (c *Config) set(k string, v value) error {
	switch k {
	case "owners":
		return asStrings(v, &c.Owners)
	case "include":
		return asStrings(v, &c.Include)
	case "exclude":
		return asStrings(v, &c.Exclude)
	case "runner_repos":
		return asStrings(v, &c.RunnerRepos)
	case "deploy_workflow":
		return asString(v, &c.DeployWorkflow)
	case "deploy_repos":
		return asStrings(v, &c.DeployRepos)
	case "start_screen":
		return asBool(v, &c.StartScreen)
	case "ai_limits":
		return asBool(v, &c.AILimits)
	case "refresh_seconds":
		return asDuration(v, time.Second, &c.Refresh)
	case "stale_hours":
		return asDuration(v, time.Hour, &c.StaleAfter)
	case "request_budget":
		return asInt(v, &c.RequestBudget)
	case "active_days":
		return asInt(v, &c.ActiveDays)
	case "repo_limit":
		return asInt(v, &c.RepoLimit)
	case "runners":
		return asBool(v, &c.Runners)
	case "notifications":
		return asBool(v, &c.Notifications)
	case "require_approval":
		return asBool(v, &c.RequireApproval)
	case "worktree_roots":
		return asStrings(v, &c.WorktreeRoots)
	case "approval_comment.enabled":
		return asBool(v, &c.ApprovalRule.Enabled)
	case "approval_comment.authors":
		return asStrings(v, &c.ApprovalRule.Authors)
	case "approval_comment.sha_pattern":
		return asString(v, &c.ApprovalRule.SHAPattern)
	case "approval_comment.approve":
		return asString(v, &c.ApprovalRule.Approve)
	case "approval_comment.reject":
		return asString(v, &c.ApprovalRule.Reject)
	}
	return errors.New("unknown key")
}

func (c *Config) validate() error {
	for _, o := range c.Owners {
		if !gh.ValidOwner(o) {
			return fmt.Errorf("owners: invalid owner %q", o)
		}
	}
	for _, list := range [][]string{c.Include, c.Exclude} {
		for _, p := range list {
			if _, err := path.Match(p, ""); err != nil || !strings.Contains(p, "/") {
				return fmt.Errorf("include/exclude: invalid pattern %q (want owner/repo, globs allowed)", p)
			}
		}
	}
	for _, r := range c.RunnerRepos {
		o, n, ok := strings.Cut(r, "/")
		if !ok || !gh.ValidOwner(o) || !gh.ValidRepo(n) {
			return fmt.Errorf("runner_repos: invalid repository %q", r)
		}
	}
	for _, r := range c.WorktreeRoots {
		if !filepath.IsAbs(r) && r != "~" && !strings.HasPrefix(r, "~/") {
			return fmt.Errorf("worktree_roots: want a full path such as ~/code, got %q", r)
		}
	}
	if c.DeployWorkflow != "" && !gh.ValidWorkflowFile(c.DeployWorkflow) {
		return fmt.Errorf("deploy_workflow: want a workflow file name such as deploy.yml, got %q", c.DeployWorkflow)
	}
	seen := map[string]bool{}
	for _, s := range c.DeployRepos {
		r, err := parseDeployRepo(s)
		if err != nil {
			return err
		}
		if seen[strings.ToLower(r.repo)] {
			return fmt.Errorf("deploy_repos: %s is there twice", r.repo)
		}
		seen[strings.ToLower(r.repo)] = true
	}
	switch {
	case c.Refresh < MinRefresh:
		return fmt.Errorf("refresh_seconds: minimum is %d", int(MinRefresh/time.Second))
	case c.StaleAfter <= 0:
		return errors.New("stale_hours: must be positive")
	case c.RequestBudget < 3:
		// Discovering the default owners takes two calls; leave room for one more.
		return errors.New("request_budget: must be at least 3")
	case c.ActiveDays < 1 || c.ActiveDays > 30:
		return errors.New("active_days: must be between 1 and 30")
	case c.RepoLimit < 1 || c.RepoLimit > 100:
		return errors.New("repo_limit: must be between 1 and 100")
	}
	if r := c.ApprovalRule; r.Enabled {
		if !strings.Contains(r.SHAPattern, "{sha}") {
			return errors.New("approval_comment.sha_pattern: must contain {sha}")
		}
		if strings.TrimSpace(r.Approve) == "" || strings.TrimSpace(r.Reject) == "" {
			return errors.New("approval_comment: approve and reject must not be empty")
		}
		for _, a := range r.Authors {
			if !gh.ValidLogin(a) {
				return fmt.Errorf("approval_comment.authors: invalid login %q", a)
			}
		}
	}
	return nil
}

type deployRepo struct{ repo, file, branch string }

func parseDeployRepo(s string) (deployRepo, error) {
	repo, rest, ok := strings.Cut(s, ":")
	file, branch, at := strings.Cut(strings.TrimSpace(rest), "@")
	r := deployRepo{strings.TrimSpace(repo), strings.TrimSpace(file), strings.TrimSpace(branch)}
	owner, name, slash := strings.Cut(r.repo, "/")
	if !ok || !slash || !gh.ValidOwner(owner) || !gh.ValidRepo(name) || !gh.ValidWorkflowFile(r.file) ||
		at && r.branch != "*" && !gh.ValidBranch(r.branch) {
		return r, fmt.Errorf("deploy_repos: want owner/repo: deploy.yml or owner/repo: deploy.yml@branch, got %q", s)
	}
	return r, nil
}

// Deploy returns the workflow that deploys the repository "owner/name" and the
// branch it deploys from: "" for the default branch, "*" for any branch or tag.
// own is true when the repository has its own entry in deploy_repos.
func (c Config) Deploy(full string) (file, branch string, own bool) {
	for _, s := range c.DeployRepos {
		if r, err := parseDeployRepo(s); err == nil && strings.EqualFold(r.repo, full) {
			return r.file, r.branch, true
		}
	}
	return c.DeployWorkflow, "", false
}

// Wants reports whether the repository "owner/name" passes include and exclude.
func (c Config) Wants(full string) bool {
	match := func(list []string) bool {
		for _, p := range list {
			if ok, _ := path.Match(strings.ToLower(p), strings.ToLower(full)); ok {
				return true
			}
		}
		return false
	}
	if len(c.Include) > 0 && !match(c.Include) {
		return false
	}
	return !match(c.Exclude)
}

func asString(v value, dst *string) error {
	s, ok := v.(string)
	if !ok {
		return errors.New("expected a string")
	}
	*dst = s
	return nil
}

func asStrings(v value, dst *[]string) error {
	s, ok := v.([]string)
	if !ok {
		return errors.New("expected an array of strings")
	}
	*dst = s
	return nil
}

func asInt(v value, dst *int) error {
	n, ok := v.(int64)
	if !ok {
		return errors.New("expected an integer")
	}
	if n < 0 || n > 1<<31-1 {
		return errors.New("out of range")
	}
	*dst = int(n)
	return nil
}

func asDuration(v value, unit time.Duration, dst *time.Duration) error {
	var n int
	if err := asInt(v, &n); err != nil {
		return err
	}
	if n > 100000 {
		return errors.New("out of range")
	}
	*dst = time.Duration(n) * unit
	return nil
}

func asBool(v any, dst *bool) error {
	b, ok := v.(bool)
	if !ok {
		return errors.New("expected true or false")
	}
	*dst = b
	return nil
}
