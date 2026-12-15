package resultdiff

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

// KeySource says where the columns that rows are matched by came from.
type KeySource uint8

const (
	// KeyNone: no key. Rows are matched as whole rows, so a row that changed
	// is a row removed and a row added.
	KeyNone KeySource = iota
	// KeyChosen: the person chose the columns.
	KeyChosen
	// KeyPrimary: the primary key of the table.
	KeyPrimary
)

// String names the source for the screen.
func (k KeySource) String() string {
	switch k {
	case KeyChosen:
		return "chosen key"
	case KeyPrimary:
		return "primary key"
	}

	return "no key"
}

// Options say how to compare.
type Options struct {
	// Key is the columns to match rows by, chosen by the person. It wins over Prefer.
	Key []string
	// Prefer is the key to use when Key is empty and every column of it is in both
	// results (the primary key of the table).
	Prefer []string
	// MaxRows bounds the rows of the two results together. Zero is the default.
	MaxRows int
}

// DefaultMaxRows is how many rows, before and after together, are compared.
const DefaultMaxRows = 400000

// Errors of Compare.
var (
	ErrTooLarge = errors.New("too many rows to compare")
	ErrNoCommon = errors.New("the two results have no column in common")
)

// A KeyMissingError says that a column that was to be the key is not in both
// results.
type KeyMissingError struct {
	Column string
	// In says which result lacks it.
	In string
}

func (e *KeyMissingError) Error() string {
	return fmt.Sprintf("the key column %q is not in the %s", e.Column, e.In)
}

// A Change is a row that is only in one result, or that is in both and is not
// the same.
type Change struct {
	// Key is the values of the key columns, empty without a key.
	Key []string
	// Before and After are the rows, as indexes into Diff.BeforeRows and
	// Diff.AfterRows; -1 where the row is not in that result.
	Before, After int
	// Cols are the columns that differ, as indexes into Diff.Columns, for a
	// modified row.
	Cols []int
	// Ambiguous: the key is not unique on one side or both, so the row could
	// not be matched with certainty (see Diff.Duplicates).
	Ambiguous bool
}

// A Duplicate is a key that more than one row has, in one result or both.
type Duplicate struct {
	Key           []string
	Before, After int
}

// Diff is what Compare found. The rows it points to are those of the two
// results, which it holds.
type Diff struct {
	// Columns are the columns in both results, in the order of the new one.
	Columns []string
	// BeforeCols and AfterCols give, for each of Columns, where it is in the rows.
	BeforeCols, AfterCols []int
	KeyColumns            []string
	// KeyIndexes are KeyColumns as indexes into Columns.
	KeyIndexes []int
	Source     KeySource

	BeforeRows, AfterRows [][]string

	Added, Removed, Modified []Change
	Unchanged                int

	// ColumnsAdded are columns only in the new result, ColumnsRemoved only in
	// the snapshot: they are not compared.
	ColumnsAdded, ColumnsRemoved []string

	// Duplicates are the keys that are not unique. NullKeys counts the rows whose
	// key has a NULL, which cannot be matched by it; they are compared as whole
	// rows.
	Duplicates []Duplicate
	NullKeys   struct{ Before, After int }
}

// Same reports that there is no difference at all.
func (d *Diff) Same() bool {
	return len(d.Added) == 0 && len(d.Removed) == 0 && len(d.Modified) == 0 &&
		len(d.ColumnsAdded) == 0 && len(d.ColumnsRemoved) == 0
}

// Compare sets a result against a snapshot. after is the result as the table
// holds it: after[0] is the header.
func Compare(before Snapshot, after [][]string, opts Options) (*Diff, error) {
	if len(after) == 0 || len(after[0]) == 0 {
		return nil, ErrNoColumns
	}

	limit := opts.MaxRows
	if limit <= 0 {
		limit = DefaultMaxRows
	}
	if len(before.Rows)+len(after)-1 > limit {
		return nil, fmt.Errorf("%w: %d rows, at most %d", ErrTooLarge, len(before.Rows)+len(after)-1, limit)
	}

	diff := &Diff{BeforeRows: before.Rows, AfterRows: after[1:]}
	diff.pairColumns(before.Columns, after[0])
	if len(diff.Columns) == 0 {
		return nil, ErrNoCommon
	}

	if err := diff.chooseKey(opts); err != nil {
		return nil, err
	}

	diff.match()
	diff.order()

	return diff, nil
}

// pairColumns finds the columns that are in both results. A name that is used
// twice in a result (a join of two tables with an id each) is paired by order.
func (d *Diff) pairColumns(before, after []string) {
	seen := map[string][]int{}
	for i, name := range before {
		seen[name] = append(seen[name], i)
	}

	used := map[string]int{}
	taken := make([]bool, len(before))

	for i, name := range after {
		k := used[name]
		used[name]++

		if k < len(seen[name]) {
			d.Columns = append(d.Columns, name)
			d.AfterCols = append(d.AfterCols, i)
			d.BeforeCols = append(d.BeforeCols, seen[name][k])
			taken[seen[name][k]] = true

			continue
		}

		d.ColumnsAdded = append(d.ColumnsAdded, name)
	}

	for i, name := range before {
		if !taken[i] {
			d.ColumnsRemoved = append(d.ColumnsRemoved, name)
		}
	}
}

// chooseKey settles the columns that rows are matched by.
func (d *Diff) chooseKey(opts Options) error {
	index := func(name string) int {
		for i, c := range d.Columns {
			if c == name {
				return i
			}
		}

		return -1
	}

	use := func(names []string, source KeySource) error {
		for _, name := range names {
			at := index(name)
			if at < 0 {
				in := "snapshot or the result"
				for _, c := range d.ColumnsRemoved {
					if c == name {
						in = "new result"
					}
				}
				for _, c := range d.ColumnsAdded {
					if c == name {
						in = "snapshot"
					}
				}

				return &KeyMissingError{Column: name, In: in}
			}

			d.KeyColumns = append(d.KeyColumns, name)
			d.KeyIndexes = append(d.KeyIndexes, at)
		}
		d.Source = source

		return nil
	}

	if len(opts.Key) > 0 {
		return use(dedupe(opts.Key), KeyChosen)
	}

	if len(opts.Prefer) > 0 {
		complete := true
		for _, name := range opts.Prefer {
			if index(name) < 0 {
				complete = false
			}
		}
		if complete {
			return use(dedupe(opts.Prefer), KeyPrimary)
		}
	}

	return nil
}

func dedupe(names []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}

	return out
}

// side is the rows of one result, grouped.
type side struct {
	rows  [][]string
	cols  []int
	byKey map[string][]int
	// loose are the rows that have no usable key: no key at all, or a NULL in it.
	loose []int
}

func (d *Diff) match() {
	before := d.group(d.BeforeRows, d.BeforeCols, &d.NullKeys.Before)
	after := d.group(d.AfterRows, d.AfterCols, &d.NullKeys.After)

	keys := make([]string, 0, len(before.byKey)+len(after.byKey))
	for k := range before.byKey {
		keys = append(keys, k)
	}
	for k := range after.byKey {
		if _, both := before.byKey[k]; !both {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	for _, k := range keys {
		b, a := before.byKey[k], after.byKey[k]

		switch {
		case len(b) == 1 && len(a) == 1:
			d.compareRows(b[0], a[0], false)
		case len(a) == 0:
			for _, i := range b {
				d.Removed = append(d.Removed, Change{Key: d.keyOf(d.BeforeRows[i], d.BeforeCols), Before: i, After: -1, Ambiguous: len(b) > 1})
			}
			if len(b) > 1 {
				d.Duplicates = append(d.Duplicates, Duplicate{Key: d.keyOf(d.BeforeRows[b[0]], d.BeforeCols), Before: len(b)})
			}
		case len(b) == 0:
			for _, i := range a {
				d.Added = append(d.Added, Change{Key: d.keyOf(d.AfterRows[i], d.AfterCols), Before: -1, After: i, Ambiguous: len(a) > 1})
			}
			if len(a) > 1 {
				d.Duplicates = append(d.Duplicates, Duplicate{Key: d.keyOf(d.AfterRows[a[0]], d.AfterCols), After: len(a)})
			}
		default:
			// The key is not unique on one side: rows cannot be paired by it, so
			// the same rows cancel and the others are reported, as uncertain.
			d.Duplicates = append(d.Duplicates, Duplicate{Key: d.keyOf(d.AfterRows[a[0]], d.AfterCols), Before: len(b), After: len(a)})
			d.wholeRows(b, a, true)
		}
	}

	// Rows with no key to match by, and rows whose key is NULL, are matched as
	// they are.
	d.wholeRows(before.loose, after.loose, false)
}

// group sorts the rows of a result by their key.
func (d *Diff) group(rows [][]string, cols []int, nulls *int) side {
	s := side{rows: rows, cols: cols, byKey: map[string][]int{}}

	for i, row := range rows {
		if len(d.KeyIndexes) == 0 {
			s.loose = append(s.loose, i)

			continue
		}

		key, ok := d.encodeKey(row, cols)
		if !ok {
			*nulls++
			s.loose = append(s.loose, i)

			continue
		}

		s.byKey[key] = append(s.byKey[key], i)
	}

	return s
}

// encodeKey makes one string of the key cells of a row. It is false when a key
// cell is NULL (or the row is too short to have it): such a row has no key.
func (d *Diff) encodeKey(row []string, cols []int) (string, bool) {
	var b strings.Builder

	for _, at := range d.KeyIndexes {
		c := cols[at]
		if c >= len(row) || row[c] == cellmark.Null {
			return "", false
		}

		// A length first, so that ("ab","c") and ("a","bc") are two keys.
		b.WriteString(strconv.Itoa(len(row[c])))
		b.WriteByte(':')
		b.WriteString(row[c])
		b.WriteByte('|')
	}

	return b.String(), true
}

func (d *Diff) keyOf(row []string, cols []int) []string {
	if len(d.KeyIndexes) == 0 {
		return nil
	}

	key := make([]string, len(d.KeyIndexes))
	for i, at := range d.KeyIndexes {
		if c := cols[at]; c < len(row) {
			key[i] = row[c]
		}
	}

	return key
}

// compareRows sets the row of the snapshot against the row of the result that
// has its key.
func (d *Diff) compareRows(b, a int, ambiguous bool) {
	var changed []int

	for i := range d.Columns {
		if cell(d.BeforeRows[b], d.BeforeCols[i]) != cell(d.AfterRows[a], d.AfterCols[i]) {
			changed = append(changed, i)
		}
	}

	if len(changed) == 0 {
		d.Unchanged++

		return
	}

	d.Modified = append(d.Modified, Change{Key: d.keyOf(d.AfterRows[a], d.AfterCols), Before: b, After: a, Cols: changed, Ambiguous: ambiguous})
}

func cell(row []string, at int) string {
	if at < len(row) {
		return row[at]
	}

	return ""
}

// wholeRows matches rows by everything they hold: a row that is the same on both
// sides is unchanged, the rest are removed and added. A row that is there twice
// on one side and once on the other leaves one of the two.
func (d *Diff) wholeRows(b, a []int, ambiguous bool) {
	pool := map[string][]int{}
	for _, i := range a {
		k := d.wholeKey(d.AfterRows[i], d.AfterCols)
		pool[k] = append(pool[k], i)
	}

	for _, i := range b {
		k := d.wholeKey(d.BeforeRows[i], d.BeforeCols)
		if left := pool[k]; len(left) > 0 {
			pool[k] = left[1:]
			d.Unchanged++

			continue
		}

		d.Removed = append(d.Removed, Change{Key: d.keyOf(d.BeforeRows[i], d.BeforeCols), Before: i, After: -1, Ambiguous: ambiguous})
	}

	// What the rows of the snapshot did not take off the pool is added. A key's
	// rows leave the pool from the front, in the order of the result, so the
	// rows that are left are the last ones, and are met in order.
	for _, i := range a {
		k := d.wholeKey(d.AfterRows[i], d.AfterCols)
		left := pool[k]
		if len(left) > 0 && left[0] == i {
			pool[k] = left[1:]
			d.Added = append(d.Added, Change{Key: d.keyOf(d.AfterRows[i], d.AfterCols), Before: -1, After: i, Ambiguous: ambiguous})
		}
	}
}

func (d *Diff) wholeKey(row []string, cols []int) string {
	var b strings.Builder
	for _, c := range cols {
		v := cell(row, c)
		b.WriteString(strconv.Itoa(len(v)))
		b.WriteByte(':')
		b.WriteString(v)
		b.WriteByte('|')
	}

	return b.String()
}

// order puts every list in the order of the rows of the result it points into,
// so that the same two results always give the same diff.
func (d *Diff) order() {
	sort.SliceStable(d.Added, func(i, j int) bool { return d.Added[i].After < d.Added[j].After })
	sort.SliceStable(d.Modified, func(i, j int) bool { return d.Modified[i].After < d.Modified[j].After })
	sort.SliceStable(d.Removed, func(i, j int) bool { return d.Removed[i].Before < d.Removed[j].Before })
	sort.SliceStable(d.Duplicates, func(i, j int) bool {
		return strings.Join(d.Duplicates[i].Key, "\x00") < strings.Join(d.Duplicates[j].Key, "\x00")
	})
}

// Summary is one line: what changed, in numbers.
func (d *Diff) Summary() string {
	parts := []string{
		fmt.Sprintf("+%d added", len(d.Added)),
		fmt.Sprintf("-%d removed", len(d.Removed)),
		fmt.Sprintf("~%d modified", len(d.Modified)),
		fmt.Sprintf("%d same", d.Unchanged),
	}

	return strings.Join(parts, " · ")
}
