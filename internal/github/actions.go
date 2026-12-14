package github

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/1801-DevTeam/kiucli/internal/approval"
	"github.com/1801-DevTeam/kiucli/internal/model"
)

const runsPerPage = 30

type runJSON struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	HeadBranch string    `json:"head_branch"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	StartedAt  time.Time `json:"run_started_at"`
	HTMLURL    string    `json:"html_url"`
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
// page may hide more of them: it is full and even its oldest run is unfinished.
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
	runs := page.WorkflowRuns
	incomplete := len(runs) >= runsPerPage && page.TotalCount > len(runs) && active(runs[len(runs)-1].Status)
	return out, incomplete
}

// isWorkflow reports whether a run belongs to the workflow file (e.g. deploy.yml).
func isWorkflow(r runJSON, file string) bool {
	p, _, _ := strings.Cut(r.Path, "@")
	return p == ".github/workflows/"+file
}

// latestDeploy finds the newest run of the deploy workflow on branch in a page of
// runs (GitHub returns them newest first).
func latestDeploy(page runsJSON, file, branch string) (runJSON, bool) {
	for _, r := range page.WorkflowRuns {
		if r.HeadBranch == branch && isWorkflow(r, file) {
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

func deployFromRun(branch string, r runJSON, now time.Time) model.Deploy {
	return model.Deploy{Branch: branch, State: deployState(r), Status: model.Status{LastGood: now}, UpdatedAt: r.UpdatedAt, URL: r.HTMLURL}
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
