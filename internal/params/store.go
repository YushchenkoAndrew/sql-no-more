package params

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// The limits of what is kept, so that a file that was edited or grew cannot take
// the memory of the program.
const (
	maxRememberedQueries = 500
	maxRememberedParams  = 64
	maxRememberedBytes   = 4 << 10
	maxStoreFileBytes    = 8 << 20
)

// Store remembers the values typed for the saved queries of one connection, in
// one file that only the owner can read. A value in it is only ever data: it
// is read back as a Value and bound as an argument, never put into SQL.
type Store struct {
	path string

	mu      sync.Mutex
	queries map[string]map[string]Value
	loaded  bool
}

// OpenStore makes the store of the file. The file is read on first use and need
// not exist.
func OpenStore(path string) *Store { return &Store{path: path} }

type storeFile struct {
	Version int                         `json:"version"`
	Queries map[string]map[string]entry `json:"queries"`
}

type entry struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// Get returns the values remembered for a saved query (a copy), or nil.
func (s *Store) Get(name string) map[string]Value {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.load()
	got := s.queries[name]
	if len(got) == 0 {
		return nil
	}

	out := make(map[string]Value, len(got))
	for k, v := range got {
		out[k] = v
	}

	return out
}

// Put remembers the values for a saved query and writes the file. A value that
// is too long to be worth keeping (a document, a blob) is left out.
func (s *Store) Put(name string, values map[string]Value) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if name == "" {
		return errors.New("no name for the saved query")
	}
	s.load()

	keep := make(map[string]Value, len(values))
	for k, v := range values {
		if len(keep) >= maxRememberedParams {
			break
		}
		if len(v.Text) > maxRememberedBytes || len(k) > 256 {
			continue
		}
		keep[k] = v
	}

	if len(keep) == 0 {
		delete(s.queries, name)
	} else {
		if _, exists := s.queries[name]; !exists && len(s.queries) >= maxRememberedQueries {
			return errors.New("too many saved queries with remembered values")
		}
		s.queries[name] = keep
	}

	return s.write()
}

// Forget drops what is kept for a saved query.
func (s *Store) Forget(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.load()
	if _, ok := s.queries[name]; !ok {
		return nil
	}
	delete(s.queries, name)

	return s.write()
}

// load reads the file once. A file that cannot be read or is not what was
// written is treated as empty, entry by entry: what is wrong is dropped, what is
// right is kept, and the next write replaces the file.
func (s *Store) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.queries = map[string]map[string]Value{}

	info, err := os.Stat(s.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxStoreFileBytes {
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

	for name, byKey := range file.Queries {
		if len(s.queries) >= maxRememberedQueries {
			break
		}
		values := map[string]Value{}
		for key, e := range byKey {
			kind, ok := ParseKind(e.Kind)
			if !ok || len(e.Text) > maxRememberedBytes || len(values) >= maxRememberedParams {
				continue
			}
			values[key] = Value{Kind: kind, Text: e.Text}
		}
		if len(values) > 0 {
			s.queries[name] = values
		}
	}
}

// write replaces the file in one step, so a crash leaves the old one.
func (s *Store) write() error {
	file := storeFile{Version: 1, Queries: make(map[string]map[string]entry, len(s.queries))}

	names := make([]string, 0, len(s.queries))
	for name := range s.queries {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		byKey := make(map[string]entry, len(s.queries[name]))
		for key, v := range s.queries[name] {
			byKey[key] = entry{Kind: v.Kind.String(), Text: v.Text}
		}
		file.Queries[name] = byKey
	}

	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(s.path), ".params-*")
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
