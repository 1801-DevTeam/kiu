package leftovers

import (
	"strings"
	"testing"
	"time"
)

const (
	chromeApp = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	tmp       = "/var/folders/ab/cd/T"
)

// A made-up computer with the three kinds of leftover, and things that must not count.
var ps = strings.Join([]string{
	// an agent that started a hidden browser, three days ago; its GPU process eats the processor
	"  100     1   501  0,0  1000  3-02:00:00 /usr/local/bin/codex --secret-token=SECRET1",
	"  110   100   501  0.0  2000  3-01:59:00 node /work/run-tests.js --api-key=SECRET2",
	"  200   110   501  0.0  90000  3-01:58:00 " + chromeApp + " --headless=new --remote-debugging-port=0 --user-data-dir=" + tmp + "/playwright_profile-x1 --password=SECRET3",
	"  201   200   501  548.0 400000 3-01:58:00 " + chromeApp + " Helper --type=gpu-process --headless",
	"  202   200   501  1.0 120000 3-01:58:00 " + chromeApp + " Helper --type=renderer",
	// the everyday browser of a person: not headless, a profile of its own, a debugging port
	"  300     1   501  3.0 900000  5-00:00:00 " + chromeApp + " --remote-debugging-port=9222 --user-data-dir=/Users/x/Library/Chrome",
	"  301   300   501  9.0 400000  5-00:00:00 " + chromeApp + " Helper --type=renderer",
	"  302     1   501  2.0 800000  6-00:00:00 " + chromeApp,
	// a hidden browser that started a minute ago
	"  310     1   501  40.0 90000     01:00 " + chromeApp + " --headless --user-data-dir=" + tmp + "/new",
	// a tmux server for a test, with a program under it; and one somebody is attached to
	"  400     1   501  0.0  3000    02:10:00 tmux -L test-run new-session -d sleep 999",
	"  401   400   501  99.0 1000    02:09:00 sleep 999",
	"  410     1   501  0.0  3000    02:10:00 tmux -L mine new-session",
	// a simulation whose parent is gone, working in a temporary folder; and a service in a home folder
	"  500     1   501  100.0 200000 3-00:00:00 node sim.js --key=SECRET4",
	"  510     1   501  5.0 100000 9-00:00:00 node /Users/x/app/server.js",
	// a system service that works in the temporary folder itself
	"  520     1   501  0.0  6000  12-00:00:00 /usr/libexec/somed",
	// somebody else's process
	"  600     1     0  50.0 100000 9-00:00:00 node /tmp/other.js",
}, "\n")

func world() World {
	return World{PS: ps, UID: 501, Temp: []string{"/tmp", "/private/var/folders", "/var/folders"},
		Servers: []Server{{PID: 400, Socket: "test-run", Clients: 0}, {PID: 410, Socket: "mine", Clients: 1}},
		Cwd: func(pids []int) map[int]string {
			return map[int]string{500: "/tmp/sim", 510: "/Users/x/app", 600: "/tmp", 520: "/tmp"}
		}}
}

func TestFindsTheThreeKindsAndNotTheEverydayBrowser(t *testing.T) {
	items := Find(world())
	by := map[int]Item{}
	for _, it := range items {
		by[it.PID] = it
	}
	if len(items) != 3 {
		t.Fatalf("%d leftovers: %+v", len(items), items)
	}
	b := by[200]
	if b.Kind != Browser || b.Processes != 3 || b.CPU < 5.4 || b.CPU > 5.6 || b.StartedBy != "codex" || !strings.HasSuffix(b.Dir, "playwright_profile-x1") || b.Program != "Google Chrome" {
		t.Errorf("the hidden browser, with the whole tree: %+v", b)
	}
	if ts := by[400]; ts.Kind != Tmux || ts.Processes != 2 || ts.CPU < 0.98 || ts.Dir != "test-run" {
		t.Errorf("tmux: %+v", ts)
	}
	if o := by[500]; o.Kind != Orphan || o.CPU != 1 || o.Dir != "/tmp/sim" || o.StartedBy != "unknown" || o.Program != "node" {
		t.Errorf("orphan: %+v", o)
	}
	for _, pid := range []int{300, 301, 302, 310, 410, 510, 520, 600} {
		if _, ok := by[pid]; ok {
			t.Errorf("pid %d must not count", pid)
		}
	}
	if items[0].PID != 200 { // the heaviest first
		t.Errorf("order: %+v", items)
	}
}

func TestNeverShowsArguments(t *testing.T) {
	items := Find(world())
	all := ""
	for _, it := range items {
		all += it.Line() + "\n"
	}
	for _, secret := range []string{"SECRET", "--", "password", "api-key"} {
		if strings.Contains(all, secret) {
			t.Errorf("%q in %s", secret, all)
		}
	}
}

func TestSummaryAndColour(t *testing.T) {
	s := Sum(Find(world()))
	if s.Text() != "leftovers 3 · 7.5 cpu · 795 MB" {
		t.Errorf("%q", s.Text())
	}
	if !s.Red() {
		t.Error("more than one processor: red")
	}
	if (Summary{Count: 3, CPU: 0.4}).Red() || !(Summary{Count: 11}).Red() || (Summary{}).Text() != "" {
		t.Error("thresholds")
	}
}

func TestOnlyAfterHalfAnHour(t *testing.T) {
	young := "  5     1  501 50.0 1000 29:59 node /tmp/x.js\n"
	w := World{PS: young, UID: 501, Temp: []string{"/tmp"}, Cwd: func([]int) map[int]string { return map[int]string{5: "/tmp"} }}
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
