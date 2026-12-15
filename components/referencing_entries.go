package components

import (
	"fmt"
	"strings"
)

// referencingTableEntry describes a single foreign key pointing at the table
// that is currently open, i.e. the reverse direction of a foreign key jump.
type referencingTableEntry struct {
	Schema           string
	Table            string
	Column           string
	ReferencedColumn string
	// Composite holds every column pair of a foreign key of more than one
	// column (Column is the column of the referencing table, ReferencedColumn
	// the one of this table). It is empty for a key of one column.
	Composite []foreignKeyColumnPair
}

// pairs is the column pairs of the foreign key of the entry.
func (entry referencingTableEntry) pairs() []foreignKeyColumnPair {
	if len(entry.Composite) > 0 {
		return entry.Composite
	}

	return []foreignKeyColumnPair{{Column: entry.Column, ReferencedColumn: entry.ReferencedColumn}}
}

// columnsLabel is the columns of the key as the picker shows them: a → b, or
// (a, b) → (c, d) for a key of several columns.
func (entry referencingTableEntry) columnsLabel() string {
	pairs := entry.pairs()
	if len(pairs) == 1 {
		return fmt.Sprintf("%s  →  %s", pairs[0].Column, pairs[0].ReferencedColumn)
	}

	from := make([]string, len(pairs))
	to := make([]string, len(pairs))

	for i, pair := range pairs {
		from[i], to[i] = pair.Column, pair.ReferencedColumn
	}

	return fmt.Sprintf("(%s)  →  (%s)", strings.Join(from, ", "), strings.Join(to, ", "))
}

// QualifiedTable returns the table name in the shape the driver expects when
// opening a new tab for it.
func (entry referencingTableEntry) QualifiedTable(useSchemas bool) string {
	if useSchemas && entry.Schema != "" {
		return fmt.Sprintf("%s.%s", entry.Schema, entry.Table)
	}

	return entry.Table
}

// buildReferencingEntries converts driver rows (a header row followed by rows
// shaped as constraint_name, table_schema, table_name, column_name,
// referenced_column_name) into entries.
//
// A foreign key of several columns is one entry that holds all of its column
// pairs: filtering by one of them would show rows that do not reference this
// row.
func buildReferencingEntries(rows [][]string) []referencingTableEntry {
	if len(rows) <= 1 {
		return nil
	}

	constraintKey := func(row []string) string {
		return strings.Join([]string{row[1], row[2], row[0]}, "\x00")
	}

	entries := make([]referencingTableEntry, 0, len(rows)-1)
	at := map[string]int{} // the entry of each constraint

	for _, row := range rows[1:] {
		if len(row) < 5 {
			continue
		}

		if row[2] == "" || row[3] == "" || row[4] == "" {
			continue
		}

		pair := foreignKeyColumnPair{Column: row[3], ReferencedColumn: row[4]}

		key := constraintKey(row)
		if index, seen := at[key]; seen {
			entry := &entries[index]
			if len(entry.Composite) == 0 {
				entry.Composite = []foreignKeyColumnPair{{Column: entry.Column, ReferencedColumn: entry.ReferencedColumn}}
			}

			entry.Composite = append(entry.Composite, pair)

			continue
		}

		at[key] = len(entries)
		entries = append(entries, referencingTableEntry{
			Schema:           row[1],
			Table:            row[2],
			Column:           row[3],
			ReferencedColumn: row[4],
		})
	}

	if len(entries) == 0 {
		return nil
	}

	return entries
}
