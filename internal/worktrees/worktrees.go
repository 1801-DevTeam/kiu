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
	"io"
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
	err    string // the remote could not be read
}

// Scan finds the copies under roots, reads git and measures each one, Workers at
// a time. progress, when not nil, is called after each step, never at once.
func Scan(ctx context.Context, roots []string, progress func(Progress)) []model.Worktree {
	found := find(ctx, roots)
	each(ctx, len(found), func(i int) {
		url, err := remote(ctx, found[i].path)
		found[i].remote = url
		if err != nil {
			found[i].err = err.Error()
		}
	})
	list := pick(found)
	listedPaths := map[string]bool{}
	for _, w := range list {
		listedPaths[w.Path] = true
	}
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
		if w.Error == "" {
			inspect(ctx, &w)
		} else {
			w.Inspected = true
		}
		w.Bytes, w.SizePartial = size(ctx, w.Path, listedPaths)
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
	}
	data, ok := readSmall(p)
	if !ok {
		return checkout{}, false
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if !ok {
		return checkout{}, false
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(dir, gitdir)
	}
	clean := filepath.ToSlash(filepath.Clean(gitdir))
	at := strings.LastIndex(clean, "/worktrees/")
	if at < 0 || strings.Contains(clean[at+len("/worktrees/"):], "/") {
		return checkout{}, false // a submodule: .../.git/modules/<name>
	}
	if _, ok := readSmall(filepath.Join(filepath.FromSlash(clean), "commondir")); !ok {
		return checkout{}, false // only a worktree's folder has one, not a submodule named worktrees/x
	}
	main := filepath.FromSlash(strings.TrimSuffix(clean[:at], "/.git"))
	return checkout{path: dir, linked: true, main: main}, true
}

// listed returns the folders of the worktrees a repository records, read from
// .git/worktrees/*/gitdir. Worktrees whose folder is gone are left out later.
func listed(repo string) []string {
	base := filepath.Join(repo, ".git", "worktrees")
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		data, ok := readSmall(filepath.Join(base, e.Name(), "gitdir"))
		if !ok {
			continue
		}
		file := strings.TrimSpace(string(data)) // the worktree's .git file
		if !filepath.IsAbs(file) {              // worktree.useRelativePaths
			file = filepath.Join(base, e.Name(), file)
		}
		out = append(out, filepath.Dir(filepath.Clean(file)))
	}
	return out
}

// readSmall reads a small regular file: git's pointer files are one line. A
// big file or anything else (a pipe) is not read.
func readSmall(p string) ([]byte, bool) {
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return nil, false
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	return data, err == nil && len(data) <= 4096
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
		if !c.linked && clones[g] < 2 && c.err == "" { // unreadable: shown, it may be a copy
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
		out = append(out, model.Worktree{Path: c.path, Repo: name, Group: g, Linked: c.linked, Bytes: -1, Error: c.err})
	}
	slices.SortFunc(out, func(a, b model.Worktree) int {
		if a.Group != b.Group {
			return strings.Compare(a.Group, b.Group)
		}
		return strings.Compare(a.Path, b.Path)
	})
	return out
}

// parseRemote splits a remote address into host and path, without the user,
// password or port; ok is false for a local path.
func parseRemote(url string) (host, path string, ok bool) {
	u := strings.TrimSpace(url)
	u, _, _ = strings.Cut(u, "?") // a token may hide in the query
	u, _, _ = strings.Cut(u, "#")
	lower := strings.ToLower(u)
	if u == "" || strings.HasPrefix(u, "/") || strings.HasPrefix(lower, "file:") || strings.HasPrefix(u, ".") {
		return "", "", false
	}
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	} else if h, rest, found := strings.Cut(u, ":"); found { // user@host:owner/name
		u = h + "/" + rest
	}
	host, path, _ = strings.Cut(u, "/")
	if at := strings.LastIndexByte(host, '@'); at >= 0 {
		host = host[at+1:] // user:password@, never shown
	}
	if h, _, found := strings.Cut(host, ":"); found {
		host = h
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	return host, path, host != "" && path != ""
}

// remoteKey turns a remote address into host/owner/name, the same for every
// way of writing it; "" for a local path.
func remoteKey(url string) string {
	host, path, ok := parseRemote(url)
	if !ok {
		return ""
	}
	return strings.ToLower(host + "/" + path)
}

// remoteName is owner/name from a remote address, as written in it; "" for a
// local path.
func remoteName(url string) string {
	_, path, ok := parseRemote(url)
	if !ok {
		return ""
	}
	parts := strings.Split(path, "/")
	if n := len(parts); n >= 2 {
		return parts[n-2] + "/" + parts[n-1]
	}
	return path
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
	"-c", "protocol.allow=never", // a partial clone must not fetch what it lacks
}

// git runs git in dir, read only, and returns its output.
func git(ctx context.Context, dir string, extra []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	all := append(append(append([]string{"-C", dir}, safe...), extra...), args...)
	cmd := exec.CommandContext(ctx, "git", all...)
	env := []string{"GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat", "LC_ALL=C"}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_") && !strings.HasPrefix(e, "LC_ALL=") { // a GIT_DIR of the caller must not leak in
			env = append(env, e)
		}
	}
	cmd.Env = env
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err == nil && unreadable(stderr.String()) {
		// git goes on past folders it cannot open: what it says is incomplete.
		return "", &gitError{msg: firstLine(stderr.String()), code: 0}
	}
	if err != nil {
		e := &gitError{msg: firstLine(stderr.String()), code: -1}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			e.code = exit.ExitCode()
		}
		if e.msg == "" {
			e.msg = err.Error()
		}
		return "", e
	}
	return string(out), nil
}

// unreadable reports a warning that part of the folder could not be read.
func unreadable(stderr string) bool {
	return strings.Contains(stderr, "Permission denied") || strings.Contains(stderr, "could not open")
}

// gitError is a failed git call: its first line of error and its exit code.
type gitError struct {
	msg  string
	code int
}

func (e *gitError) Error() string { return e.msg }

// notFound reports an exit code of 1 with nothing on stderr: git config and
// rev-parse --quiet saying that what was asked for does not exist.
func notFound(err error) bool {
	var e *gitError
	return errors.As(err, &e) && e.code == 1 && strings.HasPrefix(e.msg, "exit status")
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "fatal: ")
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

func remote(ctx context.Context, dir string) (string, error) {
	out, err := git(ctx, dir, nil, "config", "--local", "--get", "remote.origin.url") // --local: fails outside a repository
	if notFound(err) {
		return "", nil // no origin
	}
	return strings.TrimSpace(out), err
}

// noFilters turns off the clean and smudge programs the repository sets, which
// git status could otherwise run. A name it cannot pass safely stops the reading.
func noFilters(ctx context.Context, dir string) ([]string, error) {
	out, err := git(ctx, dir, nil, "config", "-z", "--name-only", "--get-regexp", `^filter\.`)
	if notFound(err) {
		return nil, nil // no filter
	}
	if err != nil {
		return nil, err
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

// inspect fills in what git says about the copy. Whatever cannot be read is an
// error: a copy is never called clean on a guess.
func inspect(ctx context.Context, w *model.Worktree) {
	w.Inspected = true
	fail := func(err error) { w.Error = err.Error() }
	extra, err := noFilters(ctx, w.Path)
	if err != nil {
		fail(err)
		return
	}
	// Submodules are not entered: their own settings are not checked here.
	status, err := git(ctx, w.Path, extra, "status", "--porcelain=v2", "--branch", "-z",
		"--ignore-submodules=dirty", "--untracked-files=normal")
	if err != nil {
		fail(err)
		return
	}
	var empty bool
	w.Branch, w.Changes, empty = parseStatus(status)
	// Submodules, declared or not, are entries of mode 160000 in the index.
	stage, err := git(ctx, w.Path, nil, "ls-files", "-z", "--stage")
	if err != nil {
		fail(err)
		return
	}
	for _, e := range strings.Split(stage, "\x00") {
		w.Submodules = w.Submodules || strings.HasPrefix(e, "160000 ")
	}
	if empty && !w.Linked {
		// No commit on this branch, but the other local branches count.
		out, err := git(ctx, w.Path, nil, "rev-list", "--count", "--branches", "--not", "--remotes")
		if err != nil {
			fail(err)
			return
		}
		w.LocalCommits, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	if !empty {
		out, err := git(ctx, w.Path, nil, "log", "-1", "--format=%ct")
		if err != nil {
			fail(err)
			return
		}
		sec, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
		if err != nil {
			fail(errors.New("unreadable last commit"))
			return
		}
		w.LastCommit = time.Unix(sec, 0)
		// A clone loses every local branch with its folder; a worktree only
		// what its own checkout holds, since its branches stay in the repository.
		count := []string{"rev-list", "--count", "HEAD"}
		if !w.Linked {
			count = append(count, "--branches")
		}
		out, err = git(ctx, w.Path, nil, append(count, "--not", "--remotes")...)
		if err != nil {
			fail(err)
			return
		}
		w.LocalCommits, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	if !w.Linked { // the stash is shared by the worktrees of a repository
		_, err := git(ctx, w.Path, nil, "rev-parse", "--verify", "--quiet", "refs/stash")
		if err != nil && !notFound(err) {
			fail(err)
			return
		}
		w.Stash = err == nil
	}
	out, err := git(ctx, w.Path, nil, append([]string{"ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--"}, importantSpecs...)...)
	if err != nil {
		fail(err)
		return
	}
	w.Ignored = important(strings.Split(out, "\x00"))
}

// importantSpecs match the ignored files that would be lost with the folder:
// environment files and local databases, also inside ignored folders, except in
// dependencies.
var importantSpecs = []string{
	":(glob,icase)**/.env", ":(glob,icase)**/.env.*",
	":(glob,icase)**/*.sqlite", ":(glob,icase)**/*.sqlite3", ":(glob,icase)**/*.db",
	":(exclude,glob)**/node_modules/**", ":(exclude,glob)**/vendor/**",
}

// parseStatus reads the branch and counts the changed and untracked files in
// git status --porcelain=v2 --branch -z.
func parseStatus(out string) (branch string, changes int, empty bool) {
	fields := strings.Split(out, "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		switch {
		case f == "# branch.oid (initial)": // no commit yet
			empty = true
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
	return branch, changes, empty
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

// size is the disk space under dir, without the copies listed apart (skip),
// which are counted on their own. Symbolic links are not followed. partial: some
// of it could not be read, so there is at least that much.
func size(ctx context.Context, dir string, skip map[string]bool) (total int64, partial bool) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return filepath.SkipAll
		}
		if err != nil {
			partial = true // a folder that cannot be read
			return nil
		}
		if d.IsDir() && p != dir && skip[p] {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			partial = true
			return nil
		}
		total += blocks(info)
		return nil
	})
	if ctx.Err() != nil {
		return -1, false
	}
	return total, partial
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
