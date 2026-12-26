package agents

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	fileExt     = ".json"
	maxFileSize = 64 << 10
)

// Session is one stored agent session.
type Session struct {
	Agent     string    `json:"agent"`
	ID        string    `json:"id"` // hash of agent and session id
	CWD       string    `json:"cwd"`
	Title     string    `json:"title,omitempty"`
	State     State     `json:"state"`
	Tool      string    `json:"tool,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
	AskedAt   time.Time `json:"asked_at,omitzero"` // when the current permission request or question came
	PID       int       `json:"pid,omitempty"`     // the agent process at the last prompt, 0 when unknown
	Stale     bool      `json:"-"`
}

// DefaultDir is $XDG_STATE_HOME/kiu/agents, or ~/.local/state/kiu/agents.
func DefaultDir() (string, error) {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" && filepath.IsAbs(d) {
		return filepath.Join(d, "kiu", "agents"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "kiu", "agents"), nil
}

// Store is a checked state directory. Every operation goes through an os.Root
// opened on the checked directory, so replacing the path afterwards (for
// example with a symlink) cannot redirect reads, writes or deletions.
type Store struct {
	dir  string
	root *os.Root
}

// Open checks the directory and, when create is true, creates it (mode 0700).
// It refuses a symlink (for the directory and its parent), a non-directory, a
// directory owned by someone else and a group- or world-writable directory.
func Open(dir string, create bool) (*Store, error) {
	parent := filepath.Dir(dir)
	if create {
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return nil, err
		}
	}
	// The parent is checked before anything is created inside it.
	if err := notSymlink(parent); err != nil {
		return nil, err
	}
	if create {
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	if err := notSymlink(dir); err != nil {
		return nil, err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	rfi, err := root.Stat(".")
	if err == nil && !os.SameFile(fi, rfi) {
		err = fmt.Errorf("%s changed while being opened", dir)
	}
	if err == nil && rfi.Mode().Perm()&0o022 != 0 {
		err = fmt.Errorf("%s is group- or world-writable; run: chmod 700 %s", dir, dir)
	}
	if err == nil {
		if st, ok := rfi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
			err = fmt.Errorf("%s is not owned by the current user", dir)
		}
	}
	if err != nil {
		root.Close()
		return nil, err
	}
	return &Store{dir: dir, root: root}, nil
}

func notSymlink(p string) error {
	fi, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symlink; refusing to use it", p)
	}
	return nil
}

// Close releases the directory.
func (s *Store) Close() error { return s.root.Close() }

// name is the file name of a session: a hash, never the raw id.
func name(agent, sessionID string) string {
	sum := sha256.Sum256([]byte(agent + "\x00" + sessionID))
	return hex.EncodeToString(sum[:16]) + fileExt
}

// Apply records an event.
func (s *Store) Apply(ev Event, now time.Time) error {
	n := name(ev.Agent, ev.SessionID)
	unlock, _ := s.lock() // without the lock the event is still worth recording
	defer unlock()
	if ev.Remove {
		return s.remove(n)
	}
	cur, err := s.read(n) // nothing recorded yet: an empty session
	var asked time.Time
	if ev.State == NeedsPermission || ev.State == NeedsAnswer {
		asked = now.UTC()
		if cur.State == ev.State && ev.Tool == "" { // the same request notified again
			asked = cur.AskedAt
		}
	}
	if !ev.HasTitle {
		ev.Title = cur.Title
	}
	if !ev.Prompt {
		ev.PID = cur.PID
		waiting := err == nil && cur.State == NeedsPermission && cur.Tool != ""
		switch {
		case ev.ToolDone:
			if waiting && cur.Tool != ev.Tool {
				// shortcut: two parallel calls of the same tool look alike, because
				// PermissionRequest carries no tool_use_id; match ids if it ever does.
				return nil // a parallel tool ended; this one still waits
			}
			ev.Tool = ""
		case waiting && ev.State == NeedsPermission && ev.Tool == "":
			ev.Tool = cur.Tool // permission_prompt repeats the request without the tool
		}
	}
	data, err := json.Marshal(Session{Agent: ev.Agent, ID: strings.TrimSuffix(n, fileExt), CWD: ev.CWD, Title: ev.Title,
		State: ev.State, Tool: ev.Tool, PID: ev.PID, UpdatedAt: now.UTC(), AskedAt: asked})
	if err != nil {
		return err
	}
	return s.write(n, data)
}

// write stores data atomically: a private temporary file, then a rename. No sync:
// the state is transient and must not slow the agent down.
func (s *Store) write(n string, data []byte) error {
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmp := ".tmp-" + hex.EncodeToString(rnd[:])
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		// rename replaces the entry itself; it never writes through a symlink.
		err = s.root.Rename(tmp, n)
	}
	if err != nil {
		s.root.Remove(tmp)
	}
	return err
}

// remove deletes a regular file of the directory; anything else is left alone.
func (s *Store) remove(n string) error {
	fi, err := s.root.Lstat(n)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file; not removed", n)
	}
	return s.root.Remove(n)
}

// lock serialises hooks and the clean-up across processes. It gives up after
// about 100 ms, so a hook never holds the agent back.
func (s *Store) lock() (unlock func(), ok bool) {
	f, err := s.root.Open(".") // the directory itself: no extra file
	if err != nil {
		return func() {}, false
	}
	for range 20 {
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			return func() { f.Close() }, true // closing releases the lock
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.Close()
	return func() {}, false
}

// removeUnchanged deletes n unless a hook has rewritten it since seen was read.
// When the lock is busy the file stays until the next refresh.
func (s *Store) removeUnchanged(n string, seen os.FileInfo) {
	unlock, ok := s.lock()
	defer unlock()
	if !ok {
		return
	}
	if fi, err := s.root.Lstat(n); err == nil && os.SameFile(fi, seen) && fi.ModTime().Equal(seen.ModTime()) {
		s.remove(n)
	}
}

// List returns the sessions, newest first. Sessions idle for longer than
// staleAfter are marked stale; those idle for more than twice that are deleted,
// as are malformed regular files.
func (s *Store) List(now time.Time, staleAfter time.Duration) ([]Session, error) {
	d, err := s.root.Open(".")
	if err != nil {
		return nil, err
	}
	entries, err := d.ReadDir(-1)
	d.Close()
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, fileExt) || strings.HasPrefix(n, ".") || !e.Type().IsRegular() {
			continue
		}
		seen, err := s.root.Lstat(n)
		if err != nil {
			continue
		}
		sess, err := s.read(n)
		if err != nil {
			if errors.Is(err, errMalformed) {
				s.removeUnchanged(n, seen)
			}
			continue
		}
		idle := now.Sub(sess.UpdatedAt)
		if idle > 2*staleAfter {
			s.removeUnchanged(n, seen)
			continue
		}
		sess.Stale = idle > staleAfter
		out = append(out, sess)
	}
	sortSessions(out)
	return out, nil
}

var errMalformed = errors.New("malformed session file")

// read opens a session file without following symlinks and with a size limit.
func (s *Store) read(n string) (Session, error) {
	f, err := s.root.OpenFile(n, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return Session{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return Session{}, err
	}
	if !fi.Mode().IsRegular() {
		return Session{}, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return Session{}, err
	}
	var sess Session
	if len(data) > maxFileSize || json.Unmarshal(data, &sess) != nil {
		return Session{}, errMalformed
	}
	if sess.State == "waiting_input" { // written by v0.1.0 from idle_prompt, which only follows a finished turn
		sess.State = TurnFinished
	}
	if sess.UpdatedAt.IsZero() ||
		strings.TrimSuffix(n, fileExt) != sess.ID || (sess.Agent != "claude" && sess.Agent != "codex") ||
		!knownState(sess.State) {
		return Session{}, errMalformed
	}
	sess.CWD, sess.Tool, sess.Title = cleanCWD(sess.CWD), cleanTool(sess.Tool), cleanTitle(sess.Title)
	return sess, nil
}

// sortSessions puts fresh sessions first, then by urgency, then newest first.
func sortSessions(s []Session) {
	rank := map[State]int{NeedsPermission: 0, NeedsAnswer: 0, TurnFinished: 1, Working: 2, Background: 2}
	sort.SliceStable(s, func(i, j int) bool {
		a, b := s[i], s[j]
		if a.Stale != b.Stale {
			return !a.Stale
		}
		if rank[a.State] != rank[b.State] {
			return rank[a.State] < rank[b.State]
		}
		return a.UpdatedAt.After(b.UpdatedAt)
	})
}

func knownState(s State) bool {
	switch s {
	case NeedsPermission, NeedsAnswer, Working, Background, TurnFinished:
		return true
	}
	return false
}
