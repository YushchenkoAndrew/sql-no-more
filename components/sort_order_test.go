package components

import (
	"testing"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func TestOrderByClause(t *testing.T) {
	tests := []struct {
		name      string
		dialect   sqlstmt.Dialect
		column    string
		direction string
		key       []string
		want      string
	}{
		{"plain", sqlstmt.Postgres, "name", "ASC", nil, `"name" ASC`},
		{"descending with the key after it", sqlstmt.Postgres, "created", "DESC", []string{"id"}, `"created" DESC, "id" ASC`},
		{"the sorted column is the key", sqlstmt.Postgres, "id", "DESC", []string{"id"}, `"id" DESC`},
		{"composite key", sqlstmt.MySQL, "name", "ASC", []string{"a", "b"}, "`name` ASC, `a` ASC, `b` ASC"},
		{"a reserved word and a space", sqlstmt.Postgres, "order by", "ASC", nil, `"order by" ASC`},
		{"a name that breaks out", sqlstmt.Postgres, `x" ; DROP TABLE t; --`, "ASC", nil, `"x"" ; DROP TABLE t; --" ASC`},
		{"sql server", sqlstmt.SQLServer, "a]b", "DESC", []string{"id"}, "[a]]b] DESC, [id] ASC"},
		{"a direction that is not one is ascending", sqlstmt.Postgres, "a", "ASC; DROP TABLE t", nil, `"a" ASC`},
		{"empty key names are left out", sqlstmt.SQLite, "a", "ASC", []string{"", "id"}, `"a" ASC, "id" ASC`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := orderByClause(tt.dialect, tt.column, tt.direction, tt.key); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

// The clause is names and keywords only: it is one run of tokens with no
// literal, comment or semicolon in it, whatever the name is.
func TestOrderByClauseIsOnlyNames(t *testing.T) {
	for _, dialect := range []sqlstmt.Dialect{sqlstmt.Generic, sqlstmt.Postgres, sqlstmt.MySQL, sqlstmt.SQLite, sqlstmt.SQLServer, sqlstmt.ClickHouse} {
		for _, name := range []string{`a"; DROP TABLE t; --`, "a`; DROP TABLE t; --", "a]; DROP TABLE t; --", "a' OR '1'='1", `a\`} {
			clause := orderByClause(dialect, name, "ASC", []string{name + "2"})

			for _, token := range sqlstmt.Scan(dialect, clause) {
				switch token.Kind {
				case sqlstmt.Semicolon, sqlstmt.LineComment, sqlstmt.BlockComment, sqlstmt.String:
					t.Errorf("%s %q: a %v token in %s", dialect, name, token.Kind, clause)
				}

				if token.Flags&sqlstmt.Unterminated != 0 {
					t.Errorf("%s %q: unterminated token in %s", dialect, name, clause)
				}
			}
		}
	}
}

func TestKeyOrderBy(t *testing.T) {
	if got := keyOrderBy(sqlstmt.Postgres, nil); got != "" {
		t.Errorf("no key: %q", got)
	}

	if got, want := keyOrderBy(sqlstmt.Postgres, []string{"a", "b"}), `"a" ASC, "b" ASC`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
