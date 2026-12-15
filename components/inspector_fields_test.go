package components

import (
	"reflect"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/inspector"
)

func TestInspectorColumnTypeComesFromTheTableAndTheDriver(t *testing.T) {
	driver := coltype.Column{TypeName: "VARCHAR", Type: coltype.Parse("VARCHAR")}

	// a table: its declared type names the column, the driver's kind is kept
	column := inspectorColumn{index: 2, name: "name", driver: driver, declared: "character varying(40)"}.column()
	if column.TypeName != "character varying(40)" || column.Kind() != coltype.KindString || column.Name != "name" {
		t.Errorf("%+v", column)
	}

	// a query: only the driver says
	column = inspectorColumn{name: "n", driver: driver}.column()
	if column.TypeName != "VARCHAR" || column.Kind() != coltype.KindString {
		t.Errorf("%+v", column)
	}

	// the driver said nothing but the table declares: the declared type is parsed
	column = inspectorColumn{name: "id", declared: "bigint"}.column()
	if column.Kind() != coltype.KindInt || column.TypeName != "bigint" {
		t.Errorf("%+v", column)
	}

	// nothing is known
	if column = (inspectorColumn{name: "x"}).column(); column.Kind() != coltype.KindUnknown || column.TypeName != "" {
		t.Errorf("%+v", column)
	}
}

func TestInspectorColumnFieldCarriesEverything(t *testing.T) {
	foreign := &inspector.ForeignKey{Table: "users", Columns: []string{"id"}}
	c := inspectorColumn{index: 3, name: "owner", primaryKey: true, foreignKey: foreign, referencedBy: []string{"t.c"}}

	field := c.field("7", false)

	if field.Column != 3 || field.Name != "owner" || field.Text != "7" || field.Null || !field.PrimaryKey || field.ForeignKey != foreign || len(field.ReferencedBy) != 1 {
		t.Errorf("%+v", field)
	}

	if null := c.field("ignored", true); !null.Null || null.State() != inspector.StateNull {
		t.Errorf("%+v", null)
	}
}

func TestJSONRecordOfKeepsTheKind(t *testing.T) {
	fields := []inspector.Field{
		{Name: "id", Text: "1", Type: coltype.Column{Type: coltype.Type{Kind: coltype.KindInt}}},
		{Name: "n", Null: true},
	}

	got := jsonRecordOf(fields)
	want := jsonRecord{{name: "id", text: "1", kind: coltype.KindInt}, {name: "n", null: true}}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}

func TestReferencedByColumn(t *testing.T) {
	entries := []referencingTableEntry{
		{Schema: "public", Table: "orders", Column: "user_id", ReferencedColumn: "id"},
		{Schema: "public", Table: "items", Column: "owner", ReferencedColumn: "id"},
		{Schema: "public", Table: "orders", Column: "user_id", ReferencedColumn: "id"},
		{Table: "pairs", Composite: []foreignKeyColumnPair{{Column: "a", ReferencedColumn: "x"}, {Column: "b", ReferencedColumn: "y"}}},
	}

	got := referencedByColumn(entries, true)
	want := map[string][]string{
		"id": {"public.orders.user_id", "public.items.owner"},
		"x":  {"pairs.a"},
		"y":  {"pairs.b"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}

	if got := referencedByColumn(entries[:1], false); !reflect.DeepEqual(got, map[string][]string{"id": {"orders.user_id"}}) {
		t.Errorf("without schemas: %v", got)
	}

	if referencedByColumn(nil, true) != nil {
		t.Errorf("nothing refers to nothing")
	}
}
