package github

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/1801-DevTeam/kiucli/internal/approval"
	"github.com/1801-DevTeam/kiucli/internal/gh"
)

const (
	prsPerRepo    = 20 // must match pullRequests(first:) in prQuery
	reposPerPage  = 30
	maxOwnerPages = 4 // repo_limit is at most 100
)

// prQuery lists an owner's repositories, most recently pushed first, with their
// open pull requests, reviews and (when the comment rule is on) last comments.
var prQuery = gh.NewQuery(`query($login: String!, $first: Int!, $after: String, $withComments: Boolean!) {
  repositoryOwner(login: $login) {
    __typename
    repositories(first: $first, after: $after, ownerAffiliations: [OWNER], orderBy: {field: PUSHED_AT, direction: DESC}) {
      totalCount
      pageInfo { hasNextPage endCursor }
      nodes {
        nameWithOwner
        isArchived
        pushedAt
        defaultBranchRef { name }
        pullRequests(states: OPEN, first: 20, orderBy: {field: UPDATED_AT, direction: DESC}) {
          totalCount
          nodes {
            number
            title
            url
            isDraft
            headRefOid
            baseRefName
            mergeable
            mergeStateStatus
            reviewDecision
            updatedAt
            author { login }
            commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }
            latestOpinionatedReviews(first: 100) {
              totalCount
              nodes { state author { login } commit { oid } }
            }
            comments(last: 20) @include(if: $withComments) {
              totalCount
              nodes { author { login } authorAssociation body createdAt }
            }
          }
        }
      }
    }
  }
}`)

type login struct {
	Login string `json:"login"`
}

type prResponse struct {
	Data struct {
		RepositoryOwner *struct {
			Typename     string `json:"__typename"`
			Repositories struct {
				TotalCount int `json:"totalCount"`
				PageInfo   struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
				Nodes []repoNode `json:"nodes"`
			} `json:"repositories"`
		} `json:"repositoryOwner"`
	} `json:"data"`
	Errors []struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"errors"`
}

type repoNode struct {
	NameWithOwner    string    `json:"nameWithOwner"`
	IsArchived       bool      `json:"isArchived"`
	PushedAt         time.Time `json:"pushedAt"`
	DefaultBranchRef *struct {
		Name string `json:"name"`
	} `json:"defaultBranchRef"`
	PullRequests struct {
		TotalCount int      `json:"totalCount"`
		Nodes      []prNode `json:"nodes"`
	} `json:"pullRequests"`
}

type prNode struct {
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	IsDraft     bool      `json:"isDraft"`
	HeadRefOid  string    `json:"headRefOid"`
	BaseRefName string    `json:"baseRefName"`
	Mergeable   string    `json:"mergeable"`
	MergeState  string    `json:"mergeStateStatus"`
	Decision    string    `json:"reviewDecision"` // empty when no review is required
	UpdatedAt   time.Time `json:"updatedAt"`
	Author      *login    `json:"author"`
	Commits     struct {
		Nodes []struct {
			Commit struct {
				StatusCheckRollup *struct {
					State string `json:"state"`
				} `json:"statusCheckRollup"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"commits"`
	Reviews struct {
		TotalCount int `json:"totalCount"`
		Nodes      []struct {
			State  string `json:"state"`
			Author *login `json:"author"`
			Commit *struct {
				OID string `json:"oid"`
			} `json:"commit"`
		} `json:"nodes"`
	} `json:"latestOpinionatedReviews"`
	Comments *struct {
		TotalCount int `json:"totalCount"`
		Nodes      []struct {
			Author            *login    `json:"author"`
			AuthorAssociation string    `json:"authorAssociation"`
			Body              string    `json:"body"`
			CreatedAt         time.Time `json:"createdAt"`
		} `json:"nodes"`
	} `json:"comments"`
}

// ownerRepos is what one owner's GraphQL query returned.
type ownerRepos struct {
	IsOrg      bool
	TotalRepos int
	Repos      []repoNode
}

// errRateLimited marks a refusal because of a rate limit.
type errRateLimited struct{ resp gh.Response }

func (errRateLimited) Error() string { return "GitHub rate limit reached" }

// fetchOwner runs the PR query for one owner, paginating up to limit repositories.
// observe sees every response and reports whether it was refused by a rate limit
// and whether to stop paginating (the quota is running out).
func fetchOwner(ctx context.Context, c *gh.Client, owner string, limit int, withComments bool, observe func(gh.Response) (refused, stop bool)) (ownerRepos, error) {
	lv, err := gh.LoginVar(owner)
	if err != nil {
		return ownerRepos{}, err
	}
	var out ownerRepos
	cursor := ""
	for page := 0; page < maxOwnerPages && len(out.Repos) < limit; page++ {
		vars := map[string]any{"login": lv, "first": min(reposPerPage, limit-len(out.Repos)), "withComments": withComments}
		if cursor != "" {
			cv, err := gh.CursorVar(cursor)
			if err != nil {
				return ownerRepos{}, err
			}
			vars["after"] = cv
		}
		resp, err := c.GraphQL(ctx, prQuery, vars)
		if err != nil {
			return ownerRepos{}, err
		}
		refused, stop := observe(resp)
		if refused {
			return ownerRepos{}, errRateLimited{resp}
		}
		if resp.Status != 200 {
			return ownerRepos{}, fmt.Errorf("GitHub GraphQL: HTTP %d", resp.Status)
		}
		var r prResponse
		if err := json.Unmarshal(resp.Body, &r); err != nil {
			return ownerRepos{}, fmt.Errorf("GitHub GraphQL: %w", err)
		}
		if len(r.Errors) > 0 {
			if r.Errors[0].Type == "RATE_LIMITED" {
				return ownerRepos{}, errRateLimited{resp}
			}
			return ownerRepos{}, fmt.Errorf("GitHub GraphQL: %s", r.Errors[0].Message)
		}
		o := r.Data.RepositoryOwner
		if o == nil {
			return ownerRepos{}, fmt.Errorf("owner %q not found", owner)
		}
		out.IsOrg = o.Typename == "Organization"
		out.TotalRepos = o.Repositories.TotalCount
		out.Repos = append(out.Repos, o.Repositories.Nodes...)
		if !o.Repositories.PageInfo.HasNextPage || stop {
			break
		}
		cursor = o.Repositories.PageInfo.EndCursor
	}
	return out, nil
}

// approvalInput converts a PR node into the approval package's input.
func approvalInput(p prNode, rule approval.CommentRule) approval.Input {
	in := approval.Input{
		HeadSHA:         p.HeadRefOid,
		ReviewsComplete: p.Reviews.TotalCount <= len(p.Reviews.Nodes),
		Rule:            rule,
	}
	for _, r := range p.Reviews.Nodes {
		rv := approval.Review{State: r.State}
		if r.Author != nil {
			rv.Author = r.Author.Login
		}
		if r.Commit != nil {
			rv.CommitOID = r.Commit.OID
		}
		in.Reviews = append(in.Reviews, rv)
	}
	if p.Comments != nil {
		in.CommentsTruncated = p.Comments.TotalCount > len(p.Comments.Nodes)
		for _, c := range p.Comments.Nodes {
			cm := approval.Comment{Association: c.AuthorAssociation, Body: c.Body, CreatedAt: c.CreatedAt}
			if c.Author != nil {
				cm.Author = c.Author.Login
			}
			in.Comments = append(in.Comments, cm)
		}
	}
	return in
}

func rollupState(p prNode) string {
	if n := p.Commits.Nodes; len(n) > 0 && n[0].Commit.StatusCheckRollup != nil {
		return n[0].Commit.StatusCheckRollup.State
	}
	return ""
}
