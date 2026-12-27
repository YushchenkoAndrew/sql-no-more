package components

import (
	"strconv"
	"strings"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/internal/writeguard"
)

// explainQuery wraps the query in the EXPLAIN of the database. ANALYZE runs the
// statement, so it is only asked for from a query that reads: an UPDATE or a
// DELETE is explained, never run. The second result is false when the database
// has no EXPLAIN that fits in one statement.
func explainQuery(query, provider string) (string, bool) {
	query, one := oneStatement(query, provider)
	if !one {
		return "", false
	}

	tokens := sqlRoutingTokens(query, provider)
	if len(tokens) == 0 {
		return "", false
	}

	if tokens[0] == "explain" {
		return query, true
	}

	reads := analyzable(query, provider, tokens)

	switch provider {
	case drivers.DriverPostgres:
		if reads {
			return "EXPLAIN (ANALYZE, BUFFERS) " + query, true
		}
		return "EXPLAIN " + query, true
	case drivers.DriverMySQL:
		if reads {
			return "EXPLAIN ANALYZE " + query, true
		}
		return "EXPLAIN " + query, true
	case drivers.DriverSqlite:
		return "EXPLAIN QUERY PLAN " + query, true
	}

	return "", false
}

// oneStatement is the query without its ; when it is exactly one statement.
// EXPLAIN goes in front of the first statement only, so whatever followed it
// would run as it is.
func oneStatement(query, provider string) (string, bool) {
	dialect := sqlstmt.DialectOf(provider)
	if len(sqlstmt.Split(dialect, query)) != 1 {
		return "", false
	}

	var statement strings.Builder
	for _, token := range sqlstmt.Scan(dialect, query) {
		if token.Kind != sqlstmt.Semicolon {
			statement.WriteString(token.Text(query))
		}
	}

	return strings.TrimSpace(statement.String()), true
}

// analyzable says whether EXPLAIN ANALYZE, which runs the statement, may be
// asked for: it reads, writes nothing (not by SELECT ... INTO either) and calls
// no function that changes something.
func analyzable(query, provider string, tokens []string) bool {
	dialect := sqlstmt.DialectOf(provider)

	return statementReads(tokens) && !sqlstmt.Classify(dialect, query).Writes &&
		writeguard.SideEffectCall(query, sqlstmt.Scan(dialect, query)) == ""
}

// planKind tells how a line of a plan is shown.
type planKind int

const (
	// planNode is a step of the plan.
	planNode planKind = iota
	// planDetail is a line that belongs to a step: a filter, a sort key.
	planDetail
	// planSlow is a step that reads a whole table.
	planSlow
	// planFast is a step that uses an index.
	planFast
	// planSummary is a line about the whole query: the times.
	planSummary
)

// planLineKind sorts a line of the text plan of PostgreSQL or MySQL.
func planLineKind(line string) planKind {
	text := strings.TrimSpace(line)
	arrow := strings.HasPrefix(text, "->")
	lower := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(text, "->")))

	for _, prefix := range []string{"planning", "execution time", "total runtime", "jit"} {
		if strings.HasPrefix(lower, prefix) && !arrow {
			return planSummary
		}
	}

	// A step has a cost; whatever has not is a line of the step above.
	if !arrow && !strings.Contains(lower, "(cost=") && !strings.Contains(lower, "(actual") {
		return planDetail
	}

	switch {
	case strings.HasPrefix(lower, "seq scan"), strings.HasPrefix(lower, "table scan"),
		strings.HasPrefix(lower, "parallel seq scan"), strings.HasPrefix(lower, "scan "):
		return planSlow
	case strings.Contains(lower, "index"), strings.HasPrefix(lower, "bitmap"),
		strings.HasPrefix(lower, "search "):
		return planFast
	}

	return planNode
}

// sqlitePlanDepths returns how deep each row of EXPLAIN QUERY PLAN sits. The
// rows hold the id and the parent id of a step in their first columns.
func sqlitePlanDepths(rows [][]string) []int {
	depths := make([]int, len(rows))
	byID := map[string]int{}

	for i, row := range rows {
		if len(row) < 2 {
			continue
		}

		if parent, err := strconv.Atoi(row[1]); err == nil && parent != 0 {
			if depth, ok := byID[row[1]]; ok {
				depths[i] = depth + 1
			}
		}

		byID[row[0]] = depths[i]
	}

	return depths
}

// statementReads says whether a statement, given as its routing tokens, only reads:
// a SELECT, VALUES or TABLE, or a WITH that has no writing statement in it. Only
// such a statement may be run by EXPLAIN ANALYZE.
func statementReads(tokens []string) bool {
	if len(tokens) == 0 {
		return false
	}

	switch tokens[0] {
	case "select", "values", "table":
		return true
	case "with":
		for _, token := range tokens {
			switch token {
			case "insert", "update", "delete", "merge":
				return false
			}
		}

		return true
	}

	return false
}
