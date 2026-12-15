package resultdiff

import (
	"fmt"
	"strings"
)

// Kind says how a row differs.
type Kind uint8

const (
	// Modified rows are in both results and are not the same.
	Modified Kind = iota
	// Added rows are only in the new result.
	Added
	// Removed rows are only in the snapshot.
	Removed
)

// Mark is the sign of the kind on a line.
func (k Kind) Mark() string {
	switch k {
	case Added:
		return "+"
	case Removed:
		return "-"
	default:
		return "~"
	}
}

// An Entry is one changed row.
type Entry struct {
	Kind Kind
	Change
}

// Entries lists the changed rows: the modified ones first, then the added and
// the removed, each group in the order Compare found them.
func (d *Diff) Entries() []Entry {
	out := make([]Entry, 0, len(d.Modified)+len(d.Added)+len(d.Removed))

	for _, c := range d.Modified {
		out = append(out, Entry{Modified, c})
	}

	for _, c := range d.Added {
		out = append(out, Entry{Added, c})
	}

	for _, c := range d.Removed {
		out = append(out, Entry{Removed, c})
	}

	return out
}

// Row is the cells of an entry, in the order of Diff.Columns: the new row for a
// modified or an added one, the old row for a removed one.
func (d *Diff) Row(e Entry) []string {
	rows, cols, at := d.AfterRows, d.AfterCols, e.After
	if e.Kind == Removed {
		rows, cols, at = d.BeforeRows, d.BeforeCols, e.Before
	}

	out := make([]string, len(d.Columns))
	for i := range d.Columns {
		out[i] = cell(rows[at], cols[i])
	}

	return out
}

// Old is the cells of the snapshot's row of a modified entry, in the order of
// Diff.Columns. It is nil for an entry that has no such row.
func (d *Diff) Old(e Entry) []string {
	if e.Before < 0 || e.Kind == Added {
		return nil
	}

	out := make([]string, len(d.Columns))
	for i := range d.Columns {
		out[i] = cell(d.BeforeRows[e.Before], d.BeforeCols[i])
	}

	return out
}

// Text is the difference as plain text, a line to a changed row, for a file or
// the clipboard. show makes the text of a cell (the markers of NULL and of an
// empty text are not what a reader wants). A modified row is the new row with
// "was" after each cell that changed.
func (d *Diff) Text(show func(cell string) string) string {
	if show == nil {
		show = func(cell string) string { return cell }
	}

	var b strings.Builder

	fmt.Fprintf(&b, "%s\n", d.Summary())

	if len(d.KeyColumns) > 0 {
		fmt.Fprintf(&b, "matched by %s (%s)\n", strings.Join(d.KeyColumns, ", "), d.Source)
	} else {
		b.WriteString("no key: rows are matched as a whole\n")
	}

	if len(d.ColumnsAdded) > 0 {
		fmt.Fprintf(&b, "columns only in the new result: %s\n", strings.Join(d.ColumnsAdded, ", "))
	}

	if len(d.ColumnsRemoved) > 0 {
		fmt.Fprintf(&b, "columns only in the snapshot: %s\n", strings.Join(d.ColumnsRemoved, ", "))
	}

	b.WriteString(strings.Join(d.Columns, "\t") + "\n")

	for _, e := range d.Entries() {
		row := d.Row(e)
		old := d.Old(e)
		changed := map[int]bool{}

		for _, c := range e.Cols {
			changed[c] = true
		}

		cells := make([]string, len(row))
		for i, c := range row {
			cells[i] = show(c)

			if e.Kind == Modified && changed[i] && old != nil {
				cells[i] += " (was " + show(old[i]) + ")"
			}
		}

		line := e.Kind.Mark() + " " + strings.Join(cells, "\t")
		if e.Ambiguous {
			line += "\t(key not unique)"
		}

		b.WriteString(line + "\n")
	}

	return b.String()
}
