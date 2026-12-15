// Command kiu shows what is waiting on you: AI agent sessions, pull requests and
// their approval state, GitHub Actions runs, self-hosted runners and deploys.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/1801-DevTeam/kiu/internal/agents"
	"github.com/1801-DevTeam/kiu/internal/config"
	"github.com/1801-DevTeam/kiu/internal/desktop"
	"github.com/1801-DevTeam/kiu/internal/gh"
	"github.com/1801-DevTeam/kiu/internal/github"
	"github.com/1801-DevTeam/kiu/internal/machine"
	"github.com/1801-DevTeam/kiu/internal/model"
	"github.com/1801-DevTeam/kiu/internal/output"
	"github.com/1801-DevTeam/kiu/internal/screen"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	xterm "github.com/charmbracelet/x/term"
	"github.com/muesli/termenv"
)

// callTimeout bounds every gh call.
// version is set at build time: -ldflags "-X main.version=v0.1.0".
var version = "dev"

const callTimeout = 30 * time.Second

// maxHookInput is the largest hook event kiu reads.
const maxHookInput = 1 << 20

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, gh.OSExecutor{}))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, exec gh.Executor) int {
	if len(args) > 1 && args[0] == "hook" && args[1] == "install" {
		return hookInstall(args[2:], stdin, stdout, stderr, time.Now())
	}
	if len(args) > 0 && args[0] == "hook" {
		return hook(args[1:], stdin, stderr, time.Now())
	}
	if len(args) > 0 && args[0] == "statusline" {
		return statusline(stdin, stdout, stderr, time.Now())
	}
	fs := flag.NewFlagSet("kiu", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: kiu [all|prs|agents|ci] [--once | --json] [--config file]\n"+
			"       kiu hook claude|codex\n"+
			"       kiu statusline               (the status line of Claude Code; records its limits)\n"+
			"       kiu hook install [--print]   (connects Claude Code and Codex; asks first)\n\n"+
			"Views: all (default), prs (pull requests), agents (agent sessions),\n"+
			"ci (Actions, runners, release/deploy). In the live screen keys 1-4 switch view.\n\n")
		fs.PrintDefaults()
	}
	showVersion := fs.Bool("version", false, "print the version and exit")
	once := fs.Bool("once", false, "print one plain-text snapshot and exit")
	asJSON := fs.Bool("json", false, "print one snapshot as JSON and exit")
	cfgPath := fs.String("config", "", "config file (default $XDG_CONFIG_HOME/kiu/config.toml)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, "kiu", version)
		return 0
	}
	// One optional view name, before or after the flags: kiu prs --once.
	view := "all"
	if fs.NArg() > 0 {
		view = fs.Arg(0)
		if _, ok := output.Views[view]; !ok {
			fmt.Fprintf(stderr, "kiu: unknown view %q; use %s\n", view, strings.Join(output.ViewNames, ", "))
			return 2
		}
		if err := fs.Parse(fs.Args()[1:]); err != nil {
			return 2
		}
		if fs.NArg() > 0 {
			fmt.Fprintf(stderr, "kiu: unexpected argument %q\n", fs.Arg(0))
			return 2
		}
	}

	path := *cfgPath
	if path == "" {
		p, err := config.DefaultPath()
		if err != nil {
			fmt.Fprintln(stderr, "kiu:", err)
			return 1
		}
		path = p
	}
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(stderr, "kiu:", err)
		return 1
	}

	ctx := context.Background()
	client := gh.New(exec, callTimeout)
	if !*once && !*asJSON {
		if !isTerminal(stdin) || !isTerminal(stdout) {
			fmt.Fprintln(stderr, "kiu: the live screen needs a terminal; use --once or --json")
			return 2
		}
		return live(ctx, cfg, path, exec, view, stderr)
	}

	code := 0
	var snap model.Snapshot
	if err := client.Check(ctx); err != nil {
		// Agents do not need gh: show them with the GitHub error.
		snap = noGitHub(err)
		fmt.Fprintln(stderr, "kiu:", err)
		code = 4
		if errors.Is(err, gh.ErrMissing) {
			code = 3
		}
	} else {
		f := github.NewFetcher(client, cfg, nil)
		if isTerminal(stderr) {
			// One updating progress line; stdout stays clean for scripts.
			f.Progress = func(p github.Progress) { fmt.Fprintf(stderr, "\r\x1b[K%s", progressText(p)) }
		}
		snap = f.Refresh(ctx)
		if f.Progress != nil {
			fmt.Fprint(stderr, "\r\x1b[K")
		}
	}
	snap.Agents, snap.Hooks, snap.AgentsError = readAgents(snap.GeneratedAt, cfg.StaleAfter)

	if cfg.AILimits {
		snap.AILimits = readLimits()
	}

	if *asJSON {
		err = output.JSON(stdout, snap)
	} else {
		width := 0
		if f, ok := stdout.(*os.File); ok && isTerminal(stdout) {
			width, _, _ = xterm.GetSize(f.Fd())
		}
		err = output.Text(stdout, snap, width, view)
	}
	if err != nil {
		fmt.Fprintln(stderr, "kiu:", err)
		return 1
	}
	return code
}

func progressText(p github.Progress) string {
	if p.Stage == "owners" {
		return fmt.Sprintf("reading pull requests… %d/%d owners", p.Done, p.Total)
	}
	return fmt.Sprintf("reading Actions… %d/%d repositories", p.Done, p.Total)
}

func noGitHub(err error) model.Snapshot {
	return model.Snapshot{GeneratedAt: time.Now(), GitHubError: err.Error(),
		Owners: []model.Owner{}, Repos: []model.Repo{}, Runners: []model.Runners{}}
}

func isTerminal(v any) bool {
	f, ok := v.(*os.File)
	return ok && xterm.IsTerminal(f.Fd())
}

// live runs the full-screen view until the user quits, and again from the start
// each time the options are saved.
func live(ctx context.Context, cfg config.Config, path string, exec gh.Executor, view string, stderr io.Writer) int {
	if os.Getenv("NO_COLOR") != "" {
		lipgloss.SetColorProfile(termenv.Ascii)
	}
	message := ""
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		message = "Welcome to kiu. Press o to choose what to watch; the defaults work too."
	}
	first := true
	for {
		// A new client each time: a cancelled refresh may still be using the old one.
		var facts []machine.Fact
		if first && cfg.StartScreen {
			facts = machine.Facts()
		}
		first = false
		m, err := runScreen(ctx, cfg, path, gh.New(exec, callTimeout), view, message, facts)
		if err == nil {
			var again bool
			if view, again = m.Reload(); !again {
				return 0
			}
			message = "options saved"
			cfg, err = config.Load(path)
		}
		if err != nil {
			fmt.Fprintln(stderr, "kiu:", err)
			return 1
		}
	}
}

func runScreen(ctx context.Context, cfg config.Config, path string, client *gh.Client, view, message string, facts []machine.Fact) (*screen.Model, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	fetcher := github.NewFetcher(client, cfg, nil)
	checked := false
	var notify func(title, text string) error
	if cfg.Notifications {
		notify = desktop.Notify
	}
	watching := strings.Join(cfg.Owners, ", ")
	if watching == "" {
		watching = "you and your organisations"
	}
	limits := readLimits
	if !cfg.AILimits {
		limits = nil
	}
	file := &configFile{target{path: path}}
	var p *tea.Program
	m := screen.New(ctx, screen.Deps{
		// Runs in the background, one refresh at a time.
		Refresh: func(ctx context.Context, progress func(github.Progress)) model.Snapshot {
			if !checked {
				if err := client.Check(ctx); err != nil {
					return noGitHub(err) // retried at the next refresh
				}
				checked = true
			}
			fetcher.Progress = progress
			return fetcher.Refresh(ctx)
		},
		Interval:   fetcher.Interval,
		Agents:     func(now time.Time) ([]model.Agent, model.Hooks, string) { return readAgents(now, cfg.StaleAfter) },
		Limits:     limits,
		Now:        time.Now,
		OpenURL:    desktop.OpenURL,
		Focus:      desktop.Focus,
		Notify:     notify,
		Message:    message,
		Facts:      facts,
		Version:    version,
		Watching:   watching,
		ReadConfig: file.read,
		SaveConfig: file.save,
		Send:       func(msg tea.Msg) { p.Send(msg) },
	}, view)
	p = tea.NewProgram(m, tea.WithAltScreen(), tea.WithContext(ctx))
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // Bubble Tea handles SIGINT and SIGTERM
	defer signal.Stop(hup)
	go func() {
		select {
		case <-hup:
			p.Quit()
		case <-ctx.Done():
		}
	}()
	if _, err := p.Run(); err != nil && !errors.Is(err, tea.ErrProgramKilled) && !errors.Is(err, context.Canceled) {
		return nil, err
	}
	return m, nil
}

// configFile is the config file while the options screen changes it.
type configFile struct{ target }

func (f *configFile) read() (string, error) {
	data, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		if _, lerr := os.Lstat(f.path); lerr == nil { // saving would replace the link
			return "", errors.New("config.toml is a broken symbolic link")
		}
		f.old = nil
		return "", nil
	}
	f.old = data
	return string(data), err
}

func (f *configFile) save(text string) error {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return err
	}
	f.new = []byte(text)
	_, err := f.write(time.Now(), false)
	return err
}

// goneFor is how long after its last event a session that ended without saying so
// stays in the list, as disconnected.
const goneFor = time.Hour

// readAgents lists the recorded agent sessions. A missing directory means none.
func readAgents(now time.Time, staleAfter time.Duration) ([]model.Agent, model.Hooks, string) {
	out := []model.Agent{}
	dir, err := agents.DefaultDir()
	if err != nil {
		return out, model.HooksNone, err.Error()
	}
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return out, installedHooks(), "" // no hook has run yet
	}
	store, err := agents.Open(dir, false)
	if err != nil {
		return out, model.HooksSeen, err.Error()
	}
	defer store.Close()
	list, err := store.List(now, staleAfter)
	if err != nil {
		return out, model.HooksSeen, err.Error()
	}
	for _, s := range list {
		gone := s.PID > 0 && !desktop.Alive(s.PID)
		if gone && now.Sub(s.UpdatedAt) > goneFor {
			continue
		}
		project := ""
		if s.CWD != "" {
			project = filepath.Base(s.CWD)
		}
		out = append(out, model.Agent{Agent: s.Agent, ID: s.ID, Title: s.Title, Project: project, State: string(s.State),
			Text: agents.Text(s.State, s.Tool), Tool: s.Tool, UpdatedAt: s.UpdatedAt, Stale: s.Stale,
			PID: s.PID, AskedAt: s.AskedAt, Disconnected: gone})
	}
	return out, model.HooksSeen, ""
}

// readLimits returns the AI limits known on this machine. They are an extra: what
// cannot be read is left out.
func readLimits() []model.AILimits {
	var out []model.AILimits
	if dir, err := agents.LimitsDir(); err == nil {
		if store, err := agents.Open(dir, false); err == nil {
			out, _ = store.Limits()
			store.Close()
		}
	}
	if home, err := agentDir("CODEX_HOME", ".codex"); err == nil {
		out = append(out, agents.CodexLimits(home)...)
	}
	return out
}

// statusline is a status line for Claude Code, which gives it the limits of the
// subscription: kiu records them and prints one line. It always exits 0.
func statusline(stdin io.Reader, stdout, stderr io.Writer, now time.Time) int {
	data, err := io.ReadAll(io.LimitReader(stdin, maxHookInput))
	if err != nil {
		return 0
	}
	name, windows, ok := agents.ParseClaudeStatus(data)
	if !ok {
		fmt.Fprintln(stderr, "kiu statusline: run by Claude Code, not by hand; see the README")
		return 0
	}
	line := name
	for _, w := range windows {
		line += fmt.Sprintf(" · %s %d%%", output.WindowName(w.Minutes), int(w.Used))
	}
	fmt.Fprintln(stdout, output.Sanitize(strings.TrimPrefix(line, " · ")))
	if len(windows) == 0 {
		return 0
	}
	if err := recordLimits(windows, now); err != nil {
		fmt.Fprintln(stderr, "kiu statusline:", output.Sanitize(err.Error()))
	}
	return 0
}

func recordLimits(windows []model.AIWindow, now time.Time) error {
	home, err := agentDir("CLAUDE_CONFIG_DIR", ".claude")
	if err != nil {
		return err
	}
	dir, err := agents.LimitsDir()
	if err != nil {
		return err
	}
	store, err := agents.Open(dir, true)
	if err != nil {
		return err
	}
	defer store.Close()
	return store.SaveLimits(home, windows, now)
}

// hook records one agent event. It always exits 0 and prints nothing on stdout,
// so it can never change what the agent does; problems go to stderr.
func hook(args []string, stdin io.Reader, stderr io.Writer, now time.Time) int {
	if err := recordHook(args, stdin, now); err != nil {
		fmt.Fprintln(stderr, "kiu hook:", output.Sanitize(err.Error())) // one line
	}
	return 0
}

func recordHook(args []string, stdin io.Reader, now time.Time) error {
	if len(args) == 0 || (args[0] != "claude" && args[0] != "codex") {
		return errors.New("usage: kiu hook claude|codex [codex-notify-json]")
	}
	agent := args[0]
	var ev agents.Event
	var ok bool
	if agent == "codex" && len(args) > 1 {
		// Codex notify appends its JSON payload as the last argument.
		arg := args[len(args)-1]
		if len(arg) > maxHookInput {
			return errors.New("input too large; ignored")
		}
		ev, ok = agents.ParseCodexNotify(arg)
	} else {
		data, err := io.ReadAll(io.LimitReader(stdin, maxHookInput+1))
		if err != nil {
			return err
		}
		if len(data) > maxHookInput {
			return errors.New("input too large; ignored")
		}
		ev, ok = agents.ParseHook(agent, data)
	}
	if !ok {
		return nil // an event kiu does not track
	}
	dir, err := agents.DefaultDir()
	if err != nil {
		return err
	}
	store, err := agents.Open(dir, true)
	if err != nil {
		return err
	}
	defer store.Close()
	if ev.Prompt {
		ev.PID = desktop.AgentPID()
	}
	return store.Apply(ev, now)
}

func hookSettings(bin string) string {
	group := func(agent string, matcher bool) string {
		cmd, _ := json.Marshal(shellQuote(bin) + " hook " + agent)
		m := ""
		if matcher {
			m = `"matcher": "*", `
		}
		return `[{ ` + m + `"hooks": [{ "type": "command", "command": ` + string(cmd) + ` }] }]`
	}
	line, _ := json.Marshal(shellQuote(bin) + " statusline")
	hooks := func(agent string, events []string, more string) string {
		var lines []string
		for _, e := range events {
			lines = append(lines, fmt.Sprintf("    %-21s %s", `"`+e+`":`, group(agent, e == "PermissionRequest")))
		}
		return "{\n  \"hooks\": {\n" + strings.Join(lines, ",\n") + "\n  }" + more + "\n}\n"
	}
	notify, _ := json.Marshal([]string{bin, "hook", "codex"})
	return "# Claude Code: merge into ~/.claude/settings.json\n" +
		hooks("claude", claudeEvents, ",\n  \"statusLine\": { \"type\": \"command\", \"command\": "+string(line)+" }") +
		"\n# Codex: add to ~/.codex/config.toml (finished turns)\n" +
		"notify = " + string(notify) + "\n" +
		"\n# Codex: merge into ~/.codex/hooks.json, then approve the hooks in Codex with /hooks\n" +
		hooks("codex", codexEvents, "") +
		"\n# kiu only records the state of each session; it never answers for you.\n"
}

// shellQuote quotes a path for the shell the hook command runs in.
func shellQuote(p string) string {
	if strings.Trim(p, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._-+") == "" {
		return p
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}
