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

// ps lines as the computer prints them: the name of the program (comm), then its command line.
func line(pid, ppid, uid int, cpu string, rss int, etime, comm, args string) string {
	return strings.Join([]string{itoa(pid), itoa(ppid), itoa(uid), cpu, itoa(rss), etime, comm, args}, " ")
}

func itoa(n int) string { return strconv.Itoa(n) }

// A made-up computer with the three kinds of leftover, and things that must not count.
var ps = strings.Join([]string{
	// an agent that started a hidden browser, three days ago; its GPU process eats the processor
	line(100, 1, 501, "0,0", 1000, "3-02:00:00", "/usr/local/bin/codex", "/usr/local/bin/codex --secret-token=SECRET1"),
	line(110, 100, 501, "0.0", 2000, "3-01:59:00", "node", "node /work/run-tests.js --api-key=SECRET2"),
	line(200, 110, 501, "0.0", 90000, "3-01:58:00", "Google Chrome", chromeApp+" --headless=new --remote-debugging-port=0 --user-data-dir="+tmp+"/profile-x1 about:blank https://user:SECRET3@example.test/"),
	line(201, 200, 501, "548.0", 400000, "3-01:58:00", "Google Chrome Helper", chromeApp+" Helper --type=gpu-process --headless"),
	line(202, 200, 501, "1.0", 120000, "3-01:58:00", "Google Chrome Helper", chromeApp+" Helper --type=renderer"),
	// the everyday browser of a person: visible, a debugging port, a profile of its own
	line(300, 1, 501, "3.0", 900000, "5-00:00:00", "Google Chrome", chromeApp+" --remote-debugging-port=9222 --user-data-dir=/Users/x/Library/Chrome"),
	line(301, 300, 501, "9.0", 400000, "5-00:00:00", "Google Chrome Helper", chromeApp+" Helper --type=renderer"),
	// a visible browser with a profile in a temporary folder: still not hidden
	line(305, 1, 501, "9.0", 400000, "5-00:00:00", "Google Chrome", chromeApp+" --remote-debugging-port=9223 --user-data-dir="+tmp+"/visible"),
	// a headless browser with a profile that is kept
	line(306, 1, 501, "9.0", 400000, "5-00:00:00", "Google Chrome", chromeApp+" --headless --user-data-dir=/Users/x/.profiles/work"),
	// a hidden browser that started a minute ago
	line(310, 1, 501, "40.0", 90000, "01:00", "Google Chrome", chromeApp+" --headless --user-data-dir="+tmp+"/new"),
	// a tmux server for a test, with a program under it; one somebody is attached to; a detached one of a person
	line(400, 1, 501, "0.0", 3000, "02:10:00", "tmux", "tmux -L test-run new-session -d sleep 999"),
	line(401, 400, 501, "99.0", 1000, "02:09:00", "sleep", "sleep 999"),
	line(410, 1, 501, "0.0", 3000, "02:10:00", "tmux", "tmux -L mine new-session"),
	line(420, 1, 501, "0.0", 3000, "02:10:00", "tmux", "tmux -L work new-session -d"),
	line(421, 420, 501, "1.0", 3000, "02:10:00", "zsh", "-zsh"),
	// a tmux server whose every pane works in a temporary folder, its name saying nothing
	line(430, 1, 501, "0.0", 3000, "02:10:00", "tmux", "tmux -L r7 new-session -d"),
	line(431, 430, 501, "2.0", 3000, "02:10:00", "node", "node watch.js"),
	// a hidden browser that the same server started: it is in the server's sum, not a second item
	line(432, 430, 501, "3.0", 5000, "02:10:00", "Google Chrome", chromeApp+" --headless --user-data-dir="+tmp+"/new2"),
	// a node program inside that server, which is also an orphan by the rule of the folder: counted once
	// a simulation whose parent is gone, working in a temporary folder; and a service in a home folder
	line(500, 1, 501, "100.0", 200000, "3-00:00:00", "node", "node sim.js --key=SECRET4"),
	line(510, 1, 501, "5.0", 100000, "9-00:00:00", "node", "node /Users/x/app/server.js"),
	// system services and applications with windows that work in the temporary folder
	line(520, 1, 501, "0.0", 6000, "12-00:00:00", "/usr/libexec/somed", "/usr/libexec/somed"),
	line(530, 1, 501, "50.0", 6000, "12-00:00:00", "/Applications/Notes.app/Contents/MacOS/Notes", "/Applications/Notes.app/Contents/MacOS/Notes"),
	// somebody else's process
	line(600, 1, 0, "50.0", 100000, "9-00:00:00", "node", "node /tmp/other.js"),
}, "\n")

func world() World {
	dirs := map[string]bool{tmp + "/profile-x1": true, tmp + "/visible": true, "/Users/x/.profiles/work": true, tmp + "/new": true, tmp + "/new2": true}
	return World{PS: ps, UID: 501, Temp: []string{"/tmp", "/private/var/folders", "/var/folders"},
		IsDir:   func(d string) bool { return dirs[d] },
		Servers: []Server{{PID: 400, Socket: "test-run"}, {PID: 410, Socket: "mine", Clients: 1}, {PID: 420, Socket: "work"}, {PID: 430, Socket: "r7"}},
		Cwd: func(pids []int) map[int]string {
			all := map[int]string{500: "/tmp/sim", 510: "/Users/x/app", 600: "/tmp", 520: "/tmp/x", 530: "/tmp/y", 421: "/Users/x", 431: "/tmp/watch", 432: "/tmp/b", 401: "/tmp"}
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
	if ts := by[400]; ts.Kind != Tmux || ts.Processes != 2 || ts.CPU < 0.98 || ts.Dir != "test-run" {
		t.Errorf("tmux: %+v", ts)
	}
	if ts := by[430]; ts.Kind != Tmux || ts.Processes != 3 {
		t.Errorf("a tmux server whose panes all work in a temporary folder: %+v", ts)
	}
	if o := by[500]; o.Kind != Orphan || o.CPU != 1 || o.Dir != "/tmp/sim" || o.StartedBy != "unknown" || o.Program != "node" {
		t.Errorf("orphan: %+v", o)
	}
	// 2: visible, or kept profile, never. 4: a detached session of a person. 5: applications and system.
	for _, pid := range []int{300, 301, 305, 306, 310, 410, 420, 421, 510, 520, 530, 600} {
		if _, ok := by[pid]; ok {
			t.Errorf("pid %d must not count", pid)
		}
	}
	if len(items) != 4 || items[0].PID != 200 {
		t.Errorf("%d leftovers, the heaviest first: %+v", len(items), items)
	}
}

// 3: what is inside a counted server is not counted again on its own.
func TestEveryProcessIsAddedOnce(t *testing.T) {
	items := Find(world())
	if _, ok := byPID(items)[431]; ok || len(items) != 4 {
		t.Errorf("inside a tmux server: %+v", items)
	}
	procs := map[int]bool{}
	for _, it := range items {
		if it.Kind == Tmux && it.PID == 430 && it.Processes != 3 {
			t.Errorf("%+v", it)
		}
		procs[it.PID] = true
	}
	var mem float64
	for _, it := range items {
		mem += it.MemMB
	}
	// 200 + 201 + 202, 400 + 401, 430 + 431 + 432, 500 in KB
	want := float64(90000+400000+120000+3000+1000+3000+3000+5000+200000) / 1024
	if mem < want-0.01 || mem > want+0.01 {
		t.Errorf("memory %.1f, want %.1f", mem, want)
	}
}

// 1: no word of an argument is ever shown: not in the program, not in the folder.
func TestNeverShowsArguments(t *testing.T) {
	all := ""
	for _, it := range Find(world()) {
		all += it.Line() + "\n"
		j, _ := json.Marshal(it)
		all += string(j) + "\n"
	}
	for _, secret := range []string{"SECRET", "--", "about:blank", "example.test", "token", "api-key"} {
		if strings.Contains(all, secret) {
			t.Errorf("%q in %s", secret, all)
		}
	}
	// A profile value that trails other words: only the folder is kept, and only if it exists.
	w := world()
	w.IsDir = func(string) bool { return false }
	if _, ok := byPID(Find(w))[200]; ok {
		t.Error("a profile that is not a folder on disk is not counted")
	}
}

// 2: the program is the comm, cut from the arguments wherever they begin.
func TestSplitComm(t *testing.T) {
	for _, c := range []struct{ in, name, args string }{
		{"Google Chrome " + chromeApp + " --headless", "Google Chrome", chromeApp + " --headless"},
		{"Google Chrome Helper " + chromeApp + " Helper --type=gpu", "Google Chrome Helper", chromeApp + " Helper --type=gpu"},
		{"node node sim.js --key=X", "node", "node sim.js --key=X"},
		{"node /usr/bin/node sim.js", "node", "/usr/bin/node sim.js"},
		{"chrome_crashpad /opt/chrome/chrome_crashpad_handler --x", "chrome_crashpad", "/opt/chrome/chrome_crashpad_handler --x"},
		{"tmux", "tmux", ""},
	} {
		if n, a := splitComm(c.in); n != c.name || a != c.args {
			t.Errorf("%q: %q | %q", c.in, n, a)
		}
	}
}

// 6: the age is in seconds in the JSON.
func TestAgeIsInSeconds(t *testing.T) {
	it := byPID(Find(world()))[500]
	j, _ := json.Marshal(it)
	if !strings.Contains(string(j), `"age_seconds":259200`) {
		t.Errorf("%s", j)
	}
}

func TestSummaryAndColour(t *testing.T) {
	s := Sum(Find(world()))
	if !strings.HasPrefix(s.Text(), "leftovers 4 · 7.") || !s.Red() {
		t.Errorf("%q", s.Text())
	}
	if (Summary{Count: 3, CPU: 0.4}).Red() || !(Summary{Count: 11}).Red() || (Summary{}).Text() != "" {
		t.Error("thresholds")
	}
}

func TestOnlyAfterHalfAnHour(t *testing.T) {
	young := line(5, 1, 501, "50.0", 1000, "29:59", "node", "node /tmp/x.js") + "\n"
	w := World{PS: young, UID: 501, Temp: []string{"/tmp"}, Cwd: func([]int) map[int]string { return map[int]string{5: "/tmp/x"} }}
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
