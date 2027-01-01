package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseFull(t *testing.T) {
	src := `# kiu config
owners = ["me", "my-org"]   # trailing comment
include = ["my-org/*"]
exclude = ["my-org/old-*"]
deploy_workflow = "deploy.yml"
runner_repos = ["me/tool"]
refresh_seconds = 90
stale_hours = 6
request_budget = 40
active_days = 7
repo_limit = 50
require_approval = false

[approval_comment]
enabled = true
authors = ["reviewer", "ci-bot[bot]"]
sha_pattern = "commit: {sha}"
approve = "LGTM \"yes\""
reject = "APPROVED: no # not a comment"
`
	c, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(c.Owners, ",") != "me,my-org" || c.DeployWorkflow != "deploy.yml" ||
		c.Refresh != 90*time.Second || c.StaleAfter != 6*time.Hour || c.RequestBudget != 40 ||
		c.ActiveDays != 7 || c.RepoLimit != 50 || len(c.RunnerRepos) != 1 || c.RequireApproval {
		t.Errorf("unexpected config: %+v", c)
	}
	r := c.ApprovalRule
	if !r.Enabled || len(r.Authors) != 2 || r.Approve != `LGTM "yes"` || r.Reject != "APPROVED: no # not a comment" {
		t.Errorf("unexpected rule: %+v", r)
	}
	if !c.Wants("my-org/api") || c.Wants("my-org/old-site") || c.Wants("other/api") {
		t.Error("include/exclude not applied")
	}
}

func TestDefaults(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Refresh != 60*time.Second || c.RequestBudget != 60 || c.ActiveDays != 3 || c.RepoLimit != 30 ||
		c.ApprovalRule.Enabled || c.DeployWorkflow != "" || len(c.Owners) != 0 || !c.Runners || !c.RequireApproval {
		t.Errorf("defaults: %+v", c)
	}
	if !c.Wants("any/repo") {
		t.Error("no include list means everything")
	}
}

func TestErrorsNameTheKey(t *testing.T) {
	cases := map[string]string{
		"colour = 1":                     "colour",
		"refresh_seconds = 10":           "refresh_seconds",
		"owners = [\"bad name\"]":        "owners",
		"owners = \"me\"":                "owners",
		"deploy_workflow = \"../x.yml\"": "deploy_workflow",
		"active_days = 31":               "active_days",
		"repo_limit = 0":                 "repo_limit",
		"request_budget = 2":             "request_budget",
		"require_approval = \"no\"":      "require_approval",
		"include = [\"no-slash\"]":       "include",
		"runner_repos = [\"x\"]":         "runner_repos",
		"[approval_comment]\nenabled = true\nsha_pattern = \"no placeholder\"": "sha_pattern",
		"[approval_comment]\nenabled = \"yes\"":                                "approval_comment.enabled",
		"owners = [\"a\"\nrepo_limit = 3":                                      "line 1",
		"owners = [\"a\"]\nowners = [\"b\"]":                                   "duplicate",
		"just text":                                                            "line 1",
	}
	for src, want := range cases {
		_, err := Parse(src)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want it to mention %q", src, err, want)
		}
	}
}

func TestLoadReportsPath(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte("nope = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), p) {
		t.Errorf("error should name the file: %v", err)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg")
	if p, _ := DefaultPath(); p != "/tmp/xdg/kiu/config.toml" {
		t.Errorf("got %s", p)
	}
	t.Setenv("XDG_CONFIG_HOME", "relative")
	if p, _ := DefaultPath(); !strings.HasSuffix(p, ".config/kiu/config.toml") {
		t.Errorf("relative XDG_CONFIG_HOME must be ignored, got %s", p)
	}
}

func TestRunnersOff(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(p, []byte("runners = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil || c.Runners {
		t.Errorf("runners = false: %+v %v", c, err)
	}
	if err := os.WriteFile(p, []byte("runners = \"no\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "runners") {
		t.Errorf("want an error naming runners, got %v", err)
	}
}

func TestDeployPerRepository(t *testing.T) {
	c, err := Parse(`deploy_workflow = "deploy.yml"
deploy_repos = ["Acme/site: auto.yml", "acme/app:deploy.yml@internal/1801", "acme/tool: release.yml@*"]`)
	if err != nil {
		t.Fatal(err)
	}
	for repo, want := range map[string][2]string{"acme/site": {"auto.yml", ""}, "acme/app": {"deploy.yml", "internal/1801"},
		"acme/tool": {"release.yml", "*"}, "acme/other": {"deploy.yml", ""}} {
		file, branch, own := c.Deploy(repo)
		if file != want[0] || branch != want[1] || own != (repo != "acme/other") {
			t.Errorf("%s: %q %q %v", repo, file, branch, own)
		}
	}
	for _, bad := range []string{"acme/a", "a: d.yml", "acme/a: d.sh", "acme/a: d.yml@", "acme/a: d.yml@x y", `acme/a: d.yml", "ACME/a: e.yml`} {
		if _, err := Parse(`deploy_repos = ["` + bad + `"]`); err == nil || !strings.Contains(err.Error(), "deploy_repos") {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
}

func TestWorktreeRoots(t *testing.T) {
	c, err := Parse(`worktree_roots = ["~/code", "/srv/work", "~"]`)
	if err != nil || len(c.WorktreeRoots) != 3 || c.Text("worktree_roots") != "~/code, /srv/work, ~" {
		t.Fatalf("parse: %v %q", err, c.WorktreeRoots)
	}
	if _, err := Parse(`worktree_roots = ["code"]`); err == nil || !strings.Contains(err.Error(), "worktree_roots") {
		t.Errorf("a relative folder must be refused: %v", err)
	}
}
