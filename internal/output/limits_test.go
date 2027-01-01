package output

import (
	"strings"
	"testing"
	"time"

	"github.com/1801-DevTeam/kiu/internal/approval"
	"github.com/1801-DevTeam/kiu/internal/model"
)

func TestLimitsLine(t *testing.T) {
	at := time.Date(2026, 1, 10, 12, 0, 0, 0, time.Local)
	all := []model.AILimits{
		{Name: "Claude", UpdatedAt: at, Windows: []model.AIWindow{{Minutes: 300, Used: 81.9, Reset: at.Add(2 * time.Hour)}, {Minutes: 10080, Used: 30, Reset: at.Add(50 * time.Hour)}}},
		{Name: "Codex", UpdatedAt: at.Add(-3 * time.Hour), Windows: []model.AIWindow{{Minutes: 300, Used: 99, Reset: at.Add(-time.Minute)}, {Minutes: 10080, Used: 96, Reset: at.Add(48 * time.Hour)}}},
		{Name: "Codex old", UpdatedAt: at, Windows: []model.AIWindow{{Minutes: 300, Used: 99, Reset: at.Add(-time.Minute)}}},
	}
	for width, want := range map[int]string{
		0:  "AI  Claude 5h 81% until 14:00 week 30% · Codex week 96% until Mon 12:00 (3h ago)",
		75: "AI  Claude 5h 81% until 14:00 · Codex week 96% until Mon 12:00 (3h ago)",
		64: "AI  Claude 5h 81% · Codex week 96% (3h ago)",
		40: "AI  Codex week 96% (3h ago) +1",
	} {
		if got := Plain(Limits(all, at, width)); got != want {
			t.Errorf("width %d:\n got %q\nwant %q", width, got, want)
		}
	}
	tones := map[string]Tone{}
	for _, s := range Limits(all, at, 0) {
		tones[strings.TrimSpace(s.Text)] = s.Tone
	}
	if tones["5h 81% until 14:00"] != Warn || tones["week 96% until Mon 12:00"] != Alert || tones["week 30%"] != Dim {
		t.Errorf("tones %v", tones)
	}
	if Limits(all[2:], at, 0) != nil || Limits(nil, at, 0) != nil {
		t.Error("a line with nothing to say")
	}
}

func TestDeployRowsSayWhatHappened(t *testing.T) {
	ok := model.Status{LastGood: now}
	one := func(name, file, branch string, own bool, d model.Deploy) model.Repo {
		d.Status = ok
		return model.Repo{FullName: "acme/" + name, DefaultBranch: "main", DeployWorkflow: file, DeployBranch: branch, DeployOwn: own, Deploys: []model.Deploy{d}}
	}
	s := model.Snapshot{GeneratedAt: now, Repos: []model.Repo{
		one("site", "deploy.yml", "main", false, model.Deploy{Branch: "main", Ref: "main", Title: "Fix the form", State: approval.DeployGreen}),
		one("tool", "release.yml", "*", true, model.Deploy{Branch: "*", Ref: "v1.2.0", Title: "Faster start", State: approval.DeployGreen}),
		one("app", "deploy.yml", "prod", true, model.Deploy{Branch: "prod", Ref: "prod", Title: "Login", State: approval.DeployRunning}),
		one("new", "deploy.yml", "main", false, model.Deploy{Branch: "main", State: approval.DeployNone}),
		one("typo", "depoly.yml", "main", true, model.Deploy{Branch: "main", State: approval.DeployNotConfigured}),
		one("none", "deploy.yml", "main", false, model.Deploy{Branch: "main", State: approval.DeployNotConfigured}),
	}}
	var got []string
	for _, r := range Rows(s, now) {
		if r.Section == SecDeploys {
			got = append(got, strings.Join([]string{r.Status, r.Ref, r.Title, r.Where}, "|"))
		}
	}
	// What is wrong first, then what goes out now, what has never run, and what is fine last.
	want := []string{"missing|typo|no depoly.yml here: check deploy_repos in the options|", "deploying|app|Login|prod",
		"never|new|deploy.yml has never run on main|", "deployed|site|Fix the form|", "released|tool|Faster start|v1.2.0"}
	if g, w := strings.Join(got, "\n"), strings.Join(want, "\n"); g != w {
		t.Errorf("rows\n%s\nwant\n%s", g, w)
	}
}

// Two repositories with the same name keep their owner.
func TestDeployRowsTellSameNamesApart(t *testing.T) {
	var s model.Snapshot
	for _, n := range []string{"acme/site", "Other/Site", "acme/api"} {
		s.Repos = append(s.Repos, model.Repo{FullName: n, DefaultBranch: "main", Deploys: []model.Deploy{{Branch: "main", State: approval.DeployGreen, Status: model.Status{LastGood: now}}}})
	}
	var got []string
	for _, r := range Rows(s, now) {
		if r.Section == SecDeploys {
			got = append(got, r.Ref)
		}
	}
	if strings.Join(got, " ") != "acme/site Other/Site api" {
		t.Errorf("%v", got)
	}
}
