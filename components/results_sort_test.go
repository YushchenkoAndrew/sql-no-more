package components

import (
	"math/big"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func TestSortRowsByColumn(t *testing.T) {
	rows := [][]string{{"id", "name"}, {"10", "b"}, {"9", "c"}, {"100", "a"}}

	got := sortRowsByColumn(sqlstmt.Generic, rows, 0, false)
	want := [][]string{{"id", "name"}, {"9", "c"}, {"10", "b"}, {"100", "a"}}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("ascending numbers: %v", got)
	}

	got = sortRowsByColumn(sqlstmt.Generic, rows, 1, true)
	want = [][]string{{"id", "name"}, {"9", "c"}, {"10", "b"}, {"100", "a"}}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("descending text: %v", got)
	}

	if rows[1][0] != "10" {
		t.Error("the rows that were given were changed")
	}
}

func TestSortRowsByColumnKeepsOrderOfEqualValues(t *testing.T) {
	rows := [][]string{{"k", "n"}, {"a", "1"}, {"a", "2"}, {"a", "3"}}

	for _, descending := range []bool{false, true} {
		got := sortRowsByColumn(sqlstmt.Generic, rows, 0, descending)
		if !reflect.DeepEqual(got, rows) {
			t.Errorf("descending=%v: %v", descending, got)
		}
	}
}

func TestSortRowsByColumnLeavesShortInputAlone(t *testing.T) {
	rows := [][]string{{"id"}, {"1"}}
	if got := sortRowsByColumn(sqlstmt.Generic, rows, 0, true); !reflect.DeepEqual(got, rows) {
		t.Errorf("%v", got)
	}
}

func column(values ...string) [][]string {
	rows := [][]string{{"v"}}
	for _, value := range values {
		rows = append(rows, []string{value})
	}

	return rows
}

func values(rows [][]string) []string {
	out := make([]string, 0, len(rows)-1)
	for _, row := range rows[1:] {
		out = append(out, row[0])
	}

	return out
}

func TestSortRowsByColumnPicksOneWayForTheWholeColumn(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		// "10" < "1a" < "9" < "10" if each pair chose its own way.
		{"numbers and text are all text", []string{"10", "9", "1a"}, []string{"10", "1a", "9"}},
		{"plain decimals", []string{"10", "9", "-3", "2.5", "+7", "0", "-0.5", ".5"}, []string{"-3", "-0.5", "0", ".5", "2.5", "+7", "9", "10"}},
		{"big integers are exact", []string{"9007199254740993", "9007199254740992", "9007199254740994"}, []string{"9007199254740992", "9007199254740993", "9007199254740994"}},
		{"equal numbers in other forms", []string{"1.0", "1", "01", "1.00"}, []string{"1.0", "1", "01", "1.00"}},
		{"minus zero is zero", []string{"1", "-0", "0"}, []string{"-0", "0", "1"}},
		{"an exponent makes the column a float", []string{"1e3", "20", "5"}, []string{"5", "20", "1e3"}},
		{"nan and inf are words", []string{"b", "NaN", "Inf", "a"}, []string{"Inf", "NaN", "a", "b"}},
		{"a hex number is text", []string{"0x10", "9"}, []string{"0x10", "9"}},
		{"spaces around a number", []string{" 10", "9 ", "8"}, []string{"8", "9 ", " 10"}},
		{"text is by byte", []string{"b", "B", "a", "é"}, []string{"B", "a", "b", "é"}},
		{"only digits and dots is not a number", []string{"1.2.3", "1.5"}, []string{"1.2.3", "1.5"}},
		{"an empty value is text", []string{"2", "", "1"}, []string{"", "1", "2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := values(sortRowsByColumn(sqlstmt.Generic, column(tt.in...), 0, false))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("%v sorted = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestSortRowsByColumnNullsGoWhereTheDatabasePutsThem(t *testing.T) {
	in := column("b", cellmark.Null, "a", cellmark.Null)

	tests := []struct {
		dialect    sqlstmt.Dialect
		descending bool
		want       []string
	}{
		{sqlstmt.MySQL, false, []string{cellmark.Null, cellmark.Null, "a", "b"}},
		{sqlstmt.MySQL, true, []string{"b", "a", cellmark.Null, cellmark.Null}},
		{sqlstmt.SQLite, false, []string{cellmark.Null, cellmark.Null, "a", "b"}},
		{sqlstmt.SQLServer, true, []string{"b", "a", cellmark.Null, cellmark.Null}},
		{sqlstmt.Postgres, false, []string{"a", "b", cellmark.Null, cellmark.Null}},
		{sqlstmt.Postgres, true, []string{cellmark.Null, cellmark.Null, "b", "a"}},
		{sqlstmt.ClickHouse, false, []string{"a", "b", cellmark.Null, cellmark.Null}},
		{sqlstmt.ClickHouse, true, []string{"b", "a", cellmark.Null, cellmark.Null}},
		{sqlstmt.Generic, false, []string{cellmark.Null, cellmark.Null, "a", "b"}},
	}
	for _, tt := range tests {
		got := values(sortRowsByColumn(tt.dialect, in, 0, tt.descending))
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s descending=%v: %v, want %v", tt.dialect, tt.descending, got, tt.want)
		}
	}
}

// NULL is the marker and not the word: the text NULL, and text that looks like
// the marker, are values.
func TestSortRowsByColumnTellsNullFromTheTextNull(t *testing.T) {
	got := values(sortRowsByColumn(sqlstmt.MySQL, column("NULL", cellmark.Null, "NULL&&", "a"), 0, false))
	want := []string{cellmark.Null, "NULL", "NULL&&", "a"}

	// "NULL&&" is the text NULL&: after "NULL" and before "a" by byte.
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSortRowsByColumnNumbersWithNulls(t *testing.T) {
	got := values(sortRowsByColumn(sqlstmt.Postgres, column("10", cellmark.Null, "9", "-1"), 0, false))
	want := []string{"-1", "9", "10", cellmark.Null}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSortRowsByColumnEmptyMarkerIsAnEmptyString(t *testing.T) {
	got := values(sortRowsByColumn(sqlstmt.Postgres, column("b", cellmark.Empty, "a"), 0, false))
	want := []string{cellmark.Empty, "a", "b"}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSortRowsByColumnShortRowsAndHeader(t *testing.T) {
	rows := [][]string{{"a", "b"}, {"2"}, {"1", "x"}}

	got := sortRowsByColumn(sqlstmt.Generic, rows, 1, false)

	if !reflect.DeepEqual(got[0], rows[0]) {
		t.Errorf("the header moved: %v", got[0])
	}

	if !reflect.DeepEqual(got[1], []string{"2"}) {
		t.Errorf("a row without the column is the empty value and goes first: %v", got)
	}
}

// The comparison is a total order: sorting a rotated copy gives the same
// sequence, in both directions, which a per-pair comparison does not. Values
// that compare equal are told apart by their text only when the column is text.
func TestSortRowsByColumnIsAnOrder(t *testing.T) {
	pool := []string{"10", "9", "1a", "a", "B", "", "1e2", "-3", "007", "7", cellmark.Null, "NaN", "1.50", "1.5"}

	for _, dialect := range []sqlstmt.Dialect{sqlstmt.Generic, sqlstmt.Postgres, sqlstmt.ClickHouse} {
		for _, descending := range []bool{false, true} {
			var reference []string

			for shift := range pool {
				rotated := append(append([]string{}, pool[shift:]...), pool[:shift]...)
				got := values(sortRowsByColumn(dialect, column(rotated...), 0, descending))

				if reference == nil {
					reference = got
				} else if !reflect.DeepEqual(reference, got) {
					t.Fatalf("%s descending=%v: %v and %v are different orders of the same values", dialect, descending, reference, got)
				}
			}
		}
	}
}

// A column of decimals is sorted as the numbers are, checked against big.Rat.
func TestSortRowsByColumnAgreesWithExactArithmetic(t *testing.T) {
	random := rand.New(rand.NewSource(7))

	digits := func(n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteByte(byte('0' + random.Intn(10)))
		}

		return b.String()
	}

	for round := 0; round < 200; round++ {
		in := make([]string, 0, 30)

		for i := 0; i < 30; i++ {
			text := digits(1 + random.Intn(22))
			if random.Intn(2) == 0 {
				text += "." + digits(1+random.Intn(6))
			}

			switch random.Intn(4) {
			case 0:
				text = "-" + text
			case 1:
				text = "+" + text
			}

			in = append(in, text)
		}

		oracle := func(text string) *big.Rat {
			rat, ok := new(big.Rat).SetString(strings.TrimPrefix(text, "+"))
			if !ok {
				t.Fatalf("oracle cannot read %q", text)
			}

			return rat
		}

		for _, descending := range []bool{false, true} {
			got := values(sortRowsByColumn(sqlstmt.Generic, column(in...), 0, descending))

			for i := 1; i < len(got); i++ {
				c := oracle(got[i-1]).Cmp(oracle(got[i]))
				if (!descending && c > 0) || (descending && c < 0) {
					t.Fatalf("round %d descending=%v: %q before %q in %v", round, descending, got[i-1], got[i], got)
				}
			}
		}
	}
}

func TestSortRowsByColumnDatesAndTimestamps(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"dates", []string{"2026-12-15", "2026-02-03", "2025-12-31"}, []string{"2025-12-31", "2026-02-03", "2026-12-15"}},
		{"timestamps with a zone are by the instant, not the text",
			[]string{"2026-01-01 08:30:00-01:00", "2026-01-01 10:00:00+02", "2026-01-01 09:00:00+00"},
			[]string{"2026-01-01 10:00:00+02", "2026-01-01 09:00:00+00", "2026-01-01 08:30:00-01:00"}},
		{"zone in the form of a T and Z",
			[]string{"2026-01-01T12:00:00Z", "2026-01-01T09:00:00-05:00", "2026-01-01T10:00:00+01:00"},
			[]string{"2026-01-01T10:00:00+01:00", "2026-01-01T12:00:00Z", "2026-01-01T09:00:00-05:00"}},
		{"fractions of a second", []string{"2026-01-01 10:00:00.5", "2026-01-01 10:00:00.25", "2026-01-01 10:00:00"}, []string{"2026-01-01 10:00:00", "2026-01-01 10:00:00.25", "2026-01-01 10:00:00.5"}},
		{"sql server offset with a space", []string{"2026-01-01 10:00:00.1234567 +02:00", "2026-01-01 07:00:00.0000000 +00:00"}, []string{"2026-01-01 07:00:00.0000000 +00:00", "2026-01-01 10:00:00.1234567 +02:00"}},
		{"with and without a zone are text", []string{"2026-01-01 10:00:00+00", "2026-01-01 09:00:00"}, []string{"2026-01-01 09:00:00", "2026-01-01 10:00:00+00"}},
		{"a date and a text is text", []string{"2026-01-02", "soon", "2026-01-01"}, []string{"2026-01-01", "2026-01-02", "soon"}},
		{"an impossible date is text", []string{"2026-02-30", "2026-02-01"}, []string{"2026-02-01", "2026-02-30"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := values(sortRowsByColumn(sqlstmt.Generic, column(tt.in...), 0, false))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("%v sorted = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestSortRowsByColumnTimestampsWithNulls(t *testing.T) {
	got := values(sortRowsByColumn(sqlstmt.MySQL, column("2026-01-02 00:00:00", cellmark.Null, "2026-01-01 00:00:00"), 0, true))
	want := []string{"2026-01-02 00:00:00", "2026-01-01 00:00:00", cellmark.Null}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSortByDeclaredKind(t *testing.T) {
	text := [][]string{{"v"}, {"10"}, {"9"}, {"007"}, {"8"}}

	column := func(rows [][]string) []string {
		out := make([]string, 0, len(rows)-1)
		for _, row := range rows[1:] {
			out = append(out, row[0])
		}

		return out
	}

	// Looking at the values alone, they are numbers.
	if got, want := column(sortRowsByColumn(sqlstmt.Postgres, text, 0, false)), []string{"007", "8", "9", "10"}; !reflect.DeepEqual(got, want) {
		t.Errorf("unknown kind: %v, want %v", got, want)
	}

	// A varchar holds text: ORDER BY puts "10" before "9" and "007" first.
	if got, want := column(sortRowsByKind(sqlstmt.Postgres, text, 0, false, coltype.KindString)), []string{"007", "10", "8", "9"}; !reflect.DeepEqual(got, want) {
		t.Errorf("a string column is text: %v, want %v", got, want)
	}

	// Descending is the reverse of that.
	if got, want := column(sortRowsByKind(sqlstmt.Postgres, text, 0, true, coltype.KindText)), []string{"9", "8", "10", "007"}; !reflect.DeepEqual(got, want) {
		t.Errorf("descending: %v, want %v", got, want)
	}

	// An integer column is numbers.
	if got, want := column(sortRowsByKind(sqlstmt.Postgres, text, 0, false, coltype.KindInt)), []string{"007", "8", "9", "10"}; !reflect.DeepEqual(got, want) {
		t.Errorf("an integer column: %v, want %v", got, want)
	}
}

func TestSortByDeclaredKindNeverReadsAnotherKind(t *testing.T) {
	// A column of numbers that holds NaN cannot be read as numbers, and it is
	// not a date because it looks like one.
	rows := [][]string{{"v"}, {"10"}, {"NaN"}, {"9"}}

	got := sortRowsByKind(sqlstmt.Postgres, rows, 0, false, coltype.KindDecimal)
	want := [][]string{{"v"}, {"10"}, {"9"}, {"NaN"}}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("fell back to text: %v, want %v", got, want)
	}

	// Dates in a text column are text; in a date column they are instants.
	dates := [][]string{{"d"}, {"2024-01-02 03:00:00+02"}, {"2024-01-02 02:00:00+00"}, {"2024-01-01 23:00:00-05"}}

	asText := sortRowsByKind(sqlstmt.Postgres, dates, 0, false, coltype.KindString)
	asTime := sortRowsByKind(sqlstmt.Postgres, dates, 0, false, coltype.KindTimestamp)

	if reflect.DeepEqual(asText, asTime) {
		t.Fatalf("this fixture has to tell text and time apart: %v", asText)
	}

	if asTime[1][0] != "2024-01-02 03:00:00+02" {
		t.Errorf("the earliest instant is first as a timestamp: %v", asTime)
	}

	if asText[1][0] != "2024-01-01 23:00:00-05" {
		t.Errorf("the smallest bytes are first as text: %v", asText)
	}
}

func TestSortKindsFor(t *testing.T) {
	if got := sortKindsFor(coltype.KindUnknown); len(got) != 3 {
		t.Errorf("an unknown kind tries everything: %v", got)
	}

	if got := sortKindsFor(coltype.KindInt); !reflect.DeepEqual(got, []sortKind{sortAsDecimal, sortAsFloat}) {
		t.Errorf("numbers: %v", got)
	}

	if got := sortKindsFor(coltype.KindDate); !reflect.DeepEqual(got, []sortKind{sortAsTime}) {
		t.Errorf("dates: %v", got)
	}

	for _, kind := range []coltype.Kind{coltype.KindText, coltype.KindString, coltype.KindUUID, coltype.KindBool, coltype.KindBinary, coltype.KindJSON} {
		if got := sortKindsFor(kind); len(got) != 0 {
			t.Errorf("%v is text and nothing else: %v", kind, got)
		}
	}
}
