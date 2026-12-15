// Package resultdiff keeps snapshots of results and compares a result with one:
// which rows were added, which removed, which changed and in which cells. It has
// no dependency on the terminal, the database drivers or the table.
//
// A snapshot is deliberately old data. The rule that an answer arriving late is
// dropped (Stale Data) is about what a table shows as current; a snapshot is
// kept on purpose, is always shown with the time it was taken, and is never
// shown as the current result.
package resultdiff

import (
	"errors"
	"fmt"
	"time"

	"github.com/jorgerojas26/lazysql/internal/resultbudget"
)

// A Snapshot is a copy of a result: its columns and its rows, as the cells were
// shown (a NULL and an empty text keep their markers, so they stay different).
type Snapshot struct {
	// ID counts up in a History; the oldest has the smallest.
	ID    int
	Taken time.Time
	// Label says where the rows came from: the query, or the table.
	Label   string
	Columns []string
	Rows    [][]string
	// Key is the primary key of the table the rows came from, when it is known:
	// the columns to match rows by.
	Key []string
	// Partial says the result was cut short (the row limit, an error part of
	// the way): rows that were not read are not in it, so a comparison with it
	// shows them as added or removed.
	Partial bool
	// Bytes is an estimate of what the snapshot takes of memory.
	Bytes int64
}

// ErrNoColumns is for a result that has no header: there is nothing to keep.
var ErrNoColumns = errors.New("the result has no columns")

// NewSnapshot copies a result. records[0] is the header and the rest are rows,
// as the table holds them. The copy shares nothing with records that could be
// written later: the rows and the columns are new slices.
func NewSnapshot(label string, records [][]string, key []string, now time.Time) (Snapshot, error) {
	if len(records) == 0 || len(records[0]) == 0 {
		return Snapshot{}, ErrNoColumns
	}

	snap := Snapshot{
		Taken:   now,
		Label:   label,
		Columns: append([]string(nil), records[0]...),
		Rows:    make([][]string, 0, len(records)-1),
		Key:     append([]string(nil), key...),
	}

	snap.Bytes = resultbudget.RowSize(snap.Columns)
	for _, row := range records[1:] {
		copied := append([]string(nil), row...)
		snap.Rows = append(snap.Rows, copied)
		snap.Bytes += resultbudget.RowSize(copied)
	}

	return snap, nil
}

// Limits bound what a History keeps.
type Limits struct {
	// PerTab is how many snapshots are kept; the oldest is dropped for a new one.
	PerTab int
	// Bytes is the most memory the snapshots together may take. A snapshot that
	// is larger than this is refused; otherwise the oldest are dropped until the
	// new one fits.
	Bytes int64
}

// Default limits: five snapshots, 32 MB.
const (
	DefaultPerTab = 5
	DefaultBytes  = 32 << 20
)

// Normalised replaces a limit that is not positive with its default.
func (l Limits) Normalised() Limits {
	if l.PerTab <= 0 {
		l.PerTab = DefaultPerTab
	}
	if l.Bytes <= 0 {
		l.Bytes = DefaultBytes
	}

	return l
}

// TooLargeError says that one snapshot is more than the memory allowed.
type TooLargeError struct {
	Bytes, Limit int64
	Rows         int
}

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("%d rows take about %d MB, more than the %d MB allowed for snapshots (snapshot_memory_mb)",
		e.Rows, (e.Bytes+(1<<20)-1)>>20, e.Limit>>20)
}

// History is the snapshots of one editor tab, the oldest first. It is not safe
// for concurrent use; its owner keeps it behind a lock.
type History struct {
	limits Limits
	snaps  []Snapshot
	next   int
	bytes  int64
}

// NewHistory makes an empty history with limits (not positive ones are the
// default).
func NewHistory(limits Limits) *History {
	return &History{limits: limits.Normalised(), next: 1}
}

// SetLimits changes the limits and drops the oldest snapshots that no longer fit.
func (h *History) SetLimits(limits Limits) (dropped int) {
	h.limits = limits.Normalised()

	return h.trim(0, 0)
}

// Add keeps a snapshot, gives it its ID and drops the oldest ones that do not
// fit with it. It says how many were dropped. A snapshot larger than the whole
// allowance is refused and nothing is dropped.
func (h *History) Add(snap Snapshot) (stored Snapshot, dropped int, err error) {
	if snap.Bytes > h.limits.Bytes {
		return Snapshot{}, 0, &TooLargeError{Bytes: snap.Bytes, Limit: h.limits.Bytes, Rows: len(snap.Rows)}
	}

	dropped = h.trim(snap.Bytes, 1)

	snap.ID = h.next
	h.next++
	h.snaps = append(h.snaps, snap)
	h.bytes += snap.Bytes

	return snap, dropped, nil
}

// trim drops the oldest snapshots until there is room for `adding` more
// snapshots of together extra bytes.
func (h *History) trim(extra int64, adding int) (dropped int) {
	for len(h.snaps) > 0 && (len(h.snaps)+adding > h.limits.PerTab || h.bytes+extra > h.limits.Bytes) {
		h.bytes -= h.snaps[0].Bytes
		h.snaps[0] = Snapshot{} // let the rows go
		h.snaps = h.snaps[1:]
		dropped++
	}

	return dropped
}

// List is the snapshots, the newest first.
func (h *History) List() []Snapshot {
	out := make([]Snapshot, len(h.snaps))
	for i, s := range h.snaps {
		out[len(h.snaps)-1-i] = s
	}

	return out
}

// Len is how many snapshots are kept.
func (h *History) Len() int { return len(h.snaps) }

// Bytes is what the snapshots take, as estimated.
func (h *History) Bytes() int64 { return h.bytes }

// Get finds a snapshot by its ID.
func (h *History) Get(id int) (Snapshot, bool) {
	for _, s := range h.snaps {
		if s.ID == id {
			return s, true
		}
	}

	return Snapshot{}, false
}

// Remove drops a snapshot.
func (h *History) Remove(id int) bool {
	for i, s := range h.snaps {
		if s.ID == id {
			h.bytes -= s.Bytes
			h.snaps = append(h.snaps[:i:i], h.snaps[i+1:]...)

			return true
		}
	}

	return false
}
