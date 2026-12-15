package config

import (
	"errors"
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

// Options lists every setting, in screen order.
var Options = []Option{
	{Tab: "GitHub", Key: "owners", Label: "Owners", Empty: "you and your organisations", Help: "Users and organisations to watch, separated by commas."},
	{Tab: "GitHub", Key: "include", Label: "Only these repos", Empty: "all", Help: "Patterns such as my-org/*, separated by commas."},
	{Tab: "GitHub", Key: "exclude", Label: "Hide these repos", Empty: "none", Help: "Patterns such as my-org/archive-*, separated by commas."},
	{Tab: "Deploys", Key: "deploy_workflow", Label: "Deploy workflow", Empty: "not set", Help: "File name of the workflow that deploys, such as deploy.yml. Its last run is the deploy state, and a pull request is ready only when it is green."},
	{Tab: "Deploys", Key: "deploy_repos", Label: "Other repos", Empty: "none", Help: "Repositories that deploy differently, separated by commas: my-org/site: release.yml, my-org/app: deploy.yml@production."},
	{Tab: "GitHub", Key: "runners", Label: "Show runners", Help: "List self-hosted runners. Reading them needs admin access."},
	{Tab: "GitHub", Key: "runner_repos", Label: "Runner repos", Empty: "none", Help: "Repositories (owner/repo) that have their own runners, separated by commas."},
	{Tab: "GitHub", Key: "active_days", Label: "Active days", Step: 1, Help: "Actions are read only for repositories pushed within this many days (1 to 30)."},
	{Tab: "GitHub", Key: "repo_limit", Label: "Repos per owner", Step: 5, Help: "The most recently pushed repositories to read for each owner (1 to 100)."},
	{Tab: "Approval", Key: "require_approval", Label: "Require approval", Help: "Off if you work alone: a pull request can be ready without an approval. Checks, conflicts and GitHub's own rules still count."},
	{Tab: "Approval", Key: "approval_comment.enabled", Label: "Approve by comment", Help: "A pull request comment with the texts below counts as an approval of the latest commit."},
	{Tab: "Approval", Key: "approval_comment.authors", Label: "Comment authors", Empty: "owners, members, collaborators", Help: "GitHub users whose comments count, separated by commas."},
	{Tab: "Approval", Key: "approval_comment.sha_pattern", Label: "Commit text", Help: "Must be in the comment; {sha} stands for the full id of the latest commit."},
	{Tab: "Approval", Key: "approval_comment.approve", Label: "Approval text", Help: "The text that approves."},
	{Tab: "Approval", Key: "approval_comment.reject", Label: "Rejection text", Help: "The text that rejects. Any rejection wins over the approvals of others."},
	{Tab: "Agents", Key: "notifications", Label: "Notifications", Help: "Desktop notification when an agent asks for permission."},
	{Tab: "Agents", Key: "stale_hours", Label: "Stale after (hours)", Step: 1, Help: "Agent sessions idle this long are marked stale."},
	{Tab: "Agents", Key: "ai_limits", Label: "AI limits", Help: "Show at the top how much of your Claude and Codex subscriptions is used."},
	{Tab: "Refresh", Key: "refresh_seconds", Label: "Every (seconds)", Step: 30, Help: "How often GitHub is read (minimum 30)."},
	{Tab: "Refresh", Key: "request_budget", Label: "Calls per refresh", Step: 10, Help: "The most GitHub REST calls one refresh may use (minimum 3)."},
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
