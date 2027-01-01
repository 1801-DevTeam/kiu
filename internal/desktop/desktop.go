// Package desktop talks to the user's desktop: it opens GitHub pages, brings an
// agent's terminal to the front, shows notifications and finds agent processes.
// It only starts fixed system programs, never a shell, and passes text to them as
// arguments, never as code.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// timeout covers the first use on macOS, when the system asks for permission.
const timeout = 30 * time.Second

func run(limit time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// OpenURL opens a GitHub page in the browser; any other address is refused.
func OpenURL(url string) error {
	if !strings.HasPrefix(url, "https://github.com/") {
		return errors.New("not a GitHub address")
	}
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	if _, err := run(timeout, bin, url); err != nil {
		return fmt.Errorf("could not open the browser (%s)", bin)
	}
	return nil
}

// OpenDir shows a folder in the file manager. On macOS it is revealed in the
// Finder rather than opened, so a folder that is an application never starts.
func OpenDir(path string) error {
	info, err := os.Stat(path)
	if !filepath.IsAbs(path) || err != nil || !info.IsDir() {
		return errors.New("the folder is no longer there")
	}
	bin, args := "xdg-open", []string{path}
	if runtime.GOOS == "darwin" {
		bin, args = "open", []string{"-R", path}
	}
	if _, err := run(timeout, bin, args...); err != nil {
		return fmt.Errorf("could not open the folder (%s)", bin)
	}
	return nil
}

const notifyScript = `on run argv
display notification (item 2 of argv) with title (item 1 of argv)
end run`

// Notify shows a desktop notification.
func Notify(title, text string) error {
	if runtime.GOOS == "darwin" {
		if _, err := run(timeout, "osascript", "-e", notifyScript, title, text); err != nil {
			return errors.New("macOS did not show the notification")
		}
		return nil
	}
	if _, err := run(timeout, "notify-send", "--app-name=kiu", "--", title, text); err != nil {
		return errors.New("could not show a notification; is notify-send installed?")
	}
	return nil
}

// focusScripts select the tab on a terminal device. One script per application,
// run only when it is open: a script does not even compile without its application.
var focusScripts = []struct{ app, script string }{
	{"iTerm2", `on run argv
tell application "iTerm2"
	repeat with w in windows
		repeat with t in tabs of w
			repeat with s in sessions of t
				if tty of s is item 1 of argv then
					select w
					select t
					select s
					activate
					return "ok"
				end if
			end repeat
		end repeat
	end repeat
end tell
end run`},
	{"Terminal", `on run argv
tell application "Terminal"
	repeat with w in windows
		repeat with t in tabs of w
			if tty of t is item 1 of argv then
				set selected of t to true
				set index of w to 1
				activate
				return "ok"
			end if
		end repeat
	end repeat
end tell
end run`},
}

var validTTY = regexp.MustCompile(`^[A-Za-z0-9/]+$`)

// Focus brings the terminal of a process to the front: a pane of the same tmux,
// or an iTerm2 or Terminal tab on macOS.
func Focus(pid int) error {
	if pid <= 0 {
		return errors.New("this session's terminal is not known yet; it is after its next prompt")
	}
	tty, err := run(timeout, "ps", "-o", "tty=", "-p", strconv.Itoa(pid))
	if err != nil {
		return errors.New("this session is no longer running")
	}
	if strings.Trim(tty, "?-") == "" || !validTTY.MatchString(tty) {
		return errors.New("this session has no terminal of its own")
	}
	dev := "/dev/" + tty
	if os.Getenv("TMUX") != "" {
		panes, _ := run(timeout, "tmux", "list-panes", "-a", "-F", "#{pane_tty} #{pane_id}")
		for _, l := range strings.Split(panes, "\n") {
			if id, ok := strings.CutPrefix(l, dev+" "); ok {
				if _, err := run(timeout, "tmux", "switch-client", "-t", id); err != nil {
					return errors.New("tmux could not switch to the session")
				}
				return nil
			}
		}
	}
	if runtime.GOOS == "darwin" {
		refused := false
		for _, f := range focusScripts {
			if _, err := run(timeout, "pgrep", "-x", f.app); err != nil {
				continue // not open
			}
			out, err := run(timeout, "osascript", "-e", f.script, dev)
			if out == "ok" {
				return nil
			}
			refused = refused || err != nil
		}
		if refused {
			return errors.New("macOS did not let kiu switch tab; see System Settings, Privacy & Security, Automation")
		}
	}
	return fmt.Errorf("cannot switch to this terminal; the session runs on %s", tty)
}

// Alive reports whether a process still runs as the current user.
func Alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// AgentPID finds the agent that runs this hook: the closest ancestor that is not
// a shell. It returns 0 when it cannot tell.
func AgentPID() int {
	out, err := run(time.Second, "ps", "-ax", "-o", "pid=,ppid=,comm=") // must not hold the agent back
	if err != nil {
		return 0
	}
	return agentPID(out, os.Getppid())
}

func agentPID(table string, pid int) int {
	type proc struct {
		parent int
		name   string
	}
	procs := map[int]proc{}
	for _, l := range strings.Split(table, "\n") {
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		id, err1 := strconv.Atoi(f[0])
		parent, err2 := strconv.Atoi(f[1])
		if err1 == nil && err2 == nil {
			procs[id] = proc{parent, strings.TrimPrefix(filepath.Base(strings.Join(f[2:], " ")), "-")}
		}
	}
	for range 10 {
		p, ok := procs[pid]
		if !ok || pid <= 1 {
			return 0
		}
		switch p.name {
		case "sh", "bash", "zsh", "dash", "fish", "ksh":
			pid = p.parent
		default:
			return pid
		}
	}
	return 0
}
