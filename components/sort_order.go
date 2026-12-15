package components

import (
	"strings"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

const (
	sortAscending  = "ASC"
	sortDescending = "DESC"
)

// orderByClause is what follows ORDER BY for a page of a table sorted by a
// column. The names are quoted for the dialect, so a column called `order`, a
// name with a space, or a name that was made to break out, is a name. The key
// of the table follows the column: a sort by a column with equal values does not
// say in which order those rows come, and two pages of such a sort can show a
// row twice and skip another. The key makes the order whole.
func orderByClause(dialect sqlstmt.Dialect, column, direction string, key []string) string {
	if direction != sortDescending {
		direction = sortAscending
	}

	parts := []string{sqlstmt.QuoteIdent(dialect, column) + " " + direction}

	for _, name := range key {
		if name == column || name == "" {
			continue
		}

		parts = append(parts, sqlstmt.QuoteIdent(dialect, name)+" "+sortAscending)
	}

	return strings.Join(parts, ", ")
}

// keyOrderBy is the order of the primary key, for a page that is not sorted by
// the person: every column of the key, so the pages always follow one another.
func keyOrderBy(dialect sqlstmt.Dialect, key []string) string {
	parts := make([]string, 0, len(key))

	for _, name := range key {
		if name != "" {
			parts = append(parts, sqlstmt.QuoteIdent(dialect, name)+" "+sortAscending)
		}
	}

	return strings.Join(parts, ", ")
}
