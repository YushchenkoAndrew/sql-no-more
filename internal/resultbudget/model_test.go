package resultbudget

import (
	"math"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

// The model is checked against the heap in the tests of the components package,
// which can build a table. These are the properties that do not need one: they do not
// compare the model with itself, they say what it must do with the edges of its input.

func TestSizeClassIsTheNextClassAndNeverLess(t *testing.T) {
	previous := int64(0)

	for n := int64(1); n <= 70_000; n++ {
		class := SizeClass(n)
		if class < n {
			t.Fatalf("SizeClass(%d) = %d, less than the object", n, class)
		}

		if class < previous {
			t.Fatalf("SizeClass(%d) = %d after %d: it does not grow", n, class, previous)
		}

		if class-n > n/4+16 && n > 8 { // the allocator wastes at most an eighth, and a page at the top
			t.Fatalf("SizeClass(%d) = %d wastes too much", n, class)
		}

		previous = class
	}

	for n, want := range map[int64]int64{0: 0, -5: 0, 1: 8, 16: 16, 17: 24, 33: 48, 100: 112, 1000: 1024, 5000: 5376, 40000: 40960} {
		if got := SizeClass(n); got != want {
			t.Errorf("SizeClass(%d) = %d, want %d", n, got, want)
		}
	}

	if got := SizeClass(math.MaxInt64 - 10); got <= 0 {
		t.Errorf("SizeClass of a huge object = %d", got)
	}
}

func TestPayload(t *testing.T) {
	for text, want := range map[string]int64{
		"":                       0,
		"x":                      0,
		"ab":                     16,
		"0123456789abcdef":       16,
		"0123456789abcdefg":      24,
		strings.Repeat("a", 100): 112,
		"日本語":                    16,
		cellmark.Null:            0,
		cellmark.Empty:           0,
		cellmark.Default:         0,
	} {
		if got := Payload(text); got != want {
			t.Errorf("Payload(%q) = %d, want %d", text, got, want)
		}
	}
}

func testMeasure() *Measure { return NewMeasure(Layout{Cell: 232, Column: 100}) }

func TestAMarkerCostsAboutTheCellAndNotTheText(t *testing.T) {
	m := testMeasure()

	null := m.RowSize([]string{cellmark.Null, cellmark.Null, cellmark.Null})
	value := m.RowSize([]string{"0123456789", "0123456789", "0123456789"})
	empty := m.RowSize([]string{"", "", ""})

	if null <= 3*232 || empty <= 3*232 {
		t.Errorf("a cell that is NULL or empty costs its cell object and more: %d, %d", null, empty)
	}

	// What a marker keeps instead of text (a boxed reference, a label) is about what a
	// short value keeps (its block of 16 bytes), which is what the heap shows.
	if null < value*9/10 || null > value*11/10 || empty < value*9/10 || empty > value*11/10 {
		t.Errorf("a marker should cost about what a short value does: value %d, NULL %d, empty %d", value, null, empty)
	}

	if long := m.RowSize([]string{strings.Repeat("x", 500), strings.Repeat("x", 500), strings.Repeat("x", 500)}); long < 2*null {
		t.Errorf("500 characters in each cell cost %d, a NULL %d", long, null)
	}
}

func TestRowSizeGrowsWithColumnsAndText(t *testing.T) {
	m := testMeasure()

	var previous int64

	for columns := 1; columns <= 200; columns++ {
		row := make([]string, columns)
		for i := range row {
			row[i] = "value-" + strings.Repeat("x", i%7)
		}

		size := m.RowSize(row)
		if size <= previous {
			t.Fatalf("a row of %d columns is %d, not more than one with one column fewer (%d)", columns, size, previous)
		}

		if size < int64(columns)*232 {
			t.Fatalf("a row of %d columns is %d: less than its cell objects", columns, size)
		}

		previous = size
	}

	short, long := m.RowSize([]string{"abcdef"}), m.RowSize([]string{strings.Repeat("a", 4000)})
	if long-short < 3500 {
		t.Errorf("4,000 characters cost %d more than 6", long-short)
	}
}

// The same text, asked for again, is the same size: the answer is remembered by the
// width of the row, and it must not depend on what was asked before.
func TestRowSizeIsTheSameWhateverWasAskedBefore(t *testing.T) {
	row := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "abcdefghij"
		}

		return out
	}

	fresh := testMeasure().RowSize(row(30))

	used := testMeasure()
	for _, n := range []int{1, 2, 30, 31, 500, 30} {
		used.RowSize(row(n))
	}

	if got := used.RowSize(row(30)); got != fresh {
		t.Errorf("a row of 30 is %d after others, %d on its own", got, fresh)
	}
}

func TestTextWithBothBracketsIsCountedTwice(t *testing.T) {
	m := testMeasure()

	with := m.RowSize([]string{"[tag] some text here"})
	without := m.RowSize([]string{"(tag) some text here"})

	if with-without != Payload("(tag) some text here") {
		t.Errorf("the escaped copy costs %d, want %d", with-without, Payload("(tag) some text here"))
	}

	// Only one of the brackets is not a tag, and is not escaped.
	if one := m.RowSize([]string{"[tag some text here"}); one != without {
		t.Errorf("a single bracket costs %d more", one-without)
	}
}

func TestTheHeaderIsCounted(t *testing.T) {
	m := testMeasure()
	header := []string{"id", "name", "created_at"}

	if got := m.ColumnsSize(header); got < m.RowSize(header)+3*100 {
		t.Errorf("columns = %d: the header row and 3 columns of 100 are %d", got, m.RowSize(header)+300)
	}

	budget := NewMeasured(1<<20, m)
	budget.Account(header)

	if budget.Used() != m.ColumnsSize(header) {
		t.Errorf("used after the header = %d, want %d", budget.Used(), m.ColumnsSize(header))
	}
}

func TestAHeaderThatDoesNotFitDoesNotRefuseTheFirstRow(t *testing.T) {
	m := testMeasure()
	budget := NewMeasured(100, m) // less than any header

	budget.Account([]string{"a", "b"})

	if n, exceeded := budget.Admit([][]string{{"1", "2"}, {"3", "4"}}); n != 1 || !exceeded {
		t.Errorf("Admit = (%d, %v): the first row is always kept, the second is not", n, exceeded)
	}
}

func TestNothingOverflows(t *testing.T) {
	m := testMeasure()

	huge := make([]string, 4)
	for i := range huge {
		huge[i] = strings.Repeat("x", 1<<20)
	}

	// A budget that is the largest number, filled with big rows: it must stay positive and finish.
	budget := NewMeasured(math.MaxInt64, m)
	for range 3 {
		budget.Admit([][]string{huge})
	}

	if budget.Used() <= 0 {
		t.Fatalf("used = %d after 3 rows", budget.Used())
	}

	// The sum saturates instead of wrapping.
	budget = NewMeasured(0, m)
	budget.used = math.MaxInt64 - 10

	budget.Admit([][]string{huge})

	if budget.Used() != math.MaxInt64 {
		t.Fatalf("used = %d: it wrapped instead of stopping at the largest number", budget.Used())
	}

	// A limit of the largest number takes everything that fits and refuses once it cannot.
	budget = NewMeasured(math.MaxInt64, m)
	budget.used = math.MaxInt64 - 10

	if n, exceeded := budget.Admit([][]string{{"a"}, {"b"}}); n != 0 && !exceeded {
		t.Fatalf("admitted %d rows past the largest number without being exceeded", n)
	}

	if budget.Used() < 0 {
		t.Fatalf("used wrapped: %d", budget.Used())
	}

	// A row of a huge width is a number that does not overflow either.
	if size := NewMeasure(Layout{Cell: math.MaxInt64 / 2, Column: math.MaxInt64 / 2}).RowSize(make([]string, 100)); size <= 0 {
		t.Fatalf("a row with huge cells is %d", size)
	}
}

func TestTheLimitIsKeptByRowsInBatches(t *testing.T) {
	m := testMeasure()
	row := []string{"0123456789", "0123456789", "0123456789"}
	one := m.RowSize(row)

	for _, batch := range []int{1, 7, 100} {
		limit := 250*one + one/2
		budget := NewMeasured(limit, m)

		var taken int

		for {
			rows := make([][]string, batch)
			for i := range rows {
				rows[i] = row
			}

			n, exceeded := budget.Admit(rows)
			taken += n

			if exceeded {
				break
			}
		}

		if taken != 250 {
			t.Errorf("batches of %d: %d rows taken, want 250", batch, taken)
		}

		if budget.Used() <= limit {
			t.Errorf("batches of %d: used %d after a refusal, should be over the limit %d", batch, budget.Used(), limit)
		}
	}
}
