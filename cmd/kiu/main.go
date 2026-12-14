// Command kiu shows what is waiting on you: AI agent sessions, pull requests and
// their approval state, GitHub Actions runs, self-hosted runners and deploys.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/1801-DevTeam/kiucli/internal/agents"
	"github.com/1801-DevTeam/kiucli/internal/config"
	"github.com/1801-DevTeam/kiucli/internal/gh"
	"github.com/1801-DevTeam/kiucli/internal/github"
	"github.com/1801-DevTeam/kiucli/internal/model"
	"github.com/1801-DevTeam/kiucli/internal/output"
)

// callTimeout bounds every gh call.
const callTimeout = 30 * time.Second

// maxHookInput is the largest hook event kiu reads.
const maxHookInput = 1 << 20

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, gh.OSExecutor{}))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, exec gh.Executor) int {
	if len(args) > 0 && args[0] == "hook" {
		return hook(args[1:], stdin, stderr, time.Now())
	}
	fs := flag.NewFlagSet("kiu", flag.ContinueOnError)
	fs.SetOutput(stderr)
	once := fs.Bool("once", false, "print one plain-text snapshot and exit")
	asJSON := fs.Bool("json", false, "print one snapshot as JSON and exit")
	cfgPath := fs.String("config", "", "config file (default $XDG_CONFIG_HOME/kiu/config.toml)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "kiu: unexpected argument %q\n", fs.Arg(0))
		return 2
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

	if !*once && !*asJSON {
		fmt.Fprintln(stderr, "kiu: the live screen is not available yet; use --once or --json")
		return 2
	}

	ctx := context.Background()
	code := 0
	client := gh.New(exec, callTimeout)
	var snap model.Snapshot
	if err := client.Check(ctx); err != nil {
		// Agents do not need gh: show them with the GitHub error.
		snap = model.Snapshot{GeneratedAt: time.Now(), GitHubError: err.Error(),
			Owners: []model.Owner{}, Repos: []model.Repo{}, Runners: []model.Runners{}}
		fmt.Fprintln(stderr, "kiu:", err)
		code = 4
		if errors.Is(err, gh.ErrMissing) {
			code = 3
		}
	} else {
		snap = github.NewFetcher(client, cfg, nil).Refresh(ctx)
	}
	snap.Agents, snap.AgentsError = readAgents(snap.GeneratedAt, cfg.StaleAfter)

	if *asJSON {
		err = output.JSON(stdout, snap)
	} else {
		err = output.Text(stdout, snap)
	}
	if err != nil {
		fmt.Fprintln(stderr, "kiu:", err)
		return 1
	}
	return code
}

// readAgents lists the recorded agent sessions. A missing directory means none.
func readAgents(now time.Time, staleAfter time.Duration) ([]model.Agent, string) {
	out := []model.Agent{}
	dir, err := agents.DefaultDir()
	if err != nil {
		return out, err.Error()
	}
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return out, ""
	}
	store, err := agents.Open(dir, false)
	if err != nil {
		return out, err.Error()
	}
	defer store.Close()
	list, err := store.List(now, staleAfter)
	if err != nil {
		return out, err.Error()
	}
	for _, s := range list {
		project := ""
		if s.CWD != "" {
			project = filepath.Base(s.CWD)
		}
		out = append(out, model.Agent{Agent: s.Agent, Project: project, State: string(s.State),
			Text: agents.Text(s.State, s.Tool), UpdatedAt: s.UpdatedAt, Stale: s.Stale})
	}
	return out, ""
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
	return store.Apply(ev, now)
}
