package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/1801-DevTeam/kiu/internal/model"
	"github.com/1801-DevTeam/kiu/internal/output"
)

var (
	claudeEvents = []string{"Notification", "PermissionRequest", "PreToolUse", "PostToolUse", "PostToolUseFailure", "UserPromptSubmit", "Stop", "SessionEnd"}
	codexEvents  = []string{"PermissionRequest", "PostToolUse", "UserPromptSubmit", "Stop", "SessionEnd"}
)

// matcher is the tool matcher of a hook group: every tool for permissions, only
// the question tool before a tool runs (kiu must not run before every call).
func matcher(event string) string {
	switch event {
	case "PermissionRequest":
		return "*"
	case "PreToolUse":
		return "AskUserQuestion"
	}
	return ""
}

// target is one agent's settings file.
type target struct {
	agent, title, path string
	events             []string
	old, new           []byte // old is nil when the file does not exist yet
	added, present     []string
	note               string // what kiu leaves to the user
}

// hookInstall adds the missing kiu hooks to the Claude Code and Codex settings
// after showing them and asking, or only prints them with --print.
func hookInstall(args []string, stdin io.Reader, stdout, stderr io.Writer, now time.Time) int {
	bin := stableBinary()
	if len(args) == 1 && args[0] == "--print" {
		fmt.Fprint(stdout, hookSettings(bin))
		return 0
	}
	if len(args) != 0 {
		fmt.Fprintln(stderr, "usage: kiu hook install [--print]\nWithout --print, kiu shows what it would add and asks before writing.")
		return 2
	}
	if err := installHooks(bin, stdin, stdout, now); err != nil {
		fmt.Fprintln(stderr, "kiu hook install:", output.Sanitize(err.Error()))
		return 1
	}
	return 0
}

func installHooks(bin string, stdin io.Reader, stdout io.Writer, now time.Time) error {
	claudeDir, err := agentDir("CLAUDE_CONFIG_DIR", ".claude")
	if err != nil {
		return err
	}
	codexDir, err := agentDir("CODEX_HOME", ".codex")
	if err != nil {
		return err
	}
	var todo []*target
	found, codexChanged := false, false
	for _, t := range []*target{
		{agent: "claude", title: "Claude Code", path: filepath.Join(claudeDir, "settings.json"), events: claudeEvents},
		{agent: "codex", title: "Codex", path: filepath.Join(codexDir, "hooks.json"), events: codexEvents},
	} {
		if fi, err := os.Stat(filepath.Dir(t.path)); errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(stdout, "%s: not found (no %s), skipped.\n\n", t.title, show(filepath.Dir(t.path)))
			continue
		} else if err != nil {
			return err
		} else if !fi.IsDir() {
			return fmt.Errorf("%s is not a directory", filepath.Dir(t.path))
		}
		found = true
		if t.agent == "codex" {
			inline, err := codexInlineHooks(filepath.Join(codexDir, "config.toml"))
			if err != nil {
				return err
			}
			if inline {
				fmt.Fprintf(stdout, "Codex: your hooks are in %s, which kiu does not edit.\nAdd the Codex hooks there by hand; \"kiu hook install --print\" shows them.\n\n",
					show(filepath.Join(codexDir, "config.toml")))
				continue
			}
		}
		if err := t.plan(bin); err != nil { // nothing has been written yet
			return fmt.Errorf("%s: %w; nothing was changed", t.path, err)
		}
		fmt.Fprintf(stdout, "%s: %s\n", t.title, show(t.path))
		for _, p := range t.present {
			fmt.Fprintln(stdout, "    already there  "+output.Sanitize(p))
		}
		for _, a := range t.added {
			fmt.Fprintln(stdout, "  + add            "+output.Sanitize(a))
		}
		if t.note != "" {
			fmt.Fprintln(stdout, "    note: "+t.note)
		}
		fmt.Fprintln(stdout)
		if len(t.added) > 0 {
			todo = append(todo, t)
			codexChanged = codexChanged || t.agent == "codex"
		}
	}
	if !found {
		return errors.New("neither Claude Code nor Codex settings were found; start one of them once, then run this again")
	}
	if len(todo) == 0 {
		fmt.Fprintln(stdout, "Nothing to add.")
		return nil
	}
	fmt.Fprint(stdout, "Only the lines marked + are added; everything else stays as it is.\nExisting files are backed up first. Continue? [y/N] ")
	answer, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
		fmt.Fprintln(stdout, "\nNothing was changed.")
		return nil
	}
	for _, t := range todo {
		backup, err := t.write(now, true)
		if err != nil {
			return fmt.Errorf("%s: %w", t.path, err)
		}
		fmt.Fprintf(stdout, "%s: hooks added.", t.title)
		if backup != "" {
			fmt.Fprintf(stdout, " Backup: %s", show(backup))
		}
		fmt.Fprintln(stdout)
	}
	fmt.Fprintln(stdout, "Restart open agent sessions, then run kiu.")
	if codexChanged {
		fmt.Fprintln(stdout, "Codex skips new hooks until you approve them: type /hooks in Codex.")
	}
	return nil
}

func show(path string) string { return output.Sanitize(path) }

// agentDir is the agent's settings directory: its own variable, or under home.
func agentDir(env, name string) (string, error) {
	if d := os.Getenv(env); d != "" {
		return filepath.Abs(d)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, name), nil
}

// Hooks written in config.toml. [hooks.state] holds Codex's own approvals and
// "hooks = true" is its feature switch: neither counts.
var inlineHooks = regexp.MustCompile(`(?m)^\s*(\[+\s*["']?hooks["']?\s*(\]|\.\s*["']?[A-Z])|["']?hooks["']?\s*(=\s*\{|\.\s*["']?[A-Z]))`)

func codexInlineHooks(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return inlineHooks.Match(data), err
}

// plan reads the file and prepares the new content.
func (t *target) plan(bin string) error {
	data, err := os.ReadFile(t.path)
	if errors.Is(err, fs.ErrNotExist) {
		if _, lerr := os.Lstat(t.path); lerr == nil {
			return errors.New("is a broken symbolic link")
		}
		data = []byte("{}\n")
	} else if err != nil {
		return err
	} else {
		t.old = data
	}
	t.new, t.added, t.present, err = addHooks(data, t.agent, bin, t.events)
	if err != nil || t.agent != "claude" {
		return err
	}
	return t.planStatusLine(shellQuote(bin) + " statusline")
}

// planStatusLine adds the status line that records the limits, unless the user
// has one: there can be only one, and theirs stays.
func (t *target) planStatusLine(command string) error {
	root, err := members(t.new, 0, len(t.new))
	if err != nil {
		return err
	}
	i := slices.IndexFunc(root, func(m member) bool { return m.key == "statusLine" })
	if i < 0 {
		t.new = insert(t.new, 0, len(t.new), root, "statusLine", map[string]any{"type": "command", "command": command})
		t.added = append(t.added, "statusLine: "+command+" (model and limits, under the prompt)")
		return nil
	}
	if strings.Contains(string(t.new[root[i].start:root[i].end]), "kiu statusline") {
		t.present = append(t.present, "statusLine: "+command)
		return nil
	}
	t.note = "you have your own status line, which stays. To see the Claude limits in kiu, pass its\n" +
		"    input to \"kiu statusline\" too: the README shows how."
	return nil
}

// write replaces the file atomically, after a backup when asked. It refuses when
// the file has changed since it was read. It returns the backup's path.
func (t *target) write(now time.Time, keepOld bool) (backup string, err error) {
	path, mode, gid := t.path, fs.FileMode(0o600), -1 // -1: leave the group alone
	if t.old != nil {
		if path, err = filepath.EvalSymlinks(t.path); err != nil { // keep a link a link
			return "", err
		}
		fi, err := os.Stat(path)
		if err != nil {
			return "", err
		}
		mode = fi.Mode().Perm()
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			gid = int(st.Gid)
		}
	}
	if err := t.unchanged(path); err != nil {
		return "", err
	}
	if t.old != nil && keepOld {
		backup = path + ".kiu-backup-" + now.Format("20060102-150405")
		if err := writeNew(backup, t.old, mode, gid); err != nil {
			return "", err
		}
	}
	tmp := path + ".kiu-tmp-" + fmt.Sprint(os.Getpid())
	if err := writeNew(tmp, t.new, mode, gid); err != nil {
		return "", err
	}
	err = t.unchanged(path) // again: saving the two files took time
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	return backup, nil
}

// unchanged reports whether path still holds what plan read.
func (t *target) unchanged(path string) error {
	if t.old == nil {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) { // not even a broken link
			return nil
		}
	} else if data, err := os.ReadFile(path); err == nil && bytes.Equal(data, t.old) {
		return nil
	}
	return errors.New("changed in the meantime; not written, try again")
}

// writeNew creates path, which must not exist, and syncs it to disk.
func writeNew(path string, data []byte, mode fs.FileMode, gid int) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = f.Chown(-1, gid) // before the mode: nobody new may read it
	if err == nil {
		err = f.Chmod(mode) // whatever the umask
	}
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// stableBinary is the path to put in the hooks. A Homebrew binary lives in a
// versioned Cellar directory that the next upgrade deletes, so its fixed link
// is used instead.
func stableBinary() string {
	exe, err := os.Executable()
	if err != nil || !filepath.IsAbs(exe) {
		return "kiu"
	}
	return stablePath(exe)
}

func stablePath(exe string) string {
	prefix, _, ok := strings.Cut(exe, "/Cellar/kiu/")
	if !ok {
		return exe
	}
	self, err := os.Stat(exe)
	if err != nil {
		return exe
	}
	for _, p := range []string{prefix + "/bin/kiu", prefix + "/opt/kiu/bin/kiu"} {
		if fi, err := os.Stat(p); err == nil && os.SameFile(fi, self) {
			return p
		}
	}
	return exe
}

// installedHooks looks for a kiu hook in the agents' settings. It only reads, and
// what it cannot read counts as not installed.
func installedHooks() model.Hooks {
	for _, t := range []struct{ env, dir, file, agent string }{
		{"CLAUDE_CONFIG_DIR", ".claude", "settings.json", "claude"},
		{"CODEX_HOME", ".codex", "hooks.json", "codex"},
	} {
		dir, err := agentDir(t.env, t.dir)
		if err != nil {
			continue
		}
		data, _ := os.ReadFile(filepath.Join(dir, t.file))
		var v struct{ Hooks map[string]json.RawMessage }
		json.Unmarshal(data, &v)
		for _, raw := range v.Hooks {
			if kiuCommand(raw, t.agent, "") != "" {
				return model.HooksInstalled
			}
		}
	}
	return model.HooksNone
}

// addHooks returns data with a kiu hook for every event that has none. Text is
// only ever inserted: the user's own bytes, order and indentation stay.
func addHooks(data []byte, agent, bin string, events []string) (out []byte, added, present []string, err error) {
	if !json.Valid(data) {
		return nil, nil, nil, errors.New("is not valid JSON")
	}
	command := shellQuote(bin) + " hook " + agent
	out = data
	for _, event := range events {
		start, end := 0, len(out)
		root, err := members(out, start, end)
		if err != nil {
			return nil, nil, nil, err
		}
		group := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": command}}}
		if m := matcher(event); m != "" {
			group["matcher"] = m
		}
		hooks := slices.IndexFunc(root, func(m member) bool { return m.key == "hooks" })
		if hooks < 0 {
			out = insert(out, start, end, root, "hooks", map[string]any{event: []any{group}})
			added = append(added, event+": "+command)
			continue
		}
		h := root[hooks]
		byEvent, err := members(out, h.start, h.end)
		if err != nil {
			return nil, nil, nil, fmt.Errorf(`"hooks": %w`, err)
		}
		i := slices.IndexFunc(byEvent, func(m member) bool { return m.key == event })
		if i < 0 {
			out = insert(out, h.start, h.end, byEvent, event, []any{group})
			added = append(added, event+": "+command)
			continue
		}
		e := byEvent[i]
		groups, err := members(out, e.start, e.end)
		if err != nil || out[e.start] != '[' {
			return nil, nil, nil, fmt.Errorf(`"hooks.%s" is not a list`, event)
		}
		if cmd := kiuCommand(out[e.start:e.end], agent, command); cmd != "" {
			present = append(present, event+": "+cmd)
			continue
		}
		out = insert(out, e.start, e.end, groups, "", group)
		added = append(added, event+": "+command)
	}
	if !json.Valid(out) { // never write what the agent could not read
		return nil, nil, nil, errors.New("could not be edited safely")
	}
	return out, added, present, nil
}

// shortcut: only whole-line comments. A command that merely mentions kiu counts as
// present, and the user sees it in the list; telling them apart needs a shell parser.
var shellComment = regexp.MustCompile(`(?m)^\s*#.*$`)

// kiuCommand returns the kiu command already in an event's groups, whatever the
// path of its binary, or "". own is the command to add: it counts even when the
// binary has another name.
func kiuCommand(raw []byte, agent, own string) string {
	var groups []struct {
		Hooks []struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"hooks"`
	}
	json.Unmarshal(raw, &groups) // what does not fit is not a kiu hook
	re := regexp.MustCompile(`(^|[/\s'"])kiu['"]?\s+['"]?hook['"]?\s+['"]?` + agent + `['"]?($|[\s;&|<>)])`)
	for _, g := range groups {
		for _, h := range g.Hooks {
			if cmd := strings.Join(append([]string{h.Command}, h.Args...), " "); cmd == own || re.MatchString(shellComment.ReplaceAllString(cmd, "")) {
				return cmd
			}
		}
	}
	return ""
}

// member is one value of a JSON object or array, by position in the text.
type member struct {
	key               string // "" in an array
	first, start, end int    // first: start of the key, or of the value in an array
}

// members lists what is inside the object or array at data[start:end].
func members(data []byte, start, end int) ([]member, error) {
	d := json.NewDecoder(bytes.NewReader(data[start:end]))
	tok, err := d.Token()
	if err != nil {
		return nil, err
	}
	open, ok := tok.(json.Delim)
	if !ok {
		return nil, errors.New("is not a JSON object")
	}
	var out []member
	for d.More() {
		m := member{first: -1}
		if open == '{' {
			at := int(d.InputOffset())
			k, err := d.Token()
			if err != nil {
				return nil, err
			}
			m.key = k.(string)
			m.first = start + at + bytes.IndexByte(data[start+at:end], '"')
			if slices.ContainsFunc(out, func(o member) bool { return o.key == m.key }) {
				return nil, fmt.Errorf("has the key %q twice", m.key)
			}
		}
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return nil, err
		}
		m.end = start + int(d.InputOffset())
		m.start = m.end - len(raw)
		if m.first < 0 {
			m.first = m.start
		}
		out = append(out, m)
	}
	return out, nil
}

// insert adds a value at the end of the object or array at data[start:end],
// indented like its last member.
func insert(data []byte, start, end int, in []member, key string, value any) []byte {
	var at int
	var before, after, indent string
	if len(in) > 0 {
		last := in[len(in)-1]
		at = last.end
		gap := string(data[:last.first])
		gap = gap[len(strings.TrimRight(gap, " \t\r\n")):]
		before, indent = ","+gap, gap[strings.LastIndexByte(gap, '\n')+1:]
		if !strings.Contains(gap, "\n") {
			indent = "" // written on one line: so is the addition
			return splice(data, at, before+item(key, value, "", ""))
		}
	} else {
		at = start + bytes.IndexAny(data[start:end], "{[") + 1
		line := string(data[bytes.LastIndexByte(data[:at], '\n')+1 : at])
		outer := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		indent = outer + "  "
		before = "\n" + indent
		if rest := bytes.TrimLeft(data[at:end], " \t\r"); len(rest) > 0 && rest[0] != '\n' {
			after = "\n" + outer
		}
	}
	return splice(data, at, before+item(key, value, indent, "  ")+after)
}

func splice(data []byte, at int, s string) []byte {
	return slices.Concat(data[:at], []byte(s), data[at:])
}

// item renders `"key": value`, or only the value without a key.
func item(key string, value any, prefix, step string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if step != "" {
		e.SetIndent(prefix, step)
	}
	e.Encode(value) // plain maps, lists and strings: cannot fail
	s := strings.TrimSpace(b.String())
	if key != "" {
		s = `"` + key + `": ` + s
	}
	return s
}
