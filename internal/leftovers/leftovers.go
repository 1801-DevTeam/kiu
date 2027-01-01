// Package leftovers counts what test runs leave behind on this computer: hidden browsers,
// tmux servers made for a test and programs nobody started any more. It only reads: it never
// closes anything. Each is an index of consumption for the user, or the user's own AI agent,
// to read and decide on.
//
// The command lines of processes can hold secrets, so they are read in memory to recognise a
// process and never kept: an Item has the name of the program and one folder, no arguments.
package leftovers

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// maxOrphans is how many orphan candidates have their folder read.
const maxOrphans = 25

// MinAge is how long a process has run before it is a leftover.
const MinAge = 30 * time.Minute

// Kinds of leftover.
const (
	Browser = "browser"     // a hidden browser with everything it started
	Tmux    = "tmux server" // a tmux server nobody is attached to, on a socket that is not the default
	Orphan  = "orphan"      // a program whose parent is gone, working in a temporary folder
)

// Item is one leftover: the main process and the sum of everything it started.
type Item struct {
	Kind      string        `json:"kind"`
	PID       int           `json:"pid"`
	Program   string        `json:"program"`
	Age       time.Duration `json:"-"`
	AgeSec    int64         `json:"age_seconds"`
	CPU       float64       `json:"cpu"`       // processors used: 1 is one full processor
	MemMB     float64       `json:"memory_mb"` // resident memory
	Processes int           `json:"processes"` // the main one and its descendants
	StartedBy string        `json:"started_by"`
	Dir       string        `json:"folder,omitempty"` // profile folder, socket or working folder
}

// Summary is the numbers the screen shows.
type Summary struct {
	Count int
	CPU   float64
	MemMB float64
}

// Sum adds the items up.
func Sum(items []Item) Summary {
	s := Summary{Count: len(items)}
	for _, it := range items {
		s.CPU += it.CPU
		s.MemMB += it.MemMB
	}
	return s
}

// Red says the leftovers weigh enough to worry: more than one processor together, or more
// than ten of them.
func (s Summary) Red() bool { return s.CPU > 1 || s.Count > 10 }

// Text is «leftovers 3 · 5.5 cpu · 1.2 GB», nothing for none.
func (s Summary) Text() string {
	if s.Count == 0 {
		return ""
	}
	return fmt.Sprintf("leftovers %d · %.1f cpu · %s", s.Count, s.CPU, Mem(s.MemMB))
}

// Mem writes a size in MB or GB.
func Mem(mb float64) string {
	if mb >= 1024 {
		return fmt.Sprintf("%.1f GB", mb/1024)
	}
	return fmt.Sprintf("%.0f MB", mb)
}

// Server is a tmux server found on a socket: its process and whether a client is attached.
type Server struct {
	PID     int
	Socket  string
	Clients int
}

// World is what Find looks at, so that tests can give it a made-up computer.
type World struct {
	PS      string                          // the output of ps, see PSArgs
	UID     int                             // only the processes of this user count
	Temp    []string                        // temporary folders
	Servers []Server                        // the tmux servers on non-default sockets
	Cwd     func(pids []int) map[int]string // the working folder of processes
	IsDir   func(path string) bool          // nil: look at the disk
	// Args reads the command lines of a few processes (a second, small call to ps), only
	// to recognise them: they are never shown or kept. nil: none are known.
	Args func(pids []int) map[int]string
}

// PSArgs is the one call to ps that lists everything: pid, parent, user, cpu, memory (KB),
// running time and, last, the name of the program (ucomm, the short name: comm is cut on a Mac).
// The command lines, which may hold secrets, are not in it: see ArgsArgs.
var PSArgs = []string{"-axo", "pid=,ppid=,uid=,pcpu=,rss=,etime=,ucomm="}

// ArgsArgs is the second call to ps, for the few candidates: pid and command line.
func ArgsArgs(pids []int) []string {
	list := make([]string, len(pids))
	for i, p := range pids {
		list[i] = strconv.Itoa(p)
	}
	return []string{"-o", "pid=,args=", "-p", strings.Join(list, ",")}
}

type proc struct {
	pid, ppid, uid int
	cpu, rssKB     float64
	age            time.Duration
	name           string // the program: its own column of ps, never a word of the arguments
	args           string // read for candidates only, to recognise them; never shown or kept in an Item
	kids           []int
}

func parseEtime(s string) (time.Duration, bool) {
	var d, h, m, sec int
	days, rest, hasDays := strings.Cut(s, "-")
	if hasDays {
		n, err := strconv.Atoi(days)
		if err != nil {
			return 0, false
		}
		d, s = n, rest
	}
	parts := strings.Split(s, ":")
	nums := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return 0, false
		}
		nums[i] = n
	}
	switch len(nums) {
	case 3:
		h, m, sec = nums[0], nums[1], nums[2]
	case 2:
		m, sec = nums[0], nums[1]
	default:
		return 0, false
	}
	return time.Duration(((d*24+h)*60+m)*60+sec) * time.Second, true
}

func parsePS(out string) map[int]*proc {
	procs := map[int]*proc{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) < 6 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		uid, e3 := strconv.Atoi(f[2])
		cpu, e4 := strconv.ParseFloat(strings.Replace(f[3], ",", ".", 1), 64) // some locales print a comma
		rss, e5 := strconv.ParseFloat(f[4], 64)
		age, ok := parseEtime(f[5])
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil || !ok {
			continue
		}
		// the name is the rest of the line, with the spaces it had
		i := strings.Index(l, f[5]) + len(f[5])
		procs[pid] = &proc{pid: pid, ppid: ppid, uid: uid, cpu: cpu, rssKB: rss, age: age, name: strings.TrimSpace(l[i:])}
	}
	for _, p := range procs {
		if q := procs[p.ppid]; q != nil && q != p {
			q.kids = append(q.kids, p.pid)
		}
	}
	return procs
}

var (
	userDataDir = regexp.MustCompile(`--user-data-dir=(.*?)(?: --| -[A-Za-z]| [a-z][a-z0-9+.-]*://|$)`)
	// browserName is the whole name of a browser program, not a piece of it: chromedriver and
	// other tools that only have "chrom" in their name are not browsers.
	browserName = regexp.MustCompile(`(?i)^(google chrome( helper.*)?|chrome|chromium(-browser)?|chrome_.*|chrome-headless-shell|headless_shell|firefox(-bin|-esr)?|safari|msedge|microsoft edge.*|brave( browser.*)?|brave-browser)$`)
	testWord    = regexp.MustCompile(`(?i)(^|[-_.])(kiu)?tests?($|[-_.0-9])`)
)

func under(dir string, roots []string) bool { return within(dir, roots, true) }

// inside is under, but not the temporary folder itself: a system service that works there is not a test's.
func inside(dir string, roots []string) bool { return within(dir, roots, false) }

func within(dir string, roots []string, self bool) bool {
	dir = filepath.Clean(dir)
	for _, r := range roots {
		r = strings.TrimRight(filepath.Clean(r), "/")
		if r != "" && ((self && dir == r) || strings.HasPrefix(dir, r+"/")) {
			return true
		}
	}
	return false
}

// existingDir is the folder a profile value names: the value may have more words after it
// (a page, an address), so the longest start of it that is a folder on disk. "" if none.
func existingDir(value string, isDir func(string) bool) string {
	value = strings.Trim(value, `"'`)
	for {
		if value == "" || value == "/" {
			return ""
		}
		if isDir(value) {
			return value
		}
		i := strings.LastIndex(value, " ")
		if i < 0 {
			return ""
		}
		value = strings.TrimRight(value[:i], " ")
	}
}

// headless says that --headless is an argument of its own, or --headless=…; not a word inside
// another argument, such as an address.
func headless(args string) bool {
	for _, t := range strings.Fields(args) {
		if t == "--headless" || strings.HasPrefix(t, "--headless=") {
			return true
		}
	}
	return false
}

// hiddenBrowser says whether a process is the main process of a browser nobody looks at:
// headless, and with its profile in a temporary folder. A visible browser is never one, and a
// headless one with a profile that is kept (a folder of the person) is not either. It
// returns the profile folder.
func hiddenBrowser(p *proc, temp []string, isDir func(string) bool) (profile string, ok bool) {
	if !browserName.MatchString(p.name) || strings.Contains(p.args, "--type=") || !headless(p.args) {
		return "", false
	}
	m := userDataDir.FindStringSubmatch(p.args)
	if m == nil {
		return "", false
	}
	profile = existingDir(m[1], isDir)
	if profile == "" || !inside(profile, temp) {
		return "", false
	}
	return profile, true
}

var agentNames = []string{"claude", "codex", "gemini", "aider", "cursor", "opencode"}

// startedBy climbs the parents to the agent that started the process, or says it is unknown.
// clean drops control characters and escape sequences: a folder or a program is free text
// that must not reach the terminal as commands.
func clean(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || (r >= 0x7f && r <= 0x9f) }) {
		return s
	}
	s = ansi.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return -1
		}
		return r
	}, s)
}

var ansi = regexp.MustCompile("\x1b(\\[[0-?]*[ -/]*[@-~]|\\][^\x07\x1b]*(\x07|\x1b\\\\)|.)")

func startedBy(procs map[int]*proc, pid int) string {
	for i, p := 0, procs[pid]; p != nil && i < 64; i++ {
		p = procs[p.ppid]
		if p == nil || p.pid <= 1 {
			break
		}
		name := strings.ToLower(p.name)
		for _, a := range agentNames {
			if name == a || strings.HasPrefix(name, a+"-") {
				return a
			}
		}
	}
	return "unknown"
}

func tree(procs map[int]*proc, pid int) (ids []int) {
	stack := []int{pid}
	seen := map[int]bool{}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[id] || procs[id] == nil {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
		stack = append(stack, procs[id].kids...)
	}
	return ids
}

// system says a program is an application with windows, a browser or a service of the
// system: it is never an orphan test program. A program of /usr/bin or /usr/local/bin is not
// one: a test may leave node behind.
func system(p *proc) bool {
	if strings.Contains(p.args, ".app/Contents/") || browserName.MatchString(p.name) {
		return true
	}
	exe, _, _ := strings.Cut(p.args, " ")
	if strings.Contains(exe, "/Library/") {
		return true
	}
	for _, d := range []string{"/System/", "/usr/libexec/", "/usr/sbin/", "/sbin/", "/Applications/"} {
		if strings.HasPrefix(exe, d) {
			return true
		}
	}
	return false
}

// Find lists the leftovers, the heaviest first. In doubt a process is not counted: a false
// alarm is worse than a missed one. A process is added up once: what sits inside a counted
// tmux server or browser is not counted again on its own.
func Find(w World) []Item {
	procs := parsePS(w.PS)
	isDir := w.IsDir
	if isDir == nil {
		isDir = func(d string) bool { fi, err := os.Stat(d); return err == nil && fi.IsDir() }
	}
	counted := map[int]bool{}
	var out []Item
	add := func(kind string, root *proc, dir string) {
		it := Item{Kind: kind, PID: root.pid, Program: clean(root.name), Age: root.age, AgeSec: int64(root.age / time.Second),
			StartedBy: clean(startedBy(procs, root.pid)), Dir: clean(dir)}
		for _, id := range tree(procs, root.pid) {
			if counted[id] {
				continue
			}
			counted[id] = true
			it.Processes++
			it.CPU += procs[id].cpu / 100
			it.MemMB += procs[id].rssKB / 1024
		}
		out = append(out, it)
	}
	pids := make([]int, 0, len(procs))
	for id := range procs {
		pids = append(pids, id)
	}
	sort.Ints(pids)
	mine := func(p *proc) bool { return p != nil && p.uid == w.UID && p.age >= MinAge && !counted[p.pid] }

	// tmux servers made for a test: a socket of its own, nobody attached, and either the socket
	// says test or everything in it works in a temporary folder. A detached session of a person
	// is not one.
	for _, s := range w.Servers {
		p := procs[s.PID]
		if !mine(p) || s.Clients > 0 || p.ppid != 1 {
			continue
		}
		test := testWord.MatchString(s.Socket) // the word, not "latest"
		if !test && w.Cwd != nil && len(p.kids) > 0 {
			cwd := w.Cwd(p.kids)
			test = true
			for _, k := range p.kids {
				if d := cwd[k]; d == "" || !inside(d, w.Temp) {
					test = false
				}
			}
		}
		if test {
			add(Tmux, p, s.Socket)
		}
	}
	// The command lines are read for the few candidates only: the main processes of browsers,
	// and the heaviest programs whose parent is gone (a processor's hundredth or 200 MB; the
	// folder of each costs to read, and a parent gone is common).
	var browsers, orphans []int
	for _, id := range pids {
		p := procs[id]
		if !mine(p) {
			continue
		}
		switch {
		case browserName.MatchString(p.name):
			if q := procs[p.ppid]; q == nil || !browserName.MatchString(q.name) { // a browser started by a tool (chromedriver) is a main process
				browsers = append(browsers, id)
			}
		case id > 1 && p.ppid == 1 && (p.cpu >= 1 || p.rssKB >= 200*1024):
			orphans = append(orphans, id)
		}
	}
	readArgs := func(ids []int) {
		if w.Args == nil || len(ids) == 0 {
			return
		}
		for id, a := range w.Args(ids) {
			if procs[id] != nil {
				procs[id].args = a
			}
		}
	}
	readArgs(browsers)
	// Orphans, the heaviest first, in rounds: the command lines of a few are read, the system
	// ones are dropped, and the round goes on until enough are left. The cap is on what is left.
	weight := func(id int) float64 { return procs[id].cpu + procs[id].rssKB/1024/10 }
	sort.SliceStable(orphans, func(i, j int) bool { return weight(orphans[i]) > weight(orphans[j]) })
	var candidates []int
	for i := 0; i < len(orphans) && len(candidates) < maxOrphans && i < maxOrphans*4; i += maxOrphans {
		chunk := orphans[i:min(i+maxOrphans, len(orphans))]
		readArgs(chunk)
		for _, id := range chunk {
			if !system(procs[id]) && len(candidates) < maxOrphans {
				candidates = append(candidates, id)
			}
		}
	}
	for _, id := range browsers { // hidden browsers: the main process, with all its tree
		if p := procs[id]; !counted[id] {
			if profile, ok := hiddenBrowser(p, w.Temp, isDir); ok {
				add(Browser, p, profile)
			}
		}
	}
	if len(candidates) > 0 && w.Cwd != nil { // programs working in a temporary folder whose parent is gone
		cwd := w.Cwd(candidates)
		for _, id := range candidates {
			if dir := cwd[id]; dir != "" && inside(dir, w.Temp) && !counted[id] {
				add(Orphan, procs[id], dir)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CPU > out[j].CPU })
	return out
}

// Line is an item for a person or an agent to read: no arguments, one folder.
func (it Item) Line() string {
	age := "<1 h"
	switch h := int(it.Age.Hours()); {
	case h >= 48:
		age = fmt.Sprintf("%d days", h/24)
	case h >= 1:
		age = fmt.Sprintf("%d h", h)
	}
	s := fmt.Sprintf("%s  pid %d  %s  running %s  %.1f cpu  %s  %d processes  started by %s",
		it.Kind, it.PID, it.Program, age, it.CPU, Mem(it.MemMB), it.Processes, it.StartedBy)
	if it.Dir != "" {
		s += "  in " + it.Dir
	}
	return s
}

// ---- reading the computer ----

// Scan reads this computer: one call to ps, and for the candidates the tmux sockets and the
// working folders. Every call has a short timeout.
func Scan(ctx context.Context) ([]Item, error) {
	ps, err := run(ctx, "ps", PSArgs...)
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	temp := TempDirs()
	return Find(World{PS: ps, UID: os.Getuid(), Temp: temp, Servers: tmuxServers(ctx, tmuxPIDs(ps, os.Getuid())), Cwd: func(pids []int) map[int]string { return cwds(ctx, pids) }, Args: func(pids []int) map[int]string { return argsOf(ctx, pids) }}), nil
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out bytes.Buffer
	c := exec.CommandContext(ctx, name, args...)
	c.WaitDelay = 500 * time.Millisecond // the time limit holds even if a child keeps the output open
	c.Env = append(os.Environ(), "LC_ALL=C")
	c.Stdout = &out
	err := c.Run()
	return out.String(), err
}

// TempDirs are the temporary folders of this computer.
func TempDirs() []string {
	dirs := []string{"/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp", "/var/folders", "/private/var/folders", os.TempDir()}
	if d := os.Getenv("TMPDIR"); d != "" {
		dirs = append(dirs, d)
	}
	for _, d := range dirs[:] {
		if r, err := filepath.EvalSymlinks(d); err == nil && r != d {
			dirs = append(dirs, r)
		}
	}
	return dirs
}

// tmuxPIDs are the tmux servers running: programs called tmux whose parent is init. Looking at
// them, not at the socket folder, keeps the cost small: a folder can hold a thousand sockets of
// servers long gone.
func tmuxPIDs(ps string, uid int) []int {
	var out []int
	for _, p := range parsePS(ps) {
		if p.uid == uid && p.ppid == 1 && (p.name == "tmux" || p.name == "tmux: server") { // the server renames itself on Linux
			out = append(out, p.pid)
		}
	}
	sort.Ints(out)
	return out
}

// tmuxServers finds the socket of each server (one lsof) and whether a client is attached to it.
// The default socket is left out: it is the tmux of the person.
func tmuxServers(ctx context.Context, pids []int) []Server {
	if len(pids) == 0 {
		return nil
	}
	list := make([]string, len(pids))
	for i, p := range pids {
		list[i] = strconv.Itoa(p)
	}
	o, err := run(ctx, "lsof", "-a", "-U", "-Fpn", "-p", strings.Join(list, ","))
	if err != nil && o == "" {
		return nil
	}
	var out []Server
	cur := 0
	seen := map[int]bool{}
	for _, l := range strings.Split(o, "\n") {
		switch {
		case strings.HasPrefix(l, "p"):
			cur, _ = strconv.Atoi(l[1:])
		case strings.HasPrefix(l, "n/") && !strings.Contains(l, "->") && strings.Contains(l, "/tmux-") && cur > 0 && !seen[cur]:
			path := l[1:]
			if filepath.Base(path) == "default" {
				continue
			}
			seen[cur] = true
			clients, err := run(ctx, "tmux", "-S", path, "list-clients", "-F", "x")
			if err != nil {
				continue
			}
			out = append(out, Server{PID: cur, Socket: filepath.Base(path), Clients: len(strings.Fields(clients))})
		}
	}
	return out
}

// argsOf reads the command lines of a few processes, to recognise them.
func argsOf(ctx context.Context, pids []int) map[int]string {
	out := map[int]string{}
	o, _ := run(ctx, "ps", ArgsArgs(pids)...)
	for _, l := range strings.Split(o, "\n") {
		l = strings.TrimSpace(l)
		if pid, rest, ok := strings.Cut(l, " "); ok {
			if n, err := strconv.Atoi(pid); err == nil {
				out[n] = strings.TrimSpace(rest)
			}
		}
	}
	return out
}

// cwds reads the working folders of some processes: /proc where there is one, else one lsof.
func cwds(ctx context.Context, pids []int) map[int]string {
	out := map[int]string{}
	var rest []string
	for _, p := range pids {
		if d, err := os.Readlink("/proc/" + strconv.Itoa(p) + "/cwd"); err == nil {
			out[p] = d
		} else {
			rest = append(rest, strconv.Itoa(p))
		}
	}
	if len(rest) == 0 {
		return out
	}
	o, err := run(ctx, "lsof", "-a", "-d", "cwd", "-Fpn", "-p", strings.Join(rest, ","))
	if err != nil && o == "" {
		return out
	}
	cur := 0
	for _, l := range strings.Split(o, "\n") {
		switch {
		case strings.HasPrefix(l, "p"):
			cur, _ = strconv.Atoi(l[1:])
		case strings.HasPrefix(l, "n") && cur > 0:
			out[cur] = l[1:]
		}
	}
	return out
}
