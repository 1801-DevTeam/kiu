package agents

import (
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
	State     State     `json:"state"`
	Tool      string    `json:"tool,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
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

// Store is a checked state directory.
type Store struct{ dir string }

// Open checks the directory and, when create is true, creates it (mode 0700).
// It refuses a symlink, a non-directory, a directory owned by someone else and a
// group- or world-writable directory.
func Open(dir string, create bool) (*Store, error) {
	if create {
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return nil, err
		}
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		return nil, fmt.Errorf("%s is a symlink; refusing to use it", dir)
	case !fi.IsDir():
		return nil, fmt.Errorf("%s is not a directory", dir)
	case fi.Mode().Perm()&0o022 != 0:
		return nil, fmt.Errorf("%s is group- or world-writable; run: chmod 700 %s", dir, dir)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		return nil, fmt.Errorf("%s is not owned by the current user", dir)
	}
	return &Store{dir: dir}, nil
}

// name is the file name of a session: a hash, never the raw id.
func name(agent, sessionID string) string {
	sum := sha256.Sum256([]byte(agent + "\x00" + sessionID))
	return hex.EncodeToString(sum[:16]) + fileExt
}

// Apply records an event.
func (s *Store) Apply(ev Event, now time.Time) error {
	n := name(ev.Agent, ev.SessionID)
	if ev.Remove {
		return s.remove(n)
	}
	data, err := json.Marshal(Session{Agent: ev.Agent, ID: strings.TrimSuffix(n, fileExt), CWD: ev.CWD,
		State: ev.State, Tool: ev.Tool, UpdatedAt: now.UTC()})
	if err != nil {
		return err
	}
	return s.write(n, data)
}

// write stores data atomically: a private temporary file, then a rename.
func (s *Store) write(n string, data []byte) error {
	tmp, err := os.CreateTemp(s.dir, ".tmp-*") // O_EXCL, mode 0600
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// rename replaces the entry itself; it never writes through a symlink.
	if err := os.Rename(tmp.Name(), filepath.Join(s.dir, n)); err != nil {
		return err
	}
	ok = true
	return nil
}

// remove deletes a regular file of the directory; anything else is left alone.
func (s *Store) remove(n string) error {
	p := filepath.Join(s.dir, n)
	fi, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file; not removed", p)
	}
	return os.Remove(p)
}

// List returns the sessions, newest first. Sessions idle for longer than
// staleAfter are marked stale; those idle for more than twice that are deleted,
// as are malformed regular files.
func (s *Store) List(now time.Time, staleAfter time.Duration) ([]Session, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, fileExt) || strings.HasPrefix(n, ".") || !e.Type().IsRegular() {
			continue
		}
		sess, err := s.read(n)
		if err != nil {
			if errors.Is(err, errMalformed) {
				s.remove(n)
			}
			continue
		}
		idle := now.Sub(sess.UpdatedAt)
		if idle > 2*staleAfter {
			s.remove(n)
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
	f, err := os.OpenFile(filepath.Join(s.dir, n), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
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
	if len(data) > maxFileSize || json.Unmarshal(data, &sess) != nil || sess.UpdatedAt.IsZero() ||
		strings.TrimSuffix(n, fileExt) != sess.ID {
		return Session{}, errMalformed
	}
	sess.CWD, sess.Tool = cleanCWD(sess.CWD), cleanTool(sess.Tool)
	return sess, nil
}

// sortSessions puts fresh sessions first, then by urgency, then newest first.
func sortSessions(s []Session) {
	rank := map[State]int{NeedsPermission: 0, WaitingInput: 1, TurnFinished: 2, Working: 3}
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
