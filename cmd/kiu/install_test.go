package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/1801-DevTeam/kiu/internal/model"
)

// install runs `kiu hook install` in a throwaway home.
func install(t *testing.T, answer string) (code int, out string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code = run([]string{"hook", "install"}, strings.NewReader(answer), &stdout, &stderr, noGH{})
	return code, stdout.String() + stderr.String()
}

func tempHome(t *testing.T) (claude, codex string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	claude, codex = filepath.Join(home, ".claude"), filepath.Join(home, ".codex")
	for _, d := range []string{claude, codex} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(claude, "settings.json"), filepath.Join(codex, "hooks.json")
}

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o640); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const userSettings = `{
    "model": "opus",
    "permissions": {"allow": ["Bash(a && b)"], "max": 12345678901234567890},
    "hooks": {
        "Stop": [
            { "hooks": [{ "type": "command", "command": "say <done> & exit" }] }
        ],
        "PreToolUse": []
    },
    "zeta": "é"
}
`

func TestInstallAddsOnlyWhatIsMissing(t *testing.T) {
	claude, codex := tempHome(t)
	put(t, claude, userSettings)
	code, out := install(t, "y\n")
	if code != 0 || !strings.Contains(out, "+ add            Stop: ") || !strings.Contains(out, "/hooks") {
		t.Fatalf("code %d:\n%s", code, out)
	}
	got := get(t, claude)
	// Without the added text, the user's file is there byte for byte and in order.
	rest := got
	for _, line := range strings.SplitAfter(userSettings, "\n") {
		line = strings.TrimRight(line, "\n")
		i := strings.Index(rest, strings.TrimRight(line, "]}"))
		if i < 0 {
			t.Fatalf("line lost: %q in\n%s", line, got)
		}
		rest = rest[i:]
	}
	var v struct {
		Hooks map[string][]map[string]any
	}
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Fatal(err)
	}
	for _, e := range claudeEvents {
		if want := map[bool]int{true: 2, false: 1}[e == "Stop"]; len(v.Hooks[e]) != want {
			t.Errorf("%s has %d groups, want %d", e, len(v.Hooks[e]), want)
		}
	}
	// kiu runs before the question tool only, never before every tool call.
	if g := v.Hooks["PreToolUse"]; len(g) != 1 || g[0]["matcher"] != "AskUserQuestion" {
		t.Errorf("PreToolUse = %v", g)
	}
	if fi, _ := os.Stat(claude); fi.Mode().Perm() != 0o640 {
		t.Errorf("mode changed to %v", fi.Mode())
	}
	backups, _ := filepath.Glob(claude + ".kiu-backup-*")
	if len(backups) != 1 || get(t, backups[0]) != userSettings {
		t.Errorf("backup = %v", backups)
	}
	before, _ := os.Stat(claude)
	if saved, _ := os.Stat(backups[0]); saved.Sys().(*syscall.Stat_t).Gid != before.Sys().(*syscall.Stat_t).Gid || saved.Mode() != before.Mode() {
		t.Error("backup has other permissions")
	}
	if fi, _ := os.Stat(codex); fi == nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("new Codex file = %v", fi)
	}

	// Again: nothing to add, nothing written.
	codexBefore := get(t, codex)
	code, out = install(t, "y\n")
	if code != 0 || !strings.Contains(out, "Nothing to add.") || get(t, claude) != got || get(t, codex) != codexBefore {
		t.Errorf("second run, code %d:\n%s", code, out)
	}
}

func TestInstallNeedsAYes(t *testing.T) {
	for _, answer := range []string{"", "\n", "n\n", "yellow\n"} {
		claude, codex := tempHome(t)
		put(t, claude, userSettings)
		if code, out := install(t, answer); code != 0 || !strings.Contains(out, "Nothing was changed.") {
			t.Errorf("%q: code %d:\n%s", answer, code, out)
		}
		if get(t, claude) != userSettings {
			t.Errorf("%q: file changed", answer)
		}
		if _, err := os.Stat(codex); err == nil {
			t.Errorf("%q: Codex file created", answer)
		}
	}
}

func TestInstallStopsOnFilesItCannotEdit(t *testing.T) {
	for _, bad := range []string{"", "{", "// note\n{}", "[]", `"x"`, `{"hooks": []}`, `{"hooks": null}`, `{"hooks": {"Stop": {}}}`,
		`{"hooks": {}, "hooks": {}}`, `{} {}`} {
		claude, codex := tempHome(t)
		put(t, codex, bad) // the second file: the first must not be written either
		put(t, claude, "{}")
		code, out := install(t, "y\n")
		if code != 1 || get(t, codex) != bad || get(t, claude) != "{}" {
			t.Errorf("%q: code %d:\n%s", bad, code, out)
		}
		if all, _ := filepath.Glob(claude + ".*"); len(all) != 0 {
			t.Errorf("%q: left %v", bad, all)
		}
	}
}

func TestInstallRecognisesKiuAtAnotherPath(t *testing.T) {
	for _, cmd := range []string{"~/bin/kiu hook claude", "kiu hook claude", "'/a b/kiu' hook claude", `"$HOME/bin/kiu" hook claude`, "/x/kiu hook claude || true", `echo "a # b"; /x/kiu hook claude`, "/x/kiu 'hook' \"claude\""} {
		raw, _ := json.Marshal([]any{map[string]any{"hooks": []any{map[string]any{"command": cmd}}}})
		if kiuCommand(raw, "claude", "/b/kiu hook claude") != cmd {
			t.Errorf("not recognised: %s", cmd)
		}
	}
	if kiuCommand([]byte(`[{"hooks":[{"command":"/x/kiu","args":["hook","claude"]}]}]`), "claude", "") == "" {
		t.Error("exec form not recognised")
	}
	for _, cmd := range []string{"mykiu hook claude", "kiu hook codex", "kiu hook claudette", "kiu --once", " # kiu hook claude", "true\n# /x/kiu hook claude"} {
		raw, _ := json.Marshal([]any{map[string]any{"hooks": []any{map[string]any{"command": cmd}}}})
		if kiuCommand(raw, "claude", "/b/kiu hook claude") != "" {
			t.Errorf("wrongly recognised: %s", cmd)
		}
	}
}

func TestAddHooksKeepsLayoutAndMeaning(t *testing.T) {
	for _, in := range []string{"{}", "{}\n", "{\n}\n", `{"a":1}`, "{\n\t\"a\": [1, 2]\n}", `{"hooks":{}}`, "{\n  \"hooks\": {\n  }\n}", "{\n  \"hooks\": {\"Stop\": []}\n}", userSettings, "\r\n{\r\n  \"a\": 1\r\n}\r\n"} {
		out, added, _, err := addHooks([]byte(in), "claude", "/b/kiu", claudeEvents)
		if err != nil || len(added) != len(claudeEvents) {
			t.Errorf("%q: %v %v", in, added, err)
			continue
		}
		var before, after map[string]any
		json.Unmarshal([]byte(in), &before)
		json.Unmarshal(out, &after)
		delete(before, "hooks")
		delete(after, "hooks")
		if !reflect.DeepEqual(before, after) {
			t.Errorf("%q: other settings changed:\n%s", in, out)
		}
		if again, more, _, err := addHooks(out, "claude", "/elsewhere/kiu", claudeEvents); err != nil || len(more) != 0 || !bytes.Equal(again, out) {
			t.Errorf("%q: not idempotent: %v %v", in, more, err)
		}
	}
	want := `{
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "command": "/b/kiu hook codex",
            "type": "command"
          }
        ]
      }
    ]
  }
}
`
	if out, _, _, _ := addHooks([]byte("{}\n"), "codex", "/b/kiu", []string{"Stop"}); string(out) != want {
		t.Errorf("got\n%s", out)
	}
}

func TestInstallNeverTouchesCodexConfig(t *testing.T) {
	for config, inline := range map[string]bool{
		"notify = [\"mine\"]\n[features]\nhooks = true\n":     false,
		"[hooks.state.\"a:b\"]\ntrusted_hash = \"x\"\n":       false,
		"[[hooks.Stop]]\n[[hooks.Stop.hooks]]\ncommand='x'\n": true,
		"[hooks]\n":               true,
		"hooks = { Stop = [] }\n": true,
	} {
		_, codex := tempHome(t)
		path := filepath.Join(filepath.Dir(codex), "config.toml")
		put(t, path, config)
		code, out := install(t, "y\n")
		if code != 0 || get(t, path) != config {
			t.Errorf("%q: code %d:\n%s", config, code, out)
		}
		if _, err := os.Stat(codex); (err != nil) != inline {
			t.Errorf("%q: hooks.json: %v\n%s", config, err, out)
		}
	}
}

func TestInstallKeepsALinkAndHonoursTheAgentVariables(t *testing.T) {
	tempHome(t)
	dir, dotfiles := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	real := filepath.Join(dotfiles, "claude.json")
	put(t, real, "{}")
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if code, out := install(t, "yes\n"); code != 0 {
		t.Fatal(out)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 || !strings.Contains(get(t, real), "hook claude") {
		t.Error("the link must stay and its target must be edited")
	}
}

func TestInstallRefusesAFileChangedMeanwhile(t *testing.T) {
	claude, _ := tempHome(t)
	put(t, claude, "{}")
	x := &target{agent: "claude", path: claude, events: claudeEvents}
	if err := x.plan("/b/kiu"); err != nil {
		t.Fatal(err)
	}
	put(t, claude, `{"new": 1}`)
	if _, err := x.write(time.Now(), true); err == nil || get(t, claude) != `{"new": 1}` {
		t.Errorf("err = %v, file %s", err, get(t, claude))
	}
}

func TestStablePath(t *testing.T) {
	prefix := t.TempDir()
	exe := filepath.Join(prefix, "Cellar/kiu/0.2.0/bin/kiu")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	put(t, exe, "")
	if got := stablePath(exe); got != exe {
		t.Errorf("no link: %s", got)
	}
	os.MkdirAll(filepath.Join(prefix, "opt"), 0o755)
	os.Symlink(filepath.Join(prefix, "Cellar/kiu/0.2.0"), filepath.Join(prefix, "opt/kiu"))
	if got := stablePath(exe); got != filepath.Join(prefix, "opt/kiu/bin/kiu") {
		t.Errorf("opt: %s", got)
	}
	os.MkdirAll(filepath.Join(prefix, "bin"), 0o755)
	os.Symlink(exe, filepath.Join(prefix, "bin/kiu"))
	if got := stablePath(exe); got != filepath.Join(prefix, "bin/kiu") {
		t.Errorf("bin: %s", got)
	}
	if got := stablePath("/home/me/bin/kiu"); got != "/home/me/bin/kiu" {
		t.Errorf("plain: %s", got)
	}
}

func TestInstalledHooks(t *testing.T) {
	claude, codex := tempHome(t)
	if installedHooks() != model.HooksNone {
		t.Error("no settings: none")
	}
	put(t, claude, "{broken")
	put(t, codex, `{"hooks":{"Stop":[{"hooks":[{"command":"other"}]}]}}`)
	if installedHooks() != model.HooksNone {
		t.Error("no kiu hook: none")
	}
	data, _, _, err := addHooks([]byte("{}"), "claude", "/b/kiu", claudeEvents)
	if err != nil {
		t.Fatal(err)
	}
	put(t, claude, string(data))
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if _, h, msg := readAgents(time.Now(), time.Hour); h != model.HooksInstalled || msg != "" {
		t.Errorf("after the install: %d %q", h, msg)
	}
}

// The status line is added only where there is none, and records the limits.
func TestStatusLine(t *testing.T) {
	claude, _ := tempHome(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	put(t, claude, userSettings)
	install(t, "y\n")
	var v struct {
		StatusLine struct{ Type, Command string }
	}
	if err := json.Unmarshal([]byte(get(t, claude)), &v); err != nil || v.StatusLine.Type != "command" || !strings.HasSuffix(v.StatusLine.Command, " statusline") {
		t.Errorf("%+v %v", v, err)
	}
	mine := `{"statusLine": {"type": "command", "command": "mine.sh"}}`
	put(t, claude, mine)
	if _, out := install(t, "y\n"); !strings.Contains(out, "your own status line") || !strings.Contains(get(t, claude), "mine.sh") || strings.Contains(get(t, claude), " statusline") {
		t.Errorf("own status line touched:\n%s\n%s", out, get(t, claude))
	}

	var stdout, stderr bytes.Buffer
	in := `{"model":{"display_name":"Opus"},"rate_limits":{"seven_day":{"used_percentage":30,"resets_at":4000000000}}}`
	if code := run([]string{"statusline"}, strings.NewReader(in), &stdout, &stderr, noGH{}); code != 0 || stdout.String() != "Opus · week 30%\n" || stderr.Len() != 0 {
		t.Errorf("code %d, %q, %q", code, stdout.String(), stderr.String())
	}
	if l := readLimits(); len(l) != 1 || l[0].Name != "Claude" || l[0].Windows[0].Used != 30 {
		t.Errorf("recorded %+v", l)
	}
}
