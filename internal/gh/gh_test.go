package gh

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// fake records the arguments of each call and returns a canned response.
type fake struct {
	missing  bool
	authErr  error
	out      string
	errOut   string
	runErr   error
	block    bool
	lastArgs []string
	lastEnv  []string
	runs     int
}

func (f *fake) LookPath(string) (string, error) {
	if f.missing {
		return "", errors.New("not found")
	}
	return "/usr/bin/gh", nil
}

func (f *fake) Run(ctx context.Context, _ string, args, env []string) ([]byte, []byte, error) {
	if args[0] == "auth" {
		return nil, nil, f.authErr
	}
	f.runs++
	f.lastArgs, f.lastEnv = args, env
	if f.block {
		<-ctx.Done()
		return nil, nil, ctx.Err()
	}
	return []byte(f.out), []byte(f.errOut), f.runErr
}

func client(t *testing.T, f *fake) *Client {
	t.Helper()
	c := New(f, 50*time.Millisecond)
	if err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCheck(t *testing.T) {
	if err := New(&fake{missing: true}, time.Second).Check(context.Background()); !errors.Is(err, ErrMissing) {
		t.Errorf("missing gh: %v", err)
	}
	if err := New(&fake{authErr: errors.New("exit 1")}, time.Second).Check(context.Background()); !errors.Is(err, ErrLoggedOut) {
		t.Errorf("logged out: %v", err)
	}
}

func TestGetArgsAndEnv(t *testing.T) {
	f := &fake{out: "HTTP/2.0 200 OK\r\nX-Ratelimit-Remaining: 10\r\nX-Ratelimit-Limit: 5000\r\n\r\n{\"ok\":true}"}
	e, err := RunsEndpoint("acme", "api", 30)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client(t, f).Get(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"api", "--method", "GET", "--include", "repos/acme/api/actions/runs?per_page=30"}
	if !slices.Equal(f.lastArgs, want) {
		t.Errorf("args = %v", f.lastArgs)
	}
	for _, v := range []string{"GH_NO_UPDATE_NOTIFIER=1", "GH_PROMPT_DISABLED=1"} {
		if !slices.Contains(f.lastEnv, v) {
			t.Errorf("env lacks %s", v)
		}
	}
	if resp.Status != 200 || string(resp.Body) != `{"ok":true}` {
		t.Errorf("resp = %+v", resp)
	}
	if rem, lim, _, ok := resp.RateLimit(); !ok || rem != 10 || lim != 5000 {
		t.Errorf("rate limit %d/%d %v", rem, lim, ok)
	}
}

func TestErrorStatusIsAResponse(t *testing.T) {
	f := &fake{out: "HTTP/2.0 404 Not Found\nX-Ratelimit-Remaining: 9\n\n{}", runErr: errors.New("exit status 1")}
	resp, err := client(t, f).Get(context.Background(), UserEndpoint())
	if err != nil || resp.Status != 404 {
		t.Errorf("want a 404 response, got %+v %v", resp, err)
	}
}

func TestNoHTTPResponse(t *testing.T) {
	f := &fake{errOut: "error connecting to api.github.com\nmore", runErr: errors.New("exit status 1")}
	_, err := client(t, f).Get(context.Background(), UserEndpoint())
	if err == nil || !strings.Contains(err.Error(), "error connecting") {
		t.Errorf("err = %v", err)
	}
}

func TestTimeout(t *testing.T) {
	_, err := client(t, &fake{block: true}).Get(context.Background(), UserEndpoint())
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Errorf("err = %v", err)
	}
}

func TestEndpointValidation(t *testing.T) {
	bad := []func() error{
		func() error { _, err := RunsEndpoint("../etc", "api", 30); return err },
		func() error { _, err := RunsEndpoint("-acme", "api", 30); return err },
		func() error { _, err := RunsEndpoint("acme", "a pi", 30); return err },
		func() error { _, err := RunsEndpoint("acme", "..", 30); return err },
		func() error { _, err := RunsEndpoint("acme", "-api", 30); return err },
		func() error { _, err := RunsEndpoint("acme", "api?x=1", 30); return err },
		func() error { _, err := WorkflowRunsEndpoint("acme", "api", "deploy.sh", "main"); return err },
		func() error { _, err := WorkflowRunsEndpoint("acme", "api", "../deploy.yml", "main"); return err },
		func() error {
			_, err := WorkflowRunsEndpoint("acme", "api", "deploy.yml", "main&per_page=100")
			return err
		},
		func() error { _, err := WorkflowRunsEndpoint("acme", "api", "deploy.yml", "a/../b"); return err },
		func() error { _, err := WorkflowRunsEndpoint("acme", "api", "deploy.yml", "-x"); return err },
		func() error { _, err := WorkflowRunsEndpoint("acme", "api", "deploy.yml", "feat x"); return err },
		func() error { _, err := OrgRunnersEndpoint("acme/x"); return err },
		func() error { _, err := RepoRunnersEndpoint("acme", ""); return err },
	}
	for i, f := range bad {
		if f() == nil {
			t.Errorf("case %d: invalid name accepted", i)
		}
	}
	if e, err := WorkflowRunsEndpoint("acme", "api.go", "deploy.yml", "release/1.2"); err != nil ||
		e.String() != "repos/acme/api.go/actions/workflows/deploy.yml/runs?branch=release/1.2&per_page=1" {
		t.Errorf("valid names rejected: %v %s", err, e)
	}
}

func TestGetRefusesHandMadeEndpoint(t *testing.T) {
	f := &fake{out: "HTTP/2.0 200 OK\n\n{}"}
	c := client(t, f)
	for _, p := range []string{"", "-X", "repos/a/../b", "repos/a b"} {
		if _, err := c.Get(context.Background(), Endpoint{p}); err == nil {
			t.Errorf("endpoint %q accepted", p)
		}
	}
	if f.runs != 0 {
		t.Error("gh must not run for a refused endpoint")
	}
}

func TestGraphQL(t *testing.T) {
	f := &fake{out: "HTTP/2.0 200 OK\n\n{\"data\":{}}"}
	c := client(t, f)
	q := NewQuery("query($login: String!) { viewer { login } }")
	lv, _ := LoginVar("acme")
	if _, err := c.GraphQL(context.Background(), q, map[string]any{"login": lv, "first": 30, "full": true}); err != nil {
		t.Fatal(err)
	}
	want := []string{"api", "graphql", "--include", "-f", "query=" + q.text, "-F", "first=30", "-F", "full=true", "-f", "login=acme"}
	if !slices.Equal(f.lastArgs, want) {
		t.Errorf("args = %v", f.lastArgs)
	}
	refused := []map[string]any{
		{"login": "acme"}, // plain string, not a validated Var
		{"query": 1},      // would override the document
		{"bad-name": 1},
		{"x": 1.5},
	}
	for _, vars := range refused {
		if _, err := c.GraphQL(context.Background(), q, vars); err == nil {
			t.Errorf("vars %v accepted", vars)
		}
	}
	if _, err := c.GraphQL(context.Background(), Query{"mutation { x }"}, nil); err == nil {
		t.Error("mutation accepted")
	}
	if _, err := c.GraphQL(context.Background(), Query{}, nil); err == nil {
		t.Error("empty document accepted")
	}
}

func TestNewQueryPanicsOnMutation(t *testing.T) {
	for _, doc := range []string{"mutation { addStar }", "Subscription { x }", "query { a } mutation { b }"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%q accepted", doc)
				}
			}()
			NewQuery(doc)
		}()
	}
}

func TestVars(t *testing.T) {
	for _, s := range []string{"", "a b", "-x", "acme/x", strings.Repeat("a", 40)} {
		if _, err := LoginVar(s); err == nil {
			t.Errorf("login %q accepted", s)
		}
	}
	for _, s := range []string{"", "a b", "x\ny", "@file"} {
		if _, err := CursorVar(s); err == nil {
			t.Errorf("cursor %q accepted", s)
		}
	}
	if _, err := CursorVar("Y3Vyc29yOnYyOpHOAA=="); err != nil {
		t.Error(err)
	}
}

func TestRateLimited(t *testing.T) {
	cases := []struct {
		r    Response
		want bool
	}{
		{Response{Status: 429}, true},
		{Response{Status: 403, Header: map[string]string{"x-ratelimit-remaining": "0"}}, true},
		{Response{Status: 403, Header: map[string]string{"retry-after": "60"}}, true},
		{Response{Status: 403, Body: []byte(`{"message":"You have exceeded a secondary rate limit"}`)}, true},
		{Response{Status: 403, Header: map[string]string{"x-ratelimit-remaining": "100"}, Body: []byte(`{"message":"Must have admin rights"}`)}, false},
		{Response{Status: 200}, false},
	}
	for i, c := range cases {
		if got := c.r.RateLimited(); got != c.want {
			t.Errorf("case %d: got %v", i, got)
		}
	}
}

func TestValidLogin(t *testing.T) {
	if !ValidLogin("ci-bot[bot]") || ValidLogin("[bot]") || ValidLogin("a b") {
		t.Error("ValidLogin")
	}
}
