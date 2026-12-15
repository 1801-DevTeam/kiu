package screen

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func starting(w, h int) *Model {
	d := (&fake{snap: snap(1)}).deps()
	d.Start = [][2]string{{"Watching", "acme \x1b[31m1"}, {"Wide", "日本語 🇮🇹 ☺️ team"}, {"Deploys", strings.Repeat("long ", 40)}}
	for len(d.Start) < 7 { // as many as Config.Summary gives
		d.Start = append(d.Start, [2]string{"More", "x"})
	}
	d.Version = "v1"
	m := New(context.Background(), d, "all")
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.start()
	return m
}

func TestStartScreenFits(t *testing.T) {
	for _, size := range [][2]int{{40, 10}, {80, 10}, {80, 11}, {80, 12}, {44, 19}, {44, 20}, {72, 54}, {200, 12}} {
		lines := strings.Split(starting(size[0], size[1]).View(), "\n")
		if len(lines) != size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) != size[0] {
				t.Errorf("%v: %d cells: %q", size, ansi.StringWidth(l), l)
			}
		}
	}
	if v := starting(72, 54).View(); !strings.Contains(v, "acme 1") || !strings.Contains(v, "kiu v1") {
		t.Errorf("settings missing:\n%s", v)
	}
}

func TestStartScreenMoves(t *testing.T) {
	m := starting(72, 54)
	before := m.View()
	for range 60 { // every frame keeps its size
		if _, cmd := m.Update(rainMsg{}); cmd == nil {
			t.Fatal("the animation stops")
		}
		for _, l := range strings.Split(m.View(), "\n") {
			if ansi.StringWidth(l) != 72 {
				t.Fatalf("frame %d: %q", m.frame, l)
			}
		}
	}
	if m.View() == before || !strings.Contains(before, "by 1801") {
		t.Error("no animation, or no name under the logo")
	}
	m.Update(key("x"))
	if _, cmd := m.Update(rainMsg{}); cmd != nil {
		t.Error("the animation goes on after the start screen")
	}
}

func TestRainKeepsTextReadable(t *testing.T) {
	line := "Runners    shown" + strings.Repeat(" ", 40)
	rained := false
	for frame := range 40 {
		got := ansi.Strip(overRain(line, frame))
		if !strings.HasPrefix(got, "Runners    shown ") {
			t.Fatalf("frame %d: %q", frame, got)
		}
		rained = rained || strings.TrimSpace(got) != "Runners    shown"
	}
	if !rained {
		t.Error("no rain")
	}
}

func TestStartScreenWaitsForAKey(t *testing.T) {
	for _, msg := range []resultMsg{{snap: snap(1)}, {err: "offline"}} {
		m := starting(100, 40)
		m.Update(msg)
		if !strings.Contains(m.View(), "Ready") {
			t.Errorf("%q: does not say it is ready", msg.err)
		}
		m.Update(key("2"))
		if m.starting || m.view != "all" {
			t.Error("a key only leaves it")
		}
	}

	m := starting(100, 40) // an impatient user
	m.Update(key("x"))
	if m.starting {
		t.Error("cannot be skipped")
	}

	m = starting(100, 40)
	m.d.ReadConfig = func() (string, error) { return "", nil }
	m.Update(key("o"))
	if m.starting || m.options == nil {
		t.Error("o does not open the options")
	}
	if _, cmd := starting(100, 30).Update(key("q")); cmd == nil {
		t.Error("q does not quit")
	}
	if m := newModel(t, &fake{snap: snap(1)}, 100, 30); m.starting {
		t.Error("shown without settings")
	}
}
