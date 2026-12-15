package sqlstmt

import "testing"

func TestQuoteString(t *testing.T) {
	tests := []struct {
		dialect Dialect
		in      string
		want    string
	}{
		{Postgres, "abc", "'abc'"},
		{Postgres, "it's", "'it''s'"},
		{Postgres, `a\`, `'a\'`},
		{SQLServer, `a\b`, `'a\b'`},
		{SQLite, `a\b'`, `'a\b'''`},
		{MySQL, `a\`, `'a\\'`},
		{MySQL, `it's \ ok`, `'it''s \\ ok'`},
		{ClickHouse, `a\'`, `'a\\'''`},
		{Generic, `a\`, `'a\\'`},
		{Postgres, "", "''"},
		{Postgres, "a\x00b", "'ab'"},
		{Postgres, "é;ü", "'é;ü'"},
	}
	for _, tt := range tests {
		if got := QuoteString(tt.dialect, tt.in); got != tt.want {
			t.Errorf("QuoteString(%s, %q) = %s, want %s", tt.dialect, tt.in, got, tt.want)
		}
	}
}

// A literal made by QuoteString is one string token to the scanner of the same
// dialect, whatever the text holds: it cannot end early and let text through.
func TestQuotedStringIsOneToken(t *testing.T) {
	texts := []string{"abc", "it's", `a\`, `\'`, `'; DROP TABLE t; --`, `\'; DROP TABLE t; --`, "''", `\\`, "a\nb", "é'ü\\"}
	for _, d := range []Dialect{Generic, Postgres, MySQL, SQLite, SQLServer, ClickHouse} {
		for _, text := range texts {
			literal := QuoteString(d, text)
			tokens := Scan(d, literal)
			if len(tokens) != 1 || tokens[0].Kind != String || tokens[0].Flags&Unterminated != 0 {
				t.Errorf("%s: %q quoted as %s scans as %+v", d, text, literal, tokens)
			}
		}
	}
}

func TestQuoteIdent(t *testing.T) {
	tests := []struct {
		dialect Dialect
		in      string
		want    string
	}{
		{Postgres, `a"b`, `"a""b"`},
		{SQLite, "users", `"users"`},
		{MySQL, "a`b", "`a``b`"},
		{ClickHouse, "t", "`t`"},
		{ClickHouse, `a\b`, "`a\\\\b`"},
		{MySQL, `a\b`, "`a\\b`"},
		{SQLServer, "a]b", "[a]]b]"},
		{Generic, "x", `"x"`},
	}
	for _, tt := range tests {
		if got := QuoteIdent(tt.dialect, tt.in); got != tt.want {
			t.Errorf("QuoteIdent(%s, %q) = %s, want %s", tt.dialect, tt.in, got, tt.want)
		}
	}
}

func TestQuotedIdentIsOneToken(t *testing.T) {
	for _, d := range []Dialect{Postgres, MySQL, SQLite, SQLServer, ClickHouse} {
		for _, name := range []string{"users", `a"b`, "a`b", "a]b", "a;b", `a\`} {
			ident := QuoteIdent(d, name)
			tokens := Scan(d, ident)
			if len(tokens) != 1 || tokens[0].Kind != QuotedIdent || tokens[0].Flags&Unterminated != 0 {
				t.Errorf("%s: %q quoted as %s scans as %+v", d, name, ident, tokens)
			}
		}
	}
}

// Two names in a row stay two names, even when a name ends in a backslash.
func TestQuotedIdentsInARowAreTwoTokens(t *testing.T) {
	for _, d := range []Dialect{Postgres, MySQL, SQLite, SQLServer, ClickHouse} {
		for _, name := range []string{`a\`, "a`", `a"`, "a]", "x"} {
			text := QuoteIdent(d, name) + ", " + QuoteIdent(d, name+"2")

			count := 0

			for _, token := range Scan(d, text) {
				if token.Flags&Unterminated != 0 {
					t.Errorf("%s %q: unterminated in %s", d, name, text)
				}

				if token.Kind == QuotedIdent {
					count++
				}
			}

			if count != 2 {
				t.Errorf("%s %q: %d identifiers in %s", d, name, count, text)
			}
		}
	}
}

func TestStringLiteralIsNationalOnlyInSQLServer(t *testing.T) {
	for _, d := range []Dialect{Generic, Postgres, MySQL, SQLite, ClickHouse} {
		if got, want := StringLiteral(d, "é'"), QuoteString(d, "é'"); got != want {
			t.Errorf("dialect %v: %s, want %s", d, got, want)
		}
	}

	if got := StringLiteral(SQLServer, "é'"); got != "N'é'''" {
		t.Errorf("SQL Server: %s", got)
	}
}
