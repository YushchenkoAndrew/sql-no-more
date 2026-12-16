package params

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// bindInline reads a text and binds it the way the editor does.
func bindInline(t *testing.T, d sqlstmt.Dialect, format func(int) string, text string) []Bound {
	t.Helper()

	script, err := ReadInline(d, text)
	if err != nil {
		t.Fatalf("ReadInline: %v", err)
	}

	if !script.Declared {
		t.Fatalf("no [PARAMS] was found in %q", text)
	}

	bound, err := script.Bind(d, format)
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}

	return bound
}

// inlineError reads and binds a text that must fail, and gives the error.
func inlineError(t *testing.T, d sqlstmt.Dialect, text string) *InlineError {
	t.Helper()

	script, err := ReadInline(d, text)
	if err == nil {
		_, err = script.Bind(d, dollar)
	}

	var inline *InlineError
	if !errors.As(err, &inline) {
		t.Fatalf("want an InlineError for %q, got %v", text, err)
	}

	return inline
}

func sameArgs(t *testing.T, got []any, want ...any) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("args[%d] = %#v (%T), want %#v (%T)", i, got[i], got[i], want[i], want[i])
		}
	}
}

func TestInlineBasicPostgres(t *testing.T) {
	text := "SELECT *\nFROM users\nWHERE uuid IN ($1, $2, $3)\n-- [PARAMS] [\"uuid-1\", \"uuid-2\", \"uuid-3\"]"

	bound := bindInline(t, sqlstmt.Postgres, dollar, text)
	if len(bound) != 1 {
		t.Fatalf("%d statements", len(bound))
	}

	if want := "SELECT *\nFROM users\nWHERE uuid IN ($1, $2, $3)\n"; bound[0].SQL != want {
		t.Fatalf("SQL = %q, want %q", bound[0].SQL, want)
	}

	sameArgs(t, bound[0].Args, "uuid-1", "uuid-2", "uuid-3")
}

func TestInlineRealisticMultilineQuery(t *testing.T) {
	text := `SELECT *
FROM some_table
WHERE id = $1
  AND category IN ($2, $3, $4)
  AND status = $5
ORDER BY created_at DESC
-- [PARAMS] [123, "Contract", "Supplier", "User", true]`

	bound := bindInline(t, sqlstmt.Postgres, dollar, text)

	sameArgs(t, bound[0].Args, int64(123), "Contract", "Supplier", "User", true)

	if strings.Contains(bound[0].SQL, "PARAMS") || strings.Contains(bound[0].SQL, "Contract") {
		t.Fatalf("the comment or a value is in the SQL: %q", bound[0].SQL)
	}
}

func TestInlineTheSpecExampleWithTheLogComment(t *testing.T) {
	text := "SELECT $1, $2, $3, $4, $5\n-- [PARAMS] [\"Request\", \"Contract\", \"Supplier\", 0, true]"

	bound := bindInline(t, sqlstmt.Postgres, dollar, text)

	sameArgs(t, bound[0].Args, "Request", "Contract", "Supplier", int64(0), true)
}

func TestInlineValuesKeepTheirTypes(t *testing.T) {
	text := `SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11
-- [PARAMS] [42, -7, 1.5, 2e3, true, false, null, "123", "007", "", "true"]`

	args := bindInline(t, sqlstmt.Postgres, dollar, text)[0].Args

	sameArgs(t, args, int64(42), int64(-7), 1.5, 2000.0, true, false, nil, "123", "007", "", "true")
}

func TestInlineNumbersThatAFloatOrInt64CannotHoldAreKeptExact(t *testing.T) {
	text := `SELECT $1, $2, $3
-- [PARAMS] [12345678901234567890, 0.1234567890123456789, 9007199254740993]`

	args := bindInline(t, sqlstmt.Postgres, dollar, text)[0].Args

	// Past int64 and past what a float keeps, the digits are sent as written.
	sameArgs(t, args, "12345678901234567890", "0.1234567890123456789", int64(9007199254740993))
}

func TestInlineNestedArraysAndObjectsAreSentAsJSON(t *testing.T) {
	text := `SELECT $1, $2
-- [PARAMS] [{"a": [1, 2, {"b": null}], "c": "x y"}, [1, "two", [3]]]`

	args := bindInline(t, sqlstmt.Postgres, dollar, text)[0].Args

	sameArgs(t, args, `{"a":[1,2,{"b":null}],"c":"x y"}`, `[1,"two",[3]]`)
}

func TestInlineStringsWithCommasQuotesAndMarkers(t *testing.T) {
	tricky := []string{
		`a, b, "c"`,
		`it's "quoted" and \ back`,
		"line one\nline two\ttab",
		`'; DROP TABLE users; --`,
		`-- [PARAMS] [1]`,
		`]`,
		`ünïcödé ✓`,
	}

	var values strings.Builder

	for i, s := range tricky {
		if i > 0 {
			values.WriteString(", ")
		}

		encoded, _ := jsonString(s)
		values.WriteString(encoded)
	}

	placeholders := make([]string, len(tricky))
	for i := range placeholders {
		placeholders[i] = dollar(i + 1)
	}

	text := "SELECT " + strings.Join(placeholders, ", ") + "\n-- [PARAMS] [" + values.String() + "]"

	bound := bindInline(t, sqlstmt.Postgres, dollar, text)

	want := make([]any, len(tricky))
	for i, s := range tricky {
		want[i] = s
	}

	sameArgs(t, bound[0].Args, want...)

	for _, s := range tricky {
		if strings.Contains(bound[0].SQL, s) {
			t.Fatalf("a value was written into the SQL: %q in %q", s, bound[0].SQL)
		}
	}
}

func jsonString(s string) (string, error) {
	var b strings.Builder

	b.WriteByte('"')

	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)

				continue
			}

			b.WriteRune(r)
		}
	}

	b.WriteByte('"')

	return b.String(), nil
}

func TestInlineLargeParameterArray(t *testing.T) {
	const n = 20000

	var (
		marks  = make([]string, n)
		values = make([]string, n)
	)

	for i := 0; i < n; i++ {
		marks[i] = dollar(i + 1)
		values[i] = fmt.Sprintf("%d", i)

		if i%3 == 0 {
			values[i] = fmt.Sprintf("\"v%d\"", i)
		}
	}

	text := "SELECT * FROM t WHERE id IN (" + strings.Join(marks, ",") + ")\n-- [PARAMS] [" + strings.Join(values, ",") + "]"

	started := time.Now()
	bound := bindInline(t, sqlstmt.Postgres, dollar, text)

	if took := time.Since(started); took > 5*time.Second {
		t.Fatalf("%d values took %v", n, took)
	}

	if len(bound[0].Args) != n {
		t.Fatalf("%d args, want %d", len(bound[0].Args), n)
	}

	if bound[0].Args[0] != "v0" || bound[0].Args[1] != int64(1) || bound[0].Args[n-1] != int64(n-1) {
		t.Fatalf("args are out of place: %#v %#v %#v", bound[0].Args[0], bound[0].Args[1], bound[0].Args[n-1])
	}
}

func TestInlineMultilineList(t *testing.T) {
	for name, text := range map[string]string{
		"one value a line": "SELECT $1, $2, $3\n-- [PARAMS] [\n--   \"a, b\",\n--   2,\n--   null\n-- ]",
		"marker alone":     "SELECT $1, $2, $3\n-- [PARAMS]\n-- [\"a, b\", 2, null]",
		"brackets alone":   "SELECT $1, $2, $3\n--   [PARAMS]   [\n-- \"a, b\", 2,\n-- null]\n",
		"windows endings":  "SELECT $1, $2, $3\r\n-- [PARAMS] [\r\n--   \"a, b\",\r\n--   2,\r\n--   null\r\n-- ]\r\n",
	} {
		bound := bindInline(t, sqlstmt.Postgres, dollar, text)

		sameArgs(t, bound[0].Args, "a, b", int64(2), nil)

		if strings.Contains(bound[0].SQL, "--") {
			t.Fatalf("%s: a line of the list stayed in the SQL: %q", name, bound[0].SQL)
		}
	}
}

func TestInlineAListStopsAtItsClosingBracket(t *testing.T) {
	// The comment below the list is an ordinary comment and stays.
	text := "SELECT $1\n-- [PARAMS] [1]\n-- and this is a note"

	bound := bindInline(t, sqlstmt.Postgres, dollar, text)

	if !strings.Contains(bound[0].SQL, "-- and this is a note") {
		t.Fatalf("an ordinary comment was lost: %q", bound[0].SQL)
	}
}

func TestInlineMarkerSpellings(t *testing.T) {
	for _, comment := range []string{
		"-- [PARAMS] [1]",
		"--[PARAMS][1]",
		"--   [PARAMS]     [1]    ",
		"--\t[PARAMS]\t[1]",
	} {
		bound := bindInline(t, sqlstmt.Postgres, dollar, "SELECT $1\n"+comment)

		sameArgs(t, bound[0].Args, int64(1))
	}
}

func TestInlineWhatIsNotAMarker(t *testing.T) {
	for name, text := range map[string]string{
		"in a string":             "SELECT '-- [PARAMS] [1]'",
		"in a string with a name": "SELECT 'a', '-- [PARAMS] [1]' FROM t",
		"in a block comment":      "SELECT 1 /* -- [PARAMS] [1] */",
		"in a block comment line": "/*\n-- [PARAMS] [1]\n*/\nSELECT 1",
		"in a dollar quote":       "CREATE FUNCTION f() RETURNS int AS $$\nSELECT 1\n-- [PARAMS] [1]\n$$ LANGUAGE sql",
		"in a tagged dollar":      "DO $body$ BEGIN\n-- [PARAMS] [1]\nEND $body$",
		"in a quoted name":        "SELECT 1 AS \"-- [PARAMS] [1]\"",
		"after other words":       "SELECT 1 -- see [PARAMS] [1]",
		"a note about it":         "SELECT 1 -- note: [PARAMS] [1]",
		"other case":              "SELECT 1 -- [params] [1]",
		"a hash comment":          "SELECT 1 # [PARAMS] [1]",
	} {
		script, err := ReadInline(sqlstmt.Postgres, text)
		if err != nil || script.Declared {
			t.Errorf("%s: declared %v, err %v, for %q", name, script.Declared, err, text)
		}
	}
}

func TestInlineMarkerNextToAStringIsStillAMarker(t *testing.T) {
	text := "SELECT '-- [PARAMS] [9]', $1\n-- [PARAMS] [1]"

	bound := bindInline(t, sqlstmt.Postgres, dollar, text)

	sameArgs(t, bound[0].Args, int64(1))

	if !strings.Contains(bound[0].SQL, "'-- [PARAMS] [9]'") {
		t.Fatalf("the string was cut: %q", bound[0].SQL)
	}
}

func TestInlineAMarkerAfterABlockCommentLine(t *testing.T) {
	text := "SELECT $1 /* -- [PARAMS] [9] */\n-- [PARAMS] [1]"

	bound := bindInline(t, sqlstmt.Postgres, dollar, text)

	sameArgs(t, bound[0].Args, int64(1))

	if !strings.Contains(bound[0].SQL, "/* -- [PARAMS] [9] */") {
		t.Fatalf("the block comment was cut: %q", bound[0].SQL)
	}
}

func TestInlineOrdinaryCommentsAreKept(t *testing.T) {
	text := "-- who runs this\nSELECT $1 -- first\n/* second */ , $2 -- third\n-- [PARAMS] [1, 2]\n"

	bound := bindInline(t, sqlstmt.Postgres, dollar, text)

	for _, keep := range []string{"-- who runs this", "-- first", "/* second */", "-- third"} {
		if !strings.Contains(bound[0].SQL, keep) {
			t.Errorf("%q is gone from %q", keep, bound[0].SQL)
		}
	}

	if strings.Contains(bound[0].SQL, "PARAMS") {
		t.Errorf("the marker stayed: %q", bound[0].SQL)
	}
}

func TestInlineAParameterTwiceAndOutOfOrder(t *testing.T) {
	// $1 twice takes one value, and $2 before $1 is renumbered by the order of use,
	// with the values moved along.
	bound := bindInline(t, sqlstmt.Postgres, dollar, "SELECT * FROM t WHERE a = $1 OR b = $1\n-- [PARAMS] [\"x\"]")

	if bound[0].SQL != "SELECT * FROM t WHERE a = $1 OR b = $1\n" {
		t.Fatalf("SQL = %q", bound[0].SQL)
	}

	sameArgs(t, bound[0].Args, "x")

	bound = bindInline(t, sqlstmt.Postgres, dollar, "SELECT * FROM t WHERE a = $2 AND b = $1\n-- [PARAMS] [\"one\", \"two\"]")

	if bound[0].SQL != "SELECT * FROM t WHERE a = $1 AND b = $2\n" {
		t.Fatalf("SQL = %q", bound[0].SQL)
	}

	sameArgs(t, bound[0].Args, "two", "one")
}

func TestInlineMultipleStatementsHaveTheirOwnValues(t *testing.T) {
	for name, text := range map[string]string{
		"after the semicolon, same line": "SELECT $1; -- [PARAMS] [1]\nSELECT $1, $2; -- [PARAMS] [\"a\", \"b\"]\n",
		"on its own line":                "SELECT $1;\n-- [PARAMS] [1]\nSELECT $1, $2;\n-- [PARAMS] [\"a\", \"b\"]\n",
		"before the semicolon":           "SELECT $1 -- [PARAMS] [1]\n;\nSELECT $1, $2 -- [PARAMS] [\"a\", \"b\"]\n;",
		"no last semicolon":              "SELECT $1;\n-- [PARAMS] [1]\nSELECT $1, $2\n-- [PARAMS] [\"a\", \"b\"]",
		"a third without parameters":     "SELECT $1; -- [PARAMS] [1]\nSELECT $1, $2; -- [PARAMS] [\"a\", \"b\"]\nSELECT now();",
	} {
		bound := bindInline(t, sqlstmt.Postgres, dollar, text)

		if len(bound) < 2 {
			t.Fatalf("%s: %d statements", name, len(bound))
		}

		sameArgs(t, bound[0].Args, int64(1))
		sameArgs(t, bound[1].Args, "a", "b")

		for _, b := range bound {
			if strings.Contains(b.SQL, "PARAMS") {
				t.Errorf("%s: the marker stayed in %q", name, b.SQL)
			}
		}

		if !strings.Contains(bound[0].SQL, "SELECT $1") || strings.Contains(bound[0].SQL, "$2") {
			t.Errorf("%s: statement 1 is %q", name, bound[0].SQL)
		}

		if !strings.Contains(bound[1].SQL, "$1, $2") {
			t.Errorf("%s: statement 2 is %q", name, bound[1].SQL)
		}
	}
}

func TestInlineAMarkerInFrontOfTheFirstStatementBelongsToIt(t *testing.T) {
	bound := bindInline(t, sqlstmt.Postgres, dollar, "-- [PARAMS] [5]\nSELECT $1;")

	sameArgs(t, bound[0].Args, int64(5))
}

func TestInlineAStatementWithParametersAndNoCommentIsRefused(t *testing.T) {
	err := inlineError(t, sqlstmt.Postgres, "SELECT $1; -- [PARAMS] [1]\nSELECT $1;")

	if err.Statement != 2 || !strings.Contains(err.Error(), "no [PARAMS]") {
		t.Fatalf("error = %v (statement %d)", err, err.Statement)
	}
}

func TestInlineAStatementWithoutParametersRunsAsItIs(t *testing.T) {
	bound := bindInline(t, sqlstmt.Postgres, dollar, "SELECT 1;\nSELECT $1; -- [PARAMS] [2]\nSELECT 3")

	if len(bound) != 3 || bound[0].Args != nil || bound[2].Args != nil {
		t.Fatalf("bound = %#v", bound)
	}

	sameArgs(t, bound[1].Args, int64(2))
}

func TestInlineTwoCommentsForOneStatementAreRefused(t *testing.T) {
	err := inlineError(t, sqlstmt.Postgres, "SELECT $1 -- [PARAMS] [1]\n, $2 -- [PARAMS] [2]")

	if !strings.Contains(err.Error(), "more than one") || err.Statement != 1 {
		t.Fatalf("error = %v", err)
	}
}

func TestInlineWithoutMarkersNothingChanges(t *testing.T) {
	for _, text := range []string{
		"SELECT 1",
		"SELECT * FROM t WHERE a = $1 -- a note",
		"SELECT 1; SELECT 2;",
		"/* [PARAMS] */ SELECT 1",
		"",
		"   \n",
	} {
		script, err := ReadInline(sqlstmt.Postgres, text)
		if err != nil || script.Declared || len(script.Statements) != 0 {
			t.Errorf("%q gave %#v, %v", text, script, err)
		}
	}
}

func TestInlineCountMismatch(t *testing.T) {
	const secret = "s3cr3t-token-do-not-print"

	for name, tc := range map[string]struct {
		text string
		want string
	}{
		"fewer values":                      {"SELECT $1, $2, $3\n-- [PARAMS] [\"" + secret + "\", 2]", "only 2 values"},
		"more values":                       {"SELECT $1, $2\n-- [PARAMS] [\"" + secret + "\", 2, 3]", "list has 3 values"},
		"a hole":                            {"SELECT $1, $3\n-- [PARAMS] [\"" + secret + "\", 2, 3]", "does not use parameter 2"},
		"no parameters":                     {"SELECT 1\n-- [PARAMS] [\"" + secret + "\"]", "list has 1 values"},
		"an empty list":                     {"SELECT $1\n-- [PARAMS] []", "only 0 values"},
		"a missing value":                   {"SELECT $1, $2\n-- [PARAMS] [\"" + secret + "\"]", "only 1 value"},
		"in a string it is not a parameter": {"SELECT '$1', $1\n-- [PARAMS] [\"" + secret + "\", 2]", "list has 2 values"},
	} {
		err := inlineError(t, sqlstmt.Postgres, tc.text)

		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %q does not say %q", name, err, tc.want)
		}

		if strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the error holds a value: %q", name, err)
		}

		if err.Line == 0 {
			t.Errorf("%s: the error has no line: %q", name, err)
		}
	}
}

func TestInlineInvalidLists(t *testing.T) {
	const secret = "s3cr3t-token-do-not-print"

	for name, tc := range map[string]struct {
		text string
		want string
	}{
		"missing comma":          {"SELECT $1, $2\n-- [PARAMS] [\"" + secret + "\" 2]", "not valid JSON"},
		"double comma":           {"SELECT $1, $2\n-- [PARAMS] [1,, 2]", "not valid JSON"},
		"single quotes":          {"SELECT $1\n-- [PARAMS] ['" + secret + "']", "not valid JSON"},
		"a bare word":            {"SELECT $1\n-- [PARAMS] [nope]", "not valid JSON"},
		"missing bracket":        {"SELECT $1, $2\n-- [PARAMS] [\"" + secret + "\", 2", "not closed"},
		"missing quote":          {"SELECT $1\n-- [PARAMS] [\"" + secret + "]", "not closed"},
		"missing bracket, lines": {"SELECT $1, $2\n-- [PARAMS] [\n--  \"" + secret + "\",\n--  2\n", "not closed"},
		"an object":              {"SELECT $1\n-- [PARAMS] {\"a\": \"" + secret + "\"}", "JSON array"},
		"a number":               {"SELECT $1\n-- [PARAMS] 5", "JSON array"},
		"a string":               {"SELECT $1\n-- [PARAMS] \"" + secret + "\"", "JSON array"},
		"nothing":                {"SELECT $1\n-- [PARAMS]", "no list"},
		"text after":             {"SELECT $1\n-- [PARAMS] [1] and " + secret, "after the closing"},
		"an extra bracket":       {"SELECT $1\n-- [PARAMS] [1]]", "after the closing"},
		"a number too large":     {"SELECT $1\n-- [PARAMS] [1e999]", "value 1"},
	} {
		err := inlineError(t, sqlstmt.Postgres, tc.text)

		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %q does not say %q", name, err, tc.want)
		}

		if strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the error holds a value: %q", name, err)
		}
	}
}

func TestInlineErrorPointsAtTheLine(t *testing.T) {
	text := "SELECT *\nFROM t\nWHERE a = $1\n  AND b = $2\n-- [PARAMS] [\n--   1,\n--   ,\n--   2\n-- ]"

	err := inlineError(t, sqlstmt.Postgres, text)

	if err.Line < 5 || err.Line > 8 {
		t.Fatalf("line = %d for %q", err.Line, err)
	}
}

func TestInlineErrorsNameTheStatement(t *testing.T) {
	err := inlineError(t, sqlstmt.Postgres, "SELECT $1; -- [PARAMS] [1]\nSELECT $1, $2; -- [PARAMS] [1]\n")

	if err.Statement != 2 || err.Of != 2 || !strings.Contains(err.Error(), "statement 2 of 2") {
		t.Fatalf("error = %q (%d of %d)", err, err.Statement, err.Of)
	}
}

func TestInlineOnlyAMarker(t *testing.T) {
	script, err := ReadInline(sqlstmt.Postgres, "-- [PARAMS] [1]\n")

	var inline *InlineError
	if !errors.As(err, &inline) || script.Declared {
		t.Fatalf("a marker with no statement gave %#v, %v", script, err)
	}
}

func TestInlineOtherDatabases(t *testing.T) {
	// ? takes the values in the order of the marks; the driver's mark stays.
	bound := bindInline(t, sqlstmt.MySQL, question, "SELECT * FROM t WHERE a = ? AND b IN (?, ?)\n-- [PARAMS] [1, \"x\", \"y\"]")

	if bound[0].SQL != "SELECT * FROM t WHERE a = ? AND b IN (?, ?)\n" {
		t.Fatalf("MySQL SQL = %q", bound[0].SQL)
	}

	sameArgs(t, bound[0].Args, int64(1), "x", "y")

	// Named parameters take the values in the order the names first appear, and the
	// same name twice is one value (the placeholder of the driver is numbered).
	bound = bindInline(t, sqlstmt.SQLServer, atP, "SELECT * FROM t WHERE a = @id AND b = @name AND c = @id\n-- [PARAMS] [7, \"n\"]")

	if bound[0].SQL != "SELECT * FROM t WHERE a = @p1 AND b = @p2 AND c = @p1\n" {
		t.Fatalf("SQL Server SQL = %q", bound[0].SQL)
	}

	sameArgs(t, bound[0].Args, int64(7), "n")

	// SQLite's ?3 is the third value.
	bound = bindInline(t, sqlstmt.SQLite, question, "SELECT ?2, ?1\n-- [PARAMS] [\"one\", \"two\"]")

	sameArgs(t, bound[0].Args, "two", "one")

	// ClickHouse and MySQL do not read -- [PARAMS] in a # comment.
	script, err := ReadInline(sqlstmt.MySQL, "SELECT ?\n# [PARAMS] [1]")
	if err != nil || script.Declared {
		t.Fatalf("a # comment was read: %#v, %v", script, err)
	}
}

func TestInlineOtherDatabaseMismatches(t *testing.T) {
	err := inlineError(t, sqlstmt.MySQL, "SELECT ?, ?\n-- [PARAMS] [1]")
	if !strings.Contains(err.Error(), "only 1 value") {
		t.Fatalf("error = %q", err)
	}

	script, rerr := ReadInline(sqlstmt.SQLServer, "SELECT @a, @b\n-- [PARAMS] [1]")
	if rerr != nil {
		t.Fatal(rerr)
	}

	if _, berr := script.Bind(sqlstmt.SQLServer, atP); berr == nil || !strings.Contains(berr.Error(), "order the names first appear") {
		t.Fatalf("named mismatch error = %v", berr)
	}
}

func TestInlineAPostgresOperatorIsNotAParameter(t *testing.T) {
	// ? is a jsonb operator there, so the one value is for $1.
	bound := bindInline(t, sqlstmt.Postgres, dollar, "SELECT data ? 'k' FROM t WHERE id = $1\n-- [PARAMS] [3]")

	sameArgs(t, bound[0].Args, int64(3))
}

func TestInlineNothingIsWrittenIntoTheSQL(t *testing.T) {
	values := []string{"Bobby'; DROP TABLE students;--", "x' OR '1'='1", "$1", "$$", "/* c */", "\x00"}

	var list, marks []string

	for i, v := range values {
		enc, _ := jsonString(v)
		list = append(list, enc)
		marks = append(marks, dollar(i+1))
	}

	text := "SELECT " + strings.Join(marks, ", ") + "\n-- [PARAMS] [" + strings.Join(list, ", ") + "]"

	for _, d := range []struct {
		d      sqlstmt.Dialect
		format func(int) string
	}{{sqlstmt.Postgres, dollar}} {
		bound := bindInline(t, d.d, d.format, text)

		if want := "SELECT $1, $2, $3, $4, $5, $6\n"; bound[0].SQL != want {
			t.Fatalf("SQL = %q, want only placeholders: %q", bound[0].SQL, want)
		}

		for i, v := range values {
			if bound[0].Args[i] != v {
				t.Fatalf("arg %d = %q, want %q", i, bound[0].Args[i], v)
			}
		}
	}
}

func TestInlineGenericDialectDoesNotBind(t *testing.T) {
	// A dialect that has no parameters finds none, so a list has nothing to match.
	script, err := ReadInline(sqlstmt.Generic, "SELECT 1\n-- [PARAMS] [1]")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := script.Bind(sqlstmt.Generic, dollar); err == nil {
		t.Fatal("a value was matched to nothing")
	}
}

func TestInlineAStatementAfterASemicolonStartsAtItsFirstWord(t *testing.T) {
	bound := bindInline(t, sqlstmt.Postgres, dollar, "SELECT $1; -- [PARAMS] [1]\n  \n  SELECT $1; -- [PARAMS] [2]\n")

	if len(bound) != 2 || bound[0].SQL != "SELECT $1;" || bound[1].SQL != "SELECT $1;" {
		t.Fatalf("SQL = %q and %q", bound[0].SQL, bound[1].SQL)
	}
}
