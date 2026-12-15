package screen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/1801-DevTeam/kiu/internal/config"
	"github.com/1801-DevTeam/kiu/internal/output"
)

// options is the screen that edits the config file. Each change is made to the
// text of the file and checked at once; nothing is written before saving.
type options struct {
	saved, src string // the file as read, and as changed so far
	cfg        config.Config
	tab, row   int
	editing    bool
	text       string // being typed
	err        string
	leaving    bool // esc was pressed with unsaved changes
}

// tabs are the groups of options, in order.
var tabs = func() (out []string) {
	for _, o := range config.Options {
		if !slices.Contains(out, o.Tab) {
			out = append(out, o.Tab)
		}
	}
	return out
}()

const maxOptions = 8 // in one tab

func (o *options) list() (out []config.Option) {
	for _, opt := range config.Options {
		if opt.Tab == tabs[o.tab] {
			out = append(out, opt)
		}
	}
	return out
}

func (m *Model) openOptions() {
	src, err := m.d.ReadConfig()
	cfg, perr := config.Parse(src)
	if err == nil {
		err = perr
	}
	if err != nil {
		m.message = "cannot open the options: " + output.Sanitize(err.Error())
		return
	}
	m.options = &options{saved: src, src: src, cfg: cfg}
}

// set changes one option; an invalid value is refused with the reason.
func (o *options) set(key, text string) bool {
	src, err := config.Set(o.src, key, text)
	if err != nil {
		o.err = output.Sanitize(err.Error())
		return false
	}
	if text != o.cfg.Text(key) {
		o.src = src
		o.cfg, _ = config.Parse(src) // Set has checked it
	}
	return true
}

// step changes a switch or a number with one key.
func (o *options) step(opt config.Option, by int) {
	switch v := o.cfg.Value(opt.Key).(type) {
	case bool:
		o.set(opt.Key, strconv.FormatBool(!v))
	case int:
		o.set(opt.Key, strconv.Itoa(v+by*opt.Step))
	}
}

func (m *Model) optionsKey(k tea.KeyMsg) tea.Cmd {
	o := m.options
	if k.Type == tea.KeyCtrlC {
		return tea.Quit
	}
	leaving := o.leaving
	o.err, o.leaving = "", false
	list := o.list()
	opt := list[o.row]
	if o.editing {
		switch k.Type {
		case tea.KeyEnter:
			o.editing = !o.set(opt.Key, o.text)
		case tea.KeyEsc:
			o.editing = false
		case tea.KeyBackspace:
			if r := []rune(o.text); len(r) > 0 {
				o.text = string(r[:len(r)-1])
			}
		case tea.KeyCtrlU:
			o.text = ""
		case tea.KeyRunes, tea.KeySpace:
			o.text += output.Sanitize(string(k.Runes))
		}
		return nil
	}
	switch k.String() {
	case "esc", "q", "o":
		if o.src != o.saved && !leaving {
			o.leaving = true
			return nil
		}
		m.options = nil
	case "s":
		if o.src == o.saved {
			m.options = nil
			return nil
		}
		if err := m.d.SaveConfig(o.src); err != nil {
			o.err = output.Sanitize(err.Error())
			return nil
		}
		m.reload = true
		return tea.Quit
	case "tab":
		o.tab, o.row = (o.tab+1)%len(tabs), 0
	case "shift+tab":
		o.tab, o.row = (o.tab+len(tabs)-1)%len(tabs), 0
	case "down", "j":
		o.row = min(o.row+1, len(list)-1)
	case "up", "k":
		o.row = max(o.row-1, 0)
	case "right", "l":
		o.step(opt, 1)
	case "left", "h":
		o.step(opt, -1)
	case "enter", " ":
		if _, ok := o.cfg.Value(opt.Key).(bool); ok {
			o.step(opt, 1)
		} else {
			o.editing, o.text = true, o.cfg.Text(opt.Key)
		}
	}
	return nil
}

// view draws the panel, w cells wide and at most h high.
func (o *options) view(w, h int) string {
	accent := lipgloss.NewStyle().Foreground(colRunning)
	dim := lipgloss.NewStyle().Foreground(colDim)
	inner := w - 4

	var names []string
	for i, t := range tabs {
		if i == o.tab {
			names = append(names, bold.Reverse(true).Render(" "+t+" "))
		} else {
			names = append(names, dim.Render(" "+t+" "))
		}
	}
	head := strings.Join(names, "")
	if ansi.StringWidth(head) > inner { // narrow: only the open one
		head = names[o.tab] + dim.Render(fmt.Sprintf(" %d of %d", o.tab+1, len(tabs)))
	}
	lines := []string{head, ""}
	wrap := func(text string, n int) []string { // exactly n lines
		in := strings.Split(ansi.Wordwrap(text, inner, ""), "\n")
		if len(in) > n {
			in = append(in[:n-1], ansi.Truncate(strings.Join(in[n-1:], " "), inner, "…"))
		}
		return append(in, make([]string, n-len(in))...)
	}
	helpLines, fixed := 2, 8 // borders, tabs, blanks, help, error
	if h >= 24 {             // room to explain
		helpLines, fixed = 3, 13
		lines = append(append(lines, wrap(config.Intro[tabs[o.tab]], 3)...), "")
	}

	const labelW = 22
	valueW := inner - 2 - labelW
	list := o.list()
	rows := min(maxOptions, h-fixed)
	first := max(o.row-rows+1, 0)
	for i := first; i < first+rows; i++ {
		if i >= len(list) {
			lines = append(lines, "")
			continue
		}
		opt := list[i]
		value, style := o.cfg.Text(opt.Key), lipgloss.NewStyle()
		on, isBool := o.cfg.Value(opt.Key).(bool)
		_, isInt := o.cfg.Value(opt.Key).(int)
		switch {
		case isBool && on:
			value, style = "on", style.Foreground(colGood)
		case isBool:
			value, style = "off", dim
		case value == "":
			value, style = opt.Empty, dim
		}
		value = output.Sanitize(value)
		mark, label := "  ", lipgloss.NewStyle()
		if i == o.row {
			mark, label = accent.Bold(true).Render("› "), bold
			if isBool || isInt {
				value = "‹ " + value + " ›"
			}
			if o.editing {
				value, style = o.text+"▌", accent
				if over := ansi.StringWidth(value) - valueW; over > 0 { // the end is where one types
					value = ansi.TruncateLeft(value, over+1, "…")
				}
			}
		}
		pad := strings.Repeat(" ", labelW-ansi.StringWidth(opt.Label))
		lines = append(lines, mark+label.Render(opt.Label)+pad+style.Render(ansi.Truncate(value, valueW, "…")))
	}

	lines = append(lines, "")
	for _, l := range wrap(list[o.row].Help, helpLines) {
		lines = append(lines, dim.Render(l))
	}
	keys := "tab group · ↑↓ move · ←→ change · enter edit · s save · esc close"
	switch {
	case o.err != "":
		lines = append(lines, lipgloss.NewStyle().Foreground(colAlert).Bold(true).Render(ansi.Truncate(o.err, inner, "…")))
	case o.leaving:
		lines = append(lines, lipgloss.NewStyle().Foreground(colWarn).Bold(true).Render(ansi.Truncate("not saved: s saves, esc again discards", inner, "…")))
	case o.src != o.saved:
		lines = append(lines, lipgloss.NewStyle().Foreground(colWarn).Render(ansi.Truncate("changed, not saved yet", inner, "…")))
	default:
		lines = append(lines, "")
	}
	if o.editing {
		keys = "enter confirm · esc cancel · ctrl+u clear"
	}

	edge := accent.Render("│")
	title, foot := " Options ", ansi.Truncate(" "+keys+" ", w-4, "…")
	out := []string{accent.Render("╭─") + accent.Bold(true).Render(title) + accent.Render(strings.Repeat("─", w-3-len(title))+"╮")}
	for _, l := range lines {
		out = append(out, edge+" "+l+strings.Repeat(" ", max(inner-ansi.StringWidth(l), 0))+" "+edge)
	}
	out = append(out, accent.Render("╰─")+dim.Render(foot)+accent.Render(strings.Repeat("─", w-3-ansi.StringWidth(foot))+"╯"))
	return strings.Join(out, "\n")
}
