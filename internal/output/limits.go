package output

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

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
// The age of old numbers always stays.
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
	var out []Span
	for detail := 2; detail >= 0; detail-- {
		out = limitSpans(live, now, detail)
		n := 0
		for _, s := range out {
			n += ansi.StringWidth(s.Text)
		}
		if width <= 0 || n <= width {
			break
		}
	}
	return out
}

func limitSpans(all []model.AILimits, now time.Time, detail int) []Span {
	out := []Span{{"AI ", Dim}}
	for i, l := range all {
		sep := " "
		if i > 0 {
			sep = " · "
		}
		out = append(out, Span{sep + Sanitize(l.Name), Dim})
		ws := l.Windows
		if detail < 2 {
			top := ws[0]
			for _, w := range ws {
				if w.Used > top.Used {
					top = w
				}
			}
			ws = []model.AIWindow{top}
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
