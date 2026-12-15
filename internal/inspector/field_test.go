package inspector

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func column(typeName string) coltype.Column {
	return coltype.Column{TypeName: typeName, Type: coltype.Parse(typeName)}
}

func TestFieldStateTellsNullFromEmpty(t *testing.T) {
	for _, test := range []struct {
		field Field
		want  State
	}{
		{Field{Text: "x"}, StateValue},
		{Field{Text: ""}, StateEmpty},
		{Field{Null: true}, StateNull},
		// NULL wins whatever the text holds
		{Field{Null: true, Text: "leftover"}, StateNull},
		// the word NULL is a value, not NULL
		{Field{Text: "NULL"}, StateValue},
		{Field{Text: " "}, StateValue},
	} {
		if got := test.field.State(); got != test.want {
			t.Errorf("%+v: state %d, want %d", test.field, got, test.want)
		}
	}

	if got := (Field{Null: true, Text: "leftover"}).Raw(); got != "" {
		t.Errorf("the raw value of NULL is nothing, got %q", got)
	}

	if got := (Field{Null: true}).Display(); got != "NULL" {
		t.Errorf("display of NULL = %q", got)
	}

	if got := (Field{Text: ""}).Display(); got != "" {
		t.Errorf("display of an empty string = %q", got)
	}
}

func TestFormattedIndentsJSONAndKeepsEverythingElse(t *testing.T) {
	doc := Field{Text: `{"b":1,"a":[1,2.50,{"x":null}],"b":2}`}

	want := "{\n  \"b\": 1,\n  \"a\": [\n    1,\n    2.50,\n    {\n      \"x\": null\n    }\n  ],\n  \"b\": 2\n}"
	if got := doc.Formatted(); got != want {
		t.Errorf("order, duplicates and numbers as written are kept:\n%s\nwant\n%s", got, want)
	}

	for _, text := range []string{
		`not json`,
		`{broken`,
		`123`,
		"  padded text  ",
		``,
		`{"a":1} trailing`,
	} {
		if got := (Field{Text: text}).Formatted(); got != text {
			t.Errorf("%q must come back as it is, got %q", text, got)
		}
	}

	// a JSON column may hold a scalar; formatting it does not change it
	scalar := Field{Text: `"abc"`, Type: column("jsonb")}
	if got := scalar.Formatted(); got != `"abc"` {
		t.Errorf("a JSON scalar: %q", got)
	}

	huge := Field{Text: "[" + strings.Repeat("1,", maxFormatBytes) + "1]"}
	if got := huge.Formatted(); got != huge.Text {
		t.Errorf("a value beyond the limit is shown as it is")
	}

	if got := (Field{Null: true}).Formatted(); got != "" {
		t.Errorf("formatted NULL = %q", got)
	}
}

func TestSQLLiteral(t *testing.T) {
	type tc struct {
		name    string
		field   Field
		dialect sqlstmt.Dialect
		want    string
	}

	tests := []tc{
		{"null", Field{Null: true}, sqlstmt.Postgres, "NULL"},
		{"null of a number", Field{Null: true, Type: column("int4")}, sqlstmt.Postgres, "NULL"},
		{"text", Field{Text: "abc"}, sqlstmt.Postgres, "'abc'"},
		{"empty is a string, not NULL", Field{Text: ""}, sqlstmt.Postgres, "''"},
		{"the word NULL is a string", Field{Text: "NULL"}, sqlstmt.Postgres, "'NULL'"},
		{"quote doubled", Field{Text: "it's"}, sqlstmt.Postgres, "'it''s'"},
		{"injection stays a string", Field{Text: "x'; DROP TABLE t; --"}, sqlstmt.Postgres, "'x''; DROP TABLE t; --'"},
		{"backslash in MySQL", Field{Text: `a\`}, sqlstmt.MySQL, `'a\\'`},
		{"backslash in SQLite", Field{Text: `a\`}, sqlstmt.SQLite, `'a\'`},
		{"SQL Server is national", Field{Text: "é"}, sqlstmt.SQLServer, "N'é'"},
		{"integer", Field{Text: "42", Type: column("int8")}, sqlstmt.Postgres, "42"},
		{"big integer as written", Field{Text: "9007199254740993", Type: column("bigint")}, sqlstmt.MySQL, "9007199254740993"},
		{"negative decimal", Field{Text: "-1.50", Type: column("numeric(10,2)")}, sqlstmt.Postgres, "-1.50"},
		{"float exponent", Field{Text: "1e-3", Type: column("float8")}, sqlstmt.Postgres, "1e-3"},
		{"number of an unknown column is a string", Field{Text: "42"}, sqlstmt.Postgres, "'42'"},
		{"NaN is not a number literal", Field{Text: "NaN", Type: column("float8")}, sqlstmt.Postgres, "'NaN'"},
		{"leading zero stays text", Field{Text: "007", Type: column("int4")}, sqlstmt.Postgres, "'007'"},
		{"an injection in a numeric column is a string", Field{Text: "1; DROP TABLE t", Type: column("int4")}, sqlstmt.Postgres, "'1; DROP TABLE t'"},
		{"bool postgres", Field{Text: "t", Type: column("bool")}, sqlstmt.Postgres, "TRUE"},
		{"bool mysql", Field{Text: "0", Type: column("bit")}, sqlstmt.MySQL, "FALSE"},
		{"bool sqlite", Field{Text: "true", Type: column("boolean")}, sqlstmt.SQLite, "1"},
		{"bool sql server", Field{Text: "false", Type: column("bit")}, sqlstmt.SQLServer, "0"},
		{"bool that is not one", Field{Text: "maybe", Type: column("bool")}, sqlstmt.Postgres, "'maybe'"},
		{"timestamp is a string", Field{Text: "2024-01-02 03:04:05", Type: column("timestamptz")}, sqlstmt.Postgres, "'2024-01-02 03:04:05'"},
		{"uuid is a string", Field{Text: "123e4567-e89b-12d3-a456-426614174000", Type: column("uuid")}, sqlstmt.Postgres, "'123e4567-e89b-12d3-a456-426614174000'"},
		{"padded number", Field{Text: " 42 ", Type: column("int4")}, sqlstmt.Postgres, "42"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.field.SQLLiteral(test.dialect); got != test.want {
				t.Errorf("SQLLiteral = %s, want %s", got, test.want)
			}
		})
	}
}

// The literal of a text is read by the scanner as one string: nothing the value
// holds can end it early.
func TestSQLLiteralOfAnyTextIsOneStringToken(t *testing.T) {
	texts := []string{"", "'", "''", `\`, `\'`, `'\`, "a'b'c", "--", "/*", "*/", ";", "$$", "x'; --", "\x00", "é'é"}

	for _, dialect := range []sqlstmt.Dialect{sqlstmt.Generic, sqlstmt.Postgres, sqlstmt.MySQL, sqlstmt.SQLite, sqlstmt.SQLServer, sqlstmt.ClickHouse} {
		for _, text := range texts {
			literal := Field{Text: text}.SQLLiteral(dialect)
			tokens := sqlstmt.Scan(dialect, "SELECT "+literal+" ; SELECT 2")

			var kinds []sqlstmt.Kind

			for _, token := range tokens {
				if token.Kind != sqlstmt.Space {
					kinds = append(kinds, token.Kind)
				}
			}

			want := []sqlstmt.Kind{sqlstmt.Word, sqlstmt.String, sqlstmt.Semicolon, sqlstmt.Word, sqlstmt.Number}
			if dialect == sqlstmt.SQLServer {
				// N'...': the N is a word of its own, then the string
				want = []sqlstmt.Kind{sqlstmt.Word, sqlstmt.Word, sqlstmt.String, sqlstmt.Semicolon, sqlstmt.Word, sqlstmt.Number}
			}

			if !reflect.DeepEqual(kinds, want) {
				t.Errorf("dialect %v, text %q: %s is %v", dialect, text, literal, kinds)
			}
		}
	}
}

func TestCopy(t *testing.T) {
	field := Field{Text: `{"a":1}`, Type: column("jsonb")}

	if got := field.Copy(CopyRaw, sqlstmt.Postgres); got != `{"a":1}` {
		t.Errorf("raw = %q", got)
	}

	if got := field.Copy(CopyDisplay, sqlstmt.Postgres); got != "{\n  \"a\": 1\n}" {
		t.Errorf("display = %q", got)
	}

	if got := field.Copy(CopySQL, sqlstmt.Postgres); got != `'{"a":1}'` {
		t.Errorf("sql = %q", got)
	}

	null := Field{Null: true}
	if null.Copy(CopyRaw, sqlstmt.Postgres) != "" || null.Copy(CopyDisplay, sqlstmt.Postgres) != "NULL" || null.Copy(CopySQL, sqlstmt.Postgres) != "NULL" {
		t.Errorf("NULL is nothing, NULL and NULL")
	}
}

func TestTypeLabel(t *testing.T) {
	if got := (Field{Type: column("numeric(10,2)")}).TypeLabel(); got != "numeric(10,2)" {
		t.Errorf("label = %q", got)
	}

	if got := (Field{Type: coltype.Column{Type: coltype.Type{Kind: coltype.KindInt}}}).TypeLabel(); got != "integer" {
		t.Errorf("a kind without a name: %q", got)
	}

	if got := (Field{}).TypeLabel(); got != "" {
		t.Errorf("nothing known: %q", got)
	}
}
