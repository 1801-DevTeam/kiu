package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)

const secret = "SECRET-PROMPT-TEXT"

func TestParseHook(t *testing.T) {
	cases := []struct {
		name  string
		json  string
		ok    bool
		state State
		tool  string
		rm    bool
	}{
		{"permission prompt", `{"session_id":"s1","cwd":"/w/api","hook_event_name":"Notification","notification_type":"permission_prompt","message":"` + secret + `"}`, true, NeedsPermission, "", false},
		{"idle prompt", `{"session_id":"s1","hook_event_name":"Notification","notification_type":"idle_prompt","message":"` + secret + `"}`, false, "", "", false},
		{"other notification", `{"session_id":"s1","hook_event_name":"Notification","notification_type":"auth_success"}`, false, "", "", false},
		{"permission request", `{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"` + secret + `"}}`, true, NeedsPermission, "Bash", false},
		{"mcp tool", `{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"mcp__srv__do.it"}`, true, NeedsPermission, "mcp__srv__do.it", false},
		{"weird tool dropped", `{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"Bash\u001b[31m"}`, true, NeedsPermission, "", false},
		{"prompt submit", `{"session_id":"s1","hook_event_name":"UserPromptSubmit","prompt":"` + secret + `"}`, true, Working, "", false},
		{"stop", `{"session_id":"s1","hook_event_name":"Stop","last_assistant_message":"` + secret + `"}`, true, TurnFinished, "", false},
		{"session end", `{"session_id":"s1","hook_event_name":"SessionEnd","reason":"exit"}`, true, "", "", true},
		{"other tool before running", `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"Bash"}`, false, "", "", false},
		{"question", `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_input":{"questions":"` + secret + `"}}`, true, NeedsAnswer, "", false},
		{"question as permission", `{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"AskUserQuestion"}`, true, NeedsAnswer, "", false},
		{"mcp form", `{"session_id":"s1","hook_event_name":"Notification","notification_type":"elicitation_dialog","message":"` + secret + `"}`, true, NeedsAnswer, "", false},
		{"mcp link", `{"session_id":"s1","hook_event_name":"Notification","notification_type":"elicitation_url_dialog"}`, true, NeedsAnswer, "", false},
		{"background question", `{"session_id":"s1","hook_event_name":"Notification","notification_type":"agent_needs_input"}`, true, NeedsAnswer, "", false},
		{"stop with tasks", `{"session_id":"s1","hook_event_name":"Stop","background_tasks":[{"id":"b1","type":"shell","status":"running","description":"` + secret + `"}]}`, true, Background, "", false},
		{"stop with no tasks", `{"session_id":"s1","hook_event_name":"Stop","background_tasks":[]}`, true, TurnFinished, "", false},
		{"unknown event", `{"session_id":"s1","hook_event_name":"SubagentStop"}`, false, "", "", false},
		{"no session", `{"hook_event_name":"Stop"}`, false, "", "", false},
		{"not json", `nope`, false, "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev, ok := ParseHook("claude", []byte(c.json))
			if ok != c.ok || ev.State != c.state || ev.Tool != c.tool || ev.Remove != c.rm {
				t.Errorf("got %+v ok=%v", ev, ok)
			}
		})
	}
}

func TestParseCodexNotify(t *testing.T) {
	ev, ok := ParseCodexNotify(`{"type":"agent-turn-complete","thread-id":"t-1","turn-id":"9","cwd":"/w/web","input-messages":["` + secret + `"],"last-assistant-message":"` + secret + `"}`)
	if !ok || ev.Agent != "codex" || ev.SessionID != "t-1" || ev.State != TurnFinished || ev.CWD != "/w/web" {
		t.Errorf("got %+v ok=%v", ev, ok)
	}
	for _, bad := range []string{`{"type":"approval-requested","thread-id":"t"}`, `{"type":"agent-turn-complete"}`, `x`} {
		if _, ok := ParseCodexNotify(bad); ok {
			t.Errorf("%s accepted", bad)
		}
	}
}

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "kiu", "agents")
	s, err := Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, dir
}

func TestApplyStoresNoFreeText(t *testing.T) {
	s, dir := newStore(t)
	for _, j := range []string{
		`{"session_id":"s1","cwd":"/w/api","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"` + secret + `"},"transcript_path":"/tmp/` + secret + `"}`,
		`{"session_id":"s2","hook_event_name":"UserPromptSubmit","prompt":"` + secret + `"}`,
	} {
		ev, _ := ParseHook("claude", []byte(j))
		if err := s.Apply(ev, now); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("want 2 files, got %d", len(entries))
	}
	for _, e := range entries {
		data, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		if strings.Contains(string(data), secret) || strings.Contains(e.Name(), "s1") {
			t.Errorf("%s leaks agent text or the raw id: %s", e.Name(), data)
		}
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("leftover temporary file %s", e.Name())
		}
		fi, _ := e.Info()
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v", e.Name(), fi.Mode().Perm())
		}
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v", fi.Mode().Perm())
	}
}

func TestCodexNotifyAndHooksShareOneFile(t *testing.T) {
	s, dir := newStore(t)
	hookEv, _ := ParseHook("codex", []byte(`{"session_id":"thread-7","cwd":"/w/web","hook_event_name":"PermissionRequest","tool_name":"shell"}`))
	notifyEv, _ := ParseCodexNotify(`{"type":"agent-turn-complete","thread-id":"thread-7","cwd":"/w/web"}`)
	if err := s.Apply(hookEv, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(notifyEv, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	list, _ := s.List(now.Add(time.Minute), time.Hour)
	if len(list) != 1 || list[0].State != TurnFinished {
		t.Fatalf("want one session in turn_finished, got %+v", list)
	}
	end, _ := ParseHook("codex", []byte(`{"session_id":"thread-7","hook_event_name":"SessionEnd"}`))
	if err := s.Apply(end, now); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("SessionEnd must remove the file, %d left", len(entries))
	}
}

func TestOpenRefusesUnsafeDirectories(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	os.Mkdir(real, 0o700)
	link := filepath.Join(base, "link")
	os.Symlink(real, link)
	if _, err := Open(link, true); err == nil {
		t.Error("symlinked directory accepted")
	}
	wide := filepath.Join(base, "wide")
	os.Mkdir(wide, 0o700)
	os.Chmod(wide, 0o770)
	if _, err := Open(wide, false); err == nil {
		t.Error("group-writable directory accepted")
	}
	os.Chmod(wide, 0o702)
	if _, err := Open(wide, false); err == nil {
		t.Error("world-writable directory accepted")
	}
	file := filepath.Join(base, "file")
	os.WriteFile(file, nil, 0o600)
	if _, err := Open(file, true); err == nil {
		t.Error("regular file accepted as directory")
	}
	if entries, _ := os.ReadDir(real); len(entries) != 0 {
		t.Error("something was written through the symlink")
	}
}

func TestSymlinkedStateFileIsNeitherReadNorFollowed(t *testing.T) {
	s, dir := newStore(t)
	outside := filepath.Join(t.TempDir(), "victim.json")
	os.WriteFile(outside, []byte(`{"keep":true}`), 0o600)
	ev := Event{Agent: "claude", SessionID: "s1", State: Working}
	target := filepath.Join(dir, name(ev.Agent, ev.SessionID))
	if err := os.Symlink(outside, target); err != nil {
		t.Fatal(err)
	}
	// List skips the symlink and never deletes it or its target.
	if list, _ := s.List(now, time.Hour); len(list) != 0 {
		t.Errorf("symlink read as a session: %+v", list)
	}
	// SessionEnd refuses to remove a non-regular file.
	if err := s.Apply(Event{Agent: "claude", SessionID: "s1", Remove: true}, now); err == nil {
		t.Error("symlink removal should be refused")
	}
	// A new event replaces the link itself, never writes into the target.
	if err := s.Apply(ev, now); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(outside); string(data) != `{"keep":true}` {
		t.Errorf("target modified: %s", data)
	}
	if fi, _ := os.Lstat(target); fi.Mode()&os.ModeSymlink != 0 {
		t.Error("state file should now be a regular file")
	}
	if _, err := s.read(filepath.Base(target)); err != nil {
		t.Error(err)
	}
}

func TestStaleAndPrune(t *testing.T) {
	s, dir := newStore(t)
	apply := func(id string, st State, at time.Time) {
		if err := s.Apply(Event{Agent: "claude", SessionID: id, State: st, CWD: "/w/" + id}, at); err != nil {
			t.Fatal(err)
		}
	}
	apply("fresh", Working, now.Add(-time.Hour))
	apply("perm", NeedsPermission, now.Add(-2*time.Hour))
	apply("stale", TurnFinished, now.Add(-13*time.Hour))
	apply("old", TurnFinished, now.Add(-25*time.Hour))
	os.WriteFile(filepath.Join(dir, "deadbeefdeadbeefdeadbeefdeadbeef.json"), []byte("{broken"), 0o600)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("keep"), 0o600)

	list, err := s.List(now, 12*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, x := range list {
		got = append(got, filepath.Base(x.CWD)+map[bool]string{true: "(stale)", false: ""}[x.Stale])
	}
	if strings.Join(got, ",") != "perm,fresh,stale(stale)" {
		t.Errorf("order/stale = %v", got)
	}
	entries, _ := os.ReadDir(dir)
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(entries) != 4 || !strings.Contains(strings.Join(names, ","), "notes.txt") {
		t.Errorf("want 3 sessions plus notes.txt after pruning, got %v", names)
	}
}

func TestOversizedFileIgnored(t *testing.T) {
	s, dir := newStore(t)
	n := name("claude", "big")
	os.WriteFile(filepath.Join(dir, n), []byte(strings.Repeat(" ", maxFileSize+10)), 0o600)
	if list, _ := s.List(now, time.Hour); len(list) != 0 {
		t.Error("oversized file read")
	}
}

func TestDefaultDir(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/x/state")
	if d, _ := DefaultDir(); d != "/x/state/kiu/agents" {
		t.Errorf("got %s", d)
	}
	t.Setenv("XDG_STATE_HOME", "rel")
	if d, _ := DefaultDir(); !strings.HasSuffix(d, ".local/state/kiu/agents") {
		t.Errorf("relative XDG_STATE_HOME must be ignored, got %s", d)
	}
}

func TestParseCodexHooks(t *testing.T) {
	cases := map[string]State{
		`{"session_id":"t","hook_event_name":"PermissionRequest","tool_name":"shell","tool_input":{"command":"x"}}`: NeedsPermission,
		`{"session_id":"t","hook_event_name":"UserPromptSubmit","prompt":"` + secret + `"}`:                         Working,
		`{"session_id":"t","hook_event_name":"Stop"}`:                                                               TurnFinished,
	}
	for in, want := range cases {
		ev, ok := ParseHook("codex", []byte(in))
		if !ok || ev.Agent != "codex" || ev.State != want {
			t.Errorf("%s: got %+v ok=%v", in, ev, ok)
		}
	}
	if ev, ok := ParseHook("codex", []byte(`{"session_id":"t","hook_event_name":"SessionEnd"}`)); !ok || !ev.Remove {
		t.Error("codex SessionEnd")
	}
}

func TestFailedWriteLeavesNoTemporaryFile(t *testing.T) {
	s, dir := newStore(t)
	ev := Event{Agent: "claude", SessionID: "s1", State: Working}
	// A non-empty directory where the file should go makes the rename fail.
	blocker := filepath.Join(dir, name(ev.Agent, ev.SessionID))
	os.MkdirAll(filepath.Join(blocker, "x"), 0o700)
	if err := s.Apply(ev, now); err == nil {
		t.Fatal("write onto a directory should fail")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("leftover %s", e.Name())
		}
	}
}

func TestSemanticallyMalformedFilesDropped(t *testing.T) {
	s, dir := newStore(t)
	for i, body := range []string{
		`{"agent":"claude","state":"hacked","updated_at":"2026-01-10T11:00:00Z"}`,
		`{"agent":"other","state":"working","updated_at":"2026-01-10T11:00:00Z"}`,
	} {
		n := name("claude", string(rune('a'+i)))
		body = strings.Replace(body, "{", `{"id":"`+strings.TrimSuffix(n, fileExt)+`",`, 1)
		os.WriteFile(filepath.Join(dir, n), []byte(body), 0o600)
	}
	if list, _ := s.List(now, time.Hour); len(list) != 0 {
		t.Errorf("malformed sessions listed: %+v", list)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("malformed files not deleted: %d", len(entries))
	}
}

func TestSymlinkedParentRefused(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real-kiu")
	os.MkdirAll(real, 0o700)
	os.Symlink(real, filepath.Join(base, "kiu"))
	if _, err := Open(filepath.Join(base, "kiu", "agents"), true); err == nil {
		t.Error("symlinked parent accepted")
	}
	if entries, _ := os.ReadDir(real); len(entries) != 0 {
		t.Error("something was created through the symlinked parent")
	}
}

// An idle Claude session after a finished turn must not read as waiting for an answer:
// Stop sets TurnFinished, the later idle_prompt is ignored, and a v0.1.0 file that
// still says waiting_input is read as a finished turn.
func TestIdlePromptKeepsTurnFinished(t *testing.T) {
	s, dir := newStore(t)
	for _, in := range []string{
		`{"session_id":"s1","cwd":"/w/autopilot","hook_event_name":"Stop"}`,
		`{"session_id":"s1","cwd":"/w/autopilot","hook_event_name":"Notification","notification_type":"idle_prompt"}`,
	} {
		if ev, ok := ParseHook("claude", []byte(in)); ok {
			if err := s.Apply(ev, now.Add(-time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
	}
	legacy := `{"agent":"claude","id":"0123456789abcdef0123456789abcdef","cwd":"/w/mvp","state":"waiting_input","updated_at":"` + now.Add(-time.Hour).Format(time.RFC3339) + `"}`
	if err := os.WriteFile(filepath.Join(dir, "0123456789abcdef0123456789abcdef.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := s.List(now, 12*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("sessions = %+v", list)
	}
	for _, x := range list {
		if x.State != TurnFinished {
			t.Errorf("%s state = %s, want %s", x.CWD, x.State, TurnFinished)
		}
	}
}

func TestToolDoneClearsOnlyItsPermission(t *testing.T) {
	for _, c := range []struct {
		name, event, tool string
		state             State
		left              string
	}{
		{"tool ran", "PostToolUse", "Bash", Working, ""},
		{"tool failed", "PostToolUseFailure", "Bash", Working, ""},
		{"parallel tool", "PostToolUse", "Read", NeedsPermission, "Bash"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := newStore(t)
			for _, in := range []string{
				`{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"Bash"}`,
				`{"session_id":"s1","hook_event_name":"Notification","notification_type":"permission_prompt"}`,
				`{"session_id":"s1","hook_event_name":"` + c.event + `","tool_name":"` + c.tool + `"}`,
			} {
				ev, ok := ParseHook("claude", []byte(in))
				if !ok {
					t.Fatalf("ignored: %s", in)
				}
				if err := s.Apply(ev, now); err != nil {
					t.Fatal(err)
				}
			}
			list, err := s.List(now, time.Hour)
			if err != nil || len(list) != 1 || list[0].State != c.state || list[0].Tool != c.left {
				t.Errorf("got %+v, %v", list, err)
			}
		})
	}
}

func TestRemoveUnchangedKeepsRewrittenFile(t *testing.T) {
	s, _ := newStore(t)
	ev := Event{Agent: "claude", SessionID: "s1", State: Working}
	if err := s.Apply(ev, now); err != nil {
		t.Fatal(err)
	}
	n := name("claude", "s1")
	seen, err := s.root.Lstat(n)
	if err != nil {
		t.Fatal(err)
	}
	ev.State = NeedsPermission
	if err := s.Apply(ev, now); err != nil { // a hook rewrites it before the clean-up
		t.Fatal(err)
	}
	s.removeUnchanged(n, seen)
	if _, err := s.root.Lstat(n); err != nil {
		t.Fatalf("rewritten file deleted: %v", err)
	}
	seen, _ = s.root.Lstat(n)
	s.removeUnchanged(n, seen)
	if _, err := s.root.Lstat(n); err == nil {
		t.Error("unchanged file must be deleted")
	}
}

func TestLockIsExclusiveAndBounded(t *testing.T) {
	s, dir := newStore(t)
	other, err := Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	ev := Event{Agent: "claude", SessionID: "s1", State: Working}
	if err := s.Apply(ev, now); err != nil {
		t.Fatal(err)
	}
	n := name("claude", "s1")
	seen, _ := s.root.Lstat(n)

	unlock, ok := other.lock()
	if !ok {
		t.Fatal("free lock not taken")
	}
	s.removeUnchanged(n, seen)
	if _, err := s.root.Lstat(n); err != nil {
		t.Error("clean-up must not delete while a hook holds the lock")
	}
	start := time.Now()
	ev.State = NeedsPermission
	if err := s.Apply(ev, now); err != nil { // recorded even when the lock stays busy
		t.Error(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("a busy lock held the hook for %v", d)
	}
	unlock()
	if u, ok := s.lock(); !ok {
		t.Error("lock not released")
	} else {
		u()
	}
}

func TestSessionTitle(t *testing.T) {
	s, dir := newStore(t)
	send := func(agent, in string) Session {
		t.Helper()
		ev, ok := ParseHook(agent, []byte(in))
		if !ok {
			t.Fatalf("ignored: %s", in)
		}
		if err := s.Apply(ev, now); err != nil {
			t.Fatal(err)
		}
		list, err := s.List(now, time.Hour)
		if err != nil || len(list) != 1 {
			t.Fatalf("%+v, %v", list, err)
		}
		return list[0]
	}
	prompt := func(title string) string {
		return `{"session_id":"s1","cwd":"/w/ri","hook_event_name":"UserPromptSubmit","prompt":"` + secret + `"` + title + `}`
	}
	if got := send("claude", prompt(`,"session_title":"Pro Recruinterest"`)); got.Title != "Pro Recruinterest" {
		t.Errorf("title = %q", got.Title)
	}
	for _, in := range []string{
		`{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"Bash"}`,
		`{"session_id":"s1","hook_event_name":"Notification","notification_type":"permission_prompt"}`,
		`{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"Bash"}`,
		`{"session_id":"s1","hook_event_name":"Stop"}`,
	} {
		if got := send("claude", in); got.Title != "Pro Recruinterest" {
			t.Errorf("after %s: title = %q", in, got.Title)
		}
	}
	if got := send("claude", prompt(`,"session_title":"Renamed"`)); got.Title != "Renamed" {
		t.Errorf("rename: %q", got.Title)
	}
	if got := send("claude", prompt("")); got.Title != "" {
		t.Errorf("no title any more: %q", got.Title)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if data, _ := os.ReadFile(filepath.Join(dir, e.Name())); strings.Contains(string(data), secret) {
			t.Error("the prompt was stored")
		}
	}
	if ev, _ := ParseHook("codex", []byte(prompt(`,"session_title":"x"`))); ev.Title != "" {
		t.Error("Codex documents no title")
	}
}

func TestCleanTitle(t *testing.T) {
	for in, want := range map[string]string{
		"  a\n\tb  ":                            "a b",
		"\x1b[31mred\x1b[0m":                    "red",
		"\x1b]0;evil\x07ok":                     "ok",
		"\u202egnp.exe\x00\u009b":               "gnp.exe",
		" \x07 ":                                "",
		"日本語 é":                                 "日本語 é",
		strings.Repeat("é", maxTitle+5):         strings.Repeat("é", maxTitle),
		strings.Repeat("a", maxTitle-1) + " bc": strings.Repeat("a", maxTitle-1),
	} {
		if got := cleanTitle(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestPIDComesFromThePrompt(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "kiu", "agents"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Now()
	for _, step := range []struct {
		ev   Event
		want int
	}{
		{Event{State: Working, Prompt: true, PID: 42}, 42},
		{Event{State: NeedsPermission, Tool: "Bash"}, 42},
		{Event{State: TurnFinished}, 42},
		{Event{State: Working, Prompt: true}, 0}, // resumed elsewhere and not found: the old one is wrong
	} {
		step.ev.Agent, step.ev.SessionID = "claude", "x"
		if err := s.Apply(step.ev, at); err != nil {
			t.Fatal(err)
		}
		list, err := s.List(at, time.Hour)
		if err != nil || len(list) != 1 || list[0].PID != step.want {
			t.Errorf("%+v: %+v %v, want pid %d", step.ev, list, err, step.want)
		}
	}
}

func TestAskedAtTellsRequestsApart(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "kiu", "agents"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Now().UTC()
	asked := func(sec int, ev Event) time.Time {
		t.Helper()
		ev.Agent, ev.SessionID = "claude", "x"
		if err := s.Apply(ev, at.Add(time.Duration(sec)*time.Second)); err != nil {
			t.Fatal(err)
		}
		list, err := s.List(at, time.Hour)
		if err != nil || len(list) != 1 {
			t.Fatalf("%+v %v", list, err)
		}
		return list[0].AskedAt
	}
	first := asked(0, Event{State: NeedsPermission, Tool: "Bash"})
	if got := asked(6, Event{State: NeedsPermission}); !got.Equal(first) {
		t.Error("permission_prompt repeats the same request")
	}
	if got := asked(7, Event{State: Working, Tool: "Bash", ToolDone: true}); !got.IsZero() {
		t.Error("nothing is asked while working")
	}
	if got := asked(8, Event{State: NeedsPermission, Tool: "Bash"}); got.IsZero() || got.Equal(first) {
		t.Error("a second request must be a new one")
	}
}
