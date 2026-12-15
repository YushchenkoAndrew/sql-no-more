package coltype

import (
	"math"
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		want Type
	}{
		// PostgreSQL, as pgx names them and as information_schema does
		{"uuid", Type{Kind: KindUUID}},
		{"BOOL", Type{Kind: KindBool}},
		{"INT4", Type{Kind: KindInt}},
		{"int8", Type{Kind: KindInt}},
		{"bigint", Type{Kind: KindInt}},
		{"NUMERIC", Type{Kind: KindDecimal}},
		{"numeric(12,4)", Type{Kind: KindDecimal, Length: 12, Scale: 4}},
		{"FLOAT8", Type{Kind: KindFloat}},
		{"double precision", Type{Kind: KindFloat}},
		{"character varying(40)", Type{Kind: KindString, Length: 40}},
		{"TIMESTAMPTZ", Type{Kind: KindTimestamp}},
		{"timestamp with time zone", Type{Kind: KindTimestamp}},
		{"time without time zone", Type{Kind: KindTime}},
		{"date", Type{Kind: KindDate}},
		{"JSONB", Type{Kind: KindJSON}},
		{"TEXT", Type{Kind: KindText}},
		{"BYTEA", Type{Kind: KindBinary}},
		{"ARRAY", Type{Kind: KindJSON}},
		{"_INT4", Type{}},
		{"interval", Type{Kind: KindInterval}},
		// MySQL
		{"int(11) unsigned", Type{Kind: KindInt, Length: 11}},
		{"tinyint(1)", Type{Kind: KindInt, Length: 1}},
		{"varchar(255)", Type{Kind: KindString, Length: 255}},
		{"decimal(10,2)", Type{Kind: KindDecimal, Length: 10, Scale: 2}},
		{"datetime", Type{Kind: KindTimestamp}},
		{"longtext", Type{Kind: KindText}},
		{"enum('a','b')", Type{Kind: KindString}},
		{"json", Type{Kind: KindJSON}},
		{"UNSIGNED BIGINT", Type{Kind: KindInt}},
		// SQLite
		{"INTEGER", Type{Kind: KindInt}},
		{"REAL", Type{Kind: KindFloat}},
		{"BLOB", Type{Kind: KindBinary}},
		{"", Type{}},
		{"mystery", Type{}},
		// SQL Server
		{"uniqueidentifier", Type{Kind: KindUUID}},
		{"nvarchar(100)", Type{Kind: KindString, Length: 100}},
		{"datetime2", Type{Kind: KindTimestamp}},
		{"datetimeoffset", Type{Kind: KindTimestamp}},
		{"bit", Type{Kind: KindBool}},
		{"money", Type{Kind: KindDecimal}},
		{"VARBINARY", Type{Kind: KindBinary}},
		// ClickHouse
		{"UInt64", Type{Kind: KindInt}},
		{"Int128", Type{Kind: KindInt}},
		{"Nullable(UUID)", Type{Kind: KindUUID}},
		{"LowCardinality(String)", Type{Kind: KindString}},
		{"LowCardinality(Nullable(String))", Type{Kind: KindString}},
		{"DateTime64(3, 'UTC')", Type{Kind: KindTimestamp, Length: 3}},
		{"FixedString(16)", Type{Kind: KindString, Length: 16}},
		{"Float64", Type{Kind: KindFloat}},
		{"Decimal(18, 4)", Type{Kind: KindDecimal, Length: 18, Scale: 4}},
		{"Date32", Type{Kind: KindDate}},
		{"Array(String)", Type{Kind: KindJSON}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Parse(test.name); got != test.want {
				t.Errorf("Parse(%q) = %+v, want %+v", test.name, got, test.want)
			}
		})
	}

	if got := Parse("bit(8)"); got.Kind != KindString {
		t.Errorf("bit(8) is a bit string, not a flag: %+v", got)
	}
}

func TestParseKeepsHugeNumbersFromOverflowing(t *testing.T) {
	got := Parse("varchar(99999999999999999999999)")
	if got.Kind != KindString || got.Length < 0 || got.Length > 1<<21 {
		t.Errorf("a huge length must stay a small positive number: %+v", got)
	}
}

func TestKindGroups(t *testing.T) {
	for kind := KindUnknown; kind <= KindInterval; kind++ {
		groups := 0
		for _, in := range []bool{kind.Numeric(), kind.Temporal(), kind.Textual()} {
			if in {
				groups++
			}
		}

		if groups > 1 {
			t.Errorf("%v is in %d groups: a value is ordered one way", kind, groups)
		}

		if kind.String() == "" {
			t.Errorf("kind %d has no name", kind)
		}
	}

	if KindUnknown.Numeric() || KindUnknown.Temporal() || KindUnknown.Textual() {
		t.Errorf("an unknown kind is in no group: the values have to be read")
	}

	if got := Kind(200).String(); got != "unknown" {
		t.Errorf("a kind from the future is %q", got)
	}
}

type fakeType struct {
	name, typeName       string
	nullable, nullableOK bool
	precision, scale     int64
	decimalOK            bool
	length               int64
	lengthOK             bool
}

func (f fakeType) Name() string             { return f.name }
func (f fakeType) DatabaseTypeName() string { return f.typeName }
func (f fakeType) Nullable() (bool, bool)   { return f.nullable, f.nullableOK }
func (f fakeType) DecimalSize() (int64, int64, bool) {
	return f.precision, f.scale, f.decimalOK
}
func (f fakeType) Length() (int64, bool) { return f.length, f.lengthOK }

func TestFromSQL(t *testing.T) {
	tests := []struct {
		name string
		in   fakeType
		want Column
	}{
		{
			name: "nothing reported but the name",
			in:   fakeType{name: "id", typeName: "INT4"},
			want: Column{Name: "id", TypeName: "INT4", Type: Type{Kind: KindInt}},
		},
		{
			name: "not null",
			in:   fakeType{name: "id", typeName: "INT4", nullableOK: true},
			want: Column{Name: "id", TypeName: "INT4", Type: Type{Kind: KindInt}, Nullable: NotNull},
		},
		{
			name: "nullable",
			in:   fakeType{name: "n", typeName: "TEXT", nullable: true, nullableOK: true},
			want: Column{Name: "n", TypeName: "TEXT", Type: Type{Kind: KindText}, Nullable: Nullable},
		},
		{
			name: "the precision of the driver is used, the name has none",
			in:   fakeType{name: "p", typeName: "NUMERIC", precision: 10, scale: 2, decimalOK: true},
			want: Column{
				Name: "p", TypeName: "NUMERIC",
				Type:      Type{Kind: KindDecimal, Length: 10, Scale: 2},
				Precision: 10, Scale: 2, HasPrecision: true,
			},
		},
		{
			name: "a precision on a float does not make it a decimal",
			in:   fakeType{name: "f", typeName: "FLOAT8", precision: 53, scale: 0, decimalOK: true},
			want: Column{
				Name: "f", TypeName: "FLOAT8",
				Type:      Type{Kind: KindFloat},
				Precision: 53, HasPrecision: true,
			},
		},
		{
			name: "a length on text",
			in:   fakeType{name: "s", typeName: "VARCHAR", length: 40, lengthOK: true},
			want: Column{Name: "s", TypeName: "VARCHAR", Type: Type{Kind: KindString, Length: 40}, Length: 40, HasLength: true},
		},
		{
			name: "no limit is no length",
			in:   fakeType{name: "s", typeName: "TEXT", length: math.MaxInt64, lengthOK: true},
			want: Column{Name: "s", TypeName: "TEXT", Type: Type{Kind: KindText}},
		},
		{
			name: "a length on an integer is not its width",
			in:   fakeType{name: "i", typeName: "INT", length: 4, lengthOK: true},
			want: Column{Name: "i", TypeName: "INT", Type: Type{Kind: KindInt}, Length: 4, HasLength: true},
		},
		{
			name: "an unknown type keeps what the driver says",
			in:   fakeType{name: "x", typeName: "WEIRD", precision: 5, scale: 1, decimalOK: true},
			want: Column{
				Name: "x", TypeName: "WEIRD",
				Type:      Type{Length: 5, Scale: 1},
				Precision: 5, Scale: 1, HasPrecision: true,
			},
		},
		{
			name: "a negative scale is no scale",
			in:   fakeType{name: "n", typeName: "NUMBER", precision: 5, scale: -2, decimalOK: true},
			want: Column{
				Name: "n", TypeName: "NUMBER",
				Type:      Type{Kind: KindDecimal, Length: 5},
				Precision: 5, Scale: -2, HasPrecision: true,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := FromSQL(test.in)
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("got  %+v\nwant %+v", got, test.want)
			}
		})
	}
}

func TestNamedAndNames(t *testing.T) {
	columns := NamedAll([]string{"a", "b", "a"})
	if len(columns) != 3 || columns[2].Name != "a" || columns[1].Kind() != KindUnknown {
		t.Fatalf("NamedAll = %+v", columns)
	}

	if got := Names(columns); !reflect.DeepEqual(got, []string{"a", "b", "a"}) {
		t.Errorf("Names = %v", got)
	}

	if got := NamedAll(nil); len(got) != 0 {
		t.Errorf("no names, no columns: %v", got)
	}

	if got := Names(nil); got == nil || len(got) != 0 {
		t.Errorf("Names(nil) = %#v", got)
	}
}

func TestFromSQLAllKeepsTheNamesOfTheRows(t *testing.T) {
	// The driver can name a column differently from the header of the rows
	// (a duplicate, an alias); the rows are the ones that count.
	names := []string{"id", "id"}
	if got := FromSQLAll(names, nil); !reflect.DeepEqual(Names(got), names) || got[0].Kind() != KindUnknown {
		t.Errorf("no types: %+v", got)
	}

	if got := FromSQLAll(nil, nil); len(got) != 0 {
		t.Errorf("no columns: %+v", got)
	}
}
