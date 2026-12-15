// Package gh runs the user's GitHub CLI for read-only API calls.
//
// kiu opens no network connection of its own: every GitHub request is a `gh api`
// child process using the user's existing login. This package is the only place
// that starts `gh`, and it accepts only a fixed set of read operations: REST GET
// calls on endpoints built from constant templates and validated names, and
// GraphQL queries declared as constants (never mutations).
package gh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrMissing means the gh executable is not on PATH.
	ErrMissing = errors.New("the GitHub CLI (gh) was not found on PATH; install it from https://cli.github.com")
	// ErrLoggedOut means gh is installed but has no valid login.
	ErrLoggedOut = errors.New("the GitHub CLI is not logged in; run: gh auth login")
)

// Executor starts a program. The real one is OSExecutor; tests use a fake.
type Executor interface {
	LookPath(name string) (string, error)
	Run(ctx context.Context, bin string, args, env []string) (stdout, stderr []byte, err error)
}

// OSExecutor runs programs with os/exec, without a shell.
type OSExecutor struct{}

func (OSExecutor) LookPath(name string) (string, error) { return exec.LookPath(name) }

func (OSExecutor) Run(ctx context.Context, bin string, args, env []string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	return out.Bytes(), errb.Bytes(), err
}

// Client issues read-only calls through gh.
type Client struct {
	exec    Executor
	bin     string
	timeout time.Duration
	slots   chan struct{} // limits gh processes running at once
}

// MaxParallel is the most gh processes kiu runs at the same time.
const MaxParallel = 4

// New returns a client that gives each call the given timeout.
func New(e Executor, timeout time.Duration) *Client {
	return &Client{exec: e, timeout: timeout, slots: make(chan struct{}, MaxParallel)}
}

// Check verifies that gh is installed and logged in.
func (c *Client) Check(ctx context.Context) error {
	bin, err := c.exec.LookPath("gh")
	if err != nil {
		return ErrMissing
	}
	c.bin = bin
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	_, _, err = c.exec.Run(ctx, bin, []string{"auth", "status", "--hostname", "github.com"}, env())
	if ctx.Err() != nil {
		return fmt.Errorf("gh auth status: %w", ctx.Err())
	}
	if err != nil {
		return ErrLoggedOut
	}
	return nil
}

// env is the environment for gh: the user's, with prompts, pagers, colours and
// gh's own update check turned off.
func env() []string {
	return append(os.Environ(),
		"GH_NO_UPDATE_NOTIFIER=1", "GH_PROMPT_DISABLED=1", "GH_SPINNER_DISABLED=1",
		"GH_PAGER=", "NO_COLOR=1", "CLICOLOR=0")
}

// Response is an HTTP response as printed by `gh api --include`.
type Response struct {
	Status int
	Header map[string]string // lower-case names
	Body   []byte
}

// RateLimit returns the core quota headers, or ok=false when absent.
func (r Response) RateLimit() (remaining, limit int, reset time.Time, ok bool) {
	rem, err1 := strconv.Atoi(r.Header["x-ratelimit-remaining"])
	lim, err2 := strconv.Atoi(r.Header["x-ratelimit-limit"])
	if err1 != nil || err2 != nil {
		return 0, 0, time.Time{}, false
	}
	if s, err := strconv.ParseInt(r.Header["x-ratelimit-reset"], 10, 64); err == nil {
		reset = time.Unix(s, 0)
	}
	return rem, lim, reset, true
}

// RateLimited reports whether GitHub refused the call because of a rate limit
// (429, or 403 with no quota left or a secondary-limit message).
func (r Response) RateLimited() bool {
	if r.Status == 429 {
		return true
	}
	if r.Status != 403 {
		return false
	}
	if r.Header["x-ratelimit-remaining"] == "0" || r.Header["retry-after"] != "" {
		return true
	}
	return bytes.Contains(bytes.ToLower(r.Body), []byte("rate limit"))
}

// Get performs a REST GET. A non-2xx status is returned in Response, not as an
// error; the error is for calls that produced no HTTP response at all.
func (c *Client) Get(ctx context.Context, e Endpoint) (Response, error) {
	if e.path == "" || strings.HasPrefix(e.path, "-") || strings.Contains(e.path, "..") ||
		strings.ContainsAny(e.path, " \t\r\n") {
		return Response{}, fmt.Errorf("refused endpoint %q", e.path)
	}
	return c.run(ctx, []string{"api", "--method", "GET", "--include", e.path})
}

// GraphQL runs a constant query with validated variables.
func (c *Client) GraphQL(ctx context.Context, q Query, vars map[string]any) (Response, error) {
	if q.text == "" || containsMutation(q.text) {
		return Response{}, errors.New("refused GraphQL document")
	}
	args := []string{"api", "graphql", "--include", "-f", "query=" + q.text}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !varName.MatchString(k) || k == "query" {
			return Response{}, fmt.Errorf("refused variable name %q", k)
		}
		switch v := vars[k].(type) {
		case Var:
			// -f sends the value as a raw string; unlike -F it never reads a file.
			args = append(args, "-f", k+"="+v.s)
		case int:
			args = append(args, "-F", k+"="+strconv.Itoa(v))
		case bool:
			args = append(args, "-F", k+"="+strconv.FormatBool(v))
		default:
			return Response{}, fmt.Errorf("refused variable %q of type %T", k, v)
		}
	}
	return c.run(ctx, args)
}

func (c *Client) run(ctx context.Context, args []string) (Response, error) {
	if c.bin == "" {
		return Response{}, errors.New("gh not checked; call Check first")
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return Response{}, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	out, errOut, err := c.exec.Run(ctx, c.bin, args, env())
	if ctx.Err() != nil {
		return Response{}, fmt.Errorf("gh timed out after %s", c.timeout)
	}
	resp, perr := parseResponse(out)
	if perr != nil {
		msg := strings.TrimSpace(firstLine(string(errOut)))
		if err != nil && msg != "" {
			return Response{}, fmt.Errorf("gh: %s", msg)
		}
		return Response{}, perr
	}
	return resp, nil
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

// parseResponse splits `gh api --include` output into status, headers and body.
func parseResponse(out []byte) (Response, error) {
	if !bytes.HasPrefix(out, []byte("HTTP/")) {
		return Response{}, errors.New("gh returned no HTTP response")
	}
	head, body, ok := bytes.Cut(out, []byte("\r\n\r\n"))
	if !ok {
		head, body, ok = bytes.Cut(out, []byte("\n\n"))
	}
	if !ok {
		head, body = out, nil
	}
	lines := strings.Split(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n")
	f := strings.Fields(lines[0])
	if len(f) < 2 {
		return Response{}, errors.New("gh returned a malformed status line")
	}
	status, err := strconv.Atoi(f[1])
	if err != nil {
		return Response{}, errors.New("gh returned a malformed status line")
	}
	h := map[string]string{}
	for _, l := range lines[1:] {
		if k, v, ok := strings.Cut(l, ":"); ok {
			h[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	return Response{Status: status, Header: h, Body: body}, nil
}

// Query is a GraphQL document. Create it only from a constant with NewQuery.
type Query struct{ text string }

// NewQuery wraps a constant query; it panics on a mutation or subscription, so a
// bad constant fails at start-up and in tests.
func NewQuery(text string) Query {
	if containsMutation(text) {
		panic("gh: GraphQL document is not a read-only query")
	}
	return Query{text: text}
}

var opWord = regexp.MustCompile(`(?i)\b(mutation|subscription)\b`)

func containsMutation(q string) bool { return opWord.MatchString(q) }

var varName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,30}$`)

// Var is a validated GraphQL string variable.
type Var struct{ s string }

// LoginVar validates a user or organisation login.
func LoginVar(s string) (Var, error) {
	if !ValidOwner(s) {
		return Var{}, fmt.Errorf("invalid login %q", s)
	}
	return Var{s}, nil
}

var cursorRe = regexp.MustCompile(`^[A-Za-z0-9+/=_:-]{1,200}$`)

// CursorVar validates an opaque pagination cursor returned by GitHub.
func CursorVar(s string) (Var, error) {
	if !cursorRe.MatchString(s) {
		return Var{}, errors.New("invalid pagination cursor")
	}
	return Var{s}, nil
}
