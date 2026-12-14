// Command kiu shows what is waiting on you: pull requests and their approval
// state, GitHub Actions runs, self-hosted runners and deploys.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/1801-DevTeam/kiucli/internal/config"
	"github.com/1801-DevTeam/kiucli/internal/gh"
	"github.com/1801-DevTeam/kiucli/internal/github"
	"github.com/1801-DevTeam/kiucli/internal/output"
)

// callTimeout bounds every gh call.
const callTimeout = 30 * time.Second

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, gh.OSExecutor{}))
}

func run(args []string, stdout, stderr io.Writer, exec gh.Executor) int {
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
	client := gh.New(exec, callTimeout)
	if err := client.Check(ctx); err != nil {
		fmt.Fprintln(stderr, "kiu:", err)
		if errors.Is(err, gh.ErrMissing) {
			return 3
		}
		return 4
	}
	snap := github.NewFetcher(client, cfg, nil).Refresh(ctx)
	if *asJSON {
		err = output.JSON(stdout, snap)
	} else {
		err = output.Text(stdout, snap)
	}
	if err != nil {
		fmt.Fprintln(stderr, "kiu:", err)
		return 1
	}
	return 0
}
