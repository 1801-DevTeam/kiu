package screen

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// withOptions is a model over a config file held in memory.
func withOptions(t *testing.T, file *string, w, h int) *Model {
	m := newModel(t, &fake{snap: snap(1)}, w, h)
	m.d.ReadConfig = func() (string, error) { return *file, nil }
	m.d.SaveConfig = func(s string) error { *file = s; return nil }
	m.Update(key("o"))
	if m.options == nil {
		t.Fatal("o does not open the options")
	}
	return m
}

func press(m *Model, keys ...string) (cmd tea.Cmd) {
	for _, k := range keys {
		_, cmd = m.Update(key(k))
	}
	return cmd
}

func TestOptionsEditAndSave(t *testing.T) {
	file := "# mine\nowners = [\"acme\"]\n"
	m := withOptions(t, &file, 100, 30)
	press(m, "enter")
	for _, r := range ", me" {
		press(m, string(r))
	}
	press(m, "enter", "tab", "tab", "enter") // Ready rules: require approval off
	press(m, "tab", "tab")                   // Screen: one step more
	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if v := m.View(); !strings.Contains(v, "‹ 90 ›") || !strings.Contains(v, "not saved yet") {
		t.Fatalf("change not shown:\n%s", v)
	}
	if strings.Contains(file, "me") && strings.Contains(file, "90") {
		t.Fatal("written before saving")
	}
	if cmd := press(m, "s"); cmd == nil {
		t.Fatal("saving does not restart the screen")
	}
	if _, again := m.Reload(); !again {
		t.Error("no reload after saving")
	}
	want := "# mine\nowners = [\"acme\", \"me\"]\nrequire_approval = false\nrefresh_seconds = 90\n"
	if file != want {
		t.Errorf("file\n%s\nwant\n%s", file, want)
	}
}

func TestOptionsRefuseAndDiscard(t *testing.T) {
	file := ""
	m := withOptions(t, &file, 100, 30)
	press(m, "enter", "a", " ", "b", "enter")
	if !m.options.editing || !strings.Contains(m.View(), "invalid owner") {
		t.Errorf("invalid owner accepted:\n%s", m.View())
	}
	press(m, "esc", "tab", "tab", "enter", "esc")
	if m.options == nil || !strings.Contains(m.View(), "not saved") {
		t.Fatal("esc drops the changes without asking")
	}
	press(m, "esc")
	if m.options != nil || file != "" {
		t.Errorf("second esc: open %v, file %q", m.options != nil, file)
	}
	if _, again := m.Reload(); again {
		t.Error("reload without saving")
	}
}

func TestOptionsStayOpenWhenSavingFails(t *testing.T) {
	file := ""
	m := withOptions(t, &file, 100, 30)
	m.d.SaveConfig = func(string) error { return errors.New("read-only") }
	if press(m, "tab", "tab", "enter", "s") != nil || m.reload || !strings.Contains(m.View(), "read-only") {
		t.Errorf("failure not shown:\n%s", m.View())
	}
}

func TestOptionsBrokenFile(t *testing.T) {
	m := newModel(t, &fake{snap: snap(1)}, 100, 30)
	m.d.ReadConfig = func() (string, error) { return "nope", nil }
	press(m, "o")
	if m.options != nil || !strings.Contains(m.View(), "cannot open the options") {
		t.Errorf("broken file:\n%s", m.View())
	}
}

func TestOptionsFitTheTerminal(t *testing.T) {
	for _, size := range [][2]int{{40, 10}, {60, 14}, {100, 30}, {200, 60}} {
		file := "owners = [\"" + strings.Repeat("a", 39) + "\", \"" + strings.Repeat("b", 39) + "\"]\n"
		m := withOptions(t, &file, size[0], size[1])
		for range tabs {
			for range maxOptions {
				press(m, "enter")
				check := func() {
					lines := strings.Split(m.View(), "\n")
					if len(lines) != size[1] {
						t.Fatalf("%v: %d lines", size, len(lines))
					}
					for _, l := range lines {
						if ansi.StringWidth(l) != size[0] {
							t.Fatalf("%v: %d cells: %q", size, ansi.StringWidth(l), l)
						}
					}
				}
				check()
				press(m, "esc")
				m.options.leaving = false
				if m.options == nil {
					t.Fatal("closed")
				}
				check()
				press(m, "down")
			}
			press(m, "tab")
		}
	}
}
