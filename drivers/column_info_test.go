package drivers

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"reflect"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/coltype"
)

// typedDriver is a database/sql driver whose result says what its columns are,
// the way a real driver does, with no database behind it.
type typedDriver struct {
	names     []string
	types     []string
	nullable  []bool
	precision []int64
	scale     []int64
	rows      [][]driver.Value
	typesFail bool
}

func (d *typedDriver) Open(string) (driver.Conn, error) { return &typedConn{d: d}, nil }

type typedConn struct{ d *typedDriver }

func (c *typedConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not used") }
func (c *typedConn) Close() error                        { return nil }
func (c *typedConn) Begin() (driver.Tx, error)           { return nil, errors.New("not used") }

func (c *typedConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &typedRows{d: c.d}, nil
}

type typedRows struct {
	d    *typedDriver
	next int
}

func (r *typedRows) Columns() []string { return r.d.names }
func (r *typedRows) Close() error      { return nil }

func (r *typedRows) Next(dest []driver.Value) error {
	if r.next >= len(r.d.rows) {
		return io.EOF
	}

	copy(dest, r.d.rows[r.next])
	r.next++

	return nil
}

func (r *typedRows) ColumnTypeDatabaseTypeName(i int) string { return r.d.types[i] }

func (r *typedRows) ColumnTypeNullable(i int) (bool, bool) {
	if r.d.nullable == nil {
		return false, false
	}

	return r.d.nullable[i], true
}

func (r *typedRows) ColumnTypePrecisionScale(i int) (int64, int64, bool) {
	if r.d.precision == nil || r.d.precision[i] == 0 {
		return 0, 0, false
	}

	return r.d.precision[i], r.d.scale[i], true
}

var driverCount int

func openTyped(t *testing.T, d *typedDriver) *sql.DB {
	t.Helper()

	driverCount++
	name := "typed-" + t.Name() + string(rune('a'+driverCount%26))

	sql.Register(name, d)

	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = db.Close() })

	return db
}

func typedFixture() *typedDriver {
	return &typedDriver{
		names:     []string{"id", "price", "label", "note"},
		types:     []string{"INT8", "NUMERIC", "VARCHAR", "TEXT"},
		nullable:  []bool{false, true, true, true},
		precision: []int64{0, 10, 0, 0},
		scale:     []int64{0, 2, 0, 0},
		rows:      [][]driver.Value{{int64(1), "9.50", "a", "b"}},
	}
}

func wantTypedColumns() []coltype.Column {
	return []coltype.Column{
		{Name: "id", TypeName: "INT8", Type: coltype.Type{Kind: coltype.KindInt}, Nullable: coltype.NotNull},
		{
			Name: "price", TypeName: "NUMERIC", Nullable: coltype.Nullable,
			Type:      coltype.Type{Kind: coltype.KindDecimal, Length: 10, Scale: 2},
			Precision: 10, Scale: 2, HasPrecision: true,
		},
		{Name: "label", TypeName: "VARCHAR", Type: coltype.Type{Kind: coltype.KindString}, Nullable: coltype.Nullable},
		{Name: "note", TypeName: "TEXT", Type: coltype.Type{Kind: coltype.KindText}, Nullable: coltype.Nullable},
	}
}

func TestStreamQueryCarriesColumnInfo(t *testing.T) {
	db := openTyped(t, typedFixture())

	var batches []QueryBatch

	result, err := streamQuery(context.Background(), db, "SELECT", 0, func(batch QueryBatch) error {
		batches = append(batches, batch)

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	want := wantTypedColumns()

	if !reflect.DeepEqual(result.ColumnInfo, want) {
		t.Errorf("result.ColumnInfo = %+v\nwant %+v", result.ColumnInfo, want)
	}

	if len(batches) != 1 || !reflect.DeepEqual(batches[0].ColumnInfo, want) {
		t.Fatalf("the batch has to say what its columns are: %+v", batches)
	}

	if !reflect.DeepEqual(coltype.Names(batches[0].ColumnInfo), batches[0].Columns) {
		t.Errorf("ColumnInfo and Columns have to be the same columns: %v / %v", coltype.Names(batches[0].ColumnInfo), batches[0].Columns)
	}
}

func TestStreamQueryWithoutRowsStillSaysTheColumns(t *testing.T) {
	d := typedFixture()
	d.rows = nil
	db := openTyped(t, d)

	called := false

	result, err := streamQuery(context.Background(), db, "SELECT", 0, func(QueryBatch) error {
		called = true

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if called {
		t.Errorf("no rows, no batch")
	}

	if !reflect.DeepEqual(result.ColumnInfo, wantTypedColumns()) {
		t.Errorf("an empty result still has columns: %+v", result.ColumnInfo)
	}
}

func TestResultColumnsOfADriverThatDoesNotSayTheTypes(t *testing.T) {
	// A driver that reports nothing gives empty type names; the columns are
	// known by name and their kind is unknown, which is what readers expect.
	d := &typedDriver{
		names: []string{"a", "a"},
		types: []string{"", ""},
		rows:  [][]driver.Value{{int64(1), int64(2)}},
	}
	db := openTyped(t, d)

	rows, err := db.QueryContext(context.Background(), "SELECT")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	names, _ := rows.Columns()
	got := resultColumns(rows, names)

	if len(got) != 2 || got[0].Name != "a" || got[1].Name != "a" {
		t.Fatalf("a duplicate name is two columns: %+v", got)
	}

	for _, column := range got {
		if column.Kind() != coltype.KindUnknown || column.Nullable != coltype.NullabilityUnknown {
			t.Errorf("nothing was reported, nothing is known: %+v", column)
		}
	}
}

func TestResultColumnsAfterTheRowsAreClosed(t *testing.T) {
	// ColumnTypes fails on closed rows. The names are still what the rows
	// use, so the columns are known by name.
	db := openTyped(t, typedFixture())

	rows, err := db.QueryContext(context.Background(), "SELECT")
	if err != nil {
		t.Fatal(err)
	}

	names, _ := rows.Columns()
	_ = rows.Close()

	got := resultColumns(rows, names)
	if !reflect.DeepEqual(coltype.Names(got), names) {
		t.Fatalf("names = %v, want %v", coltype.Names(got), names)
	}

	for _, column := range got {
		if column.Kind() != coltype.KindUnknown {
			t.Errorf("a failed ColumnTypes says nothing about a type: %+v", column)
		}
	}
}
