package leftovers

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	chromeApp = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	tmp       = "/var/folders/ab/cd/T"
)

// A line of the first ps: numbers, then the name of the program, which is all that is left.
func line(pid, ppid, uid int, cpu string, rss int, etime, name string) string {
	return strings.Join([]string{strconv.Itoa(pid), strconv.Itoa(ppid), strconv.Itoa(uid), cpu, strconv.Itoa(rss), etime, name}, " ")
}

// A made-up computer with the three kinds of leftover, and things that must not count.
var ps = strings.Join([]string{
	// an agent that started a hidden browser, three days ago; its GPU process eats the processor
	line(100, 1, 501, "0,0", 1000, "3-02:00:00", "codex"),
	line(110, 100, 501, "0.0", 2000, "3-01:59:00", "node"),
	line(200, 110, 501, "0.0", 90000, "3-01:58:00", "Google Chrome"),
	line(201, 200, 501, "548.0", 400000, "3-01:58:00", "Google Chrome Helper"),
	line(202, 200, 501, "1.0", 120000, "3-01:58:00", "Google Chrome Helper"),
	// the everyday browser of a person: visible, a debugging port, a profile of its own
	line(300, 1, 501, "3.0", 900000, "5-00:00:00", "Google Chrome"),
	line(301, 300, 501, "9.0", 400000, "5-00:00:00", "Google Chrome Helper"),
	// a visible browser with a profile in a temporary folder: still not hidden
	line(305, 1, 501, "9.0", 400000, "5-00:00:00", "Google Chrome"),
	// a headless browser with a profile that is kept
	line(306, 1, 501, "9.0", 400000, "5-00:00:00", "Google Chrome"),
	// a hidden browser that started a minute ago
	line(310, 1, 501, "40.0", 90000, "01:00", "Google Chrome"),
	// "--headless" only inside an address: not a headless browser
	line(311, 1, 501, "9.0", 90000, "5-00:00:00", "Google Chrome"),
	// browsers known by a bare name, as on Linux, and one that is not a browser at all
	line(320, 1, 501, "9.0", 90000, "2-00:00:00", "firefox"),
	line(321, 1, 501, "9.0", 90000, "2-00:00:00", "chromium"),
	line(322, 1, 501, "70.0", 90000, "2-00:00:00", "chrome_crashpad"),
	// a tmux server for a test, with a program under it; one somebody is attached to; a detached one of a person
	line(400, 1, 501, "0.0", 3000, "02:10:00", "tmux"),
	line(401, 400, 501, "99.0", 1000, "02:09:00", "sleep"),
	line(410, 1, 501, "0.0", 3000, "02:10:00", "tmux"),
	line(420, 1, 501, "0.0", 3000, "02:10:00", "tmux"),
	line(421, 420, 501, "1.0", 3000, "02:10:00", "zsh"),
	// a server whose name has "latest" in it, and one called as on Linux; the last one's panes all work in a temporary folder
	line(425, 1, 501, "0.0", 3000, "02:10:00", "tmux"),
	line(426, 425, 501, "1.0", 3000, "02:10:00", "zsh"),
	line(430, 1, 501, "0.0", 3000, "02:10:00", "tmux: server"),
	line(431, 430, 501, "2.0", 3000, "02:10:00", "node"),
	// a hidden browser that the same server started: it is in the server's sum, not a second item
	line(432, 430, 501, "3.0", 5000, "02:10:00", "Google Chrome"),
	// a simulation whose parent is gone, working in a temporary folder; a program of /usr/bin too; and a service in a home folder
	line(500, 1, 501, "100.0", 200000, "3-00:00:00", "node"),
	line(505, 1, 501, "20.0", 20000, "3-00:00:00", "node"),
	line(510, 1, 501, "5.0", 100000, "9-00:00:00", "node"),
	// system services and applications with windows that work in the temporary folder
	line(520, 1, 501, "5.0", 6000, "12-00:00:00", "somed"),
	line(530, 1, 501, "50.0", 6000, "12-00:00:00", "Notes"),
	// somebody else's process
	line(600, 1, 0, "50.0", 100000, "9-00:00:00", "node"),
}, "\n")

// The command lines, read only for the candidates; the secrets are there to see that none comes out.
var args = map[int]string{
	200: chromeApp + " --headless=new --remote-debugging-port=0 --user-data-dir=" + tmp + "/profile-x1 about:blank https://user:SECRET3@example.test/",
	300: chromeApp + " --remote-debugging-port=9222 --user-data-dir=/Users/x/Library/Chrome",
	305: chromeApp + " --remote-debugging-port=9223 --user-data-dir=" + tmp + "/visible",
	306: chromeApp + " --headless --user-data-dir=/Users/x/.profiles/work",
	310: chromeApp + " --headless --user-data-dir=" + tmp + "/new",
	311: chromeApp + " --user-data-dir=" + tmp + "/url https://example.test/?--headless",
	320: "/usr/lib/firefox/firefox --headless --user-data-dir=" + tmp + "/ff",
	321: "/usr/bin/chromium --headless=new --user-data-dir=" + tmp + "/cr",
	322: "/opt/chrome/chrome_crashpad_handler --headless --user-data-dir=" + tmp + "/crash",
	432: chromeApp + " --headless --user-data-dir=" + tmp + "/new2",
	500: "node runner KEY=abc node runner KEY=abc --key=SECRET4",
	505: "/usr/bin/node /tmp/work/sim.js --token=SECRET5",
	510: "node /Users/x/app/server.js",
	520: "/usr/libexec/somed",
	530: "/Applications/Notes.app/Contents/MacOS/Notes",
}

func world() World {
	dirs := map[string]bool{}
	for _, d := range []string{"profile-x1", "visible", "new", "new2", "url", "ff", "cr", "crash"} {
		dirs[tmp+"/"+d] = true
	}
	dirs["/Users/x/.profiles/work"] = true
	return World{PS: ps, UID: 501, Temp: []string{"/tmp", "/private/var/folders", "/var/folders"},
		IsDir: func(d string) bool { return dirs[d] },
		Args: func(pids []int) map[int]string {
			out := map[int]string{}
			for _, p := range pids {
				out[p] = args[p]
			}
			return out
		},
		Servers: []Server{{PID: 400, Socket: "kiutest-123"}, {PID: 410, Socket: "mine", Clients: 1}, {PID: 420, Socket: "work"}, {PID: 425, Socket: "latest"}, {PID: 430, Socket: "r7"}},
		Cwd: func(pids []int) map[int]string {
			all := map[int]string{500: "/tmp/sim", 505: "/tmp/work", 510: "/Users/x/app", 600: "/tmp", 520: "/tmp/x", 530: "/tmp/y",
				421: "/Users/x", 426: "/Users/x", 431: "/tmp/watch", 432: "/tmp/b", 401: "/tmp"}
			out := map[int]string{}
			for _, p := range pids {
				out[p] = all[p]
			}
			return out
		}}
}

func byPID(items []Item) map[int]Item {
	by := map[int]Item{}
	for _, it := range items {
		by[it.PID] = it
	}
	return by
}

func TestFindsTheThreeKindsAndNotWhatIsNotATest(t *testing.T) {
	items := Find(world())
	by := byPID(items)
	b := by[200]
	if b.Kind != Browser || b.Processes != 3 || b.CPU < 5.4 || b.CPU > 5.6 || b.StartedBy != "codex" || b.Dir != tmp+"/profile-x1" || b.Program != "Google Chrome" {
		t.Errorf("the hidden browser, with the whole tree and only its profile folder: %+v", b)
	}
	if ts := by[400]; ts.Kind != Tmux || ts.Processes != 2 || ts.CPU < 0.98 || ts.Dir != "kiutest-123" {
		t.Errorf("tmux: %+v", ts)
	}
	if o := by[500]; o.Kind != Orphan || o.CPU != 1 || o.Dir != "/tmp/sim" || o.StartedBy != "unknown" || o.Program != "node" {
		t.Errorf("orphan: %+v", o)
	}
	// visible, or a kept profile; an address; a young one; a detached session of a person; "latest";
	// applications and system services; a service in a home folder; another user
	for _, pid := range []int{300, 301, 305, 306, 310, 311, 410, 420, 421, 425, 426, 510, 520, 530, 600} {
		if _, ok := by[pid]; ok {
			t.Errorf("pid %d must not count", pid)
		}
	}
}

// 1: the program is only its name, whatever the arguments hold.
func TestProgramIsNeverAWordOfTheArguments(t *testing.T) {
	o := byPID(Find(world()))[500]
	if o.Program != "node" {
		t.Errorf("%q", o.Program)
	}
	// The name is the column of ps; the command lines are another read and never reach it.
	if o := byPID(Find(world()))[500]; strings.Contains(o.Line(), "KEY=") {
		t.Errorf("%s", o.Line())
	}
}

// 2: --headless is an argument of its own, not a word of an address; --headless=new is one.
func TestHeadlessIsAnArgumentOfItsOwn(t *testing.T) {
	for args, want := range map[string]bool{
		"--headless": true, "--headless=new --x": true, "--x --headless": true,
		"https://example.test/?--headless": false, "--headless-mode": false, "--no-headless": false, "": false,
	} {
		if headless(args) != want {
			t.Errorf("%q: %v", args, !want)
		}
	}
	if _, ok := byPID(Find(world()))[311]; ok {
		t.Error("a browser with --headless inside an address")
	}
	if _, ok := byPID(Find(world()))[200]; !ok {
		t.Error("--headless=new counts")
	}
}

// 3: "test" is a word of the socket name, not a piece of "latest".
func TestTestIsAWholeWord(t *testing.T) {
	for name, want := range map[string]bool{
		"test": true, "tests": true, "kiutest-123": true, "my-test": true, "run_test_1": true, "test.x": true,
		"latest": false, "attest": false, "contest": false, "fastest-run": false, "work": false, "": false,
	} {
		if testWord.MatchString(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
	if _, ok := byPID(Find(world()))[425]; ok {
		t.Error("a server called latest is not a test's")
	}
}

// 4: on Linux the server calls itself «tmux: server».
func TestLinuxTmuxServerName(t *testing.T) {
	if got := tmuxPIDs(ps, 501); len(got) != 5 || got[4] != 430 { // 400, 410, 420, 425 and 430, the last one named as on Linux
		t.Errorf("%v", got)
	}
	by := byPID(Find(world()))
	if s := by[430]; s.Kind != Tmux || s.Processes != 3 || s.Program != "tmux: server" {
		t.Errorf("a server named as on Linux: %+v", s)
	}
}

// 5: browsers are known by a bare name too; programs of /usr/bin count in a temporary folder.
func TestBrowsersByNameAndProgramsOfUsrBin(t *testing.T) {
	by := byPID(Find(world()))
	for _, pid := range []int{320, 321, 322} {
		if it, ok := by[pid]; !ok || it.Kind != Browser {
			t.Errorf("pid %d: %+v", pid, it)
		}
	}
	if o := by[505]; o.Kind != Orphan || o.Dir != "/tmp/work" {
		t.Errorf("/usr/bin/node in a temporary folder: %+v", o)
	}
	for _, name := range []string{"firefox", "chromium", "Google Chrome", "chrome", "brave", "Brave Browser", "safari", "msedge", "Microsoft Edge"} {
		if !browserName.MatchString(name) {
			t.Errorf("%s is a browser", name)
		}
	}
	// an orphan browser is not an orphan program
	w := world()
	w.Args = func(pids []int) map[int]string { return map[int]string{} }
	if _, ok := byPID(Find(w))[322]; ok {
		t.Error("without its command line a browser is not guessed")
	}
}

// Every process is added up once: inside a counted server is not counted again.
func TestEveryProcessIsAddedOnce(t *testing.T) {
	items := Find(world())
	by := byPID(items)
	if _, ok := by[432]; ok {
		t.Errorf("a browser inside a counted tmux server is counted again on its own: %+v", items)
	}
	total := 0
	for _, it := range items {
		total += it.Processes
	}
	// 200 with its 2 children, 400 with 1, 430 with 2 (one of them a browser), and 500, 505, 320, 321, 322 alone
	if total != 3+2+3+5 || by[430].Processes != 3 {
		t.Errorf("%d processes: %+v", total, items)
	}
}

// No word of an argument is ever shown: not in the program, not in the folder.
func TestNeverShowsArguments(t *testing.T) {
	all := ""
	for _, it := range Find(world()) {
		all += it.Line() + "\n"
		j, _ := json.Marshal(it)
		all += string(j) + "\n"
	}
	for _, secret := range []string{"SECRET", "--", "about:blank", "example.test", "token", "KEY=abc"} {
		if strings.Contains(all, secret) {
			t.Errorf("%q in %s", secret, all)
		}
	}
	w := world()
	w.IsDir = func(string) bool { return false }
	if _, ok := byPID(Find(w))[200]; ok {
		t.Error("a profile that is not a folder on disk is not counted")
	}
}

// The age is in seconds in the JSON.
func TestAgeIsInSeconds(t *testing.T) {
	j, _ := json.Marshal(byPID(Find(world()))[500])
	if !strings.Contains(string(j), `"age_seconds":259200`) {
		t.Errorf("%s", j)
	}
}

func TestSummaryAndColour(t *testing.T) {
	s := Sum(Find(world()))
	if !s.Red() || !strings.HasPrefix(s.Text(), "leftovers ") {
		t.Errorf("%q", s.Text())
	}
	if (Summary{Count: 3, CPU: 0.4}).Red() || !(Summary{Count: 11}).Red() || (Summary{}).Text() != "" {
		t.Error("thresholds")
	}
}

func TestOnlyAfterHalfAnHour(t *testing.T) {
	young := line(5, 1, 501, "50.0", 1000, "29:59", "node") + "\n"
	w := World{PS: young, UID: 501, Temp: []string{"/tmp"}, Cwd: func([]int) map[int]string { return map[int]string{5: "/tmp/x"} },
		Args: func([]int) map[int]string { return map[int]string{5: "node /tmp/x.js"} }}
	if len(Find(w)) != 0 {
		t.Error("29 minutes is not a leftover")
	}
	if d, ok := parseEtime("3-02:00:00"); !ok || d != 74*time.Hour {
		t.Errorf("etime %v", d)
	}
	if d, _ := parseEtime("45:10"); d != 45*time.Minute+10*time.Second {
		t.Errorf("etime %v", d)
	}
}

// A browser started by a tool whose name has "chrom" in it (chromedriver) is still a browser's main process.
func TestBrowserStartedByChromedriver(t *testing.T) {
	w := world()
	w.PS += "\n" + line(800, 110, 501, "0.0", 1000, "3-00:00:00", "chromedriver") +
		"\n" + line(801, 800, 501, "20.0", 90000, "3-00:00:00", "Google Chrome")
	a := w.Args
	w.Args = func(pids []int) map[int]string {
		out := a(pids)
		out[801] = chromeApp + " --headless=new --user-data-dir=" + tmp + "/cd"
		return out
	}
	w.IsDir = func(d string) bool { return d == tmp+"/cd" || d == tmp+"/profile-x1" }
	it, ok := byPID(Find(w))[801]
	if !ok || it.Kind != Browser || it.StartedBy != "codex" {
		t.Errorf("%+v", it)
	}
	if browserName.MatchString("chromedriver") || browserName.MatchString("chrome-remote-desktop") {
		t.Error("only whole names of browsers")
	}
}

// The cap on orphans is on what is left after the system ones are dropped: heavy services do
// not push out a test program.
func TestOrphanCapComesAfterTheSystemOnesAreDropped(t *testing.T) {
	var lines []string
	args := map[int]string{}
	for i := 0; i < 60; i++ {
		pid := 1000 + i
		lines = append(lines, line(pid, 1, 501, "50.0", 1000, "5-00:00:00", "svc"))
		args[pid] = "/usr/libexec/svc" + strconv.Itoa(i)
	}
	lines = append(lines, line(2000, 1, 501, "2.0", 1000, "5-00:00:00", "node"))
	args[2000] = "/usr/bin/node /tmp/z/sim.js"
	w := World{PS: strings.Join(lines, "\n"), UID: 501, Temp: []string{"/tmp"},
		Args: func(pids []int) map[int]string {
			out := map[int]string{}
			for _, p := range pids {
				out[p] = args[p]
			}
			return out
		},
		Cwd: func(pids []int) map[int]string {
			out := map[int]string{}
			for _, p := range pids {
				out[p] = "/tmp/z"
			}
			return out
		}}
	items := Find(w)
	if len(items) != 1 || items[0].PID != 2000 {
		t.Errorf("%+v", items)
	}
}

// A folder or a program name with control characters must not reach the terminal.
func TestControlCharactersAreDropped(t *testing.T) {
	if got := clean("/tmp/a\x1b[31mb\x1b]0;x\x07c\nd"); got != "/tmp/abcd" {
		t.Errorf("%q", got)
	}
	w := world()
	w.IsDir = func(d string) bool { return true }
	w.Args = func(pids []int) map[int]string {
		out := map[int]string{}
		for _, id := range pids {
			out[id] = chromeApp + " --headless=new --user-data-dir=" + tmp + "/p\x1b[2Jx"
		}
		return out
	}
	for _, it := range Find(w) {
		if strings.ContainsRune(it.Line()+it.Dir+it.Program, 0x1b) {
			t.Errorf("%+v", it)
		}
	}
}
