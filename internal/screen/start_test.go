package screen

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/1801-DevTeam/kiu/internal/github"
	"github.com/1801-DevTeam/kiu/internal/machine"
)

func starting(w, h int) *Model {
	d := (&fake{snap: snap(1)}).deps()
	d.Facts = []machine.Fact{{Label: "System", Value: "TestOS \x1b[31m1"}, {Label: "CPU", Value: strings.Repeat("long ", 40)}}
	for len(d.Facts) < 8 { // as many as a computer has
		d.Facts = append(d.Facts, machine.Fact{Label: "More", Value: "x"})
	}
	d.Version, d.Watching = "v1", "acme"
	m := New(context.Background(), d, "all")
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.start()
	return m
}

func shown(m *Model) bool { return strings.Contains(m.View(), "any key") }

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
	if v := starting(72, 54).View(); !strings.Contains(v, "TestOS 1") || !strings.Contains(v, "kiu v1") || !strings.Contains(v, "acme") {
		t.Errorf("facts missing:\n%s", v)
	}
}

func TestStartScreenEnds(t *testing.T) {
	part := snap(1)
	data := progressMsg(github.Progress{Stage: "repositories", Total: 2, Partial: &part})

	m := starting(100, 30) // data first: it stays long enough to be read
	m.Update(data)
	if !shown(m) {
		t.Error("gone before it can be read")
	}
	m.Update(startMsg{})
	if shown(m) {
		t.Error("still there with the data ready")
	}

	m = starting(100, 30) // slow GitHub
	m.Update(startMsg{})
	if !shown(m) {
		t.Error("gone with nothing to show")
	}
	m.Update(startMsg{last: true})
	if shown(m) {
		t.Error("hides the agents for too long")
	}

	m = starting(100, 30)
	m.Update(key("o"))
	if shown(m) || m.options != nil {
		t.Error("a key only skips it")
	}
	if _, cmd := starting(100, 30).Update(key("q")); cmd == nil {
		t.Error("q does not quit")
	}
	if m := newModel(t, &fake{snap: snap(1)}, 100, 30); shown(m) {
		t.Error("shown without facts")
	}
}
