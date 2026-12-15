// Package coltype says what a column of a result is: its kind (integer,
// decimal, text, timestamp...), whether it can be NULL, and the size the
// database declared for it. It has no dependency on the terminal or on a
// database driver, so the drivers fill it in and the sorting, the sizing of
// the columns, the alignment and the JSON view all read the same facts.
//
// The kind comes from the name of the type as the database reports it
// ("numeric(10,2)", "INT4", "Nullable(UUID)", "datetime2"). The names are
// not the same in any two databases, so the classifier looks at the words of
// the name, not at the whole of it, and the first word it knows decides.
// A name it does not know is KindUnknown, and a reader that gets
// KindUnknown has to look at the values, as it did before there was a kind.
package coltype

import (
	"database/sql"
	"strings"
)

// Kind is what a type is made of, without the names of the types of any one
// database.
type Kind uint8

const (
	// KindUnknown is a type the classifier does not know. Readers fall back
	// to the values.
	KindUnknown Kind = iota
	KindBool
	// KindInt is an integer of any width, signed or not.
	KindInt
	// KindDecimal is an exact number with a fixed number of decimals
	// (numeric, decimal, money).
	KindDecimal
	// KindFloat is an approximate number (real, double, float).
	KindFloat
	KindDate
	KindTime
	// KindTimestamp is a date and a time, with or without a zone.
	KindTimestamp
	KindUUID
	KindJSON
	// KindText is text without a declared length (text, clob).
	KindText
	// KindString is text that is declared with a length, or is short by
	// nature (varchar, char, enum).
	KindString
	// KindBinary is bytes (bytea, blob, varbinary).
	KindBinary
	// KindInterval is a length of time (PostgreSQL interval).
	KindInterval
)

var kindNames = [...]string{
	KindUnknown:   "unknown",
	KindBool:      "boolean",
	KindInt:       "integer",
	KindDecimal:   "decimal",
	KindFloat:     "float",
	KindDate:      "date",
	KindTime:      "time",
	KindTimestamp: "timestamp",
	KindUUID:      "uuid",
	KindJSON:      "json",
	KindText:      "text",
	KindString:    "string",
	KindBinary:    "binary",
	KindInterval:  "interval",
}

func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}

	return "unknown"
}

// Numeric is true for the kinds whose values are numbers: they are ordered by
// value and drawn to the right.
func (k Kind) Numeric() bool {
	return k == KindInt || k == KindDecimal || k == KindFloat
}

// Temporal is true for the kinds whose values are points in time.
func (k Kind) Temporal() bool {
	return k == KindDate || k == KindTime || k == KindTimestamp
}

// Textual is true for the kinds whose values are ordered as text, byte by byte,
// whatever they look like: "10" is before "9" in a varchar column.
func (k Kind) Textual() bool {
	switch k {
	case KindText, KindString, KindUUID, KindBinary, KindBool, KindJSON, KindInterval:
		return true
	}

	return false
}

// Type is a type as far as its name says: the kind and the two numbers in the
// brackets. Length is the declared length of a text type, and the precision of
// a number; Scale is the digits after the point. Both are 0 when the name has
// none.
type Type struct {
	Kind          Kind
	Length, Scale int
}

// maxDeclared is the largest length or scale that is kept: a name with a
// longer number has a number that is of no use, and must not overflow.
const maxDeclared = 1 << 20

// Parse reads the name of a type as the databases say it:
// "character varying(20)", "numeric(10,2)", "Nullable(UUID)", "datetime2",
// "int unsigned". The first word that is known sets the kind; the numbers in
// the brackets are the length or the precision.
func Parse(name string) Type {
	var (
		t       Type
		numbers []int
	)

	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_'
	})

	for _, word := range words {
		base := strings.TrimRight(word, "0123456789")
		if base == "" {
			number := 0

			for _, digit := range word {
				number = number*10 + int(digit-'0')

				if number > maxDeclared {
					number = maxDeclared

					break
				}
			}

			numbers = append(numbers, number)

			continue
		}

		if t.Kind == KindUnknown {
			t.Kind = kindOfWord(base)
		}
	}

	if len(numbers) > 0 {
		t.Length = numbers[0]
	}

	if len(numbers) > 1 {
		t.Scale = numbers[1]
	}

	// bit(1) is a flag; a longer bit string is text.
	if t.Kind == KindBool && t.Length > 1 {
		t.Kind = KindString
	}

	return t
}

func kindOfWord(word string) Kind {
	switch word {
	case "uuid", "uniqueidentifier":
		return KindUUID
	case "bool", "boolean", "bit":
		return KindBool
	case "int", "uint", "integer", "tinyint", "smallint", "mediumint", "bigint",
		"serial", "smallserial", "bigserial", "oid":
		return KindInt
	case "numeric", "decimal", "dec", "number", "money", "smallmoney":
		return KindDecimal
	case "float", "double", "real", "binary_float", "binary_double":
		return KindFloat
	case "date":
		return KindDate
	case "time", "timetz":
		return KindTime
	case "timestamp", "timestamptz", "datetime", "smalldatetime", "datetimeoffset":
		return KindTimestamp
	case "json", "jsonb", "xml", "variant", "object", "array", "map", "tuple", "nested", "struct", "super":
		return KindJSON
	case "text", "tinytext", "mediumtext", "longtext", "ntext", "clob", "nclob":
		return KindText
	case "blob", "tinyblob", "mediumblob", "longblob", "bytea", "image", "binary", "varbinary":
		return KindBinary
	case "interval":
		return KindInterval
	case "char", "varchar", "nvarchar", "nchar", "character", "bpchar", "fixedstring", "string",
		"enum", "set", "citext", "name":
		return KindString
	}

	return KindUnknown
}

// Nullability is whether a column can hold NULL, as far as the driver says.
type Nullability uint8

const (
	// NullabilityUnknown is what a driver that does not report it gives.
	NullabilityUnknown Nullability = iota
	Nullable
	NotNull
)

// Column is a column of a result.
type Column struct {
	Name string
	// TypeName is the name of the type as the database reports it, "" if it
	// does not.
	TypeName string
	Type     Type
	Nullable Nullability

	// Precision and Scale are the exact size of a decimal as the driver
	// reports it; HasPrecision says whether it did.
	Precision, Scale int64
	HasPrecision     bool
	// Length is the declared length of a text or binary type, when the driver
	// reports one. A type with no limit (text, varchar(max)) has none.
	Length    int64
	HasLength bool
}

// Kind is the kind of the column.
func (c Column) Kind() Kind { return c.Type.Kind }

// Named is a column known only by its name: nothing is known of the type, so
// its readers look at the values.
func Named(name string) Column { return Column{Name: name} }

// NamedAll makes the columns of a result whose drivers know the names only.
func NamedAll(names []string) []Column {
	columns := make([]Column, len(names))
	for i, name := range names {
		columns[i] = Named(name)
	}

	return columns
}

// Names is the names of the columns.
func Names(columns []Column) []string {
	names := make([]string, len(columns))
	for i := range columns {
		names[i] = columns[i].Name
	}

	return names
}

// SQLType is what the classifier reads of a column of a database/sql result.
// *sql.ColumnType has all of it.
type SQLType interface {
	Name() string
	DatabaseTypeName() string
	Nullable() (nullable, ok bool)
	DecimalSize() (precision, scale int64, ok bool)
	Length() (length int64, ok bool)
}

var _ SQLType = (*sql.ColumnType)(nil)

// unboundedLength is where a length stops being a length: database/sql returns
// math.MaxInt64 for a type without a limit, and a driver may use the largest
// value of a 32-bit length for the same thing.
const unboundedLength = 1 << 31

// FromSQL makes the column of a column of a database/sql result. What the driver
// reports about the size wins over what the name says (a name can say
// "numeric" with no brackets and the driver still know the precision).
func FromSQL(column SQLType) Column {
	result := Column{
		Name:     column.Name(),
		TypeName: column.DatabaseTypeName(),
	}
	result.Type = Parse(result.TypeName)

	if nullable, ok := column.Nullable(); ok {
		result.Nullable = NotNull
		if nullable {
			result.Nullable = Nullable
		}
	}

	if precision, scale, ok := column.DecimalSize(); ok && precision > 0 {
		result.Precision, result.Scale, result.HasPrecision = precision, scale, true
		// Only the types that have a precision: a driver may report one for a
		// float too, and that is not a decimal.
		if result.Type.Kind == KindDecimal || result.Type.Kind == KindUnknown {
			result.Type.Length = int(min(precision, 1<<20))
			result.Type.Scale = int(min(max(scale, 0), 1<<20))
		}
	}

	if length, ok := column.Length(); ok && length > 0 && length < unboundedLength {
		result.Length, result.HasLength = length, true

		switch result.Type.Kind {
		case KindString, KindBinary:
			result.Type.Length = int(length)
		}
	}

	return result
}

// FromSQLAll makes the columns of a result. When the driver cannot say what the
// types are (ColumnTypes failed, or it returned fewer columns than there are
// names), the columns it cannot say anything of are known by name only.
func FromSQLAll(names []string, types []*sql.ColumnType) []Column {
	columns := NamedAll(names)

	for i := range columns {
		if i >= len(types) || types[i] == nil {
			break
		}

		column := FromSQL(types[i])
		// The name of the result is the one the rows use.
		column.Name = names[i]
		columns[i] = column
	}

	return columns
}
