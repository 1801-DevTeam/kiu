// Package approval decides whether a pull request is approved for its head
// commit and whether it is ready to merge. Both are pure functions.
package approval

import (
	"strings"
	"time"
)

// State is the approval state of a pull request for its head commit.
type State string

const (
	Approved         State = "approved"          // approved for the head commit
	Stale            State = "stale"             // approved only on an older commit
	ChangesRequested State = "changes_requested" // a reviewer (or trusted comment) blocks it
	None             State = "none"              // no approval
	Unknown          State = "unknown"           // the data was incomplete
)

// Review is a reviewer's latest opinionated review.
type Review struct {
	Author    string
	State     string // APPROVED, CHANGES_REQUESTED, ...
	CommitOID string
}

// Comment is a pull request comment.
type Comment struct {
	Author      string
	Association string // OWNER, MEMBER, COLLABORATOR, ...
	Body        string
	CreatedAt   time.Time
}

// CommentRule lets a comment count as an approval. Off unless Enabled.
type CommentRule struct {
	Enabled    bool
	Authors    []string // empty: OWNER, MEMBER or COLLABORATOR
	SHAPattern string   // contains {sha}
	Approve    string
	Reject     string
}

// Input is everything Evaluate needs.
type Input struct {
	HeadSHA           string
	Reviews           []Review
	ReviewsComplete   bool // false when there were more reviewers than fetched
	Comments          []Comment
	CommentsTruncated bool // older comments were not fetched
	Rule              CommentRule
}

// Evaluate returns the approval state for the head commit.
//
// Reviews: the PR is approved when at least one reviewer's latest review is
// APPROVED on the head commit and no reviewer's latest review is
// CHANGES_REQUESTED, whatever the order between reviewers. With the comment rule
// on, a trusted author's latest comment for the head SHA approves or, when it
// rejects, blocks like a change request; truncated comments make it Unknown.
func Evaluate(in Input) State {
	if !in.ReviewsComplete || in.HeadSHA == "" {
		return Unknown
	}
	blocked, approvedHead, approvedOld := false, false, false
	for _, r := range in.Reviews {
		switch r.State {
		case "CHANGES_REQUESTED":
			blocked = true
		case "APPROVED":
			if r.CommitOID == in.HeadSHA {
				approvedHead = true
			} else {
				approvedOld = true
			}
		}
	}
	if in.Rule.Enabled {
		if in.CommentsTruncated { // an older comment may hold a rejection
			return Unknown
		}
		switch commentVerdict(in.HeadSHA, in.Comments, in.Rule) {
		case Approved:
			approvedHead = true
		case ChangesRequested:
			blocked = true
		}
	}
	switch {
	case blocked:
		return ChangesRequested
	case approvedHead:
		return Approved
	case approvedOld:
		return Stale
	}
	return None
}

// commentVerdict applies the comment rule: for each trusted author only the
// latest comment that names the head SHA and carries a verdict counts; any
// rejection wins over approvals.
func commentVerdict(head string, comments []Comment, rule CommentRule) State {
	pattern := strings.ToLower(strings.ReplaceAll(rule.SHAPattern, "{sha}", head))
	approve, reject := strings.ToLower(rule.Approve), strings.ToLower(rule.Reject)
	type verdict struct {
		at  time.Time
		res State
	}
	latest := map[string]verdict{}
	for _, c := range comments {
		if !trusted(c, rule.Authors) {
			continue
		}
		body := strings.ToLower(c.Body)
		if !strings.Contains(body, pattern) {
			continue
		}
		var res State
		switch {
		case strings.Contains(body, reject):
			res = ChangesRequested
		case strings.Contains(body, approve):
			res = Approved
		default:
			continue
		}
		key := strings.ToLower(c.Author)
		if v, ok := latest[key]; !ok || !c.CreatedAt.Before(v.at) {
			latest[key] = verdict{c.CreatedAt, res}
		}
	}
	out := None
	for _, v := range latest {
		if v.res == ChangesRequested {
			return ChangesRequested
		}
		out = Approved
	}
	return out
}

func trusted(c Comment, authors []string) bool {
	if c.Author == "" {
		return false
	}
	if len(authors) == 0 {
		switch c.Association {
		case "OWNER", "MEMBER", "COLLABORATOR":
			return true
		}
		return false
	}
	for _, a := range authors {
		if strings.EqualFold(a, c.Author) {
			return true
		}
	}
	return false
}
