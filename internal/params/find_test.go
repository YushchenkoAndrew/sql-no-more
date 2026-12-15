package params

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func keys(f Found) []string {
	var out []string
	for _, p := range f.Params {
		out = append(out, p.Key)
	}

	return out
}

func TestFindByDialect(t *testing.T) {
	tests := []struct {
		name string
		d    sqlstmt.Dialect
		sql  string
		want []string
		uses int
	}{
		{"postgres numbered, one reused", sqlstmt.Postgres, `select * from t where a = $1 and b = $2 or c = $1`, []string{"$1", "$2"}, 3},
		{"postgres gap is kept as written", sqlstmt.Postgres, `select $2`, []string{"$2"}, 1},
		{"postgres $0 is not one", sqlstmt.Postgres, `select $0`, nil, 0},
		{"postgres jsonb operators are not parameters", sqlstmt.Postgres, `select * from t where d ? 'k' and d ?| array['a'] and d ?& array['b']`, nil, 0},
		{"postgres cast and slice are not parameters", sqlstmt.Postgres, `select a::int, b[1:2], c[:x] from t`, nil, 0},
		{"postgres :name is not a parameter", sqlstmt.Postgres, `select :name`, nil, 0},
		{"postgres in a string", sqlstmt.Postgres, `select '$1', 'it''s $2' from t`, nil, 0},
		{"postgres in a comment", sqlstmt.Postgres, "select 1 -- $1\n/* $2 */", nil, 0},
		{"postgres in a dollar quote", sqlstmt.Postgres, `select $$ $1 $$, $q$ $2 $q$ , $3`, []string{"$3"}, 1},
		{"postgres in a quoted name", sqlstmt.Postgres, `select "a$1" from "t$2" where x = $1`, []string{"$1"}, 1},
		{"mysql positional", sqlstmt.MySQL, `select * from t where a = ? and b = ?`, []string{"?1", "?2"}, 2},
		{"mysql named", sqlstmt.MySQL, `select * from t where a = :id or b = :id or c = :other`, []string{":id", ":other"}, 3},
		{"mysql user variable is not one", sqlstmt.MySQL, `set @a = 1; select @a, ?`, []string{"?1"}, 1},
		{"mysql ?1 is not numbering", sqlstmt.MySQL, `select ?1`, nil, 0},
		{"mysql in strings and comments", sqlstmt.MySQL, "select '?', \"?\", `?` -- ?\n# ?\n/* ? */ , ?", []string{"?1"}, 1},
		{"mysql := is an assignment", sqlstmt.MySQL, `select @a := 1`, nil, 0},
		{"sqlite numbered and bare", sqlstmt.SQLite, `select ?3, ?, ?3`, []string{"?3", "?4"}, 3},
		{"sqlite named in three ways", sqlstmt.SQLite, `select :a, @b, $c, :a`, []string{":a", "@b", "$c"}, 4},
		{"sqlite $1 is a named parameter", sqlstmt.SQLite, `select $1`, []string{"$1"}, 1},
		{"sqlserver @name", sqlstmt.SQLServer, `select * from t where a = @id and b = @name or c = @id`, []string{"@id", "@name"}, 3},
		{"sqlserver server variables are not parameters", sqlstmt.SQLServer, `select @@rowcount, @@version, @id`, []string{"@id"}, 1},
		{"sqlserver question mark is not one", sqlstmt.SQLServer, `select ? , :a`, nil, 0},
		{"sqlserver declare means variables", sqlstmt.SQLServer, `declare @a int = 1; select @a, @b`, nil, 0},
		{"sqlserver set @ means variables", sqlstmt.SQLServer, `set @a = 1; select @a`, nil, 0},
		{"sqlserver set nocount is fine", sqlstmt.SQLServer, `set nocount on; select @a`, []string{"@a"}, 1},
		{"sqlserver exec names arguments", sqlstmt.SQLServer, `exec p @a = 1, @b = 2`, nil, 0},
		{"sqlserver bracket name", sqlstmt.SQLServer, `select [a@b], '@c', @d`, []string{"@d"}, 1},
		{"clickhouse", sqlstmt.ClickHouse, `select ?, :n, {x:UInt8}`, []string{"?1", ":n"}, 2},
		{"generic has none", sqlstmt.Generic, `select ?, $1, :a, @b`, nil, 0},
		{"unterminated string", sqlstmt.MySQL, `select 'abc ?`, nil, 0},
		{"leading comment and paren", sqlstmt.MySQL, "-- c\n(select ?)", []string{"?1"}, 1},
		{"empty", sqlstmt.Postgres, ``, nil, 0},
		{"create is not asked for values", sqlstmt.MySQL, `create table t (a int default ?)`, nil, 0},
		{"a later statement still is", sqlstmt.MySQL, `create table t (a int); select ?`, []string{"?1"}, 1},
		{"drop and alter", sqlstmt.Postgres, `alter table t add c int default $1; drop table x`, nil, 0},
		{"call takes them", sqlstmt.Postgres, `call p($1)`, []string{"$1"}, 1},
		{"adjacent to a word is not one", sqlstmt.SQLServer, `select a@b from t`, nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Find(tt.d, tt.sql)
			if !reflect.DeepEqual(keys(got), tt.want) {
				t.Fatalf("params = %v, want %v (sql %q)", keys(got), tt.want, tt.sql)
			}
			if len(got.Uses) != tt.uses {
				t.Fatalf("uses = %d, want %d", len(got.Uses), tt.uses)
			}
			if got.Empty() != (len(tt.want) == 0) {
				t.Fatalf("Empty() = %v", got.Empty())
			}
			for _, use := range got.Uses {
				if text := tt.sql[use.Start:use.End]; text == "" {
					t.Fatalf("use of %q is empty", use.Key)
				}
			}
		})
	}
}

func TestFindCountsTheUses(t *testing.T) {
	got := Find(sqlstmt.Postgres, `select $1, $1, $2, $1`)
	if got.Params[0].Uses != 3 || got.Params[1].Uses != 1 {
		t.Fatalf("uses = %+v", got.Params)
	}
	if got.Params[0].Label != "$1" {
		t.Fatalf("label = %q", got.Params[0].Label)
	}
}

func TestFindSpansAreTheTextOfTheParameter(t *testing.T) {
	sql := "select 'é', $1, \"ü\", $2 -- $3"
	got := Find(sqlstmt.Postgres, sql)
	var texts []string
	for _, use := range got.Uses {
		texts = append(texts, sql[use.Start:use.End])
	}
	if !reflect.DeepEqual(texts, []string{"$1", "$2"}) {
		t.Fatalf("texts = %v", texts)
	}
}

func TestFindNeverPanicsOnAnyPrefix(t *testing.T) {
	sql := "select '$1', $$x$$, :a, @b, ?, ?2, $c /* ? */ -- @z\n; declare @x; exec p @a=1; 'unterminated ?"
	for _, d := range []sqlstmt.Dialect{sqlstmt.Generic, sqlstmt.Postgres, sqlstmt.MySQL, sqlstmt.SQLite, sqlstmt.SQLServer, sqlstmt.ClickHouse} {
		for i := 0; i <= len(sql); i++ {
			f := Find(d, sql[:i])
			prev := 0
			for _, use := range f.Uses {
				if use.Start < prev || use.End > i || use.End <= use.Start {
					t.Fatalf("%v %q: bad use %+v", d, sql[:i], use)
				}
				prev = use.End
			}
		}
	}
}

func TestFindOfAHugeStatement(t *testing.T) {
	sql := "select " + strings.Repeat("?, ", 20000) + "?"
	got := Find(sqlstmt.MySQL, sql)
	if len(got.Params) != 20001 {
		t.Fatalf("params = %d", len(got.Params))
	}
}
