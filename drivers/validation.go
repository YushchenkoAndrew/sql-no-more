package drivers

import (
	"errors"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// The read-only check reads the query as tokens (internal/sqlstmt), not as
// text: a keyword in a string or a comment is no keyword, and a script is
// several statements of which any one may change data.
//
// What it can and cannot promise: it refuses the statements that are written
// as a change (INSERT, DROP, ...), data-changing statements inside a WITH,
// EXPLAIN ANALYZE of such a statement (it runs the statement), CREATE of
// anything but a temporary table or view, and code in a MySQL executable
// comment. It does not know what a function or a procedure does, so
// SELECT my_function() and CALL are not refused. A server-side read-only
// session is the only complete protection.

// mutationWords are the words that start a statement that changes data or
// schema, or that do so inside a WITH or an EXPLAIN ANALYZE.
var mutationWords = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "DROP": true, "ALTER": true,
	"TRUNCATE": true, "REPLACE": true, "MERGE": true,
	"GRANT": true, "REVOKE": true, "RENAME": true,
}

// createModifiers may stand between CREATE and what is created.
var createModifiers = map[string]bool{
	"OR": true, "REPLACE": true, "UNIQUE": true, "MATERIALIZED": true, "GLOBAL": true,
	"LOCAL": true, "UNLOGGED": true, "RECURSIVE": true, "TEMP": true, "TEMPORARY": true,
}

// IsQueryMutation checks if a SQL query is a mutation operation. It reads the
// query as standard SQL; IsQueryMutationIn is for a known dialect.
func IsQueryMutation(query string) bool {
	return IsQueryMutationIn(sqlstmt.Generic, query)
}

// IsQueryMutationIn checks if a SQL script holds a statement that changes
// data or schema, reading it in the SQL of the dialect.
func IsQueryMutationIn(dialect sqlstmt.Dialect, query string) bool {
	for _, tok := range sqlstmt.Scan(dialect, query) {
		// MySQL runs the text of /*! ... */ as SQL; look at it as SQL.
		if tok.Kind == sqlstmt.BlockComment && tok.Flags&sqlstmt.Ambiguous != 0 && executableComment(query[tok.Start:tok.End]) {
			if containsMutationWord(dialect, executableBody(query[tok.Start:tok.End])) {
				return true
			}
		}
	}

	for _, stmt := range sqlstmt.Split(dialect, query) {
		if statementMutates(query, stmt.Tokens) {
			return true
		}
	}

	return false
}

func executableComment(comment string) bool {
	return strings.HasPrefix(comment, "/*!") || strings.HasPrefix(comment, "/*M!")
}

func executableBody(comment string) string {
	body := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(comment, "/*M!"), "/*!"), "*/")

	return body
}

func containsMutationWord(dialect sqlstmt.Dialect, text string) bool {
	for _, tok := range sqlstmt.Scan(dialect, text) {
		if tok.Kind == sqlstmt.Word && mutationWords[strings.ToUpper(tok.Text(text))] {
			return true
		}
	}

	return false
}

// statementMutates classifies one statement, given its tokens without blanks
// and comments.
func statementMutates(query string, tokens []sqlstmt.Token) bool {
	if len(tokens) == 0 || tokens[0].Kind != sqlstmt.Word {
		return false
	}

	// The words in upper case; a parenthesis is kept (it tells a function call
	// such as replace(a, b, c) from the statement REPLACE).
	words := make([]string, len(tokens))
	for i, tok := range tokens {
		switch tok.Kind {
		case sqlstmt.Word:
			words[i] = strings.ToUpper(tok.Text(query))
		case sqlstmt.Punct:
			words[i] = tok.Text(query)
		}
	}

	switch first := words[0]; {
	case mutationWords[first]:
		return true

	case first == "CREATE":
		return createMutates(words[1:])

	case first == "WITH":
		// A data-modifying CTE hides in the parentheses: WITH x AS (DELETE ...).
		return anyMutationWord(words[1:])

	case first == "EXPLAIN":
		// EXPLAIN only plans, EXPLAIN ANALYZE runs what it explains.
		analyzes := false
		for _, word := range words[1:] {
			if word == "ANALYZE" || word == "ANALYSE" {
				analyzes = true
			}
		}

		return analyzes && anyMutationWord(words[1:])
	}

	return false
}

// createMutates reports whether CREATE ... changes the schema for good. A
// temporary table or view is allowed in read-only mode.
func createMutates(words []string) bool {
	temporary := false
	for _, word := range words {
		if word == "TEMP" || word == "TEMPORARY" {
			temporary = true
		}
		if createModifiers[word] {
			continue
		}

		return !(temporary && (word == "TABLE" || word == "VIEW"))
	}

	return true
}

// anyMutationWord reports whether one of the words starts a data change. A
// word that is called like a function, as in replace(a, 'x', 'y'), does not.
func anyMutationWord(words []string) bool {
	for i, word := range words {
		if !mutationWords[word] {
			continue
		}
		if i+1 < len(words) && words[i+1] == "(" {
			continue
		}

		return true
	}

	return false
}

// ValidateQueryForReadOnly refuses a query that changes data. It reads the
// query as standard SQL; ValidateQueryForReadOnlyIn is for a known dialect.
func ValidateQueryForReadOnly(query string) error {
	return ValidateQueryForReadOnlyIn(sqlstmt.Generic, query)
}

// ValidateQueryForReadOnlyIn refuses a script that changes data, reading it in
// the SQL of the dialect.
func ValidateQueryForReadOnlyIn(dialect sqlstmt.Dialect, query string) error {
	if IsQueryMutationIn(dialect, query) {
		return errors.New("mutation queries are not allowed in read-only mode")
	}

	return nil
}
