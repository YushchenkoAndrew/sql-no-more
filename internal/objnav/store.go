package objnav

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// The limits of what is kept, so that a file that was edited or that grew over the
// years cannot take the memory of the program.
const (
	MaxEntries    = 1000
	MaxPinned     = 200
	maxFileBytes  = 4 << 20
	storeVersion  = 1
	maxNameLength = 256
)

// ErrTooManyPinned is for a favorite that would be more than MaxPinned.
var ErrTooManyPinned = errors.New("too many favorites: unpin one first")

// Entry is what is known of an object the person has used or pinned: how many
// times it was opened, when last, and whether it is a favorite. It is kept even
// when the object is no longer in the schema, so that a table that is dropped and
// created again, or that is on a database that is not loaded now, keeps its place.
type Entry struct {
	Object
	Count  int
	Last   time.Time
	Pinned bool
}

// Store keeps the entries of one connection in one file that only the owner can
// read. Nothing in it is ever sent to a database or run: it is names, counts and
// times.
type Store struct {
	path string

	mu      sync.Mutex
	entries map[string]*Entry
	loaded  bool
}

// OpenStore makes the store of the file. The file is read on first use and need not
// exist; an empty path is a store that is never written (for tests).
func OpenStore(path string) *Store { return &Store{path: path} }

type storeFile struct {
	Version int          `json:"version"`
	Objects []storedItem `json:"objects"`
}

type storedItem struct {
	Database string    `json:"database"`
	Schema   string    `json:"schema,omitempty"`
	Name     string    `json:"name"`
	View     bool      `json:"view,omitempty"`
	Count    int       `json:"count,omitempty"`
	Last     time.Time `json:"last,omitempty"`
	Pinned   bool      `json:"pinned,omitempty"`
}

// Entries is a copy of every entry, in no particular order.
func (s *Store) Entries() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.load()

	out := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, *e)
	}

	return out
}

// Touch records that the object was opened.
func (s *Store) Touch(o Object, now time.Time) error {
	if !o.valid() {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.load()

	e := s.entry(o)
	e.Object = o // the kind may have changed (a table made a view)
	e.Count++
	e.Last = now

	s.trim()

	return s.write()
}

// SetPinned makes the object a favorite, or not. A favorite that has never been
// opened has a count of zero.
func (s *Store) SetPinned(o Object, pinned bool, now time.Time) error {
	if !o.valid() {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.load()

	if pinned && !s.has(o) || pinned && !s.entries[o.Key()].Pinned {
		if s.pinned() >= MaxPinned {
			return ErrTooManyPinned
		}
	}

	e := s.entry(o)
	e.Object = o

	if e.Last.IsZero() {
		e.Last = now
	}

	e.Pinned = pinned

	if !pinned && e.Count == 0 {
		delete(s.entries, o.Key())
	}

	s.trim()

	return s.write()
}

// Forget drops an object from the entries: a table that is gone, or that was
// renamed, does not have to be looked at for ever.
func (s *Store) Forget(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.load()

	if _, ok := s.entries[key]; !ok {
		return nil
	}

	delete(s.entries, key)

	return s.write()
}

func (s *Store) has(o Object) bool {
	_, ok := s.entries[o.Key()]

	return ok
}

func (s *Store) entry(o Object) *Entry {
	e, ok := s.entries[o.Key()]
	if !ok {
		e = &Entry{Object: o}
		s.entries[o.Key()] = e
	}

	return e
}

func (s *Store) pinned() int {
	n := 0

	for _, e := range s.entries {
		if e.Pinned {
			n++
		}
	}

	return n
}

// trim drops the entries that are worth least, never a favorite, when there are
// more than MaxEntries: the ones that were opened longest ago, and fewest times.
func (s *Store) trim() {
	if len(s.entries) <= MaxEntries {
		return
	}

	var loose []*Entry

	for _, e := range s.entries {
		if !e.Pinned {
			loose = append(loose, e)
		}
	}

	sort.Slice(loose, func(i, j int) bool {
		a, b := loose[i], loose[j]

		switch {
		case !a.Last.Equal(b.Last):
			return a.Last.Before(b.Last)
		case a.Count != b.Count:
			return a.Count < b.Count
		}

		return a.Key() < b.Key()
	})

	for _, e := range loose {
		if len(s.entries) <= MaxEntries {
			break
		}

		delete(s.entries, e.Key())
	}
}

// load reads the file once. A file that cannot be read or is not what was written
// is treated as empty, entry by entry: what is wrong is dropped, what is right is
// kept, and the next write replaces the file.
func (s *Store) load() {
	if s.loaded {
		return
	}

	s.loaded = true
	s.entries = map[string]*Entry{}

	if s.path == "" {
		return
	}

	info, err := os.Stat(s.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return
	}

	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}

	var file storeFile
	if json.Unmarshal(raw, &file) != nil {
		return
	}

	for _, item := range file.Objects {
		o := Object{Database: item.Database, Schema: item.Schema, Name: item.Name, View: item.View}
		if !o.valid() || len(item.Name) > maxNameLength || len(item.Schema) > maxNameLength || len(item.Database) > maxNameLength {
			continue
		}

		if _, dup := s.entries[o.Key()]; dup {
			continue
		}

		s.entries[o.Key()] = &Entry{Object: o, Count: max(item.Count, 0), Last: item.Last, Pinned: item.Pinned}
	}

	s.trim()
}

// write replaces the file in one step, so a crash leaves the old one.
func (s *Store) write() error {
	if s.path == "" {
		return nil
	}

	file := storeFile{Version: storeVersion, Objects: make([]storedItem, 0, len(s.entries))}

	for _, e := range s.entries {
		file.Objects = append(file.Objects, storedItem{
			Database: e.Database, Schema: e.Schema, Name: e.Name, View: e.View,
			Count: e.Count, Last: e.Last, Pinned: e.Pinned,
		})
	}

	// The same entries give the same file.
	sort.Slice(file.Objects, func(i, j int) bool {
		a, b := file.Objects[i], file.Objects[j]

		return Object{Database: a.Database, Schema: a.Schema, Name: a.Name}.Key() < Object{Database: b.Database, Schema: b.Schema, Name: b.Name}.Key()
	})

	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}

	temp, err := os.CreateTemp(filepath.Dir(s.path), ".objects-*")
	if err != nil {
		return err
	}

	name := temp.Name()
	_, werr := temp.Write(raw)
	cerr := temp.Close()

	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(name)

		return err
	}

	if err := os.Chmod(name, 0o600); err != nil {
		_ = os.Remove(name)

		return err
	}

	if err := os.Rename(name, s.path); err != nil {
		_ = os.Remove(name)

		return err
	}

	return nil
}
