package approval

import (
	"testing"
	"time"
)

const (
	head = "1111111111111111111111111111111111111111"
	old  = "0000000000000000000000000000000000000000"
)

var rule = CommentRule{Enabled: true, SHAPattern: "commit: {sha}", Approve: "APPROVED: yes", Reject: "APPROVED: no"}

func at(min int) time.Time { return time.Date(2026, 1, 1, 10, min, 0, 0, time.UTC) }

func TestEvaluateReviews(t *testing.T) {
	cases := []struct {
		name    string
		reviews []Review
		full    bool
		want    State
	}{
		{"no reviews", nil, true, None},
		{"approved on head", []Review{{"a", "APPROVED", head}}, true, Approved},
		{"approved on old commit", []Review{{"a", "APPROVED", old}}, true, Stale},
		{"changes requested wins after approval", []Review{{"a", "APPROVED", head}, {"b", "CHANGES_REQUESTED", head}}, true, ChangesRequested},
		{"changes requested wins before approval", []Review{{"b", "CHANGES_REQUESTED", old}, {"a", "APPROVED", head}}, true, ChangesRequested},
		{"one head approval among stale", []Review{{"a", "APPROVED", old}, {"b", "APPROVED", head}}, true, Approved},
		{"comments do not count as reviews", []Review{{"a", "COMMENTED", head}}, true, None},
		{"too many reviewers", []Review{{"a", "APPROVED", head}}, false, Unknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Evaluate(Input{HeadSHA: head, Reviews: c.reviews, ReviewsComplete: c.full})
			if got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

func TestEvaluateCommentRule(t *testing.T) {
	ok := "commit: " + head + "\nAPPROVED: yes"
	no := "commit: " + head + "\nAPPROVED: no"
	cases := []struct {
		name     string
		comments []Comment
		authors  []string
		want     State
	}{
		{"member approves head", []Comment{{"m", "MEMBER", ok, at(1)}}, nil, Approved},
		{"case-insensitive markers", []Comment{{"m", "OWNER", "COMMIT: " + head + " approved: YES", at(1)}}, nil, Approved},
		{"outsider ignored", []Comment{{"x", "CONTRIBUTOR", ok, at(1)}}, nil, None},
		{"approval of another sha ignored", []Comment{{"m", "MEMBER", "commit: " + old + " APPROVED: yes", at(1)}}, nil, None},
		{"sha prefix is not enough", []Comment{{"m", "MEMBER", "commit: " + head[:7] + " APPROVED: yes", at(1)}}, nil, None},
		{"later rejection revokes", []Comment{{"m", "MEMBER", ok, at(1)}, {"m", "MEMBER", no, at(2)}}, nil, ChangesRequested},
		{"later approval replaces rejection", []Comment{{"m", "MEMBER", no, at(1)}, {"m", "MEMBER", ok, at(2)}}, nil, Approved},
		{"other author rejection blocks", []Comment{{"m", "MEMBER", ok, at(1)}, {"n", "COLLABORATOR", no, at(2)}}, nil, ChangesRequested},
		{"comment without verdict ignored", []Comment{{"m", "MEMBER", ok, at(1)}, {"m", "MEMBER", "commit: " + head + " looking", at(2)}}, nil, Approved},
		{"allow-list: listed author", []Comment{{"Bot", "NONE", ok, at(1)}}, []string{"bot"}, Approved},
		{"allow-list: member not listed", []Comment{{"m", "MEMBER", ok, at(1)}}, []string{"bot"}, None},
		{"ghost author ignored", []Comment{{"", "MEMBER", ok, at(1)}}, nil, None},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := rule
			r.Authors = c.authors
			got := Evaluate(Input{HeadSHA: head, ReviewsComplete: true, Comments: c.comments, Rule: r})
			if got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

func TestCommentRuleOffByDefault(t *testing.T) {
	c := []Comment{{"m", "MEMBER", "commit: " + head + " APPROVED: yes", at(1)}}
	if got := Evaluate(Input{HeadSHA: head, ReviewsComplete: true, Comments: c}); got != None {
		t.Errorf("rule disabled: got %s", got)
	}
}

func TestCommentRejectionBlocksReviewApproval(t *testing.T) {
	in := Input{HeadSHA: head, ReviewsComplete: true, Rule: rule,
		Reviews:  []Review{{"a", "APPROVED", head}},
		Comments: []Comment{{"m", "MEMBER", "commit: " + head + " APPROVED: no", at(1)}}}
	if got := Evaluate(in); got != ChangesRequested {
		t.Errorf("got %s", got)
	}
}

func TestReady(t *testing.T) {
	good := ReadyInput{Checks: ChecksGreen, Approval: Approved, Mergeable: "MERGEABLE", MergeState: "CLEAN", Deploy: DeployGreen, Fresh: true}
	if ok, why := Ready(good); !ok {
		t.Fatalf("all good must be ready, got %v", why)
	}
	cases := map[string]func(*ReadyInput){
		"checks pending":    func(i *ReadyInput) { i.Checks = ChecksPending },
		"checks failed":     func(i *ReadyInput) { i.Checks = ChecksFailed },
		"checks unknown":    func(i *ReadyInput) { i.Checks = ChecksUnknown },
		"approval stale":    func(i *ReadyInput) { i.Approval = Stale },
		"approval unknown":  func(i *ReadyInput) { i.Approval = Unknown },
		"changes requested": func(i *ReadyInput) { i.Approval = ChangesRequested },
		"no approval":       func(i *ReadyInput) { i.Approval = None },
		"conflicting":       func(i *ReadyInput) { i.Mergeable = "CONFLICTING" },
		"mergeable unknown": func(i *ReadyInput) { i.Mergeable = "UNKNOWN" },
		"mergeable missing": func(i *ReadyInput) { i.Mergeable = "" },
		"deploy running":    func(i *ReadyInput) { i.Deploy = DeployRunning },
		"deploy failed":     func(i *ReadyInput) { i.Deploy = DeployFailed },
		"deploy cancelled":  func(i *ReadyInput) { i.Deploy = DeployCancelled },
		"deploy unknown":    func(i *ReadyInput) { i.Deploy = DeployUnknown },
		"deploy never run":  func(i *ReadyInput) { i.Deploy = DeployNone },
		"refresh failed":    func(i *ReadyInput) { i.Fresh = false },
		"no checks at all":  func(i *ReadyInput) { i.Checks = ChecksNone },
		"draft":             func(i *ReadyInput) { i.Draft = true },
		"review required":   func(i *ReadyInput) { i.ReviewDecision = "REVIEW_REQUIRED" },
		"blocked by rules":  func(i *ReadyInput) { i.MergeState = "BLOCKED" },
		"behind base":       func(i *ReadyInput) { i.MergeState = "BEHIND" },
		"merge state unset": func(i *ReadyInput) { i.MergeState = "" },
	}
	for name, mod := range cases {
		in := good
		mod(&in)
		if ok, why := Ready(in); ok || len(why) == 0 {
			t.Errorf("%s: must not be ready", name)
		}
	}
	for name, mod := range map[string]func(*ReadyInput){
		"no deploy configured": func(i *ReadyInput) { i.Deploy = DeployNotConfigured },
	} {
		in := good
		mod(&in)
		if ok, why := Ready(in); !ok {
			t.Errorf("%s: should be ready, got %v", name, why)
		}
	}
}

func TestApprovalOptional(t *testing.T) {
	for state, want := range map[State]bool{Approved: true, None: true, Stale: true, ChangesRequested: false, Unknown: false} {
		in := ReadyInput{Checks: ChecksGreen, Approval: state, ApprovalOptional: true, Mergeable: "MERGEABLE", MergeState: "CLEAN", Deploy: DeployGreen, Fresh: true}
		if ok, why := Ready(in); ok != want {
			t.Errorf("%s: ready %v %v, want %v", state, ok, why, want)
		}
		in.Checks = ChecksFailed
		if ok, _ := Ready(in); ok {
			t.Errorf("%s: failed checks must still block", state)
		}
	}
}

func TestChecksFromRollup(t *testing.T) {
	for in, want := range map[string]Checks{"SUCCESS": ChecksGreen, "PENDING": ChecksPending, "EXPECTED": ChecksPending,
		"FAILURE": ChecksFailed, "ERROR": ChecksFailed, "": ChecksNone, "NEW": ChecksUnknown} {
		if got := ChecksFromRollup(in); got != want {
			t.Errorf("%q = %s, want %s", in, got, want)
		}
	}
}

func TestTruncatedCommentsAreUnknown(t *testing.T) {
	in := Input{HeadSHA: "abc", ReviewsComplete: true, CommentsTruncated: true,
		Reviews: []Review{{Author: "a", State: "APPROVED", CommitOID: "abc"}}}
	if got := Evaluate(in); got != Approved {
		t.Errorf("rule off: %s", got)
	}
	in.Rule.Enabled = true
	if got := Evaluate(in); got != Unknown {
		t.Errorf("rule on: %s, want unknown", got)
	}
}
