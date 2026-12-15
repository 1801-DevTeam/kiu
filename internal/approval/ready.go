package approval

// Checks is the combined state of a pull request's head-commit checks.
type Checks string

const (
	ChecksGreen   Checks = "green"
	ChecksPending Checks = "pending"
	ChecksFailed  Checks = "failed"
	ChecksNone    Checks = "none" // the commit has no checks at all
	ChecksUnknown Checks = "unknown"
)

// ChecksFromRollup maps GitHub's statusCheckRollup.state; "" means no rollup.
func ChecksFromRollup(state string) Checks {
	switch state {
	case "SUCCESS":
		return ChecksGreen
	case "PENDING", "EXPECTED":
		return ChecksPending
	case "FAILURE", "ERROR":
		return ChecksFailed
	case "":
		return ChecksNone
	}
	return ChecksUnknown
}

// Deploy is the state of the latest deploy run of a branch.
type Deploy string

const (
	DeployGreen         Deploy = "green"
	DeployRunning       Deploy = "running"
	DeployFailed        Deploy = "failed"
	DeployCancelled     Deploy = "cancelled"
	DeployNone          Deploy = "none" // workflow exists, no run on this branch
	DeployUnknown       Deploy = "unknown"
	DeployNotConfigured Deploy = "not_configured" // no deploy workflow for this repo
)

// ReadyInput collects what decides whether a pull request is ready.
type ReadyInput struct {
	Draft    bool
	Checks   Checks
	Approval State
	// ApprovalOptional lets a pull request nobody approved be ready. Requested
	// changes and incomplete review data still block it.
	ApprovalOptional bool
	Mergeable        string // MERGEABLE, CONFLICTING, UNKNOWN
	MergeState       string // GitHub mergeStateStatus: CLEAN, BLOCKED, BEHIND, ...
	ReviewDecision   string // GitHub reviewDecision; "" when no review is required
	Deploy           Deploy // latest deploy of the base branch
	// Fresh is false when the latest refresh of any input failed or was skipped;
	// older data may still be shown, but it never makes a PR ready.
	Fresh bool
}

// Ready reports whether every input is known and good, and otherwise why not.
func Ready(in ReadyInput) (bool, []string) {
	var why []string
	if !in.Fresh {
		why = append(why, "data not refreshed")
	}
	if in.Draft {
		why = append(why, "draft")
	}
	if in.Checks != ChecksGreen {
		why = append(why, "checks "+string(in.Checks))
	}
	if in.Approval != Approved && !(in.ApprovalOptional && (in.Approval == None || in.Approval == Stale)) {
		why = append(why, "approval "+string(in.Approval))
	}
	if in.Mergeable != "MERGEABLE" {
		m := in.Mergeable
		if m == "" {
			m = "UNKNOWN"
		}
		why = append(why, "mergeable "+m)
	}
	if in.ReviewDecision == "REVIEW_REQUIRED" || in.ReviewDecision == "CHANGES_REQUESTED" {
		why = append(why, "github "+in.ReviewDecision)
	}
	switch in.MergeState {
	case "BLOCKED", "BEHIND": // branch rules refuse the merge
		why = append(why, "github "+in.MergeState)
	case "", "UNKNOWN":
		why = append(why, "merge state UNKNOWN")
	}
	if in.Deploy != DeployGreen && in.Deploy != DeployNotConfigured {
		why = append(why, "base deploy "+string(in.Deploy))
	}
	return len(why) == 0, why
}
