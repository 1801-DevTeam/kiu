// Package worktrees finds the git worktrees and the repeated clones of a
// repository on this computer, and measures the disk space they take.
//
// It only reads. The repositories it finds may come from anybody, so git runs
// without optional locks and with every setting that could start a program of
// the repository (fsmonitor, hooks, filters, signature checks) turned off.
package worktrees

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/1801-DevTeam/kiu/internal/model"
)

// Workers is how many repositories are read and measured at once.
const Workers = 4

// maxDepth bounds the search under each root.
const maxDepth = 8

// skipped are folders never searched: dependencies and system folders. Hidden
// folders are skipped too; worktrees kept in one (.claude/worktrees) are found
// through their repository.
var skipped = map[string]bool{
	"node_modules": true, "vendor": true, "Library": true, "Applications": true,
	"Movies": true, "Music": true, "Pictures": true, "proc": true, "sys": true,
}

// Progress is how far a scan is: Partial holds every copy found, measured or not.
type Progress struct {
	Done, Total int
	Partial     []model.Worktree
}

// DefaultRoots is the home folder.
func DefaultRoots() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return []string{home}, nil
}

// checkout is a folder that holds a .git entry.
type checkout struct {
	path   string
	linked bool   // .git is a file pointing into another repository's worktrees
	main   string // of a linked worktree: the repository it belongs to
	remote string
}

// Scan finds the copies under roots, reads git and measures each one, Workers at
// a time. progress, when not nil, is called after each step, never at once.
func Scan(ctx context.Context, roots []string, progress func(Progress)) []model.Worktree {
	found := find(ctx, roots)
	each(ctx, len(found), func(i int) { found[i].remote = remote(ctx, found[i].path) })
	list := pick(found)
	var mu sync.Mutex
	done := 0
	report := func() {
		if progress != nil {
			progress(Progress{Done: done, Total: len(list), Partial: clone(list)})
		}
	}
	report()
	each(ctx, len(list), func(i int) {
		w := list[i]
		inspect(ctx, &w)
		w.Bytes = size(ctx, w.Path)
		mu.Lock()
		defer mu.Unlock()
		list[i] = w
		done++
		report()
	})
	return list
}

func clone(list []model.Worktree) []model.Worktree {
	out := slices.Clone(list)
	for i := range out {
		out[i].Ignored = slices.Clone(out[i].Ignored)
	}
	return out
}

// each runs f(0..n-1), Workers at a time, until ctx is cancelled.
func each(ctx context.Context, n int, f func(int)) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, Workers)
	for i := range n {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			f(i)
		}()
	}
	wg.Wait()
}

// find walks the roots for checkouts, then adds the worktrees each repository
// lists, wherever they are.
func find(ctx context.Context, roots []string) []checkout {
	seen := map[string]bool{}
	var out []checkout
	add := func(c checkout) {
		if !seen[c.path] {
			seen[c.path] = true
			out = append(out, c)
		}
	}
	for _, root := range roots {
		// Real paths, the ones git writes, so a worktree found twice is one.
		if real, err := filepath.EvalSymlinks(root); err == nil {
			root = real
		}
		root = filepath.Clean(root)
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return filepath.SkipAll
			}
			if err != nil || !d.IsDir() {
				return nil
			}
			name := d.Name()
			if p != root && (skipped[name] || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			if strings.Count(p[len(root):], string(filepath.Separator)) > maxDepth {
				return filepath.SkipDir
			}
			if c, ok := readCheckout(p); ok {
				add(c)
			}
			return nil
		})
	}
	for _, c := range slices.Clone(out) {
		if c.linked {
			continue
		}
		for _, w := range listed(c.path) {
			if wc, ok := readCheckout(w); ok && wc.linked {
				add(wc)
			}
		}
	}
	return out
}

// readCheckout reports whether dir is a checkout: a repository (.git folder) or a
// linked worktree (.git file pointing to .../worktrees/<name>). Submodules and
// bare repositories are not.
func readCheckout(dir string) (checkout, bool) {
	p := filepath.Join(dir, ".git")
	info, err := os.Lstat(p)
	switch {
	case err != nil:
		return checkout{}, false
	case info.IsDir():
		return checkout{path: dir}, true
	case !info.Mode().IsRegular() || info.Size() > 4096:
		return checkout{}, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return checkout{}, false
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if !ok {
		return checkout{}, false
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(dir, gitdir)
	}
	common, _, ok := strings.Cut(filepath.ToSlash(filepath.Clean(gitdir)), "/worktrees/")
	if !ok {
		return checkout{}, false // a submodule
	}
	main := filepath.FromSlash(strings.TrimSuffix(common, "/.git"))
	return checkout{path: dir, linked: true, main: main}, true
}

// listed returns the folders of the worktrees a repository records, read from
// .git/worktrees/*/gitdir. Worktrees whose folder is gone are left out.
func listed(repo string) []string {
	entries, err := os.ReadDir(filepath.Join(repo, ".git", "worktrees"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(repo, ".git", "worktrees", e.Name(), "gitdir"))
		if err != nil || len(data) > 4096 {
			continue
		}
		dir := filepath.Dir(strings.TrimSpace(string(data))) // it names the worktree's .git file
		if filepath.IsAbs(dir) {
			out = append(out, dir)
		}
	}
	return out
}

// pick keeps the linked worktrees and the clones of repositories cloned more
// than once, copies of one repository next to each other.
func pick(found []checkout) []model.Worktree {
	group := func(c checkout) string {
		if key := remoteKey(c.remote); key != "" {
			return key
		}
		if c.linked {
			return c.main
		}
		return c.path
	}
	clones := map[string]int{}
	for _, c := range found {
		if !c.linked {
			clones[group(c)]++
		}
	}
	var out []model.Worktree
	for _, c := range found {
		g := group(c)
		if !c.linked && clones[g] < 2 {
			continue
		}
		name := remoteName(c.remote)
		if name == "" {
			base := c.path
			if c.linked {
				base = c.main
			}
			name = filepath.Base(base)
		}
		out = append(out, model.Worktree{Path: c.path, Repo: name, Group: g, Linked: c.linked, Bytes: -1})
	}
	slices.SortFunc(out, func(a, b model.Worktree) int {
		if a.Group != b.Group {
			return strings.Compare(a.Group, b.Group)
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out
}

// remoteKey turns a remote address into host/owner/name, the same for every
// way of writing it; "" for a local path.
func remoteKey(url string) string {
	u := strings.ToLower(strings.TrimSpace(url))
	if u == "" || strings.HasPrefix(u, "/") || strings.HasPrefix(u, "file:") || strings.HasPrefix(u, ".") {
		return ""
	}
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	} else if host, path, ok := strings.Cut(u, ":"); ok { // git@host:owner/name
		u = host + "/" + path
	}
	if at := strings.Index(u, "@"); at >= 0 && at < strings.Index(u+"/", "/") {
		u = u[at+1:] // user@
	}
	host, path, _ := strings.Cut(u, "/")
	if h, _, ok := strings.Cut(host, ":"); ok { // host:port
		host = h
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if host == "" || path == "" {
		return ""
	}
	return host + "/" + path
}

// remoteName is owner/name from a remote address, as written in it; "" for a
// local path.
func remoteName(url string) string {
	key := remoteKey(url)
	if key == "" {
		return ""
	}
	url = strings.TrimSuffix(strings.Trim(strings.TrimSpace(url), "/"), ".git")
	parts := strings.FieldsFunc(url, func(r rune) bool { return r == '/' || r == ':' })
	if n := len(parts); n >= 2 {
		return parts[n-2] + "/" + parts[n-1]
	}
	return parts[len(parts)-1]
}

// gitTimeout bounds every git call.
const gitTimeout = 20 * time.Second

// safe turns off what could start a program of the repository or write to it.
var safe = []string{
	"-c", "core.fsmonitor=false",
	"-c", "core.hooksPath=" + os.DevNull,
	"-c", "core.untrackedCache=false",
	"-c", "core.pager=cat",
	"-c", "diff.external=",
	"-c", "log.showSignature=false",
	"-c", "status.submoduleSummary=false",
}

// git runs git in dir, read only, and returns its output.
func git(ctx context.Context, dir string, extra []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	all := append(append(append([]string{"-C", dir}, safe...), extra...), args...)
	cmd := exec.CommandContext(ctx, "git", all...)
	env := []string{"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat", "LC_ALL=C"}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_") && !strings.HasPrefix(e, "LC_ALL=") { // a GIT_DIR of the caller must not leak in
			env = append(env, e)
		}
	}
	cmd.Env = env
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := firstLine(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	return string(out), nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "fatal: ")
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

func remote(ctx context.Context, dir string) string {
	out, _ := git(ctx, dir, nil, "config", "--get", "remote.origin.url")
	return strings.TrimSpace(out)
}

// noFilters turns off the clean and smudge programs the repository sets, which
// git status could otherwise run. A name it cannot pass safely stops the reading.
func noFilters(ctx context.Context, dir string) ([]string, error) {
	out, err := git(ctx, dir, nil, "config", "-z", "--name-only", "--get-regexp", `^filter\.`)
	if err != nil {
		return nil, nil // exit 1: no filter
	}
	var extra []string
	for _, name := range strings.Split(out, "\x00") {
		if name == "" {
			continue
		}
		if strings.ContainsAny(name, "=\n") {
			return nil, errors.New("unusual filter settings; not read")
		}
		switch {
		case strings.HasSuffix(name, ".required"):
			extra = append(extra, "-c", name+"=false")
		case strings.HasSuffix(name, ".clean"), strings.HasSuffix(name, ".smudge"), strings.HasSuffix(name, ".process"):
			extra = append(extra, "-c", name+"=")
		}
	}
	return extra, nil
}

// inspect fills in what git says about the copy.
func inspect(ctx context.Context, w *model.Worktree) {
	w.Inspected = true
	extra, err := noFilters(ctx, w.Path)
	if err != nil {
		w.Error = err.Error()
		return
	}
	status, err := git(ctx, w.Path, extra, "status", "--porcelain=v2", "--branch", "-z",
		"--ignore-submodules=all", "--untracked-files=normal")
	if err != nil {
		w.Error = err.Error()
		return
	}
	w.Branch, w.Changes = parseStatus(status)
	if out, err := git(ctx, w.Path, nil, "log", "-1", "--format=%ct"); err == nil {
		if sec, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64); err == nil {
			w.LastCommit = time.Unix(sec, 0)
		}
	}
	if !w.LastCommit.IsZero() {
		if out, err := git(ctx, w.Path, nil, "rev-list", "--count", "HEAD", "--not", "--remotes"); err == nil {
			w.LocalCommits, _ = strconv.Atoi(strings.TrimSpace(out))
		}
	}
	_, err = git(ctx, w.Path, nil, "rev-parse", "--verify", "--quiet", "refs/stash")
	w.Stash = err == nil
	if out, err := git(ctx, w.Path, nil, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory"); err == nil {
		w.Ignored = important(strings.Split(out, "\x00"))
	}
}

// parseStatus reads the branch and counts the changed and untracked files in
// git status --porcelain=v2 --branch -z.
func parseStatus(out string) (branch string, changes int) {
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		switch {
		case strings.HasPrefix(f, "# branch.head "):
			branch = strings.TrimPrefix(f, "# branch.head ")
		case strings.HasPrefix(f, "2 "): // a rename: the old path follows
			changes++
			i++
		case strings.HasPrefix(f, "1 "), strings.HasPrefix(f, "u "), strings.HasPrefix(f, "? "):
			changes++
		}
	}
	if branch == "(detached)" {
		branch = "detached"
	}
	return branch, changes
}

// important picks, among ignored files, those that would be lost with the
// folder: environment files and local databases.
func important(paths []string) []string {
	var out []string
	for _, p := range paths {
		if p == "" || strings.HasSuffix(p, "/") {
			continue
		}
		name := filepath.Base(p)
		lower := strings.ToLower(name)
		env := lower == ".env" || strings.HasPrefix(lower, ".env.") &&
			!strings.HasSuffix(lower, ".example") && !strings.HasSuffix(lower, ".sample") && !strings.HasSuffix(lower, ".dist")
		db := false
		for _, ext := range []string{".sqlite", ".sqlite3", ".db"} {
			db = db || strings.HasSuffix(lower, ext)
		}
		if (env || db) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// size is the disk space under dir, without the checkouts nested in it, which
// are counted on their own. Symbolic links are not followed.
func size(ctx context.Context, dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		if d.IsDir() && p != dir && d.Name() != ".git" {
			if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
				return filepath.SkipDir
			}
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		total += blocks(info)
		return nil
	})
	if ctx.Err() != nil {
		return -1
	}
	return total
}

// blocks is the space a file takes on disk, or its size where that is unknown.
func blocks(info fs.FileInfo) int64 {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return int64(st.Blocks) * 512
	}
	return info.Size()
}

// Roots expands "~/" in the configured folders.
func Roots(configured []string) ([]string, error) {
	if len(configured) == 0 {
		return DefaultRoots()
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(configured))
	for _, r := range configured {
		if r == "~" || strings.HasPrefix(r, "~/") {
			r = filepath.Join(home, strings.TrimPrefix(r, "~"))
		}
		out = append(out, r)
	}
	return out, nil
}
