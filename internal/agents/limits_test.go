package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1801-DevTeam/kiu/internal/model"
)

func TestParseClaudeStatus(t *testing.T) {
	name, w, ok := ParseClaudeStatus([]byte(`{"model":{"display_name":"Opus\u001b[31m"},"rate_limits":{"five_hour":{"used_percentage":0,"resets_at":1797352314},"seven_day":{"used_percentage":30.5,"resets_at":1797458400}}}`))
	if !ok || !strings.HasPrefix(name, "Opus") || strings.Contains(name, "\x1b") || len(w) != 2 || w[0].Minutes != 300 || w[1].Used != 30.5 || w[1].Reset.Unix() != 1797458400 {
		t.Errorf("%q %+v %v", name, w, ok)
	}
	if _, w, ok := ParseClaudeStatus([]byte(`{"model":{}}`)); !ok || len(w) != 0 {
		t.Errorf("no limits: %v %v", w, ok)
	}
	if _, _, ok := ParseClaudeStatus([]byte("x")); ok {
		t.Error("not JSON")
	}
}

// An idle session repeats old numbers: they must not replace newer ones.
func TestSaveLimitsKeepsTheNewest(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "kiu", "limits"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	t0 := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	reset := t0.Add(time.Hour)
	for i, step := range []struct {
		used  float64
		reset time.Time
		want  float64
		at    int // which step the age comes from
	}{{40, reset, 40, 0}, {30, reset, 40, 0}, {41, reset.Add(time.Second), 41, 2}, {90, reset.Add(-5 * time.Hour), 41, 2}, {2, reset.Add(5 * time.Hour), 2, 4}} {
		if err := s.SaveLimits("/home/me/.claude-work", []model.AIWindow{{Minutes: 300, Used: step.used, Reset: step.reset}}, t0.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
		l, err := s.Limits()
		if err != nil || len(l) != 1 || l[0].Name != "Claude work" || l[0].Windows[0].Used != step.want || !l[0].UpdatedAt.Equal(t0.Add(time.Duration(step.at)*time.Minute)) {
			t.Errorf("step %d: %+v %v", i, l, err)
		}
	}
}

func TestCodexLimits(t *testing.T) {
	home := filepath.Join(t.TempDir(), ".codex")
	event := func(id string, used int) string {
		return fmt.Sprintf(`{"timestamp":"2026-01-10T11:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"limit_id":%q,"primary":{"used_percent":%d,"window_minutes":300,"resets_at":1797352314},"secondary":null}}}`, id, used)
	}
	put := func(path, text string, at time.Time) {
		path = filepath.Join(path)
		os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(path, at, at)
	}
	now := time.Now()
	long := strings.Repeat(`{"type":"response_item","payload":"`+strings.Repeat("x", 1000)+`"}`+"\n", 700)
	put(home+"/sessions/2026/01/09/a.jsonl", event("codex", 99), now.Add(-time.Hour))
	put(home+"/sessions/2026/01/10/b.jsonl", event("codex", 5)+"\n"+long+event("codex", 7)+"\n"+event("codex_mini", 50)+"\nhalf a li", now.Add(-time.Minute))
	put(home+"/sessions/2026/01/10/c.jsonl", `{"type":"event_msg","payload":{"type":"user","text":"\"rate_limits\":{"}}`, now) // no limits yet
	put(home+"/sessions/2026/01/10/e.jsonl", strings.Replace(event("codex", 3), "T11:", "T10:", 1), now)                       // written last, read earlier
	put(home+"-work/sessions/2026/01/10/d.jsonl", event("codex", 61), now)
	os.MkdirAll(home+"-empty/sessions", 0o700)
	got := CodexLimits(home)
	if len(got) != 2 || got[0].Name != "Codex" || got[0].Windows[0].Used != 7 || got[1].Name != "Codex work" || got[1].Windows[0].Used != 61 {
		t.Errorf("%+v", got)
	}
	if CodexLimits(filepath.Join(t.TempDir(), "none")) != nil {
		t.Error("limits from nowhere")
	}
}
