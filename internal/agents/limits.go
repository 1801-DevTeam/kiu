package agents

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/1801-DevTeam/kiu/internal/model"
)

// LimitsDir holds the Claude usage limits; it stands next to the sessions.
func LimitsDir() (string, error) {
	dir, err := DefaultDir()
	return filepath.Join(filepath.Dir(dir), "limits"), err
}

// ParseClaudeStatus reads the model name and the usage limits from the JSON that
// Claude Code gives to its status line. Accounts without limits have no windows.
func ParseClaudeStatus(data []byte) (modelName string, windows []model.AIWindow, ok bool) {
	type limit struct {
		Used  *float64 `json:"used_percentage"`
		Reset float64  `json:"resets_at"`
	}
	var in struct {
		Model struct {
			Name string `json:"display_name"`
		} `json:"model"`
		Limits struct {
			FiveHour limit `json:"five_hour"`
			SevenDay limit `json:"seven_day"`
		} `json:"rate_limits"`
	}
	if json.Unmarshal(data, &in) != nil {
		return "", nil, false
	}
	add := func(l limit, minutes int) {
		if l.Used != nil {
			windows = append(windows, model.AIWindow{Minutes: minutes, Used: *l.Used, Reset: unix(l.Reset)})
		}
	}
	add(in.Limits.FiveHour, 5*60)
	add(in.Limits.SevenDay, 7*24*60)
	return cleanTitle(in.Model.Name), windows, true
}

func unix(s float64) time.Time {
	if s <= 0 || s > math.MaxInt32*2 {
		return time.Time{}
	}
	return time.Unix(int64(s), 0).UTC()
}

// SaveLimits records the limits of the Claude account whose settings are in home.
// Several sessions of one account report in turn, and an idle one repeats old
// numbers: within a window usage only grows, so the higher one is kept.
func (s *Store) SaveLimits(home string, windows []model.AIWindow, now time.Time) error {
	n := name("limits", home)
	unlock, ok := s.lock()
	defer unlock()
	if !ok {
		return errors.New("busy; the next update will be recorded")
	}
	old, _ := s.readLimits(n)
	news := false
	windows = slices.Clone(windows)
	for i, w := range windows {
		at := slices.IndexFunc(old.Windows, func(o model.AIWindow) bool { return o.Minutes == w.Minutes })
		if at < 0 {
			news = true
			continue
		}
		o := old.Windows[at]
		switch later := w.Reset.Sub(o.Reset); {
		case later < -time.Minute, later <= time.Minute && w.Used < o.Used:
			windows[i] = o
		default:
			news = true
		}
	}
	if !news { // nothing newer: the recorded numbers keep their age
		return nil
	}
	data, err := json.Marshal(model.AILimits{Name: accountName("Claude", home, ".claude"), Windows: windows, UpdatedAt: now.UTC()})
	if err != nil {
		return err
	}
	return s.write(n, data)
}

func (s *Store) readLimits(n string) (model.AILimits, error) {
	var l model.AILimits
	f, err := s.root.OpenFile(n, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return l, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return l, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize))
	if err == nil {
		err = json.Unmarshal(data, &l)
	}
	if l.Name = cleanTitle(l.Name); err == nil && l.Name == "" {
		err = errMalformed
	}
	return l, err
}

// Limits returns the recorded limits of every Claude account, by name.
func (s *Store) Limits() ([]model.AILimits, error) {
	d, err := s.root.Open(".")
	if err != nil {
		return nil, err
	}
	defer d.Close()
	names, err := d.Readdirnames(-1)
	var out []model.AILimits
	for _, n := range names {
		if strings.HasPrefix(n, ".") || !strings.HasSuffix(n, fileExt) {
			continue
		}
		if l, err := s.readLimits(n); err == nil {
			out = append(out, l)
		}
	}
	slices.SortFunc(out, func(a, b model.AILimits) int { return strings.Compare(a.Name, b.Name) })
	return out, err
}

// accountName tells apart the settings directories of one agent: ~/.codex is
// "Codex", ~/.codex-work is "Codex work".
func accountName(agent, home, base string) string {
	b := filepath.Base(home)
	if !strings.HasPrefix(b, base) {
		return cleanTitle(agent + " " + b)
	}
	return cleanTitle(strings.TrimSpace(agent + " " + strings.Trim(strings.TrimPrefix(b, base), "-_. ")))
}

const (
	codexDays  = 3         // newest days with sessions to look in
	codexFiles = 5         // newest session files to look in
	codexTail  = 512 << 10 // of each file: the limits follow every answer
)

// CodexLimits reads the latest limits Codex wrote in its own session files, for
// home and the directories next to it named after it (~/.codex-work). Only the
// numbers are taken; a format kiu does not know yields nothing.
func CodexLimits(home string) []model.AILimits {
	homes, _ := filepath.Glob(globQuote(home) + "-*")
	var out []model.AILimits
	for _, h := range append([]string{home}, homes...) {
		var last model.AILimits // the newest file may hold older numbers than another
		for _, f := range newestSessions(filepath.Join(h, "sessions")) {
			if l, ok := codexFile(f); ok && (last.Windows == nil || l.UpdatedAt.After(last.UpdatedAt)) {
				last = l
			}
		}
		if last.Windows != nil {
			last.Name = accountName("Codex", h, ".codex")
			out = append(out, last)
		}
	}
	return out
}

func globQuote(s string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(s)
}

// newestSessions lists the latest files of sessions/YYYY/MM/DD, newest first.
// shortcut: a session older than codexDays that is still in use is not seen.
func newestSessions(root string) []string {
	var days []string
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth == 3 {
			days = append(days, dir)
			return
		}
		list, _ := os.ReadDir(dir) // sorted by name: by date
		for i := len(list) - 1; i >= 0 && len(days) < codexDays; i-- {
			if list[i].IsDir() {
				walk(filepath.Join(dir, list[i].Name()), depth+1)
			}
		}
	}
	walk(root, 0)
	type file struct {
		path string
		at   time.Time
	}
	var files []file
	for _, d := range days {
		list, _ := os.ReadDir(d)
		for _, e := range list {
			if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() && strings.HasSuffix(e.Name(), ".jsonl") {
				files = append(files, file{filepath.Join(d, e.Name()), fi.ModTime()})
			}
		}
	}
	slices.SortFunc(files, func(a, b file) int { return b.at.Compare(a.at) })
	var out []string
	for _, f := range files[:min(len(files), codexFiles)] {
		out = append(out, f.path)
	}
	return out
}

// codexFile finds the last limits in the tail of a session file.
func codexFile(path string) (model.AILimits, bool) {
	f, err := os.Open(path)
	if err != nil {
		return model.AILimits{}, false
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil && fi.Size() > codexTail {
		f.Seek(-codexTail, io.SeekEnd) // the first line is then cut, and skipped as invalid
	}
	data, _ := io.ReadAll(io.LimitReader(f, codexTail))
	lines := bytes.Split(data, []byte("\n"))
	type limit struct {
		Used    float64 `json:"used_percent"`
		Minutes int     `json:"window_minutes"`
		Reset   float64 `json:"resets_at"`
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if !bytes.Contains(lines[i], []byte(`"rate_limits":{`)) {
			continue
		}
		var in struct {
			At      time.Time `json:"timestamp"`
			Type    string    `json:"type"`
			Payload struct {
				Type   string `json:"type"`
				Limits struct {
					ID        string `json:"limit_id"`
					Primary   *limit `json:"primary"`
					Secondary *limit `json:"secondary"`
				} `json:"rate_limits"`
			} `json:"payload"`
		}
		// Other limit ids are extra limits of single models.
		if json.Unmarshal(lines[i], &in) != nil || in.Type != "event_msg" || in.Payload.Type != "token_count" ||
			(in.Payload.Limits.ID != "" && in.Payload.Limits.ID != "codex") {
			continue
		}
		out := model.AILimits{UpdatedAt: in.At}
		for _, l := range []*limit{in.Payload.Limits.Primary, in.Payload.Limits.Secondary} {
			if l != nil && l.Minutes > 0 {
				out.Windows = append(out.Windows, model.AIWindow{Minutes: l.Minutes, Used: l.Used, Reset: unix(l.Reset)})
			}
		}
		if len(out.Windows) > 0 {
			return out, true
		}
	}
	return model.AILimits{}, false
}
