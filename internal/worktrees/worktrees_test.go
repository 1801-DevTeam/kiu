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
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_DEFAULT_HASH"} {
		t.Setenv(v, "") // restored after the test
		os.Unsetenv(v)
	}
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
	write(t, filepath.Join(dir, ".gitignore"), ".env\n*.sqlite\nnode_modules/\n.env.example\ndata/\n")
	write(t, filepath.Join(dir, ".env"), "SECRET=x\n")
	write(t, filepath.Join(dir, ".env.example"), "SECRET=\n")
	write(t, filepath.Join(dir, "database", "app.sqlite"), "db")
	write(t, filepath.Join(dir, "node_modules", "x", ".env"), "a dependency's: not ours")
	write(t, filepath.Join(dir, "data", "local.db"), "inside an ignored folder")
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
	slices.Sort(w.Ignored)
	if !slices.Equal(w.Ignored, []string{".env", "app.sqlite", "local.db"}) {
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
	alone, _ := size(context.Background(), dir, nil)
	write(t, filepath.Join(dir, "inner", ".git"), "gitdir: /elsewhere/.git/worktrees/inner\n")
	write(t, filepath.Join(dir, "inner", "big"), strings.Repeat("x", 1_000_000))
	inner := map[string]bool{filepath.Join(dir, "inner"): true}
	if got, partial := size(context.Background(), dir, inner); got != alone || partial {
		t.Errorf("size = %d, want %d: the nested checkout counts on its own", got, alone)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got, _ := size(ctx, dir, nil); got != -1 {
		t.Errorf("cancelled size = %d, want -1", got)
	}
}

func TestRemoteKeyAndName(t *testing.T) {
	for _, c := range []struct{ url, key, name string }{
		{"git@github.com:Acme/API.git", "github.com/acme/api", "Acme/API"},
		{"https://github.com/acme/api", "github.com/acme/api", "acme/api"},
		{"https://user@github.com/acme/api.git/", "github.com/acme/api", "acme/api"},
		{"https://user:s3cret@github.com/acme/api.git", "github.com/acme/api", "acme/api"}, // never the token
		{"https://github.com/acme/api.git?token=s3cret", "github.com/acme/api", "acme/api"},
		{"https://git.example?path=/repo&token=s3cret", "", ""},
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
	if b, n, empty := parseStatus(out); b != "feat/x" || n != 3 || empty {
		t.Errorf("parseStatus = %q %d", b, n)
	}
	if b, _, _ := parseStatus("# branch.head (detached)\x00"); b != "detached" {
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

func TestInspectNeverGuessesClean(t *testing.T) {
	home := isolate(t)
	// Not a repository any more: an error, not "nothing unpublished".
	w := testCopy(filepath.Join(home, "gone"))
	os.MkdirAll(w.Path, 0o700)
	inspect(context.Background(), &w)
	if w.Error == "" {
		t.Errorf("inspect of a broken copy = %+v", w)
	}

	// A clone: commits on another local branch count, and so do submodules.
	dir := filepath.Join(home, "repo")
	repo(t, dir, "")
	run(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD") // main is published
	run(t, dir, "checkout", "-qb", "side")
	run(t, dir, "commit", "-q", "--allow-empty", "-m", "only here")
	run(t, dir, "checkout", "-q", "main")
	// A submodule entry with no .gitmodules: still a submodule.
	run(t, dir, "update-index", "--add", "--cacheinfo", "160000,1111111111111111111111111111111111111111,lib")
	c := testCopy(dir)
	inspect(context.Background(), &c)
	if c.Error != "" || c.LocalCommits != 1 || !c.Submodules {
		t.Errorf("clone = %+v", c)
	}

	// A worktree: the branches and the stash stay with the repository.
	write(t, filepath.Join(dir, "s.txt"), "s")
	run(t, dir, "stash", "push", "-qum", "x", "--", "s.txt")
	wt := filepath.Join(home, "wt")
	run(t, dir, "worktree", "add", "-q", "--detach", wt, "main")
	l := testCopy(wt)
	l.Linked = true
	inspect(context.Background(), &l)
	if l.Error != "" || l.LocalCommits != 0 || l.Stash {
		t.Errorf("worktree = %+v", l)
	}

	// A repository with no commit yet.
	empty := filepath.Join(home, "empty")
	os.MkdirAll(empty, 0o700)
	run(t, empty, "init", "-q")
	e := testCopy(empty)
	inspect(context.Background(), &e)
	if e.Error != "" || !e.LastCommit.IsZero() {
		t.Errorf("empty = %+v", e)
	}

	// On a branch with no commit, the other local branches still count.
	run(t, dir, "checkout", "-q", "--orphan", "fresh")
	o := testCopy(dir)
	inspect(context.Background(), &o)
	if o.Error != "" || o.LocalCommits != 1 {
		t.Errorf("orphan branch = %+v", o)
	}
}

func TestListedReadsRelativePaths(t *testing.T) {
	home := isolate(t)
	base := filepath.Join(home, "r", ".git", "worktrees", "x")
	write(t, filepath.Join(base, "gitdir"), "../../../../wt/.git\n")
	if got := listed(filepath.Join(home, "r")); !slices.Equal(got, []string{filepath.Join(home, "wt")}) {
		t.Errorf("listed = %q", got)
	}
	write(t, filepath.Join(base, "gitdir"), strings.Repeat("x", 5000))
	if got := listed(filepath.Join(home, "r")); len(got) != 0 {
		t.Errorf("a big file is not read: %q", got)
	}
}

func TestReadCheckoutTellsWorktreesFromSubmodules(t *testing.T) {
	home := isolate(t)
	admin := func(p string, commondir bool) string {
		dir := filepath.Join(home, p)
		write(t, filepath.Join(dir, "HEAD"), "ref: refs/heads/main\n")
		if commondir {
			write(t, filepath.Join(dir, "commondir"), "../..\n")
		}
		return dir
	}
	for pointer, linked := range map[string]bool{
		admin("app/.git/worktrees/fix", true):          true,
		admin("worktrees/app/.git/modules/lib", false): false, // a submodule under a folder named worktrees
		admin("app/.git/modules/worktrees/lib", false): false, // a submodule named worktrees/lib
	} {
		dir := filepath.Join(home, "c")
		write(t, filepath.Join(dir, ".git"), "gitdir: "+pointer+"\n")
		if _, ok := readCheckout(dir); ok != linked {
			t.Errorf("%s: worktree %v, want %v", pointer, ok, linked)
		}
	}
}

func TestSizeSaysWhenPartial(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	home := isolate(t)
	locked := filepath.Join(home, "copy", "locked")
	write(t, filepath.Join(locked, "f"), "x")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o700)
	if _, partial := size(context.Background(), filepath.Join(home, "copy"), nil); !partial {
		t.Error("an unreadable folder must make the size partial")
	}
}

func TestRemoteOfABrokenRepositoryIsAnError(t *testing.T) {
	home := isolate(t)
	dir := filepath.Join(home, "broken")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o700); err != nil { // no HEAD: not a repository
		t.Fatal(err)
	}
	if _, err := remote(context.Background(), dir); err == nil {
		t.Error("a broken repository must not read as one without a remote")
	}
}

func TestUnreadableFolderIsNotClean(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	home := isolate(t)
	dir := filepath.Join(home, "repo")
	repo(t, dir, "")
	locked := filepath.Join(dir, "locked")
	write(t, filepath.Join(locked, "f"), "x")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o700)
	w := testCopy(dir)
	inspect(context.Background(), &w)
	if w.Error == "" {
		t.Errorf("git could not read a folder, yet: %+v", w)
	}
}
