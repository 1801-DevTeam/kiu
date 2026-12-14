package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/1801-DevTeam/kiucli/internal/approval"
	"github.com/1801-DevTeam/kiucli/internal/model"
)

func TestSanitize(t *testing.T) {
	cases := map[string]string{
		"plain":                          "plain",
		"red \x1b[31mtext\x1b[0m":        "red text",
		"title \x1b]0;pwned\x07after":    "title after",
		"osc \x1b]8;;http://x\x1b\\link": "osc link",
		"line\nbreak\ttab\rcr":           "line break tab cr",
		"bell\x07 nul\x00 del\x7f":       "bell nul del",
		"c1 \u009b31m":                   "c1 31m",
		"bidi \u202eevil\u202c":          "bidi evil",
		"unicode ok: è 日本 ✓":             "unicode ok: è 日本 ✓",
		"trailing esc \x1b":              "trailing esc ",
		"two-char \x1bc reset":           "two-char  reset",
	}
	for in, want := range cases {
		if got := Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

var now = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

func snapshot() model.Snapshot {
	return model.Snapshot{
		GeneratedAt: now,
		Agents: []model.Agent{{Agent: "claude", Project: "api\x1b]0;x\x07-server", State: "needs_permission",
			Text: "needs permission: Bash", UpdatedAt: now.Add(-4 * time.Minute)}},
		RateLimit: model.RateLimit{Remaining: 4000, Limit: 5000},
		Owners:    []model.Owner{{Login: "acme", IsOrg: true, Status: model.Status{LastGood: now}, Notice: "showing 30 of 57 repositories"}},
		Repos: []model.Repo{{
			FullName: "acme/api", DefaultBranch: "main",
			PRStatus: model.Status{LastGood: now},
			PullRequests: []model.PullRequest{
				{Repo: "acme/api", Number: 104, Title: "Add \x1b[2Jlogin", Ready: true, Checks: approval.ChecksGreen,
					Approval: approval.Approved, Mergeable: "MERGEABLE", UpdatedAt: now.Add(-time.Hour)},
				{Repo: "acme/api", Number: 105, Title: "Refactor", Checks: approval.ChecksPending, Approval: approval.Stale,
					Mergeable: "MERGEABLE", NotReadyBecause: []string{"checks pending", "approval stale"}, UpdatedAt: now.Add(-3 * time.Hour)},
			},
			Actions: model.Status{Error: "workflow runs: HTTP 500", LastGood: now.Add(-10 * time.Minute)},
			Runs:    []model.Run{{Workflow: "CI", Branch: "main", Status: "in_progress", StartedAt: now.Add(-52 * time.Minute)}},
			Deploys: []model.Deploy{{Branch: "main", State: approval.DeployGreen, Status: model.Status{LastGood: now}, UpdatedAt: now.Add(-2 * time.Hour)}},
		}},
		Runners: []model.Runners{
			{Scope: "acme", Status: model.Status{LastGood: now}, Runners: []model.Runner{{Name: "r1", Online: true}, {Name: "r2", Online: true, Busy: true}, {Name: "r3"}}},
			{Scope: "other", Status: model.Status{LastGood: now}, NoAccess: true},
		},
	}
}

func TestText(t *testing.T) {
	var b bytes.Buffer
	if err := Text(&b, snapshot()); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"kiu — 1 agents waiting · 1 ready · 1 blocked · 1 running · quota 4000/5000",
		"acme: showing 30 of 57 repositories",
		"claude  api-server  needs permission: Bash  4m",
		"acme/api#104  ready",
		"Add login",
		"acme/api#105  blocked  checks pending · approval stale",
		"acme/api: error: workflow runs: HTTP 500 (data from 10m ago)",
		"acme/api  CI  in_progress  main  52m",
		"acme: r1 idle · r2 busy · r3 offline",
		"other: no access",
		"acme/api main green 2h ago",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.ContainsRune(out, 0x1b) {
		t.Error("escape character reached the output")
	}
}

func TestJSONEscapes(t *testing.T) {
	var b bytes.Buffer
	if err := JSON(&b, snapshot()); err != nil {
		t.Fatal(err)
	}
	if bytes.ContainsRune(b.Bytes(), 0x1b) || !strings.Contains(b.String(), `\u001b[2J`) {
		t.Error("JSON must escape control characters")
	}
	var back model.Snapshot
	if err := json.Unmarshal(b.Bytes(), &back); err != nil || back.Repos[0].PullRequests[0].Number != 104 {
		t.Errorf("round trip: %v", err)
	}
}

func TestAge(t *testing.T) {
	for d, want := range map[time.Duration]string{12 * time.Second: "12s", 4 * time.Minute: "4m", 3 * time.Hour: "3h", 72 * time.Hour: "3d"} {
		if got := age(now.Add(-d), now); got != want {
			t.Errorf("%s = %s, want %s", d, got, want)
		}
	}
}
