package schemadrift

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/coltype"
)

func live(pairs ...string) []coltype.Column {
	var out []coltype.Column

	for i := 0; i < len(pairs); i += 2 {
		out = append(out, coltype.Column{Name: pairs[i], TypeName: pairs[i+1], Type: coltype.Parse(pairs[i+1])})
	}

	return out
}

func cached(pairs ...string) []Column {
	var out []Column

	for i := 0; i < len(pairs); i += 2 {
		out = append(out, Column{Name: pairs[i], Type: pairs[i+1]})
	}

	return out
}

func TestColumnsReadsTheDescriptionsOfEveryDriver(t *testing.T) {
	cases := map[string][][]string{
		"postgres": {{"column_name", "data_type", "is_nullable", "column_default", "comment"}, {"id", "integer", "NO", "", ""}, {"name", "text", "YES", "", ""}},
		"mysql":    {{"Field", "Type", "Collation", "Null"}, {"id", "int(11)", "", "NO"}, {"name", "text", "", "YES"}},
		"sqlite":   {{"cid", "name", "type", "notnull"}, {"0", "id", "INTEGER", "1"}, {"1", "name", "TEXT", "0"}},
		"mssql":    {{"column_name", "data_type", "is_nullable"}, {"id", "int", "0"}, {"name", "text", "1"}},
		"click":    {{"name", "type", "default_kind"}, {"id", "UInt64", ""}, {"name", "String", ""}},
	}

	for driver, rows := range cases {
		got, ok := Columns(rows)
		if !ok || len(got) != 2 || got[0].Name != "id" || got[1].Name != "name" || got[0].Type == "" {
			t.Errorf("%s: %+v %v", driver, got, ok)
		}
	}

	for _, rows := range [][][]string{nil, {{}}, {{"something", "else"}, {"a", "b"}}} {
		if got, ok := Columns(rows); ok {
			t.Errorf("a description that is not known is not read: %+v", got)
		}
	}

	got, ok := Columns([][]string{{"column_name"}, {"id"}, {""}, {}})
	if !ok || len(got) != 1 || got[0].Type != "" {
		t.Errorf("no type column, empty names and short rows: %+v %v", got, ok)
	}
}

func TestCompareFindsAddedRemovedAndChangedColumns(t *testing.T) {
	d := Compare(
		cached("id", "integer", "name", "character varying", "legacy", "text", "price", "integer"),
		live("id", "INT4", "name", "VARCHAR", "created", "TIMESTAMP", "price", "NUMERIC"),
	)

	if !reflect.DeepEqual(d.Added, []string{"created"}) || !reflect.DeepEqual(d.Removed, []string{"legacy"}) {
		t.Fatalf("added %v removed %v", d.Added, d.Removed)
	}

	if len(d.Changed) != 1 || d.Changed[0] != (TypeChange{"price", "integer", "NUMERIC"}) {
		t.Fatalf("changed %+v", d.Changed)
	}

	if d.Empty() {
		t.Fatal("not empty")
	}

	for _, want := range []string{"new: created", "gone: legacy", "price was integer, now NUMERIC"} {
		if !strings.Contains(d.String(), want) {
			t.Errorf("%q lacks %q", d.String(), want)
		}
	}

	if d.Short() != "+1 -1 ~1" {
		t.Errorf("short = %q", d.Short())
	}
}

func TestCompareIsSilentWhereTheSameThingIsSaidInAnotherWay(t *testing.T) {
	// Spellings of one type, as the description and the rows give them.
	pairs := [][2]string{
		{"character varying", "VARCHAR"}, {"character varying", "TEXT"}, {"text", "VARCHAR"},
		{"timestamp without time zone", "TIMESTAMP"}, {"timestamp with time zone", "TIMESTAMPTZ"},
		{"double precision", "FLOAT8"}, {"real", "FLOAT4"}, {"smallint", "INT2"}, {"bigint", "INT8"},
		{"boolean", "BOOL"}, {"integer", "INT4"}, {"numeric", "NUMERIC"},
		{"int(11)", "INT"}, {"bigint(20) unsigned", "UNSIGNED BIGINT"}, {"tinyint(1)", "TINYINT"},
		{"datetime", "DATETIME"}, {"INTEGER", "INTEGER"}, {"Nullable(String)", "Nullable(String)"},
		{"uuid", "UUID"}, {"jsonb", "JSONB"},
		// Not known on one side: nothing to say.
		{"USER-DEFINED", "MOOD"}, {"ARRAY", "_INT4"}, {"integer", ""},
	}

	for _, p := range pairs {
		d := Compare(cached("c", p[0]), live("c", p[1]))
		if !d.Empty() {
			t.Errorf("%q and %q are not a change: %s", p[0], p[1], d)
		}
	}

	// And real changes of kind are seen.
	for _, p := range [][2]string{{"integer", "TEXT"}, {"text", "INT4"}, {"date", "TIMESTAMP"}, {"numeric", "FLOAT8"}, {"boolean", "INT4"}, {"uuid", "TEXT"}} {
		if d := Compare(cached("c", p[0]), live("c", p[1])); len(d.Changed) != 1 {
			t.Errorf("%q to %q is a change", p[0], p[1])
		}
	}
}

func TestCompareIsSilentWhenItCannotTell(t *testing.T) {
	// A view or a materialized view that the description does not list, a
	// description that failed, a result with no columns.
	if !Compare(nil, live("a", "INT")).Empty() || !Compare(cached("a", "int"), nil).Empty() {
		t.Fatal("nothing to compare with is not a change")
	}

	if !Compare(cached("a", "int", "b", "text"), live("b", "TEXT", "a", "INT")).Empty() {
		t.Fatal("the order of the columns is not a change")
	}

	d := Compare(cached("a", "int", "a", "int", "b", ""), live("a", "INT", "a", "INT", "b", "TEXT", "b", "TEXT"))
	if !d.Empty() {
		t.Fatalf("repeated names count once: %s", d)
	}
}

func TestADriftThatIsLongIsShortened(t *testing.T) {
	d := Drift{Added: []string{"a", "b", "c", "d", "e", "f"}}
	if got := d.String(); got != "new: a, b, c, d and 2 more" {
		t.Fatalf("string = %q", got)
	}

	if !d.Equal(Drift{Added: []string{"a", "b", "c", "d", "e", "f"}}) || d.Equal(Drift{}) {
		t.Fatal("equal")
	}

	if (Drift{}).String() != "" || (Drift{}).Short() != "" || !(Drift{}).Empty() {
		t.Fatal("empty")
	}
}
