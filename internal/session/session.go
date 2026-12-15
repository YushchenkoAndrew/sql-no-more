// Package session keeps what was open when the program was left: the tabs, the
// text of the editors, the filter and the sort of the tables. It knows nothing
// of the screen. What it keeps is data about places, never something to run: a
// restored editor holds its text and is not run, and the program that restores
// it decides how a table is opened.
//
// The file has the text of the queries that were typed, which may hold
// secrets, so it is written for its owner only (0600, in a directory of 0700),
// and it is replaced as a whole (written to a file of its own, then renamed) so
// a crash leaves the old session and not half of a new one. A file that cannot
// be read, is of another version or is too big is not an error for the program:
// it is a session with nothing in it.
package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Version is the version of the file. A file of another version is not read.
const Version = 1

// The limits that keep the file small and a damaged one from doing harm.
const (
	MaxTabs      = 50
	MaxNameBytes = 256
	MaxWhere     = 10_000
	MaxTextBytes = 1 << 20
	MaxFileBytes = 4 << 20
)

// The kinds of tab.
const (
	KindTable  = "table"
	KindEditor = "editor"
)

// Tab is one tab.
type Tab struct {
	Kind string `json:"kind"`
	// Name is the title of the tab.
	Name string `json:"name,omitempty"`

	Database string `json:"database,omitempty"`

	// For a table: the table, the filter that was typed and the sort.
	Table         string `json:"table,omitempty"`
	Where         string `json:"where,omitempty"`
	SortColumn    string `json:"sort_column,omitempty"`
	SortDirection string `json:"sort_direction,omitempty"`

	// For an editor: the text and where the cursor was. TextDropped says that
	// the text was too long to keep.
	Text        string `json:"text,omitempty"`
	TextDropped bool   `json:"text_dropped,omitempty"`
	Row         int    `json:"row,omitempty"`
	Col         int    `json:"col,omitempty"`
}

// Session is the tabs of one connection.
type Session struct {
	Version int       `json:"version"`
	Saved   time.Time `json:"saved"`
	// Current is the index in Tabs of the tab that was in front.
	Current int   `json:"current"`
	Tabs    []Tab `json:"tabs"`
}

// ErrTooLarge is the error of a session that does not fit MaxFileBytes.
var ErrTooLarge = errors.New("the session is too large to keep")

// Clean returns the session as it may be used: tabs of an unknown kind or with
// what they need missing are dropped, what is too long is cut (a text is never
// cut: it is dropped, with a mark, because half a query is worse than none),
// and Current points at a tab that exists.
func (s Session) Clean() Session {
	out := Session{Version: Version, Saved: s.Saved}

	front := s.Current

	for index, tab := range s.Tabs {
		if len(out.Tabs) >= MaxTabs {
			break
		}

		clean, ok := tab.clean()
		if !ok {
			if index < front {
				front--
			}

			continue
		}

		out.Tabs = append(out.Tabs, clean)
	}

	out.Current = min(max(front, 0), max(len(out.Tabs)-1, 0))

	return out
}

func (t Tab) clean() (Tab, bool) {
	switch t.Kind {
	case KindTable:
		if t.Table == "" || len(t.Table) > MaxNameBytes || len(t.Database) > MaxNameBytes {
			return Tab{}, false
		}

		out := Tab{Kind: KindTable, Name: limit(t.Name, MaxNameBytes), Database: t.Database, Table: t.Table}

		if len(t.Where) <= MaxWhere {
			out.Where = t.Where
		}

		if t.SortColumn != "" && len(t.SortColumn) <= MaxNameBytes && (t.SortDirection == "ASC" || t.SortDirection == "DESC") {
			out.SortColumn, out.SortDirection = t.SortColumn, t.SortDirection
		}

		return out, valid(out.Table) && valid(out.Database) && valid(out.Where) && valid(out.SortColumn)
	case KindEditor:
		if len(t.Database) > MaxNameBytes {
			return Tab{}, false
		}

		out := Tab{Kind: KindEditor, Name: limit(t.Name, MaxNameBytes), Database: t.Database}

		if len(t.Text) > MaxTextBytes || t.TextDropped {
			out.TextDropped = true
		} else {
			out.Text = t.Text
			out.Row, out.Col = max(t.Row, 0), max(t.Col, 0)
		}

		return out, valid(out.Text) && valid(out.Database)
	}

	return Tab{}, false
}

// valid says that text is UTF-8 and has no NUL.
func valid(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

func limit(text string, n int) string {
	if len(text) <= n {
		if !valid(text) {
			return ""
		}

		return text
	}

	cut := text[:n]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}

	if !valid(cut) {
		return ""
	}

	return cut
}

// Encode is the bytes of the session as they are written: the same session
// gives the same bytes (the time of saving is not part of it), so a program can
// tell that nothing changed.
func Encode(s Session) ([]byte, error) {
	s = s.Clean()
	s.Saved = time.Time{}

	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}

	if len(data) > MaxFileBytes {
		return nil, ErrTooLarge
	}

	return data, nil
}

// Save writes the session to path, for its owner only, and replaces the file
// as a whole.
func Save(path string, s Session) error {
	s.Saved = time.Now().UTC()

	s = s.Clean()

	data, err := json.Marshal(s)
	if err != nil {
		return err
	}

	if len(data) > MaxFileBytes {
		return ErrTooLarge
	}

	return writeAtomic(path, data)
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("cannot make the folder of the session: %w", err)
	}

	file, err := os.CreateTemp(dir, ".session-*.tmp")
	if err != nil {
		return err
	}

	name := file.Name()

	cleanup := func() { _ = os.Remove(name) }

	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		cleanup()

		return err
	}

	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		cleanup()

		return err
	}

	if err := file.Sync(); err != nil {
		_ = file.Close()
		cleanup()

		return err
	}

	if err := file.Close(); err != nil {
		cleanup()

		return err
	}

	if err := os.Rename(name, path); err != nil {
		cleanup()

		return err
	}

	return nil
}

// Load reads the session at path. A file that is not there is a session with
// nothing in it. A file that is too big, is not JSON or is of another version is
// an error (and nothing to restore); the caller goes on without a session.
func Load(path string) (Session, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Session{Version: Version}, nil
	}

	if err != nil {
		return Session{}, err
	}

	if info.Size() > MaxFileBytes {
		return Session{}, ErrTooLarge
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Session{}, err
	}

	decoder := json.NewDecoder(bytes.NewReader(data))

	var s Session
	if err := decoder.Decode(&s); err != nil {
		return Session{}, fmt.Errorf("the session file is damaged: %w", err)
	}

	if s.Version != Version {
		return Session{}, fmt.Errorf("the session file is of version %d, not %d", s.Version, Version)
	}

	return s.Clean(), nil
}
