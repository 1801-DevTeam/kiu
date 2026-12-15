package desktop

import (
	"os"
	"testing"
)

func TestAgentPID(t *testing.T) {
	table := `    1     0 /sbin/launchd
  100     1 -zsh
  200   100 claude
  300   200 /bin/sh
  301   300 /bin/zsh
  400   200 /Applications/Some App/My Agent
  500     1 sh`
	for from, want := range map[int]int{
		200: 200, // the agent runs the hook without a shell
		301: 200, // through two shells
		400: 400, // spaces in the path
		500: 0,   // only shells up to init
		999: 0,   // gone
	} {
		if got := agentPID(table, from); got != want {
			t.Errorf("from %d: %d, want %d", from, got, want)
		}
	}
	if AgentPID() == 0 { // the real ps: the parent is the go command
		t.Error("ps output not understood")
	}
}

func TestOpenURLOnlyGitHub(t *testing.T) {
	for _, u := range []string{"", "http://github.com/a", "https://github.com.evil.example/a", "file:///etc/passwd", "-a Calculator"} {
		if OpenURL(u) == nil {
			t.Errorf("%q must be refused", u)
		}
	}
}

func TestAlive(t *testing.T) {
	if !Alive(os.Getpid()) || Alive(1<<30) {
		t.Error("Alive is wrong")
	}
}

func TestFocusWithoutProcess(t *testing.T) {
	if Focus(0) == nil || Focus(1<<30) == nil {
		t.Error("want an error")
	}
}
