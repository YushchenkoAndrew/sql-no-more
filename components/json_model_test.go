package components

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/coltype"
)

// rec makes a row from pairs of a column name and a text; the text NULL& is
// SQL NULL, the way the table holds it.
func rec(pairs ...string) jsonRecord {
	row := make(jsonRecord, 0, len(pairs)/2)

	for i := 0; i+1 < len(pairs); i += 2 {
		row = append(row, jsonField{name: pairs[i], text: pairs[i+1], null: pairs[i+1] == "NULL&"})
	}

	return row
}

func TestFormatJSONRows(t *testing.T) {
	long := strings.Repeat("long text ", 40) + "<tag> & more"

	tests := []struct {
		name string
		rows []jsonRecord
		want string
	}{
		{"nothing", nil, "{}"},
		{"one cell of json", []jsonRecord{rec("raw", `{"a":1}`)}, "{\n  \"a\": 1\n}"},
		{"one cell of text keeps its column", []jsonRecord{rec("name", "bob")}, "{\n  \"name\": \"bob\"\n}"},
		{"text that looks like a number stays text", []jsonRecord{rec("id", "1", "name", "bob")}, "{\n  \"id\": \"1\",\n  \"name\": \"bob\"\n}"},
		{"cells of many rows are a list", []jsonRecord{rec("id", "1"), rec("id", "2")}, "[\n  \"1\",\n  \"2\"\n]"},
		{"rows are a list of objects", []jsonRecord{rec("a", "1", "b", "x"), rec("a", "2", "b", "y")}, "[\n  {\n    \"a\": \"1\",\n    \"b\": \"x\"\n  },\n  {\n    \"a\": \"2\",\n    \"b\": \"y\"\n  }\n]"},
		{"long text is whole and not escaped", []jsonRecord{rec("a", long, "b", "1")}, "{\n  \"a\": " + strconv.Quote(long) + ",\n  \"b\": \"1\"\n}"},
		{"columns keep their order", []jsonRecord{rec("z", "1", "a", "2", "m", "3")}, "{\n  \"z\": \"1\",\n  \"a\": \"2\",\n  \"m\": \"3\"\n}"},
		{"a column name that is there twice is shown twice", []jsonRecord{rec("a", "1", "a", "2")}, "{\n  \"a\": \"1\",\n  \"a\": \"2\"\n}"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := formatJSONRows(test.rows); got != test.want {
				t.Errorf("got\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

func TestJSONModelNullIsNullAndTextIsText(t *testing.T) {
	tests := []struct {
		name string
		rows []jsonRecord
		want string
	}{
		{"NULL is null", []jsonRecord{rec("a", "NULL&", "b", "x")}, "{\n  \"a\": null,\n  \"b\": \"x\"\n}"},
		{"the text NULL is a string", []jsonRecord{{{name: "a", text: "NULL"}, {name: "b", text: "x"}}}, "{\n  \"a\": \"NULL\",\n  \"b\": \"x\"\n}"},
		{"the text null is a string", []jsonRecord{rec("a", "null", "b", "x")}, "{\n  \"a\": \"null\",\n  \"b\": \"x\"\n}"},
		{"true is a string", []jsonRecord{rec("a", "true", "b", "x")}, "{\n  \"a\": \"true\",\n  \"b\": \"x\"\n}"},
		{"a number is a string", []jsonRecord{rec("a", "123", "b", "x")}, "{\n  \"a\": \"123\",\n  \"b\": \"x\"\n}"},
		{"a quoted string is a string with its quotes", []jsonRecord{rec("a", `"x"`, "b", "y")}, "{\n  \"a\": \"\\\"x\\\"\",\n  \"b\": \"y\"\n}"},
		{"one NULL cell keeps its column", []jsonRecord{rec("a", "NULL&")}, "{\n  \"a\": null\n}"},
		{"NULL in a list of one cell rows", []jsonRecord{rec("a", "NULL&"), rec("a", "x")}, "[\n  null,\n  \"x\"\n]"},
		{"an empty text is an empty string", []jsonRecord{rec("a", "", "b", "x")}, "{\n  \"a\": \"\",\n  \"b\": \"x\"\n}"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := formatJSONRows(test.rows); got != test.want {
				t.Errorf("got\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

func TestJSONModelKeepsTheOrderAndDuplicatesOfADocument(t *testing.T) {
	got := formatJSONRows([]jsonRecord{rec("doc", `{"b":1,"a":2,"b":3,"n":12345678901234567890.5,"p":1.10}`)})

	want := "{\n  \"b\": 1,\n  \"a\": 2,\n  \"b\": 3,\n  \"n\": 12345678901234567890.5,\n  \"p\": 1.10\n}"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestJSONModelKeepsTextThatIsNotAWholeDocument(t *testing.T) {
	for _, text := range []string{`{"a":1} x`, `{"a":1}{"b":2}`, `[1,2`, `{"a":}`, `{a:1}`, `[1,]`} {
		got := formatJSONRows([]jsonRecord{rec("a", text, "b", "x")})

		want := "{\n  \"a\": " + strconv.Quote(text) + ",\n  \"b\": \"x\"\n}"
		if got != want {
			t.Errorf("%q: got\n%s\nwant\n%s", text, got, want)
		}
	}
}

func TestJSONModelDoesNotReadADocumentThatNestsTooDeep(t *testing.T) {
	deep := strings.Repeat("[", jsonMaxDepth+5) + strings.Repeat("]", jsonMaxDepth+5)
	ok := strings.Repeat("[", jsonMaxDepth-1) + strings.Repeat("]", jsonMaxDepth-1)

	if _, err := parseJSONDocument(deep); err == nil {
		t.Error("a document that nests deeper than the limit was read")
	}

	if _, err := parseJSONDocument(ok); err != nil {
		t.Errorf("a document that nests to the limit was refused: %v", err)
	}

	// The text is shown as it is, as a string.
	got := formatJSONRows([]jsonRecord{rec("a", deep, "b", "x")})
	if !strings.Contains(got, strconv.Quote(deep)) {
		t.Error("the text that is too deep was not kept as a string")
	}
}

func TestFormatJSONRowsTypedColumns(t *testing.T) {
	row := jsonRecord{
		{name: "id", text: "9007199254740993", kind: coltype.KindInt},
		{name: "price", text: "1.50", kind: coltype.KindDecimal},
		{name: "ratio", text: "1e-3", kind: coltype.KindFloat},
		{name: "code", text: "007", kind: coltype.KindInt},
		{name: "nan", text: "NaN", kind: coltype.KindFloat},
		{name: "zip", text: "01234", kind: coltype.KindString},
		{name: "active", text: "t", kind: coltype.KindBool},
		{name: "deleted", text: "0", kind: coltype.KindBool},
		{name: "flag", text: "maybe", kind: coltype.KindBool},
		{name: "plain", text: "42"},
		{name: "none", null: true, kind: coltype.KindInt},
	}

	got := formatJSONRows([]jsonRecord{row})

	for _, want := range []string{
		`"id": 9007199254740993,`,
		`"price": 1.50,`,
		`"ratio": 1e-3,`,
		`"code": "007",`,
		`"nan": "NaN",`,
		`"zip": "01234",`,
		`"active": true,`,
		`"deleted": false,`,
		`"flag": "maybe",`,
		`"plain": "42",`,
		`"none": null`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
}

func TestFormatJSONRowsJSONColumnMayHoldAScalar(t *testing.T) {
	for _, test := range []struct {
		text, want string
	}{
		{`"abc"`, `"abc"`},
		{`12`, `12`},
		{`true`, `true`},
		{`null`, `null`},
		{`{"a":1}`, `"a": 1`},
		// not JSON at all: it stays the text that it is
		{`abc`, `"abc"`},
		{`{broken`, `"{broken"`},
	} {
		got := formatJSONRows([]jsonRecord{{{name: "doc", text: test.text, kind: coltype.KindJSON}, {name: "n", text: "1"}}})
		if !strings.Contains(got, test.want) {
			t.Errorf("a JSON column with %q: want %s in:\n%s", test.text, test.want, got)
		}
	}

	// A column that is not declared JSON does not read a scalar as JSON.
	got := formatJSONRows([]jsonRecord{{{name: "doc", text: "12"}, {name: "n", text: "1"}}})
	if !strings.Contains(got, `"doc": "12"`) {
		t.Errorf("an unknown column keeps its scalar a string: %s", got)
	}
}

// isJSONNumber has to say what encoding/json says: the text is a number.
func TestIsJSONNumberAgreesWithEncodingJSON(t *testing.T) {
	alphabet := []byte("019-+.eE x")

	var check func(prefix []byte, left int)

	checked := 0

	check = func(prefix []byte, left int) {
		text := string(prefix)

		var value any

		decoder := json.NewDecoder(strings.NewReader(text))
		decoder.UseNumber()

		want := false

		if err := decoder.Decode(&value); err == nil && !decoder.More() {
			_, want = value.(json.Number)
		}

		// Decode skips blanks around a value; the text of a cell is trimmed
		// before it is asked, so a blank is not part of a number.
		if strings.TrimSpace(text) != text {
			want = false
		}

		if got := isJSONNumber(text); got != want {
			t.Fatalf("isJSONNumber(%q) = %v, encoding/json says %v", text, got, want)
		}

		checked++

		if left == 0 {
			return
		}

		for _, c := range alphabet {
			check(append(prefix[:len(prefix):len(prefix)], c), left-1)
		}
	}

	check(nil, 6)

	if checked < 1_000_000 {
		t.Errorf("only %d texts checked", checked)
	}
}
