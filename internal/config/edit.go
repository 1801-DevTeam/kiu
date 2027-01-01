package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Option is one setting as the options screen shows it.
type Option struct {
	Tab, Key, Label, Help string
	Empty                 string // what an empty value means
	Step                  int    // of a number, for one key press
}

// Intro says what each group of options is for.
var Intro = map[string]string{
	"GitHub":      "What to watch. kiu only reads GitHub: it never writes there.",
	"Deploys":     "How to recognise your deploys. kiu shows how the last one went; it never starts one.",
	"Ready rules": "When a pull request is listed as ready to merge. These rules only change what you see: kiu approves nothing, merges nothing and unlocks nothing on GitHub.",
	"Agents":      "What to show about your Claude Code and Codex sessions.",
	"Screen":      "How kiu starts, and how often it reads GitHub, which allows a limited number of calls per hour.",
}

// Options lists every setting, in screen order.
var Options = []Option{
	{Tab: "GitHub", Key: "owners", Label: "Owners", Empty: "you and your organisations", Help: "Whose repositories to watch: users and organisations, separated by commas."},
	{Tab: "GitHub", Key: "include", Label: "Only these repos", Empty: "all", Help: "Show only the repositories that match, for example my-org/*. Separate them with commas."},
	{Tab: "GitHub", Key: "exclude", Label: "Hide these repos", Empty: "none", Help: "Leave out the repositories that match, for example my-org/archive-*. Separate them with commas."},
	{Tab: "GitHub", Key: "runners", Label: "Show runners", Help: "List your own machines that run GitHub Actions. Turn it off if you have none; reading them needs admin access."},
	{Tab: "GitHub", Key: "runner_repos", Label: "Runner repos", Empty: "none", Help: "Those of your organisations are found by themselves. Add here the repositories (owner/repo) that have their own."},
	{Tab: "GitHub", Key: "active_days", Label: "Active days", Step: 1, Help: "Skip the Actions of repositories with nothing pushed for this many days (1 to 30), unless they have open pull requests or are in Deploys, Other repos."},
	{Tab: "GitHub", Key: "repo_limit", Label: "Repos per owner", Step: 5, Help: "How many repositories to read for each owner, the most recently pushed first (1 to 100)."},
	{Tab: "Deploys", Key: "deploy_workflow", Label: "Deploy workflow", Empty: "not set", Help: "The file in .github/workflows that deploys, such as deploy.yml. A pull request is not ready while the last deploy is running or failed. Not set: only Other repos."},
	{Tab: "Deploys", Key: "deploy_repos", Label: "Other repos", Empty: "none", Help: "Repositories that deploy with another file, or from another branch: my-org/site: publish.yml, my-org/app: deploy.yml@production. Use @* for any branch or tag."},
	{Tab: "Ready rules", Key: "require_approval", Label: "Require approval", Help: "On: ready only once somebody has approved it. Off, if you work alone: no approval needed. Green checks, no conflicts and GitHub's own rules count either way."},
	{Tab: "Ready rules", Key: "approval_comment.enabled", Label: "Approve by comment", Help: "For reviews outside GitHub's button, such as by an AI. kiu also takes as an approval a comment that holds the commit text and the approval text below."},
	{Tab: "Ready rules", Key: "approval_comment.authors", Label: "Comment authors", Empty: "owners, members, collaborators", Help: "Whose comments count, separated by commas. Comments by anybody else are ignored."},
	{Tab: "Ready rules", Key: "approval_comment.sha_pattern", Label: "Commit text", Help: "Ties the approval to one version of the code: {sha} stands for the full id of the latest commit. After a new commit the old comment no longer counts."},
	{Tab: "Ready rules", Key: "approval_comment.approve", Label: "Approval text", Help: "The words in the comment that mean yes."},
	{Tab: "Ready rules", Key: "approval_comment.reject", Label: "Rejection text", Help: "The words in the comment that mean no. One no wins over the approvals of others."},
	{Tab: "Agents", Key: "notifications", Label: "Notifications", Help: "Desktop notification when an agent stops to ask for your permission or an answer."},
	{Tab: "Agents", Key: "stale_hours", Label: "Stale after (hours)", Step: 1, Help: "A session with no activity for this long is dimmed and no longer counts as waiting."},
	{Tab: "Agents", Key: "worktree_roots", Label: "Worktree folders", Empty: "your home folder", Help: "Where the worktrees view (key 5) looks for git worktrees and repeated clones, such as ~/code. Separate them with commas."},
	{Tab: "Agents", Key: "ai_limits", Label: "AI limits", Help: "The line at the top with how much of your Claude and Codex subscriptions is used."},
	{Tab: "Screen", Key: "refresh_seconds", Label: "Every (seconds)", Step: 30, Help: "How long to wait between two readings of GitHub (minimum 30)."},
	{Tab: "Screen", Key: "request_budget", Label: "Calls per refresh", Step: 10, Help: "The most REST calls one reading may make (minimum 3); pull requests are read apart. If it is not enough, what is left out says not refreshed."},
	{Tab: "Screen", Key: "start_screen", Label: "Start screen", Help: "The logo and your main settings while the first data arrives, until you press a key."},
}

// Value returns a setting by key, as a string, an int, a bool or a []string.
func (c Config) Value(key string) any {
	switch key {
	case "owners":
		return c.Owners
	case "include":
		return c.Include
	case "exclude":
		return c.Exclude
	case "runner_repos":
		return c.RunnerRepos
	case "deploy_workflow":
		return c.DeployWorkflow
	case "deploy_repos":
		return c.DeployRepos
	case "start_screen":
		return c.StartScreen
	case "ai_limits":
		return c.AILimits
	case "refresh_seconds":
		return int(c.Refresh / time.Second)
	case "stale_hours":
		return int(c.StaleAfter / time.Hour)
	case "request_budget":
		return c.RequestBudget
	case "active_days":
		return c.ActiveDays
	case "repo_limit":
		return c.RepoLimit
	case "runners":
		return c.Runners
	case "notifications":
		return c.Notifications
	case "require_approval":
		return c.RequireApproval
	case "worktree_roots":
		return c.WorktreeRoots
	case "approval_comment.enabled":
		return c.ApprovalRule.Enabled
	case "approval_comment.authors":
		return c.ApprovalRule.Authors
	case "approval_comment.sha_pattern":
		return c.ApprovalRule.SHAPattern
	case "approval_comment.approve":
		return c.ApprovalRule.Approve
	case "approval_comment.reject":
		return c.ApprovalRule.Reject
	}
	return nil
}

// Summary is the main settings in words, as label and value.
func (c Config) Summary() [][2]string {
	or := func(s, empty string) string {
		if s == "" {
			return empty
		}
		return s
	}
	onOff := map[bool]string{true: "on", false: "off"}
	deploys := c.DeployWorkflow
	if n := len(c.DeployRepos); n > 0 {
		deploys = strings.TrimPrefix(fmt.Sprintf("%s + %d by repo", deploys, n), " + ")
	}
	approval := "not needed"
	if c.RequireApproval {
		approval = "needed"
		if c.ApprovalRule.Enabled {
			approval += ", comments count"
		}
	}
	return [][2]string{
		{"Watching", or(strings.Join(c.Owners, ", "), "you and your orgs")},
		{"Deploys", or(deploys, "not set")},
		{"Approval", approval},
		{"Runners", map[bool]string{true: "shown", false: "hidden"}[c.Runners]},
		{"Alerts", onOff[c.Notifications]},
		{"AI limits", onOff[c.AILimits]},
		{"Refresh", fmt.Sprintf("every %d seconds", c.Refresh/time.Second)},
	}
}

// Text is a setting as the user types it; lists are separated by commas.
func (c Config) Text(key string) string {
	switch v := c.Value(key).(type) {
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	case bool:
		return strconv.FormatBool(v)
	case []string:
		return strings.Join(v, ", ")
	}
	return ""
}

// Set returns the config file src with one setting changed, leaving every other
// line and all comments as they are. It fails if the result is not valid.
func Set(src, key, text string) (string, error) {
	val := ""
	switch Default().Value(key).(type) {
	case string:
		val = quote(text)
	case int:
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			return src, errors.New("want a whole number")
		}
		val = strconv.Itoa(n)
	case bool:
		val = text
	case []string:
		var items []string
		class := false // a comma inside the [ ] of a pattern belongs to it
		for _, s := range strings.FieldsFunc(text, func(r rune) bool {
			class = r == '[' || class && r != ']'
			return r == ',' && !class
		}) {
			if s = strings.TrimSpace(s); s != "" {
				items = append(items, quote(s))
			}
		}
		val = "[" + strings.Join(items, ", ") + "]"
	default:
		return src, errors.New("unknown key")
	}
	out := setLine(src, key, val)
	if _, err := Parse(out); err != nil {
		return src, err
	}
	return out, nil
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`).Replace(s) + `"`
}

// setLine replaces the line of key, or adds one after the last key of its table.
func setLine(src, key, val string) string {
	table, name := "", key
	if t, n, ok := strings.Cut(key, "."); ok {
		table, name = t, n
	}
	lines := strings.Split(src, "\n")
	in, at := "", -1 // the line to add after
	for i, raw := range lines {
		code := stripComment(raw)
		line := strings.TrimSpace(code)
		if strings.HasPrefix(line, "[") {
			in = strings.TrimSpace(strings.Trim(line, "[]"))
			if in == table {
				at = i
			}
			continue
		}
		k, _, ok := strings.Cut(code, "=")
		if !ok || in != table {
			continue
		}
		if strings.TrimSpace(k) == name {
			v := code[len(k)+1:]
			end := len(strings.TrimRight(v, " \t\r"))
			lines[i] = k + "= " + val + v[end:] + raw[len(code):]
			return strings.Join(lines, "\n")
		}
		at = i
	}
	add := name + " = " + val
	switch {
	case at >= 0:
		lines = append(lines[:at+1], append([]string{add}, lines[at+1:]...)...)
	case table == "":
		return add + "\n" + src
	default:
		src = strings.TrimRight(src, "\n")
		if src != "" {
			src += "\n\n"
		}
		return src + "[" + table + "]\n" + add + "\n"
	}
	return strings.Join(lines, "\n")
}
