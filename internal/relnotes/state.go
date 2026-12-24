package relnotes

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tattsun/collie/internal/auth"
	"github.com/tattsun/collie/internal/fsutil"
)

// Who read what. Each user has read the notes up to a version, kept in
// their folder on the server (users/<id>/release-notes.json) by the notes'
// prefix, so that a build with other names ("acme-v1.52.0" after
// "v0.7.68") starts over rather than comparing them.
//
// Without a version read yet:
//   - A user who existed before this server first had notes so named
//     (release-notes.json in the data folder, written when it first
//     starts with them) has read up to FirstUnread versions below the
//     newest then: they see those as new, and every version since.
//   - Anyone else is new here and has read everything there is when Collie
//     first looks: nobody starts with all the past versions to read.

// FirstUnread is how many of the newest versions users who were there
// before see as new, the first time the server has notes.
const FirstUnread = 3

// Store keeps who read what.
type Store struct {
	dir   string
	notes *Notes
	// since is when the server first had notes of their prefix (unix ms)
	// and the newest version then.
	since since

	mu sync.Mutex
}

type since struct {
	At      int64  `json:"at"`
	Version string `json:"version"`
}

type serverFile struct {
	// First is, by prefix, when the server first had notes so named.
	First map[string]since `json:"first"`
}

type userFile struct {
	// Read is the version read up to, by prefix.
	Read map[string]string `json:"read"`
}

// Open opens the read state in dataDir for notes (nil or none: nothing to
// read), noting now as when the server first had them if it hadn't. The
// store works whatever the error says: a server file that can't be read
// is taken as missing (so everyone there now counts as there before), one
// that can't be written is kept in memory until the next start.
func Open(dataDir string, notes *Notes, now time.Time) (*Store, error) {
	s := &Store{dir: dataDir, notes: notes}
	if notes.Newest() == "" {
		return s, nil
	}
	path := filepath.Join(dataDir, "release-notes.json")
	var f serverFile
	var bad error
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &f); err != nil {
			bad, f = fmt.Errorf("%s: %w (started over)", path, err), serverFile{}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		bad = err
	}
	if got, ok := f.First[notes.scheme]; ok {
		s.since = got
		return s, bad
	}
	if f.First == nil {
		f.First = map[string]since{}
	}
	s.since = since{At: now.UnixMilli(), Version: notes.Newest()}
	f.First[notes.scheme] = s.since
	b, err := json.MarshalIndent(f, "", "  ")
	if err == nil {
		err = fsutil.WriteFile(path, b, 0o600)
	}
	return s, errors.Join(bad, err)
}

// Notes are the notes the store keeps the reading of.
func (s *Store) Notes() *Notes { return s.notes }

func (s *Store) userPath(uid string) string {
	if uid == "" || uid == "." || uid == ".." || strings.ContainsAny(uid, `/\`) {
		return ""
	}
	return filepath.Join(s.dir, "users", uid, "release-notes.json")
}

func (s *Store) readUser(uid string) userFile {
	var f userFile
	if p := s.userPath(uid); p != "" {
		b, err := os.ReadFile(p)
		if err == nil {
			err = json.Unmarshal(b, &f)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("release notes read by %s: %v", uid, err)
		}
	}
	if f.Read == nil {
		f.Read = map[string]string{}
	}
	return f
}

func (s *Store) writeUser(uid string, f userFile) error {
	p := s.userPath(uid)
	if p == "" {
		return fmt.Errorf("no such user %q", uid)
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return fsutil.WriteFile(p, b, 0o600)
}

// ReadUpTo is the version u has read the notes up to ("": none of them).
// For someone new here that is the newest, kept from now on.
func (s *Store) ReadUpTo(u auth.User) (string, error) {
	if s.notes.Newest() == "" {
		return "", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.readUser(u.ID)
	if v, ok := f.Read[s.notes.scheme]; ok {
		return v, nil
	}
	if u.CreatedAt < s.since.At {
		return s.notes.olderBy(s.since.Version, FirstUnread), nil
	}
	f.Read[s.notes.scheme] = s.notes.Newest()
	return s.notes.Newest(), s.writeUser(u.ID, f)
}

// ErrUnknownVersion: there are no notes of that version.
var ErrUnknownVersion = errors.New("no release notes of that version")

// MarkRead notes that u has read the notes up to version v (never back to
// an older one).
func (s *Store) MarkRead(u auth.User, v string) error {
	if !s.notes.Has(v) {
		return ErrUnknownVersion
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.readUser(u.ID)
	if cur, ok := f.Read[s.notes.scheme]; ok && !s.notes.newer(v, cur) {
		return nil
	}
	f.Read[s.notes.scheme] = v
	return s.writeUser(u.ID, f)
}

// Unread is the notes after version read, newest first.
func (s *Store) Unread(read string) []Note {
	var out []Note
	for _, n := range s.notes.List() {
		if s.notes.newer(n.Version, read) {
			out = append(out, n)
		}
	}
	return out
}
