package gh

import (
	"fmt"
	"regexp"
	"strings"
)

// Endpoint is a REST path built only by the constructors below, from a constant
// template and validated names.
type Endpoint struct{ path string }

func (e Endpoint) String() string { return e.path }

var (
	ownerRe    = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$`)
	repoRe     = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	branchRe   = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,255}$`)
	workflowRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}\.ya?ml$`)
)

// ValidOwner reports whether s is a valid GitHub user or organisation login.
func ValidOwner(s string) bool { return ownerRe.MatchString(s) }

// ValidLogin is ValidOwner plus the "[bot]" suffix GitHub uses for app accounts.
func ValidLogin(s string) bool { return ValidOwner(strings.TrimSuffix(s, "[bot]")) }

// ValidRepo reports whether s is a valid repository name.
func ValidRepo(s string) bool {
	return repoRe.MatchString(s) && s != "." && s != ".." && !strings.HasPrefix(s, "-")
}

// ValidBranch accepts the common subset of branch names that is safe in a path
// and a query string without escaping.
func ValidBranch(s string) bool {
	return branchRe.MatchString(s) && !strings.HasPrefix(s, "-") && !strings.HasPrefix(s, "/") &&
		!strings.HasSuffix(s, "/") && !strings.Contains(s, "..") && !strings.Contains(s, "//") &&
		!strings.HasSuffix(s, ".lock")
}

// ValidWorkflowFile reports whether s is a workflow file name such as deploy.yml.
func ValidWorkflowFile(s string) bool { return workflowRe.MatchString(s) && !strings.HasPrefix(s, "-") }

func checkRepo(owner, repo string) error {
	if !ValidOwner(owner) {
		return fmt.Errorf("invalid owner %q", owner)
	}
	if !ValidRepo(repo) {
		return fmt.Errorf("invalid repository %q", repo)
	}
	return nil
}

// UserEndpoint is GET /user.
func UserEndpoint() Endpoint { return Endpoint{"user"} }

// UserOrgsEndpoint is GET /user/orgs.
func UserOrgsEndpoint() Endpoint { return Endpoint{"user/orgs?per_page=100"} }

// RunsEndpoint lists the latest workflow runs of a repository.
func RunsEndpoint(owner, repo string, perPage int) (Endpoint, error) {
	if err := checkRepo(owner, repo); err != nil {
		return Endpoint{}, err
	}
	return Endpoint{fmt.Sprintf("repos/%s/%s/actions/runs?per_page=%d", owner, repo, clamp(perPage))}, nil
}

// WorkflowRunsEndpoint lists the latest run of one workflow on one branch, or on
// any branch or tag with "*".
func WorkflowRunsEndpoint(owner, repo, file, branch string) (Endpoint, error) {
	if err := checkRepo(owner, repo); err != nil {
		return Endpoint{}, err
	}
	if !ValidWorkflowFile(file) {
		return Endpoint{}, fmt.Errorf("invalid workflow file %q", file)
	}
	if branch == "*" {
		return Endpoint{fmt.Sprintf("repos/%s/%s/actions/workflows/%s/runs?per_page=1", owner, repo, file)}, nil
	}
	if !ValidBranch(branch) {
		return Endpoint{}, fmt.Errorf("invalid branch %q", branch)
	}
	return Endpoint{fmt.Sprintf("repos/%s/%s/actions/workflows/%s/runs?branch=%s&per_page=1", owner, repo, file, branch)}, nil
}

// OrgRunnersEndpoint lists an organisation's self-hosted runners.
func OrgRunnersEndpoint(org string) (Endpoint, error) {
	if !ValidOwner(org) {
		return Endpoint{}, fmt.Errorf("invalid organisation %q", org)
	}
	return Endpoint{fmt.Sprintf("orgs/%s/actions/runners?per_page=100", org)}, nil
}

// RepoRunnersEndpoint lists a repository's self-hosted runners.
func RepoRunnersEndpoint(owner, repo string) (Endpoint, error) {
	if err := checkRepo(owner, repo); err != nil {
		return Endpoint{}, err
	}
	return Endpoint{fmt.Sprintf("repos/%s/%s/actions/runners?per_page=100", owner, repo)}, nil
}

func clamp(n int) int {
	if n < 1 {
		return 1
	}
	if n > 100 {
		return 100
	}
	return n
}
