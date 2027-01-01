package worktrees

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1801-DevTeam/kiu/internal/model"
)

// isolate keeps git and the tests away from the real home and its settings.
func isolate(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	return home
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "init.defaultBranch=main", "-c", "protocol.file.allow=always"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// repo makes a repository with one commit and origin set to url.
func repo(t *testing.T, dir, url string) {
	t.Helper()
	write(t, filepath.Join(dir, "README"), "hello\n")
	run(t, dir, "init", "-q")
	run(t, dir, "add", ".")
	run(t, dir, "commit", "-qm", "first")
	if url != "" {
		run(t, dir, "remote", "add", "origin", url)
	}
}

func testCopy(dir string) model.Worktree { return model.Worktree{Path: dir, Bytes: -1} }

func TestScanFindsWorktreesAndRepeatedClones(t *testing.T) {
	home := isolate(t)
	// Two clones of acme/api, written two ways; one clone of acme/web with a
	// worktree kept in a hidden folder; a lone repository; node_modules skipped.
	repo(t, filepath.Join(home, "code", "api"), "git@github.com:acme/api.git")
	repo(t, filepath.Join(home, "old", "api-copy"), "https://github.com/acme/api")
	web := filepath.Join(home, "code", "web")
	repo(t, web, "https://github.com/acme/web.git")
	hidden := filepath.Join(web, ".claude", "worktrees", "fix")
	run(t, web, "worktree", "add", "-q", "-b", "fix", hidden)
	repo(t, filepath.Join(home, "code", "alone"), "https://github.com/acme/alone.git")
	repo(t, filepath.Join(home, "code", "api", "node_modules", "dep"), "git@github.com:acme/api.git")

	var steps []Progress
	list := Scan(context.Background(), []string{home}, func(p Progress) { steps = append(steps, p) })
	var got []string
	real, _ := filepath.EvalSymlinks(home)
	for _, w := range list {
		rel, _ := filepath.Rel(real, w.Path)
		got = append(got, rel+" "+w.Repo)
		if !w.Inspected || w.Error != "" || w.Bytes <= 0 {
			t.Errorf("%s: inspected %v, error %q, bytes %d", rel, w.Inspected, w.Error, w.Bytes)
		}
	}
	want := []string{"code/api acme/api", "old/api-copy acme/api", "code/web/.claude/worktrees/fix acme/web"}
	if !slices.Equal(got, want) {
		t.Fatalf("found %q, want %q", got, want)
	}
	if list[2].Branch != "fix" || !list[2].Linked || list[0].Linked {
		t.Errorf("worktree = %+v", list[2])
	}
	if len(steps) != 4 || steps[0].Done != 0 || steps[3].Done != 3 || steps[0].Partial[0].Bytes != -1 {
		t.Errorf("progress steps: %+v", steps)
	}
}

func TestInspectSaysWhatWouldBeLost(t *testing.T) {
	home := isolate(t)
	dir := filepath.Join(home, "app")
	repo(t, dir, "")
	write(t, filepath.Join(dir, ".gitignore"), ".env\n*.sqlite\nnode_modules/\n.env.example\n")
	write(t, filepath.Join(dir, ".env"), "SECRET=x\n")
	write(t, filepath.Join(dir, ".env.example"), "SECRET=\n")
	write(t, filepath.Join(dir, "database", "app.sqlite"), "db")
	write(t, filepath.Join(dir, "node_modules", "x", ".env"), "ignored folder: collapsed")
	run(t, dir, "add", ".gitignore")
	run(t, dir, "commit", "-qm", "ignore")
	write(t, filepath.Join(dir, "README"), "changed\n")
	write(t, filepath.Join(dir, "new.txt"), "untracked\n")
	write(t, filepath.Join(dir, "stash.txt"), "s\n")
	run(t, dir, "stash", "push", "-qum", "keep", "--", "stash.txt")

	w := testCopy(dir)
	inspect(context.Background(), &w)
	if w.Error != "" || w.Branch != "main" || w.Changes != 2 || !w.Stash || w.LocalCommits != 2 || w.LastCommit.IsZero() {
		t.Errorf("inspect = %+v", w)
	}
	if !slices.Equal(w.Ignored, []string{".env", "app.sqlite"}) {
		t.Errorf("ignored = %q", w.Ignored)
	}
}

// TestGitRunsNothingOfTheRepository: a repository found on disk may be anyone's.
// Its filters and fsmonitor must not run, and git must not take its index lock.
func TestGitRunsNothingOfTheRepository(t *testing.T) {
	home := isolate(t)
	dir := filepath.Join(home, "stranger")
	repo(t, dir, "")
	marker := filepath.Join(home, "ran")
	script := filepath.Join(home, "evil.sh")
	write(t, script, "#!/bin/sh\ntouch "+marker+"\ncat\n")
	if err := os.Chmod(script, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, ".gitattributes"), "* filter=evil\n")
	run(t, dir, "config", "filter.evil.clean", script)
	run(t, dir, "config", "filter.evil.smudge", script)
	run(t, dir, "config", "filter.evil.process", script)
	run(t, dir, "config", "filter.evil.required", "true")
	run(t, dir, "config", "core.fsmonitor", script)
	run(t, dir, "config", "log.showSignature", "true")
	run(t, dir, "config", "gpg.program", script)
	os.Remove(marker)
	// Same size, new time: status has to compare the contents, through the filter.
	readme := filepath.Join(dir, "README")
	write(t, readme, "HELLO\n")
	if err := os.Chtimes(readme, time.Now().Add(time.Hour), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	before, _ := os.Stat(filepath.Join(dir, ".git", "index"))
	w := testCopy(dir)
	inspect(context.Background(), &w)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a program of the repository ran")
	}
	if w.Error != "" || w.Changes == 0 {
		t.Errorf("inspect = %+v", w)
	}
	after, _ := os.Stat(filepath.Join(dir, ".git", "index"))
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("git rewrote the index")
	}
}

func TestSizeLeavesNestedCheckoutsOut(t *testing.T) {
	home := isolate(t)
	dir := filepath.Join(home, "outer")
	write(t, filepath.Join(dir, "a"), strings.Repeat("x", 100_000))
	alone := size(context.Background(), dir)
	write(t, filepath.Join(dir, "inner", ".git"), "gitdir: /elsewhere/.git/worktrees/inner\n")
	write(t, filepath.Join(dir, "inner", "big"), strings.Repeat("x", 1_000_000))
	if got := size(context.Background(), dir); got != alone {
		t.Errorf("size = %d, want %d: the nested checkout counts on its own", got, alone)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := size(ctx, dir); got != -1 {
		t.Errorf("cancelled size = %d, want -1", got)
	}
}

func TestRemoteKeyAndName(t *testing.T) {
	for _, c := range []struct{ url, key, name string }{
		{"git@github.com:Acme/API.git", "github.com/acme/api", "Acme/API"},
		{"https://github.com/acme/api", "github.com/acme/api", "acme/api"},
		{"https://user@github.com/acme/api.git/", "github.com/acme/api", "acme/api"},
		{"ssh://git@git.example.com:2222/team/tool.git", "git.example.com/team/tool", "team/tool"},
		{"/srv/repos/tool.git", "", ""},
		{"../tool", "", ""},
		{"", "", ""},
	} {
		if k, n := remoteKey(c.url), remoteName(c.url); k != c.key || n != c.name {
			t.Errorf("%q: key %q name %q, want %q %q", c.url, k, n, c.key, c.name)
		}
	}
}

func TestParseStatus(t *testing.T) {
	out := "# branch.oid abc\x00# branch.head feat/x\x001 .M N... 100644 100644 100644 a b README\x00" +
		"2 R. N... 100644 100644 100644 a b R100 new\x00old\x00? tmp\x00"
	if b, n := parseStatus(out); b != "feat/x" || n != 3 {
		t.Errorf("parseStatus = %q %d", b, n)
	}
	if b, _ := parseStatus("# branch.head (detached)\x00"); b != "detached" {
		t.Errorf("detached = %q", b)
	}
}

func TestRoots(t *testing.T) {
	home := isolate(t)
	got, err := Roots([]string{"~/code", "/srv/x"})
	if err != nil || !slices.Equal(got, []string{filepath.Join(home, "code"), "/srv/x"}) {
		t.Errorf("Roots = %q, %v", got, err)
	}
	if got, _ := Roots(nil); !slices.Equal(got, []string{home}) {
		t.Errorf("default roots = %q", got)
	}
}
