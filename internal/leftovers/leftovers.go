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
	Age       time.Duration `json:"age_seconds"`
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
}

// PSArgs is the one call to ps: pid, parent, user, cpu, memory (KB), running time, command.
var PSArgs = []string{"-axo", "pid=,ppid=,uid=,pcpu=,rss=,etime=,command="}

type proc struct {
	pid, ppid, uid int
	cpu, rssKB     float64
	age            time.Duration
	cmd            string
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
		if len(f) < 7 {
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
		// the command is the rest of the line, with the spaces it had
		i := strings.Index(l, f[5]) + len(f[5])
		procs[pid] = &proc{pid: pid, ppid: ppid, uid: uid, cpu: cpu, rssKB: rss, age: age, cmd: strings.TrimSpace(l[i:])}
	}
	for _, p := range procs {
		if q := procs[p.ppid]; q != nil && q != p {
			q.kids = append(q.kids, p.pid)
		}
	}
	return procs
}

var (
	userDataDir = regexp.MustCompile(`--user-data-dir=(.*?)(?: --|$)`)
	browserName = regexp.MustCompile(`(?i)(chrom|headless_shell|msedge|google chrome)`)
)

// program is the name of the program of a command line, with no arguments: the file name of
// the first word, or of the whole path for a Mac application, whose name may hold spaces.
func program(cmd string) string {
	exe, _, _ := strings.Cut(cmd, " --")
	exe = strings.TrimSpace(exe)
	if strings.Contains(exe, ".app/") {
		return filepath.Base(exe)
	}
	if f := strings.Fields(exe); len(f) > 0 {
		return filepath.Base(f[0])
	}
	return ""
}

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

// hiddenBrowser says whether a command line is the main process of a browser nobody looks at:
// headless, or driven through a debugging port with a profile in a temporary folder. The
// everyday browser of a person is neither. It returns the profile folder.
func hiddenBrowser(cmd string, temp []string) (profile string, ok bool) {
	if !browserName.MatchString(program(cmd)) || strings.Contains(cmd, " --type=") {
		return "", false
	}
	if m := userDataDir.FindStringSubmatch(cmd); m != nil {
		profile = strings.Trim(m[1], `"'`)
	}
	if strings.Contains(cmd, "--headless") {
		return profile, true
	}
	if strings.Contains(cmd, "--remote-debugging-port") && profile != "" && under(profile, temp) {
		return profile, true
	}
	return "", false
}

var agentNames = []string{"claude", "codex", "gemini", "aider", "cursor", "opencode"}

// startedBy climbs the parents to the agent that started the process, or says it is unknown.
func startedBy(procs map[int]*proc, pid int) string {
	for i, p := 0, procs[pid]; p != nil && i < 64; i++ {
		p = procs[p.ppid]
		if p == nil || p.pid <= 1 {
			break
		}
		name := strings.ToLower(program(p.cmd))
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

// Find lists the leftovers, the heaviest first. In doubt a process is not counted: a false
// alarm is worse than a missed one.
func Find(w World) []Item {
	procs := parsePS(w.PS)
	counted := map[int]bool{}
	var out []Item
	add := func(kind string, root *proc, dir string) {
		ids := tree(procs, root.pid)
		it := Item{Kind: kind, PID: root.pid, Program: program(root.cmd), Age: root.age, Processes: len(ids),
			StartedBy: startedBy(procs, root.pid), Dir: dir}
		for _, id := range ids {
			counted[id] = true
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
	for _, id := range pids { // hidden browsers: the main process, with all its tree
		p := procs[id]
		if p.uid != w.UID || p.age < MinAge {
			continue
		}
		if profile, ok := hiddenBrowser(p.cmd, w.Temp); ok && !counted[id] {
			add(Browser, p, profile)
		}
	}
	for _, s := range w.Servers { // tmux servers made for a test: a socket of its own, nobody attached
		p := procs[s.PID]
		if p == nil || p.uid != w.UID || p.age < MinAge || s.Clients > 0 || p.ppid != 1 || counted[p.pid] {
			continue
		}
		add(Tmux, p, s.Socket)
	}
	var orphans []int
	for _, id := range pids {
		if p := procs[id]; p.ppid == 1 && p.uid == w.UID && p.age >= MinAge && !counted[id] && id > 1 {
			orphans = append(orphans, id)
		}
	}
	if len(orphans) > 0 && w.Cwd != nil { // programs working in a temporary folder whose parent is gone
		cwd := w.Cwd(orphans)
		for _, id := range orphans {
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
	return Find(World{PS: ps, UID: os.Getuid(), Temp: temp, Servers: tmuxServers(ctx), Cwd: func(pids []int) map[int]string { return cwds(ctx, pids) }}), nil
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out bytes.Buffer
	c := exec.CommandContext(ctx, name, args...)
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

func tmuxServers(ctx context.Context) []Server {
	if _, err := exec.LookPath("tmux"); err != nil {
		return nil
	}
	base := os.Getenv("TMUX_TMPDIR")
	if base == "" {
		base = "/tmp"
	}
	entries, _ := os.ReadDir(filepath.Join(base, "tmux-"+strconv.Itoa(os.Getuid())))
	var out []Server
	for _, e := range entries {
		if e.Name() == "default" || e.Type()&os.ModeSocket == 0 {
			continue
		}
		pid, err := run(ctx, "tmux", "-L", e.Name(), "display-message", "-p", "#{pid}")
		if err != nil {
			continue // no server behind the socket: nothing runs
		}
		n, err := strconv.Atoi(strings.TrimSpace(pid))
		if err != nil {
			continue
		}
		clients, err := run(ctx, "tmux", "-L", e.Name(), "list-clients", "-F", "x")
		if err != nil {
			continue
		}
		out = append(out, Server{PID: n, Socket: e.Name(), Clients: len(strings.Fields(clients))})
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
