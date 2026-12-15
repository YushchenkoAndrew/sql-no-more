// Package inspector is the model of the Inspector: the fields of one row of a
// result, what they hold, and what can be done with a value (see it whole,
// search in it, copy it as text or as SQL). It has nothing of the screen in it,
// so the sidebar, the JSON viewer, the preview and the full-screen Inspector
// are all drawn from the same data and the same rules, and the rules can be
// tested without a terminal.
package inspector

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// ForeignKey says where the value of a field points to.
type ForeignKey struct {
	// Table is the table that the field refers to, as the table is named
	// (with its schema when it has one), and Columns the columns of it.
	Table   string
	Columns []string
}

// Field is one cell of a row, with what is known of its column.
type Field struct {
	// Column is the index of the column in the result that the field is the
	// cell of, so a field can be taken back to its place in the table.
	Column int
	Name   string
	// Text is the value. It is of no use when Null is set.
	Text string
	Null bool
	// Type is what the driver said the column is; the zero Column when it did
	// not.
	Type       coltype.Column
	PrimaryKey bool
	// ForeignKey is where the field points to, nil when it is not a foreign
	// key.
	ForeignKey *ForeignKey
	// ReferencedBy is the columns of other tables that point at this column,
	// written table.column, when the metadata of the table is known.
	ReferencedBy []string
}

// State is what a field holds: a value, an empty string, or NULL. A value of
// "" and NULL are not the same thing and are never shown the same way.
type State uint8

const (
	StateValue State = iota
	StateEmpty
	StateNull
)

// State is what the field holds.
func (f Field) State() State {
	switch {
	case f.Null:
		return StateNull
	case f.Text == "":
		return StateEmpty
	}

	return StateValue
}

// Raw is the value as it is stored: the text, and nothing for NULL.
func (f Field) Raw() string {
	if f.Null {
		return ""
	}

	return f.Text
}

// maxFormatBytes is the largest value that is parsed to be indented. A value
// beyond it is shown as it is: the person asked to see it, not to wait for it.
const maxFormatBytes = 8 << 20

// Formatted is the value as it is read: a JSON object or array is indented, in
// the order it was written and with its numbers as they were written, and any
// other text is the text. A value that does not parse as JSON is the text, so
// nothing is ever lost.
func (f Field) Formatted() string {
	if f.Null {
		return ""
	}

	text := strings.TrimSpace(f.Text)
	if len(text) == 0 || len(text) > maxFormatBytes {
		return f.Text
	}

	if text[0] != '{' && text[0] != '[' && f.Type.Kind() != coltype.KindJSON {
		return f.Text
	}

	var out bytes.Buffer

	if err := json.Indent(&out, []byte(text), "", "  "); err != nil {
		return f.Text
	}

	return out.String()
}

// Display is what the person sees as the value: NULL for NULL, the formatted
// value otherwise. An empty string is shown as nothing; it is the State that
// tells it from a value.
func (f Field) Display() string {
	if f.Null {
		return "NULL"
	}

	return f.Formatted()
}

// TypeLabel is the type of the column as the database names it, or the kind of
// it when the name is empty, and "" when nothing is known.
func (f Field) TypeLabel() string {
	switch {
	case f.Type.TypeName != "":
		return f.Type.TypeName
	case f.Type.Kind() != coltype.KindUnknown:
		return f.Type.Kind().String()
	}

	return ""
}

// SQLLiteral is the value written as a literal of SQL for the dialect: NULL as
// NULL, a number as it is written when it is a number of a numeric column, a
// flag as a boolean the dialect has, and anything else as a quoted string,
// with the quotes in it doubled (and the backslashes where the dialect needs
// it). A string is never put in SQL unquoted.
func (f Field) SQLLiteral(dialect sqlstmt.Dialect) string {
	if f.Null {
		return "NULL"
	}

	text := strings.TrimSpace(f.Text)

	switch kind := f.Type.Kind(); {
	case kind.Numeric():
		if coltype.IsJSONNumber(text) {
			return text
		}
	case kind == coltype.KindBool:
		if literal, ok := boolLiteral(dialect, text); ok {
			return literal
		}
	}

	return sqlstmt.StringLiteral(dialect, f.Text)
}

// boolLiteral is the boolean of the text for the dialect. SQLite and SQL Server
// have no TRUE and FALSE that every version reads, and ClickHouse reads
// 1 and 0, so they get a number.
func boolLiteral(dialect sqlstmt.Dialect, text string) (string, bool) {
	var value bool

	switch strings.ToLower(text) {
	case "true", "t", "1":
		value = true
	case "false", "f", "0":
		value = false
	default:
		return "", false
	}

	switch dialect {
	case sqlstmt.Postgres, sqlstmt.MySQL:
		if value {
			return "TRUE", true
		}

		return "FALSE", true
	}

	if value {
		return "1", true
	}

	return "0", true
}

// CopyKind is what is copied of a field.
type CopyKind uint8

const (
	// CopyRaw is the value as it is stored.
	CopyRaw CopyKind = iota
	// CopyDisplay is the value as it is shown.
	CopyDisplay
	// CopySQL is the value as a literal of SQL.
	CopySQL
)

// Copy is the text to copy for the kind.
func (f Field) Copy(kind CopyKind, dialect sqlstmt.Dialect) string {
	switch kind {
	case CopyDisplay:
		return f.Display()
	case CopySQL:
		return f.SQLLiteral(dialect)
	}

	return f.Raw()
}
