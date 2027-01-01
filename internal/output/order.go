package output

import (
	"cmp"
	"slices"
	"time"

	"github.com/1801-DevTeam/kiu/internal/model"
)

// One rule for every list: what is broken or waits for you first, then what works, what is
// fine last. Among equals, the oldest first for what waits, the most recent for the rest.

// agentRank: 0 waits for you, 1 lost or silent, 2 works, 3 finished.
func agentRank(a model.Agent) int {
	switch {
	case a.Disconnected || a.Stale:
		return 1
	case Waiting(a.State):
		return 0
	case a.State == "turn_finished":
		return 3
	}
	return 2
}

// asked is when an agent started to wait.
func asked(a model.Agent) time.Time {
	if !a.AskedAt.IsZero() {
		return a.AskedAt
	}
	return a.UpdatedAt
}

// orderRows sorts the rows of each section that is not ordered where it is built. The rows
// of the other sections stay where they are.
func orderRows(rows []Row) {
	for sec, rank := range map[string]func(Row) int{
		SecReady: func(Row) int { return 0 }, SecPRs: prRank, SecActions: actionRank,
		SecRunners: runnerRank, SecDeploys: deployRank,
	} {
		var at []int
		var in []Row
		for i, r := range rows {
			if r.Section == sec {
				at, in = append(at, i), append(in, r)
			}
		}
		slices.SortStableFunc(in, func(a, b Row) int {
			if c := cmp.Compare(rank(a), rank(b)); c != 0 {
				return c
			}
			if sec == SecReady || sec == SecActions && rank(a) == 2 { // the one that waited longest
				return a.At.Compare(b.At)
			}
			return b.At.Compare(a.At)
		})
		for j, i := range at {
			rows[i] = in[j]
		}
	}
}

// A line that says the data is old, or incomplete, comes first.
func prRank(r Row) int {
	switch {
	case r.Status == "stale", r.Status == "":
		return 0
	case r.Status == "failing" && r.Reason == "conflicts":
		return 2
	case r.Status == "failing":
		return 1
	case r.Status == "blocked", r.Status == "checking":
		return 3
	case r.Status == "draft":
		return 4
	}
	return 5 // updates
}

func actionRank(r Row) int {
	switch r.Status {
	case "stale":
		return 0
	case "running":
		return 1
	case "":
		return 3
	}
	return 2 // queued, waiting
}

func runnerRank(r Row) int {
	switch r.Status {
	case "stale":
		return 0
	case "offline":
		return 1
	case "busy":
		return 2
	case "idle":
		return 3
	}
	return 4
}

func deployRank(r Row) int {
	switch r.Status {
	case "failed":
		return 0
	case "cancelled":
		return 1
	case "missing":
		return 2
	case "unknown":
		return 3
	case "deploying", "releasing":
		return 4
	case "never":
		return 5
	}
	return 6 // deployed, released
}
