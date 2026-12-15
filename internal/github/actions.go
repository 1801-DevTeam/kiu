package github

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/1801-DevTeam/kiu/internal/approval"
	"github.com/1801-DevTeam/kiu/internal/model"
)

const runsPerPage = 30

type runJSON struct {
	Name       string    `json:"name"`
	Title      string    `json:"display_title"`
	Path       string    `json:"path"`
	HeadBranch string    `json:"head_branch"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	StartedAt  time.Time `json:"run_started_at"`
	HTMLURL    string    `json:"html_url"`
	HeadCommit struct {
		Message string `json:"message"`
	} `json:"head_commit"`
}

type runsJSON struct {
	TotalCount   int       `json:"total_count"`
	WorkflowRuns []runJSON `json:"workflow_runs"`
}

func parseRuns(body []byte) (runsJSON, error) {
	var r runsJSON
	if err := json.Unmarshal(body, &r); err != nil {
		return runsJSON{}, fmt.Errorf("workflow runs: %w", err)
	}
	return r, nil
}

// active reports whether a run has not finished yet.
func active(status string) bool {
	switch status {
	case "queued", "in_progress", "waiting", "requested", "pending":
		return true
	}
	return false
}

// activeRuns keeps the queued and running runs of a page, and says whether the
// page may hide more of them: an old run can still wait behind newer finished ones.
func activeRuns(page runsJSON) ([]model.Run, bool) {
	var out []model.Run
	for _, r := range page.WorkflowRuns {
		if active(r.Status) {
			start := r.StartedAt
			if start.IsZero() {
				start = r.CreatedAt
			}
			out = append(out, model.Run{Workflow: r.Name, Branch: r.HeadBranch, Status: r.Status, StartedAt: start, URL: r.HTMLURL})
		}
	}
	return out, page.TotalCount > len(page.WorkflowRuns)
}

// isWorkflow reports whether a run belongs to the workflow file (e.g. deploy.yml).
func isWorkflow(r runJSON, file string) bool {
	p, _, _ := strings.Cut(r.Path, "@")
	return p == ".github/workflows/"+file
}

// latestDeploy finds the newest run of the deploy workflow on branch ("*": any) in a page of
// runs (GitHub returns them newest first).
func latestDeploy(page runsJSON, file, branch string) (runJSON, bool) {
	for _, r := range page.WorkflowRuns {
		if (branch == "*" || r.HeadBranch == branch) && isWorkflow(r, file) {
			return r, true
		}
	}
	return runJSON{}, false
}

// deployState maps a run's status and conclusion to a deploy state.
func deployState(r runJSON) approval.Deploy {
	if active(r.Status) {
		return approval.DeployRunning
	}
	if r.Status != "completed" {
		return approval.DeployUnknown
	}
	switch r.Conclusion {
	case "success":
		return approval.DeployGreen
	case "failure", "timed_out", "startup_failure", "action_required":
		return approval.DeployFailed
	case "cancelled":
		return approval.DeployCancelled
	}
	return approval.DeployUnknown
}

var mergeTitle = regexp.MustCompile(`^Merge pull request (#\d+) from `)

// runTitle is what a run was about. For a merged pull request GitHub gives "Merge
// pull request #12 from branch"; its title is in the body of the commit message.
func runTitle(r runJSON) string {
	m := mergeTitle.FindStringSubmatch(r.Title)
	if m == nil {
		return r.Title
	}
	_, body, _ := strings.Cut(r.HeadCommit.Message, "\n")
	title, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	if title = strings.TrimSpace(title); title == "" {
		return r.Title
	}
	return title + " (" + m[1] + ")"
}

func deployFromRun(branch string, r runJSON, now time.Time) model.Deploy {
	return model.Deploy{Branch: branch, Ref: r.HeadBranch, Title: runTitle(r), State: deployState(r), Status: model.Status{LastGood: now}, UpdatedAt: r.UpdatedAt, URL: r.HTMLURL}
}

type runnersJSON struct {
	TotalCount int `json:"total_count"`
	Runners    []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
		Busy   bool   `json:"busy"`
	} `json:"runners"`
}

func parseRunners(body []byte) ([]model.Runner, string, error) {
	var r runnersJSON
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, "", fmt.Errorf("runners: %w", err)
	}
	out := make([]model.Runner, 0, len(r.Runners))
	for _, x := range r.Runners {
		out = append(out, model.Runner{Name: x.Name, Online: x.Status == "online", Busy: x.Busy})
	}
	notice := ""
	if r.TotalCount > len(out) {
		notice = fmt.Sprintf("showing %d of %d", len(out), r.TotalCount)
	}
	return out, notice, nil
}
