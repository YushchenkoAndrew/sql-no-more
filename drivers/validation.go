package drivers

import (
	"fmt"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/internal/writeguard"
)

// The read-only check is writeguard.ReadOnlyViolation: it reads the script with
// the classifier of the write guard. It is not a security boundary by itself:
// the PostgreSQL, MySQL and SQLite drivers also open their sessions read-only
// (see readonly.go), and an account that has only SELECT is stronger than both.

// IsQueryMutation checks if a SQL query is a mutation operation. It reads the
// query as standard SQL; IsQueryMutationIn is for a known dialect.
func IsQueryMutation(query string) bool {
	return IsQueryMutationIn(sqlstmt.Generic, query)
}

// IsQueryMutationIn checks if a SQL script holds a statement that may change
// data, the schema or the state of the server, reading it in the SQL of the
// dialect.
func IsQueryMutationIn(dialect sqlstmt.Dialect, query string) bool {
	return writeguard.ReadOnlyViolation(dialect, query) != ""
}

// ValidateQueryForReadOnly refuses a query that changes data. It reads the
// query as standard SQL; ValidateQueryForReadOnlyIn is for a known dialect.
func ValidateQueryForReadOnly(query string) error {
	return ValidateQueryForReadOnlyIn(sqlstmt.Generic, query)
}

// ValidateQueryForReadOnlyIn refuses a script that may change something,
// reading it in the SQL of the dialect.
func ValidateQueryForReadOnlyIn(dialect sqlstmt.Dialect, query string) error {
	if reason := writeguard.ReadOnlyViolation(dialect, query); reason != "" {
		return fmt.Errorf("not allowed in read-only mode: %s", reason)
	}

	return nil
}
