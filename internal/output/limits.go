package output

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/1801-DevTeam/kiu/internal/leftovers"
	"github.com/1801-DevTeam/kiu/internal/model"
)

// Span is a piece of a line with its own tone.
type Span struct {
	Text string
	Tone Tone
}

// Limits is the line with how much of each AI subscription is used, or nothing.
// Windows that have started again since they were read are left out. When width is
// short all but the fullest window of each account go first, then the reset times.
// and last the least used accounts. The age of old numbers always stays.
func Limits(all []model.AILimits, now time.Time, width int) []Span {
	var live []model.AILimits
	for _, l := range all {
		var ws []model.AIWindow
		for _, w := range l.Windows {
			if w.Reset.IsZero() || w.Reset.After(now) {
				ws = append(ws, w)
			}
		}
		if len(ws) > 0 {
			l.Windows = ws
			live = append(live, l)
		}
	}
	if len(live) == 0 {
		return nil
	}
	fits := func(spans []Span) bool { return width <= 0 || ansi.StringWidth(Plain(spans)) <= width }
	var out []Span
	for detail := 2; detail >= 0; detail-- {
		if out = limitSpans(live, now, detail); fits(out) {
			return out
		}
	}
	for hidden := 1; len(live) > 1 && !fits(out); hidden++ { // the least used accounts go
		low := 0
		for i, l := range live {
			if fullest(l).Used < fullest(live[low]).Used {
				low = i
			}
		}
		live = slices.Delete(live, low, low+1)
		out = append(limitSpans(live, now, 0), Span{fmt.Sprintf(" +%d", hidden), Dim})
	}
	return out
}

func fullest(l model.AILimits) model.AIWindow {
	return slices.MaxFunc(l.Windows, func(a, b model.AIWindow) int { return cmp.Compare(a.Used, b.Used) })
}

func limitSpans(all []model.AILimits, now time.Time, detail int) []Span {
	out := []Span{{"AI ", Dim}}
	for i, l := range all {
		sep := " "
		if i > 0 {
			sep = " · "
		}
		name := Sanitize(l.Name)
		if detail == 0 {
			name = ansi.Truncate(name, 12, "…") // so that one account fits the narrowest screen
		}
		out = append(out, Span{sep + name, Dim})
		ws := l.Windows
		if detail < 2 {
			ws = []model.AIWindow{fullest(l)}
		}
		for _, w := range ws {
			s := Span{fmt.Sprintf(" %s %d%%", WindowName(w.Minutes), int(w.Used)), Dim}
			if w.Used >= 80 {
				s.Tone = Warn
				if !w.Reset.IsZero() && detail > 0 {
					s.Text += " until " + clock(w.Reset, now)
				}
			}
			if w.Used >= 95 {
				s.Tone = Alert
			}
			out = append(out, s)
		}
		if now.Sub(l.UpdatedAt) >= time.Hour {
			out = append(out, Span{" (" + age(l.UpdatedAt, now) + " ago)", Dim})
		}
	}
	return out
}

// WindowName is the length of a limit: "5h", "week".
func WindowName(minutes int) string {
	switch {
	case minutes == 7*24*60:
		return "week"
	case minutes >= 24*60:
		return fmt.Sprintf("%dd", minutes/(24*60))
	case minutes >= 60:
		return fmt.Sprintf("%dh", minutes/60)
	}
	return fmt.Sprintf("%dm", minutes)
}

// clock is the time of t, with the day when it is not today.
func clock(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04")
	}
	return t.Format("Mon 15:04")
}

// Plain joins the spans without colours.
func Plain(spans []Span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

// LeftoversLine is «leftovers 3 · 5.5 cpu · 1.2 GB»: yellow, red when together they use more
// than one processor or there are more than ten. Nothing when there are none.
func LeftoversLine(l model.Leftovers) []Span {
	s := leftovers.Summary{Count: l.Count, CPU: l.CPU, MemMB: l.MemMB}
	if s.Count == 0 {
		return nil
	}
	tone := Warn
	if s.Red() {
		tone = Alert
	}
	return []Span{{s.Text(), tone}}
}
