// Package schemadrift tells that the columns of a table are not the columns
// that the program has cached for it. The rows of a page of a table come from
// SELECT *, so their header is the table as the database has it now; the cached
// description of the columns is the table as it was when it was read. When the two
// differ, the cache is out of date, and nothing had to be asked of the database to
// find out. It has no dependency on the terminal or on a driver.
package schemadrift

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/coltype"
)

// Column is a column as the cached description of the table has it.
type Column struct {
	Name string
	// Type is the name of the type as the database wrote it ("character
	// varying", "int(11)", "Nullable(String)"); empty when it is not known.
	Type string
}

// nameHeaders and typeHeaders are what the drivers call the columns of the
// description of a table: PostgreSQL and SQL Server column_name and data_type,
// MySQL Field and Type, SQLite and ClickHouse name and type.
var (
	nameHeaders = []string{"column_name", "field", "name"}
	typeHeaders = []string{"data_type", "type"}
)

// Columns reads the cached description of a table (the header first, then a row
// for each column). It says false when the header is not one it knows, so that a
// driver whose description looks different is never taken for a table that
// changed.
func Columns(rows [][]string) ([]Column, bool) {
	if len(rows) == 0 {
		return nil, false
	}

	name := indexOfHeader(rows[0], nameHeaders)
	if name < 0 {
		return nil, false
	}

	kind := indexOfHeader(rows[0], typeHeaders)
	out := make([]Column, 0, len(rows)-1)

	for _, row := range rows[1:] {
		if name >= len(row) || row[name] == "" {
			continue
		}

		column := Column{Name: row[name]}
		if kind >= 0 && kind < len(row) {
			column.Type = row[kind]
		}

		out = append(out, column)
	}

	return out, true
}

func indexOfHeader(header []string, candidates []string) int {
	for _, want := range candidates {
		for i, have := range header {
			if strings.EqualFold(strings.TrimSpace(have), want) {
				return i
			}
		}
	}

	return -1
}

// A TypeChange is a column that is there in both and whose type is not the
// same kind of type any more.
type TypeChange struct {
	Name, Was, Now string
}

// Drift is how the table differs from the cached description of it.
type Drift struct {
	// Added are columns that the table has and the cache does not, Removed the
	// other way round, in the order of the table and of the cache.
	Added, Removed []string
	Changed        []TypeChange
}

// Empty reports that the cache is as the table is.
func (d Drift) Empty() bool {
	return len(d.Added) == 0 && len(d.Removed) == 0 && len(d.Changed) == 0
}

// class puts the kinds that databases use for the same thing together: a
// varchar made into text is not a change that anyone has to be told of.
func class(k coltype.Kind) coltype.Kind {
	if k == coltype.KindString {
		return coltype.KindText
	}

	return k
}

// Compare sets the cached columns against the columns of the rows that came from
// the table. It is silent (an empty Drift) when it cannot tell: no cached columns
// (a view that the description does not list, a description that failed), or no
// columns in the rows. A type counts as changed only when both sides are
// a type that is known and they are not the same kind of type.
func Compare(cached []Column, live []coltype.Column) Drift {
	var d Drift

	if len(cached) == 0 || len(live) == 0 {
		return d
	}

	was := make(map[string]Column, len(cached))
	for _, c := range cached {
		was[c.Name] = c
	}

	now := make(map[string]bool, len(live))

	for _, c := range live {
		if now[c.Name] {
			continue
		}

		now[c.Name] = true

		before, ok := was[c.Name]
		if !ok {
			d.Added = append(d.Added, c.Name)

			continue
		}

		if before.Type == "" || c.TypeName == "" {
			continue
		}

		a, b := class(coltype.Parse(before.Type).Kind), class(c.Type.Kind)
		if a != coltype.KindUnknown && b != coltype.KindUnknown && a != b {
			d.Changed = append(d.Changed, TypeChange{Name: c.Name, Was: before.Type, Now: c.TypeName})
		}
	}

	seen := map[string]bool{}

	for _, c := range cached {
		if !now[c.Name] && !seen[c.Name] {
			d.Removed = append(d.Removed, c.Name)
		}

		seen[c.Name] = true
	}

	return d
}

// Equal reports that two drifts say the same.
func (d Drift) Equal(other Drift) bool {
	return d.String() == other.String()
}

func listOf(names []string) string {
	const shown = 4

	if len(names) <= shown {
		return strings.Join(names, ", ")
	}

	return strings.Join(names[:shown], ", ") + fmt.Sprintf(" and %d more", len(names)-shown)
}

// String is the drift in a line: the columns that came, went and changed type.
func (d Drift) String() string {
	var parts []string

	if len(d.Added) > 0 {
		parts = append(parts, "new: "+listOf(d.Added))
	}

	if len(d.Removed) > 0 {
		parts = append(parts, "gone: "+listOf(d.Removed))
	}

	if len(d.Changed) > 0 {
		changes := make([]string, len(d.Changed))
		for i, c := range d.Changed {
			changes[i] = fmt.Sprintf("%s was %s, now %s", c.Name, c.Was, c.Now)
		}

		sort.Strings(changes)
		parts = append(parts, "type: "+listOf(changes))
	}

	return strings.Join(parts, " · ")
}

// Short is for the bar at the bottom: numbers only.
func (d Drift) Short() string {
	var parts []string

	if n := len(d.Added); n > 0 {
		parts = append(parts, fmt.Sprintf("+%d", n))
	}

	if n := len(d.Removed); n > 0 {
		parts = append(parts, fmt.Sprintf("-%d", n))
	}

	if n := len(d.Changed); n > 0 {
		parts = append(parts, fmt.Sprintf("~%d", n))
	}

	return strings.Join(parts, " ")
}
