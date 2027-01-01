package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/1801-DevTeam/kiu/internal/leftovers"
	"github.com/1801-DevTeam/kiu/internal/model"
)

// readLeftovers counts what tests left running, for the screen and the snapshot.
func readLeftovers() model.Leftovers {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	items, err := leftovers.Scan(ctx)
	if err != nil {
		return model.Leftovers{}
	}
	s := leftovers.Sum(items)
	return model.Leftovers{Count: s.Count, CPU: s.CPU, MemMB: s.MemMB}
}

// leftoversCmd lists the leftovers: plain text to read or to paste to an agent, or JSON.
// It only reports: it closes nothing.
func leftoversCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("kiu leftovers", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the leftovers as JSON")
	fs.Usage = func() {
		fmt.Fprint(stderr, "usage: kiu leftovers [--json]\n\nLists what tests left running: hidden browsers, tmux servers of tests nobody is\nattached to, programs whose parent is gone working in a temporary folder. It\nonly reports; it closes nothing.\n")
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "kiu leftovers: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	items, err := leftovers.Scan(ctx)
	if err != nil {
		fmt.Fprintln(stderr, "kiu leftovers:", err)
		return 1
	}
	if *asJSON {
		if items == nil {
			items = []leftovers.Item{}
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		s := leftovers.Sum(items)
		if err := enc.Encode(map[string]any{"count": s.Count, "cpu": s.CPU, "memory_mb": s.MemMB, "leftovers": items}); err != nil {
			fmt.Fprintln(stderr, "kiu leftovers:", err)
			return 1
		}
		return 0
	}
	if len(items) == 0 {
		fmt.Fprintln(stdout, "no leftovers")
		return 0
	}
	fmt.Fprintln(stdout, leftovers.Sum(items).Text())
	for _, it := range items {
		fmt.Fprintln(stdout, it.Line())
	}
	return 0
}
