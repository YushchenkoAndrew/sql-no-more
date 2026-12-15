package components

import "testing"

// The replay check reads the query with the shared scanner (internal/sqlstmt).
// These cases pin what that scanner must still refuse, or accept, for it.
func TestReplaySafeQueryScannerCases(t *testing.T) {
	tests := []struct {
		name  string
		query string
		safe  bool
	}{
		{"semicolon inside a dollar quoted string is no statement end", "SELECT $$a; DELETE FROM t$$", true},
		{"tagged dollar quote", "SELECT $x$ a; b $x$ AS v", true},
		{"dollar quote that is not closed", "SELECT $$ a", false},
		{"backslash in a string depends on the server", `SELECT 'a\b'`, false},
		{"backslash in an escape string", `SELECT E'a\'b'`, false},
		{"escape string without a backslash", `SELECT E'ab'`, true},
		{"string that is not closed", "SELECT 'abc", false},
		{"block comment that is not closed", "SELECT 1 /* abc", false},
		{"comment inside a comment", "SELECT 1 /* a /* b */ */", false},
		{"quoted name", `SELECT "a;b" FROM t`, true},
		{"quoted name with a backslash", `SELECT "a\b" FROM t`, false},
		{"bracket name", "SELECT [a b] FROM t", true},
		{"bracket that is not closed", "SELECT a[ FROM t", false},
		{"nul byte is not a blank", "SELECT\x001", false},
		{"non ascii text in strings", "SELECT 'é' FROM users WHERE name = 'ü'", true},
		{"non ascii function name", "SELECT é(1)", false},
		{"unbalanced closing parenthesis", "SELECT 1)", false},
		{"unbalanced opening parenthesis", "SELECT (1", false},
		{"assignment split by a comment", "SELECT @a : /* x */ = 1", false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isReplaySafeQuery(test.query); got != test.safe {
				t.Fatalf("isReplaySafeQuery(%q) = %v, want %v", test.query, got, test.safe)
			}
		})
	}
}
