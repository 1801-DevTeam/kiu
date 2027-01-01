package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type noGH struct{ loggedOut bool }

func (n noGH) LookPath(string) (string, error) {
	if n.loggedOut {
		return "/usr/bin/gh", nil
	}
	return "", errors.New("not found")
}

func (noGH) Run(context.Context, string, []string, []string) ([]byte, []byte, error) {
	return nil, nil, errors.New("exit status 1")
}

func TestRunExitCodes(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	cfg := filepath.Join(t.TempDir(), "none.toml")
	cases := []struct {
		args   []string
		exec   noGH
		code   int
		stderr string
	}{
		{[]string{"--once", "--config", cfg}, noGH{}, 3, "not found on PATH"},
		{[]string{"--json", "--config", cfg}, noGH{loggedOut: true}, 4, "not logged in"},
		{[]string{"--config", cfg}, noGH{}, 2, "use --once or --json"},
		{[]string{"--once", "extra"}, noGH{}, 2, "unknown view"},
		{[]string{"prs", "--once", "extra"}, noGH{}, 2, "unexpected argument"},
		{[]string{"--nope"}, noGH{}, 2, "flag provided but not defined"},
	}
	for _, c := range cases {
		var out, errb bytes.Buffer
		if code := run(c.args, strings.NewReader(""), &out, &errb, c.exec); code != c.code || !strings.Contains(errb.String(), c.stderr) {
			t.Errorf("%v: code %d, stderr %q", c.args, code, errb.String())
		}
	}
}

// hookRun runs `kiu hook ...` and checks it never fails and never writes stdout.
func hookRun(t *testing.T, args []string, stdin string) string {
	t.Helper()
	var out, errb bytes.Buffer
	if code := run(append([]string{"hook"}, args...), strings.NewReader(stdin), &out, &errb, noGH{}); code != 0 || out.Len() != 0 {
		t.Fatalf("hook %v: code %d, stdout %q", args, code, out.String())
	}
	return errb.String()
}

func TestHookThenOnceShowsAgentsWithoutGH(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("HOME", t.TempDir())
	hookRun(t, []string{"claude"}, `{"session_id":"abc","cwd":"/work/api-server","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"rm -rf x"}}`)
	hookRun(t, []string{"codex", `{"type":"agent-turn-complete","thread-id":"t1","cwd":"/work/web-app","last-assistant-message":"hello"}`}, "")

	cfg := filepath.Join(t.TempDir(), "none.toml")
	var out, errb bytes.Buffer
	code := run([]string{"--once", "--config", cfg}, strings.NewReader(""), &out, &errb, noGH{})
	if code != 3 {
		t.Errorf("code %d", code)
	}
	text := out.String()
	for _, want := range []string{"1 agents waiting", "Claude · api-server  — waiting for your approval: Bash", "Codex · web-app      — finished, your turn", "GitHub: the GitHub CLI (gh) was not found"} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}

	out.Reset()
	run([]string{"--json", "--config", cfg}, strings.NewReader(""), &out, &errb, noGH{})
	var snap struct {
		Agents []struct{ Text string } `json:"agents"`
		Repos  []any                   `json:"repos"`
	}
	if err := json.Unmarshal(out.Bytes(), &snap); err != nil || len(snap.Agents) != 2 || snap.Repos == nil {
		t.Errorf("json: %v %s", err, out.String())
	}
	files, _ := os.ReadDir(filepath.Join(state, "kiu", "agents"))
	for _, f := range files {
		data, _ := os.ReadFile(filepath.Join(state, "kiu", "agents", f.Name()))
		if strings.Contains(string(data), "rm -rf") || strings.Contains(string(data), "hello") {
			t.Errorf("free text stored: %s", data)
		}
	}
}

func TestHookIgnoresBadInput(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("HOME", t.TempDir())
	hookRun(t, []string{"claude"}, `{"session_id":"a","hook_event_name":"PreToolUse"}`)
	hookRun(t, []string{"claude"}, "not json")
	hookRun(t, []string{"claude"}, `{"session_id":"a","hook_event_name":"Stop","x":"`+strings.Repeat("a", maxHookInput)+`"}`)
	if msg := hookRun(t, []string{"nobody"}, ""); !strings.Contains(msg, "usage") {
		t.Errorf("stderr %q", msg)
	}
	hookRun(t, nil, "")
	if entries, _ := os.ReadDir(filepath.Join(state, "kiu", "agents")); len(entries) != 0 {
		t.Errorf("ignored input stored %d files", len(entries))
	}
}

func TestHookReportsUnsafeDirectoryButExitsZero(t *testing.T) {
	state := filepath.Join(t.TempDir(), "with\nnewline")
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("HOME", t.TempDir())
	os.MkdirAll(filepath.Join(state, "kiu", "agents"), 0o777)
	os.Chmod(filepath.Join(state, "kiu", "agents"), 0o777)
	msg := hookRun(t, []string{"claude"}, `{"session_id":"a","hook_event_name":"Stop"}`)
	if !strings.Contains(msg, "world-writable") || strings.Count(msg, "\n") != 1 {
		t.Errorf("stderr %q", msg)
	}
}

func TestHookInstallPrint(t *testing.T) {
	out := hookSettings("/Users/a b/bin/kiu")
	for _, want := range []string{
		`"command": "'/Users/a b/bin/kiu' hook claude"`,
		`"command": "'/Users/a b/bin/kiu' hook codex"`,
		`notify = ["/Users/a b/bin/kiu","hook","codex"]`,
		`"PermissionRequest":  [{ "matcher": "*"`,
		`"PostToolUse":        [{ "hooks"`,
		`"PostToolUseFailure": [{ "hooks"`,
		"/hooks",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in:\n%s", want, out)
		}
	}
	// Each JSON block must parse.
	for _, part := range strings.Split(out, "\n# ")[1:] {
		if i := strings.Index(part, "{"); i >= 0 && !strings.Contains(part[:i], "config.toml") {
			var v map[string]any
			if err := json.Unmarshal([]byte(part[i:]), &v); err != nil {
				t.Errorf("block does not parse: %v\n%s", err, part)
			}
		}
	}
}

func TestVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--version"}, nil, &stdout, &stderr, noGH{}); code != 0 || stdout.String() != "kiu dev\n" {
		t.Errorf("code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestConfigFileSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kiu", "config.toml")
	f := &configFile{target{path: path}}
	if s, err := f.read(); s != "" || err != nil {
		t.Fatalf("missing file: %q, %v", s, err)
	}
	if err := f.save("runners = false\n"); err != nil {
		t.Fatal(err)
	}
	if s, err := f.read(); s != "runners = false\n" || err != nil {
		t.Fatalf("read back %q, %v", s, err)
	}
	if err := os.WriteFile(path, []byte("# edited elsewhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.save("runners = true\n"); err == nil {
		t.Error("overwrote a change made elsewhere")
	}
	link := &configFile{target{path: filepath.Join(t.TempDir(), "link.toml")}}
	if err := os.Symlink("missing.toml", link.path); err != nil {
		t.Fatal(err)
	}
	if _, err := link.read(); err == nil {
		t.Error("a broken link reads as a missing file")
	}
	if err := link.save("runners = true\n"); err == nil {
		t.Error("saving replaced a link made in the meantime")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "*")); len(left) != 1 {
		t.Errorf("files left behind: %v", left)
	}
}

func TestWorktreesOnceReadsNoGitHub(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY"} {
		t.Setenv(v, "")
		os.Unsetenv(v)
	}
	repo := filepath.Join(home, "code", "api")
	git := func(dir string, args ...string) {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "init.defaultBranch=main"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	git(repo, "init", "-q")
	git(repo, "commit", "-q", "--allow-empty", "-m", "first")
	git(repo, "worktree", "add", "-q", "-b", "fix", filepath.Join(home, "code", "api-fix"))

	cfg := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfg, []byte(`worktree_roots = ["~/code"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	// noGH fails every gh call: the worktrees view must not need one.
	if code := run([]string{"worktrees", "--once", "--config", cfg}, strings.NewReader(""), &out, &errb, noGH{}); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	for _, want := range []string{"WORKTREES · 1 · ", "api  fix  ~/code/api-fix", "1 local commit"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	out.Reset()
	run([]string{"worktrees", "--json", "--config", cfg}, strings.NewReader(""), &out, &errb, noGH{})
	var snap struct {
		Worktrees []struct {
			Path   string `json:"path"`
			Linked bool   `json:"linked"`
		} `json:"worktrees"`
	}
	if err := json.Unmarshal(out.Bytes(), &snap); err != nil || len(snap.Worktrees) != 1 || !snap.Worktrees[0].Linked {
		t.Errorf("json: %v %s", err, out.String())
	}
}
