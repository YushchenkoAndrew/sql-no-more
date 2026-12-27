package components

import (
	"strings"

	"github.com/jorgerojas26/lazysql/drivers"
)

// queryReturnsRows says whether a query may give rows, which decides how it is
// run. It says nothing about whether the query changes anything: read-only
// validation and the write guard run independently of it (EXEC and CALL give
// rows and are treated by both as changes).
func queryReturnsRows(query, provider string) bool {
	tokens := sqlRoutingTokens(query, provider)
	if len(tokens) == 0 {
		return false
	}

	switch tokens[0] {
	case "select", "with", "explain", "show", "describe", "desc", "values", "pragma",
		"table", "exec", "execute", "call", "fetch":
		return true
	case "insert", "update", "delete", "merge", "replace":
		for _, token := range tokens[1:] {
			// SQL Server returns the changed rows with OUTPUT.
			if token == "returning" || (token == "output" && provider == drivers.DriverMSSQL) {
				return true
			}
		}
	case "check", "checksum", "analyze", "optimize", "repair":
		// Table maintenance of MySQL reports what it did as rows.
		return provider == drivers.DriverMySQL
	case "exists":
		return provider == drivers.DriverClickHouse
	}

	// SQL Server runs a procedure named first in a batch without EXEC.
	return provider == drivers.DriverMSSQL &&
		(strings.HasPrefix(tokens[0], "sp_") || strings.HasPrefix(tokens[0], "xp_"))
}

// runsProcedure says whether a query calls a procedure, which can give several
// results.
func runsProcedure(query, provider string) bool {
	tokens := sqlRoutingTokens(query, provider)

	return len(tokens) > 0 && (tokens[0] == "call" || tokens[0] == "exec" || tokens[0] == "execute")
}

// sqlRoutingTokens returns unquoted words for result-set routing. Comments and
// quoted values/identifiers are skipped rather than stripped with regexes: a
// comment marker inside a string is data, and quoted RETURNING is not a clause.
// This is deliberately not a SQL parser or a read-only security check.
func sqlRoutingTokens(query, provider string) []string {
	nestedComments := provider == drivers.DriverPostgres || provider == drivers.DriverMSSQL
	bracketIdentifiers := provider == drivers.DriverSqlite || provider == drivers.DriverMSSQL
	var tokens []string
	for i := 0; i < len(query); {
		switch {
		case strings.HasPrefix(query[i:], "--"):
			for i < len(query) && query[i] != '\n' && query[i] != '\r' {
				i++
			}
		case strings.HasPrefix(query[i:], "/*"):
			i += 2
			depth := 1
			for i < len(query) && depth > 0 {
				switch {
				case nestedComments && strings.HasPrefix(query[i:], "/*"):
					depth++
					i += 2
				case strings.HasPrefix(query[i:], "*/"):
					depth--
					i += 2
				default:
					i++
				}
			}
		case query[i] == '\'' || query[i] == '"' || query[i] == '`' || (bracketIdentifiers && query[i] == '['):
			quote := query[i]
			// MySQL/MariaDB strings use backslash escapes by default. PostgreSQL
			// enables them only for E'...' with standard_conforming_strings on;
			// SQLite never treats backslashes as string escapes.
			escaped := provider == drivers.DriverMySQL && (quote == '\'' || quote == '"')
			if provider == drivers.DriverPostgres && quote == '\'' && i > 0 &&
				(query[i-1] == 'e' || query[i-1] == 'E') &&
				(i == 1 || !sqlRoutingWordByte(query[i-2])) {
				escaped = true
			}
			if quote == '[' {
				quote = ']'
			}
			i++
			for i < len(query) {
				if escaped && query[i] == '\\' && i+1 < len(query) {
					i += 2
				} else if query[i] == quote {
					i++
					if i < len(query) && query[i] == quote {
						i++ // SQL doubles the delimiter to escape it.
						continue
					}
					break
				} else {
					i++
				}
			}
		case provider == drivers.DriverPostgres && query[i] == '$':
			// PostgreSQL dollar-quoted strings: $$...$$ or $tag$...$tag$.
			end := i + 1
			for end < len(query) && query[end] != '$' && sqlRoutingWordByte(query[end]) {
				end++
			}
			if end < len(query) && query[end] == '$' &&
				(end == i+1 || query[i+1] < '0' || query[i+1] > '9') {
				delimiter := query[i : end+1]
				i = end + 1
				if closeAt := strings.Index(query[i:], delimiter); closeAt >= 0 {
					i += closeAt + len(delimiter)
				} else {
					i = len(query)
				}
			} else {
				i++
			}
		case sqlRoutingWordByte(query[i]):
			start := i
			for i < len(query) && sqlRoutingWordByte(query[i]) {
				i++
			}
			tokens = append(tokens, strings.ToLower(query[start:i]))
		default:
			i++
		}
	}
	return tokens
}

func sqlRoutingWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
		c >= '0' && c <= '9' || c == '_' || c == '$' || c >= 0x80
}
