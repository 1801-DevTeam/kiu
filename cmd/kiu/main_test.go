package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

type noGH struct{ loggedOut bool }

func (n noGH) LookPath(string) (string, error) {
	if n.loggedOut {
		return "/usr/bin/gh", nil
	}
	return "", errors.New("not found")
}

func (noGH) Run(context.Context, string, []string, []string) ([]byte, []byte, error) {
	return nil, nil, errors.New("exit status 1")
}

func TestRunExitCodes(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "none.toml")
	cases := []struct {
		args   []string
		exec   noGH
		code   int
		stderr string
	}{
		{[]string{"--once", "--config", cfg}, noGH{}, 3, "not found on PATH"},
		{[]string{"--json", "--config", cfg}, noGH{loggedOut: true}, 4, "not logged in"},
		{[]string{"--config", cfg}, noGH{}, 2, "use --once or --json"},
		{[]string{"--once", "extra"}, noGH{}, 2, "unexpected argument"},
		{[]string{"--nope"}, noGH{}, 2, "flag provided but not defined"},
	}
	for _, c := range cases {
		var out, errb bytes.Buffer
		if code := run(c.args, &out, &errb, c.exec); code != c.code || !strings.Contains(errb.String(), c.stderr) {
			t.Errorf("%v: code %d, stderr %q", c.args, code, errb.String())
		}
	}
}
