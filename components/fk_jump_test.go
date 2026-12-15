package components

import (
	"reflect"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func TestForeignKeyFilter(t *testing.T) {
	tests := []struct {
		name    string
		dialect sqlstmt.Dialect
		columns []string
		values  []string
		want    string
	}{
		{"one column", sqlstmt.Postgres, []string{"id"}, []string{"7"}, `WHERE "id" = '7'`},
		{"a quote in the value", sqlstmt.Postgres, []string{"id"}, []string{"o'neil"}, `WHERE "id" = 'o''neil'`},
		{"a quote in the name", sqlstmt.Postgres, []string{`i"d`}, []string{"1"}, `WHERE "i""d" = '1'`},
		{"composite", sqlstmt.Postgres, []string{"country", "city"}, []string{"UA", "Kyiv"}, `WHERE "country" = 'UA' AND "city" = 'Kyiv'`},
		{"mysql doubles the backslash", sqlstmt.MySQL, []string{"id"}, []string{`a\`}, "WHERE `id` = 'a\\\\'"},
		{"sql server uses brackets and a national literal", sqlstmt.SQLServer, []string{"id"}, []string{"ü"}, "WHERE [id] = N'ü'"},
		{"sqlite", sqlstmt.SQLite, []string{"id"}, []string{"1"}, `WHERE "id" = '1'`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := foreignKeyFilter(tt.dialect, tt.columns, tt.values); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

// A stored value that is made to end the string early (what the old filter did
// for MySQL with a backslash) stays inside one literal, in every dialect: the
// filter is one WHERE clause of one statement and its literal is one token.
func TestForeignKeyFilterKeepsHostileValuesAsValues(t *testing.T) {
	values := []string{`\' OR 1=1 --`, `'; DROP TABLE users; --`, `\`, `x\\' OR '1'='1`, "a\x00b'; DROP TABLE t; --"}

	for _, dialect := range []sqlstmt.Dialect{sqlstmt.Generic, sqlstmt.Postgres, sqlstmt.MySQL, sqlstmt.SQLite, sqlstmt.SQLServer, sqlstmt.ClickHouse} {
		for _, value := range values {
			filter := foreignKeyFilter(dialect, []string{"id"}, []string{value})
			tokens := sqlstmt.Scan(dialect, filter)

			var strings, semicolons, comments int

			for _, token := range tokens {
				switch token.Kind {
				case sqlstmt.String:
					strings++

					if token.Flags&sqlstmt.Unterminated != 0 {
						t.Errorf("%s %q: the literal does not end: %s", dialect, value, filter)
					}
				case sqlstmt.Semicolon:
					semicolons++
				case sqlstmt.LineComment, sqlstmt.BlockComment:
					comments++
				}
			}

			if strings != 1 || semicolons != 0 || comments != 0 || len(sqlstmt.Split(dialect, filter)) != 1 {
				t.Errorf("%s %q: %d literals, %d semicolons, %d comments in %s", dialect, value, strings, semicolons, comments, filter)
			}
		}
	}
}

func TestForeignKeyTargetPairs(t *testing.T) {
	single := foreignKeyJumpTarget{ReferencedTable: "users", ReferencedColumn: "id"}
	if got, want := single.pairs("user_id"), []foreignKeyColumnPair{{Column: "user_id", ReferencedColumn: "id"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("single pairs = %+v, want %+v", got, want)
	}

	composite := foreignKeyJumpTarget{Composite: []foreignKeyColumnPair{{"a", "x"}, {"b", "y"}}}
	if got := composite.pairs("a"); !reflect.DeepEqual(got, composite.Composite) {
		t.Errorf("composite pairs = %+v, want %+v", got, composite.Composite)
	}
}

func TestForeignKeyValueNavigable(t *testing.T) {
	tests := []struct {
		text string
		null bool
		want bool
	}{
		{"7", false, true},
		{"NULL", false, true}, // the text NULL is a value
		{"null", false, true},
		{"", false, false},
		{"   ", false, false},
		{"7", true, false},
		{"", true, false},
		{" 7 ", false, true},
	}
	for _, tt := range tests {
		if got := foreignKeyValueNavigable(tt.text, tt.null); got != tt.want {
			t.Errorf("foreignKeyValueNavigable(%q, %v) = %v, want %v", tt.text, tt.null, got, tt.want)
		}
	}
}

func TestEntryColumnsLabel(t *testing.T) {
	single := referencingTableEntry{Column: "user_id", ReferencedColumn: "id"}
	if got, want := single.columnsLabel(), "user_id  →  id"; got != want {
		t.Errorf("single label = %q, want %q", got, want)
	}

	composite := referencingTableEntry{Composite: []foreignKeyColumnPair{{"a", "x"}, {"b", "y"}}}
	if got, want := composite.columnsLabel(), "(a, b)  →  (x, y)"; got != want {
		t.Errorf("composite label = %q, want %q", got, want)
	}
}

func TestGroupForeignKeyRows(t *testing.T) {
	order, members := groupForeignKeyRows([]string{"b", "a", "b", "", "a", "b"})

	if want := []string{"b", "a", ""}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}

	if want := []int{0, 2, 5}; !reflect.DeepEqual(members["b"], want) {
		t.Errorf("members of b = %v, want %v", members["b"], want)
	}
}

func TestBuildForeignKeyTargets(t *testing.T) {
	at := foreignKeyColumnIndexes{constraint: 0, column: 1, schema: 2, table: 3, referenced: 4}
	join := func(table, schema string) string {
		if schema == "" {
			return table
		}

		return schema + "." + table
	}

	rows := [][]string{
		{"fk_user", "user_id", "public", "users", "id"},
		{"fk_loc", "country", "geo", "locations", "country_code"},
		{"fk_loc", "city", "geo", "locations", "city_code"},
		{"fk_half", "a", "public", "t", "x"},
		{"fk_half", "", "public", "t", "y"}, // a part of the key is missing
		{"", "orphan", "public", "t", "id"}, // no constraint
		{"fk_second", "user_id", "public", "other", "id"},
		{"fk_short", "z"},
	}

	got := buildForeignKeyTargets(rows, at, join)

	want := map[string]foreignKeyJumpTarget{
		"user_id": {ReferencedTable: "public.users", ReferencedColumn: "id"}, // the first key of the column
		"country": {
			ReferencedTable: "geo.locations", ReferencedColumn: "country_code",
			Composite: []foreignKeyColumnPair{{"country", "country_code"}, {"city", "city_code"}},
		},
		"city": {
			ReferencedTable: "geo.locations", ReferencedColumn: "country_code",
			Composite: []foreignKeyColumnPair{{"country", "country_code"}, {"city", "city_code"}},
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestBuildForeignKeyTargetsWithoutASchemaColumn(t *testing.T) {
	at := foreignKeyColumnIndexes{constraint: 0, column: 1, schema: -1, table: 2, referenced: 3}

	got := buildForeignKeyTargets([][]string{{"0", "user_id", "users", "id"}}, at, func(table, schema string) string { return table + "|" + schema })

	want := map[string]foreignKeyJumpTarget{"user_id": {ReferencedTable: "users|", ReferencedColumn: "id"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
