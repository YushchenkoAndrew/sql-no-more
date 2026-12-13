package components

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rivo/tview"
)

const testLimit = 32

// sizedColumns sizes a result of one batch: rows[0] is the header.
func sizedColumns(rows [][]string, limit, reserve int) []int {
	s := newColumnSizer(rows[0], limit, reserve)
	s.observe(rows, 1, measureCell)

	return slices.Clone(s.widths)
}

// oneColumn is the result of a single column.
func oneColumn(header string, values ...string) [][]string {
	rows := [][]string{{header}}
	for _, value := range values {
		rows = append(rows, []string{value})
	}

	return rows
}

// copies is n values of the text.
func copies(text string, n int) []string {
	values := make([]string, n)
	for i := range values {
		values[i] = text
	}

	return values
}

func typedSizer(rows [][]string, limit int, types map[string]string) *columnSizer {
	s := newColumnSizer(rows[0], limit, 0)

	byName := map[string]columnType{}
	for name, typeName := range types {
		byName[name] = parseColumnType(typeName)
	}

	s.setTypes(byName)
	s.observe(rows, 1, measureCell)

	return s
}

func TestSizeHeaderWiderThanValues(t *testing.T) {
	rows := oneColumn("a_rather_long_header", "1", "2", "3")

	if got := sizedColumns(rows, testLimit, 0)[0]; got != len("a_rather_long_header") {
		t.Errorf("width = %d, want the header's %d", got, len("a_rather_long_header"))
	}
}

func TestSizeHeaderLongerThanTheLimit(t *testing.T) {
	rows := oneColumn(strings.Repeat("h", 50), "x")

	if got := sizedColumns(rows, testLimit, 0)[0]; got != testLimit {
		t.Errorf("width = %d, want the limit %d", got, testLimit)
	}
}

func TestSizeValuesWiderThanHeader(t *testing.T) {
	rows := oneColumn("n", "hello world", "hi", "hello")

	if got := sizedColumns(rows, testLimit, 0)[0]; got != len("hello world") {
		t.Errorf("width = %d, want %d", got, len("hello world"))
	}
}

func TestSizeLongOutlierDoesNotDecideTheWidth(t *testing.T) {
	values := append(copies("abcdefghij", 200), strings.Repeat("z", 5000))
	rows := oneColumn("note", values...)

	// 200 of 201 values are 10 wide; the one of 5000 characters is not what
	// the column is made for.
	if got := sizedColumns(rows, testLimit, 0)[0]; got != 10 {
		t.Errorf("width = %d, want 10", got)
	}

	// Without a limit the outlier does not decide it either.
	if got := sizedColumns(rows, 0, 0)[0]; got != 10 {
		t.Errorf("width without a limit = %d, want 10", got)
	}
}

func TestSizeSlightlyWiderValueIsShownWhole(t *testing.T) {
	values := append(copies(strings.Repeat("a", 20), 50), strings.Repeat("b", 22))
	rows := oneColumn("note", values...)

	if got := sizedColumns(rows, testLimit, 0)[0]; got != 22 {
		t.Errorf("width = %d, want 22: a value two wider than the rest is no outlier", got)
	}
}

func TestSizeMixedShortAndLong(t *testing.T) {
	values := append(copies("short", 50), copies(strings.Repeat("l", 30), 50)...)
	rows := oneColumn("note", values...)

	if got := sizedColumns(rows, testLimit, 0)[0]; got != 30 {
		t.Errorf("width = %d, want 30: half of the values are that long", got)
	}
}

func TestSizeMixedLongValuesCappedByTheLimit(t *testing.T) {
	values := append(copies("short", 20), copies(strings.Repeat("l", 80), 80)...)
	rows := oneColumn("note", values...)

	if got := sizedColumns(rows, testLimit, 0)[0]; got != testLimit {
		t.Errorf("width = %d, want the limit %d", got, testLimit)
	}
}

func TestSizeNumericAndDateTypes(t *testing.T) {
	tests := []struct {
		name     string
		header   string
		typeName string
		values   []string
		want     int
	}{
		{"boolean is small", "ok", "boolean", []string{"true", "true"}, 5},
		{"bit flag", "ok", "bit", []string{"1", "0"}, 5},
		{"tinyint is an integer", "n", "tinyint(1)", []string{"1", "0"}, 4},
		{"integer takes its values", "count", "integer", []string{"7", "123456"}, 6},
		{"integer is capped", "n", "bigint", []string{strings.Repeat("9", 30)}, 20},
		{"decimal keeps room for its precision", "price", "numeric(10,2)", []string{"1.50"}, 12},
		{"decimal precision floor is bounded", "price", "decimal(38,10)", []string{"1.5"}, 16},
		{"decimal without precision takes its values", "x", "double precision", []string{"3.14159"}, 7},
		{"date is readable", "d", "date", []string{"2024-01-02"}, 10},
		{"date with short text", "d", "date", []string{"x"}, 10},
		{"timestamp is typical", "at", "timestamp with time zone", []string{"x"}, 19},
		{"timestamp takes longer values", "at", "datetime64(3)", []string{"2024-01-02 15:04:05.123456"}, 26},
		{"time", "t", "time without time zone", []string{"x"}, 8},
		{"clickhouse wrapper", "at", "Nullable(DateTime)", []string{"x"}, 19},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			s := typedSizer(oneColumn(test.header, test.values...), testLimit, map[string]string{test.header: test.typeName})

			if got := s.width(0); got != test.want {
				t.Errorf("%s: width = %d, want %d", test.typeName, got, test.want)
			}
		})
	}
}

func TestSizeWithoutTypesStillFitsTheValues(t *testing.T) {
	rows := oneColumn("created", "2024-01-02 15:04:05", "2024-01-03 08:00:00")

	if got := sizedColumns(rows, testLimit, 0)[0]; got != 19 {
		t.Errorf("width = %d, want 19", got)
	}
}

func TestSizeUUID(t *testing.T) {
	id := "123e4567-e89b-12d3-a456-426614174000"
	rows := oneColumn("id", copies(id, 20)...)

	t.Run("typed", func(t *testing.T) {
		s := typedSizer(oneColumn("id", "x"), testLimit, map[string]string{"id": "uuid"})

		if got := s.width(0); got != 36 {
			t.Errorf("width = %d, want 36", got)
		}
	})

	t.Run("found in the values", func(t *testing.T) {
		if got := sizedColumns(rows, testLimit, 0)[0]; got != 36 {
			t.Errorf("width = %d, want 36 although the limit is %d", got, testLimit)
		}
	})

	t.Run("not a UUID when one value is not", func(t *testing.T) {
		mixed := oneColumn("id", append(copies(id, 20), strings.Repeat("x", 36))...)

		if got := sizedColumns(mixed, 20, 0)[0]; got != 20 {
			t.Errorf("width = %d, want the limit 20", got)
		}
	})

	t.Run("without a limit", func(t *testing.T) {
		if got := sizedColumns(rows, 0, 0)[0]; got != 36 {
			t.Errorf("width = %d, want 36", got)
		}
	})
}

func TestSizeJSON(t *testing.T) {
	long := `{"name":"` + strings.Repeat("x", 60) + `","tags":["a","b"]}`

	t.Run("long documents are capped", func(t *testing.T) {
		s := typedSizer(oneColumn("doc", copies(long, 30)...), testLimit, map[string]string{"doc": "jsonb"})

		if got := s.width(0); got != testLimit {
			t.Errorf("width = %d, want the limit %d", got, testLimit)
		}
	})

	t.Run("small documents get a useful width", func(t *testing.T) {
		s := typedSizer(oneColumn("d", copies("{}", 30)...), testLimit, map[string]string{"d": "json"})

		if got := s.width(0); got != 8 {
			t.Errorf("width = %d, want 8", got)
		}
	})

	t.Run("one long document among short ones", func(t *testing.T) {
		values := append(copies(`{"a":1,"b":2}`, 40), long)
		s := typedSizer(oneColumn("doc", values...), testLimit, map[string]string{"doc": "json"})

		if got := s.width(0); got != 13 {
			t.Errorf("width = %d, want 13", got)
		}
	})
}

func TestSizeText(t *testing.T) {
	t.Run("short text gets its floor", func(t *testing.T) {
		s := typedSizer(oneColumn("n", copies("ok", 10)...), testLimit, map[string]string{"n": "text"})

		if got := s.width(0); got != 10 {
			t.Errorf("width = %d, want 10", got)
		}
	})

	t.Run("a varchar is never wider than it can be", func(t *testing.T) {
		s := typedSizer(oneColumn("code", "abcdef", "ab"), testLimit, map[string]string{"code": "character varying(3)"})

		if got := s.width(0); got != 4 {
			t.Errorf("width = %d, want 4 (the narrowest column)", got)
		}
	})

	t.Run("a varchar adapts to its values", func(t *testing.T) {
		s := typedSizer(oneColumn("name", "Ann", "Bartholomew"), testLimit, map[string]string{"name": "varchar(255)"})

		if got := s.width(0); got != len("Bartholomew") {
			t.Errorf("width = %d, want %d", got, len("Bartholomew"))
		}
	})
}

func TestSizeUnicodeWidths(t *testing.T) {
	tests := []struct {
		name string
		text string
		want int
	}{
		{"ascii", "hello", 5},
		{"cjk is two wide", "日本語", 6},
		{"combining marks add nothing", "éé", 2},
		{"brackets are shown", "[red]x", 6},
		{"fullwidth", "ＡＢ", 4},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := measureCell(test.text); got != test.want {
				t.Errorf("measureCell(%q) = %d, want %d", test.text, got, test.want)
			}
		})
	}

	// Whatever the text is, the width is the one that tview draws it with:
	// emoji, tabs, escapes and other controls included.
	for _, text := range []string{"👨‍👩‍👧", "a\tb", "x\x1b[31mred\x1b[0m", "line\nbreak", "​zero", "😀😀"} {
		want := tview.TaggedStringWidth(escapeText(text))

		if got := measureCell(text); got != want {
			t.Errorf("measureCell(%q) = %d, tview says %d", text, got, want)
		}
	}

	t.Run("a column of CJK is sized by its screen width", func(t *testing.T) {
		rows := oneColumn("n", "日本語テキスト", "日本")

		if got := sizedColumns(rows, testLimit, 0)[0]; got != 14 {
			t.Errorf("width = %d, want 14", got)
		}
	})

	t.Run("a wide value is cut by its screen width", func(t *testing.T) {
		rows := oneColumn("n", copies(strings.Repeat("日", 40), 10)...)

		if got := sizedColumns(rows, testLimit, 0)[0]; got != testLimit {
			t.Errorf("width = %d, want %d", got, testLimit)
		}
	})
}

func TestSizeEmptyResults(t *testing.T) {
	t.Run("no rows: the header decides", func(t *testing.T) {
		got := sizedColumns([][]string{{"identifier", "ok"}}, testLimit, 0)

		if !slices.Equal(got, []int{10, 4}) {
			t.Errorf("widths = %v, want [10 4]", got)
		}
	})

	t.Run("no columns", func(t *testing.T) {
		s := newColumnSizer(nil, testLimit, 0)
		s.observe([][]string{{}, {"a"}}, 1, measureCell)

		if s.width(0) != 0 || s.width(-1) != 0 {
			t.Errorf("a result without columns has no widths")
		}
	})

	t.Run("a nil sizer has no widths", func(t *testing.T) {
		var s *columnSizer

		if s.width(0) != 0 {
			t.Errorf("a nil sizer must not give a width")
		}
	})

	t.Run("empty strings", func(t *testing.T) {
		if got := sizedColumns(oneColumn("name", "", "", ""), testLimit, 0)[0]; got != 4 {
			t.Errorf("width = %d, want 4", got)
		}
	})

	t.Run("ragged rows", func(t *testing.T) {
		rows := [][]string{{"a", "b"}, {"1"}, {"1", "2", "3"}}

		if got := sizedColumns(rows, testLimit, 0); len(got) != 2 {
			t.Errorf("widths = %v, want two columns", got)
		}
	})
}

func TestSizeNulls(t *testing.T) {
	t.Run("only NULL: room for NULL", func(t *testing.T) {
		if got := sizedColumns(oneColumn("x", copies("NULL&", 10)...), testLimit, 0)[0]; got != 4 {
			t.Errorf("width = %d, want 4", got)
		}
	})

	t.Run("a long header with NULLs", func(t *testing.T) {
		if got := sizedColumns(oneColumn("a_long_header", copies("NULL&", 10)...), testLimit, 0)[0]; got != 13 {
			t.Errorf("width = %d, want 13", got)
		}
	})

	t.Run("NULLs do not narrow the values", func(t *testing.T) {
		values := append(copies("NULL&", 90), copies("some value", 10)...)

		if got := sizedColumns(oneColumn("x", values...), testLimit, 0)[0]; got != 10 {
			t.Errorf("width = %d, want 10", got)
		}
	})

	t.Run("DEFAULT keeps its room", func(t *testing.T) {
		if got := sizedColumns(oneColumn("x", "DEFAULT&"), testLimit, 0)[0]; got != 7 {
			t.Errorf("width = %d, want 7", got)
		}
	})
}

func TestSizeSortArrowReserve(t *testing.T) {
	rows := oneColumn("name", "a", "b")

	if got := sizedColumns(rows, testLimit, 0)[0]; got != 4 {
		t.Errorf("without the reserve: %d, want 4", got)
	}

	if got := sizedColumns(rows, testLimit, sortArrowWidth)[0]; got != 6 {
		t.Errorf("with the reserve: %d, want 6 (name and the arrow)", got)
	}
}

func TestSizeMaxCellWidthCompatibility(t *testing.T) {
	long := oneColumn("note", copies(strings.Repeat("w", 100), 20)...)

	for _, test := range []struct {
		configured, want int
	}{
		{32, 32},
		{20, 20},
		{3, minCellWidth},
		{0, 100},
		{-1, 100},
	} {
		t.Run(fmt.Sprintf("MaxCellWidth %d", test.configured), func(t *testing.T) {
			got := sizedColumns(long, capCellWidth(test.configured), 0)[0]
			if got != test.want {
				t.Errorf("width = %d, want %d", got, test.want)
			}
		})
	}

	t.Run("no column is wider than the limit", func(t *testing.T) {
		rows := [][]string{{"a", "b", "c"}}
		for i := 0; i < 50; i++ {
			rows = append(rows, []string{strings.Repeat("a", 5+i), strings.Repeat("b", 40), "c"})
		}

		for column, width := range sizedColumns(rows, testLimit, 0) {
			if width > testLimit {
				t.Errorf("column %d is %d wide, the limit is %d", column, width, testLimit)
			}
		}
	})
}

func TestSizeWidthsOnlyChangeWhenRowsArrive(t *testing.T) {
	rows := [][]string{{"id", "note"}}
	for i := 0; i < 30; i++ {
		rows = append(rows, []string{fmt.Sprint(i), "a note"})
	}

	s := newColumnSizer(rows[0], testLimit, 0)
	s.observe(rows, 1, measureCell)
	before := slices.Clone(s.widths)

	// Reading is not measuring: nothing about the width depends on how often
	// or when it is asked for.
	for i := 0; i < 100; i++ {
		for column := range before {
			if s.width(column) != before[column] {
				t.Fatalf("the width of column %d changed without new rows", column)
			}
		}
	}
}

func TestSizeRowsThatArriveLaterOnlyWiden(t *testing.T) {
	header := []string{"note"}
	s := newColumnSizer(header, testLimit, 0)

	first := [][]string{header}
	for _, value := range copies("12345678", 10) {
		first = append(first, []string{value})
	}

	s.observe(first, 1, measureCell)

	if got := s.width(0); got != 8 {
		t.Fatalf("first width = %d, want 8", got)
	}

	t.Run("a single long row is an outlier", func(t *testing.T) {
		rows := append(slices.Clone(first), []string{strings.Repeat("x", 40)})
		s.observe(rows, len(first), measureCell)

		if got := s.width(0); got != 8 {
			t.Errorf("width = %d, want 8", got)
		}
	})

	t.Run("many longer rows widen the column", func(t *testing.T) {
		rows := slices.Clone(first)
		rows = append(rows, []string{strings.Repeat("x", 40)})

		for _, value := range copies(strings.Repeat("y", 20), 200) {
			rows = append(rows, []string{value})
		}

		grown := s.observe(rows, len(first)+1, measureCell)

		if got := s.width(0); got != 20 {
			t.Errorf("width = %d, want 20", got)
		}

		if !slices.Equal(grown, []int{0}) {
			t.Errorf("grown = %v, want [0]", grown)
		}
	})

	t.Run("shorter rows never narrow it", func(t *testing.T) {
		rows := [][]string{header}
		for _, value := range copies("ab", 2000) {
			rows = append(rows, []string{value})
		}

		if grown := s.observe(rows, 1, measureCell); len(grown) != 0 {
			t.Errorf("grown = %v, want none", grown)
		}

		if got := s.width(0); got != 20 {
			t.Errorf("width = %d, want it to stay 20", got)
		}
	})
}

func TestSizeNeverShrinksProperty(t *testing.T) {
	// A deterministic mix of batches of every kind: no step may make a column
	// narrower.
	header := []string{"a", "b", "c"}
	s := newColumnSizer(header, testLimit, 0)
	previous := slices.Clone(s.widths)

	rows := [][]string{header}
	seed := 7

	for batch := 0; batch < 60; batch++ {
		first := len(rows)

		for i := 0; i < 1+batch%9; i++ {
			seed = (seed*1103515245 + 12345) & 0x7fffffff
			rows = append(rows, []string{
				strings.Repeat("a", seed%40),
				strings.Repeat("b", (seed/7)%5),
				"NULL&",
			})
		}

		s.observe(rows, first, measureCell)

		if batch%11 == 0 {
			s.setTypes(map[string]columnType{"b": parseColumnType("varchar(2)"), "a": parseColumnType("int")})
		}

		for column, width := range s.widths {
			if width < previous[column] {
				t.Fatalf("batch %d: column %d went from %d to %d", batch, column, previous[column], width)
			}
		}

		previous = slices.Clone(s.widths)
	}
}

func TestSizeSampleIsBounded(t *testing.T) {
	header := []string{"note"}
	rows := [][]string{header}

	for i := 1; i <= 100000; i++ {
		rows = append(rows, []string{"short"})
	}

	// A long value at a row that is not sampled has no say.
	rows[sampleAllRows+7] = []string{strings.Repeat("x", 30)}

	s := newColumnSizer(header, testLimit, 0)
	s.observe(rows, 1, measureCell)

	if s.sampled > sampleBudget {
		t.Errorf("sampled %d rows, the budget is %d", s.sampled, sampleBudget)
	}

	if s.count[0] != s.sampled {
		t.Errorf("counted %d values for %d rows", s.count[0], s.sampled)
	}

	if got := s.width(0); got != 5 {
		t.Errorf("width = %d, want 5", got)
	}
}

func TestSizeDoesNotDependOnTheOrderOfTheRows(t *testing.T) {
	values := []string{}
	for i := 0; i < 300; i++ {
		values = append(values, strings.Repeat("v", 3+i%25))
	}

	forward := oneColumn("note", values...)

	reversed := slices.Clone(values)
	slices.Reverse(reversed)

	if a, b := sizedColumns(forward, testLimit, 0), sizedColumns(oneColumn("note", reversed...), testLimit, 0); !slices.Equal(a, b) {
		t.Errorf("sorted differently the widths are %v and %v", a, b)
	}
}

func TestSizeTypesThatComeAfterTheRowsOnlyWiden(t *testing.T) {
	rows := oneColumn("created", "x", "y")
	s := newColumnSizer(rows[0], testLimit, 0)
	s.observe(rows, 1, measureCell)

	before := s.width(0)

	grown := s.setTypes(map[string]columnType{"created": parseColumnType("timestamp")})
	if !slices.Equal(grown, []int{0}) || s.width(0) != 19 || before >= 19 {
		t.Errorf("width %d -> %d, grown %v; want 19", before, s.width(0), grown)
	}

	// A narrower type does not narrow the column.
	if grown := s.setTypes(map[string]columnType{"created": parseColumnType("boolean")}); len(grown) != 0 || s.width(0) != 19 {
		t.Errorf("width = %d, grown %v; want 19 and nothing", s.width(0), grown)
	}

	if grown := s.setTypes(map[string]columnType{"nothing": parseColumnType("uuid")}); grown != nil {
		t.Errorf("a type of another column changed the widths: %v", grown)
	}
}

func TestColumnSizerMatches(t *testing.T) {
	s := newColumnSizer([]string{"a", "b"}, 32, 2)

	for _, test := range []struct {
		name           string
		headers        []string
		limit, reserve int
		want           bool
	}{
		{"same", []string{"a", "b"}, 32, 2, true},
		{"other name", []string{"a", "c"}, 32, 2, false},
		{"other count", []string{"a"}, 32, 2, false},
		{"other limit", []string{"a", "b"}, 40, 2, false},
		{"other reserve", []string{"a", "b"}, 32, 0, false},
	} {
		if got := s.matches(test.headers, test.limit, test.reserve); got != test.want {
			t.Errorf("%s: matches = %v, want %v", test.name, got, test.want)
		}
	}

	if (*columnSizer)(nil).matches([]string{"a"}, 32, 0) {
		t.Errorf("a nil sizer matches nothing")
	}
}

func TestParseColumnType(t *testing.T) {
	tests := []struct {
		name string
		want columnType
	}{
		// PostgreSQL
		{"uuid", columnType{kind: kindUUID}},
		{"boolean", columnType{kind: kindBool}},
		{"integer", columnType{kind: kindInt}},
		{"bigint", columnType{kind: kindInt}},
		{"numeric(12,4)", columnType{kind: kindDecimal, length: 12, scale: 4}},
		{"double precision", columnType{kind: kindDecimal}},
		{"character varying(40)", columnType{kind: kindString, length: 40}},
		{"timestamp with time zone", columnType{kind: kindTimestamp}},
		{"timestamp without time zone", columnType{kind: kindTimestamp}},
		{"time without time zone", columnType{kind: kindTime}},
		{"date", columnType{kind: kindDate}},
		{"jsonb", columnType{kind: kindJSON}},
		{"text", columnType{kind: kindText}},
		{"ARRAY", columnType{kind: kindJSON}},
		{"interval", columnType{kind: kindString}},
		// MySQL
		{"int(11) unsigned", columnType{kind: kindInt, length: 11}},
		{"tinyint(1)", columnType{kind: kindInt, length: 1}},
		{"varchar(255)", columnType{kind: kindString, length: 255}},
		{"decimal(10,2)", columnType{kind: kindDecimal, length: 10, scale: 2}},
		{"datetime", columnType{kind: kindTimestamp}},
		{"longtext", columnType{kind: kindText}},
		{"enum('a','b')", columnType{kind: kindString}},
		{"json", columnType{kind: kindJSON}},
		// SQLite
		{"INTEGER", columnType{kind: kindInt}},
		{"TEXT", columnType{kind: kindText}},
		{"REAL", columnType{kind: kindDecimal}},
		{"BLOB", columnType{kind: kindText}},
		{"", columnType{}},
		{"mystery", columnType{}},
		// SQL Server
		{"uniqueidentifier", columnType{kind: kindUUID}},
		{"nvarchar(100)", columnType{kind: kindString, length: 100}},
		{"datetime2", columnType{kind: kindTimestamp}},
		{"datetimeoffset", columnType{kind: kindTimestamp}},
		{"bit", columnType{kind: kindBool}},
		{"money", columnType{kind: kindDecimal}},
		// ClickHouse
		{"UInt64", columnType{kind: kindInt}},
		{"Nullable(UUID)", columnType{kind: kindUUID}},
		{"LowCardinality(String)", columnType{kind: kindString}},
		{"DateTime64(3, 'UTC')", columnType{kind: kindTimestamp, length: 3}},
		{"FixedString(16)", columnType{kind: kindString, length: 16}},
		{"Float64", columnType{kind: kindDecimal}},
		{"Date32", columnType{kind: kindDate}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := parseColumnType(test.name); got != test.want {
				t.Errorf("parseColumnType(%q) = %+v, want %+v", test.name, got, test.want)
			}
		})
	}

	if got := parseColumnType("bit(8)"); got.kind != kindString {
		t.Errorf("bit(8) is a bit string, not a flag: %+v", got)
	}
}

func TestLooksLikeUUID(t *testing.T) {
	for text, want := range map[string]bool{
		"123e4567-e89b-12d3-a456-426614174000":  true,
		"123E4567-E89B-12D3-A456-426614174000":  true,
		"123e4567e89b12d3a456426614174000":      false,
		"123e4567-e89b-12d3-a456-42661417400g":  false,
		"":                                      false,
		"123e4567-e89b-12d3-a456-4266141740000": false,
	} {
		if got := looksLikeUUID(text); got != want {
			t.Errorf("looksLikeUUID(%q) = %v, want %v", text, got, want)
		}
	}
}

func BenchmarkSizeObserve(b *testing.B) {
	header := make([]string, 20)
	for i := range header {
		header[i] = fmt.Sprintf("column_%d", i)
	}

	rows := [][]string{header}

	for r := 0; r < 100000; r++ {
		row := make([]string, len(header))
		for c := range row {
			row[c] = strings.Repeat("v", 3+(r+c)%40)
		}

		rows = append(rows, row)
	}

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		s := newColumnSizer(header, testLimit, 0)
		s.observe(rows, 1, measureCell)
	}
}
