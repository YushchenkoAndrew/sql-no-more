package components

import (
	"strings"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// foreignKeyColumnPair is one column of a foreign key and the column of the
// other table that it refers to.
type foreignKeyColumnPair struct {
	Column           string
	ReferencedColumn string
}

// foreignKeyJumpTarget is where a Foreign Key Jump from a column goes.
type foreignKeyJumpTarget struct {
	ReferencedTable  string
	ReferencedColumn string
	// Composite holds every column pair of a foreign key of more than one
	// column, in which case each of its columns has this same target. It is
	// empty for a key of one column.
	Composite []foreignKeyColumnPair
}

// pairs is the column pairs of the foreign key that the column is part of.
func (target foreignKeyJumpTarget) pairs(column string) []foreignKeyColumnPair {
	if len(target.Composite) > 0 {
		return target.Composite
	}

	return []foreignKeyColumnPair{{Column: column, ReferencedColumn: target.ReferencedColumn}}
}

// foreignKeyValueNavigable says whether a value can be jumped on: NULL points
// nowhere, and neither does a blank value.
func foreignKeyValueNavigable(text string, null bool) bool {
	return !null && strings.TrimSpace(text) != ""
}

// foreignKeyLiteral is the value as a string literal of the dialect. It is made
// with the quoting of the dialect, so a stored value such as `\' OR 1=1 --`
// stays a value. SQL Server compares text with a column of nvarchar type in the
// code page of the database unless the literal is national, which loses
// characters outside it.
func foreignKeyLiteral(dialect sqlstmt.Dialect, value string) string {
	return sqlstmt.StringLiteral(dialect, value)
}

// foreignKeyFilter is the filter that selects the rows where each column holds
// the value of the same place in values. The columns of a composite key are all
// part of it.
func foreignKeyFilter(dialect sqlstmt.Dialect, columns, values []string) string {
	var filter strings.Builder

	filter.WriteString("WHERE ")

	for i, column := range columns {
		if i > 0 {
			filter.WriteString(" AND ")
		}

		filter.WriteString(sqlstmt.QuoteIdent(dialect, column))
		filter.WriteString(" = ")
		filter.WriteString(foreignKeyLiteral(dialect, values[i]))
	}

	return filter.String()
}

// groupForeignKeyRows groups the rows of the foreign keys of a table by
// constraint, in the order that they first appear.
func groupForeignKeyRows(constraints []string) (order []string, members map[string][]int) {
	members = map[string][]int{}

	for i, constraint := range constraints {
		if _, seen := members[constraint]; !seen {
			order = append(order, constraint)
		}

		members[constraint] = append(members[constraint], i)
	}

	return order, members
}

// foreignKeyColumnIndexes is where the parts of a foreign key are in a row of
// the foreign keys of a table. The index of the schema is negative when the
// driver has none.
type foreignKeyColumnIndexes struct {
	column     int
	schema     int
	table      int
	referenced int
	constraint int
}

// buildForeignKeyTargets makes the targets of the foreign keys of a table, one
// for each column that is part of a key. The rows of one constraint make one
// key, so a key of several columns has all of them. A constraint with a row that
// is missing a part is left out: a part of a key is not a key.
func buildForeignKeyTargets(rows [][]string, at foreignKeyColumnIndexes, normalize func(table, schema string) string) map[string]foreignKeyJumpTarget {
	targets := map[string]foreignKeyJumpTarget{}
	constraints := make([]string, len(rows))

	for i, row := range rows {
		if at.constraint < len(row) {
			constraints[i] = strings.TrimSpace(row[at.constraint])
		}
	}

	order, members := groupForeignKeyRows(constraints)

	for _, constraintName := range order {
		if constraintName == "" {
			continue
		}

		var (
			pairs           []foreignKeyColumnPair
			referencedTable string
			foreignSchema   string
			complete        = true
		)

		for _, index := range members[constraintName] {
			row := rows[index]
			if at.column >= len(row) || at.table >= len(row) || at.referenced >= len(row) {
				complete = false
				break
			}

			pair := foreignKeyColumnPair{
				Column:           strings.TrimSpace(row[at.column]),
				ReferencedColumn: strings.TrimSpace(row[at.referenced]),
			}
			if pair.Column == "" || pair.ReferencedColumn == "" {
				complete = false
				break
			}

			if referencedTable == "" {
				referencedTable = strings.TrimSpace(row[at.table])

				if at.schema >= 0 && at.schema < len(row) {
					foreignSchema = strings.TrimSpace(row[at.schema])
				}
			}

			pairs = append(pairs, pair)
		}

		if !complete || referencedTable == "" || len(pairs) == 0 {
			continue
		}

		target := foreignKeyJumpTarget{
			ReferencedTable:  normalize(referencedTable, foreignSchema),
			ReferencedColumn: pairs[0].ReferencedColumn,
		}
		if len(pairs) > 1 {
			target.Composite = pairs
		}

		// A column that is part of several keys goes by the first of them.
		for _, pair := range pairs {
			if _, taken := targets[pair.Column]; !taken {
				targets[pair.Column] = target
			}
		}
	}

	return targets
}
