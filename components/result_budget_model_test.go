package components

import (
	"fmt"
	"strings"
	"testing"
	"unsafe"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/internal/resultbudget"
)

// These tests check the model of internal/resultbudget against the heap of the
// program, which is the only thing that can say that it is right: every one builds
// what a result is (the rows as a driver makes them, then the table that shows
// them, the way the stream puts them there) and measures what stays alive after a
// collection (retainedBytes). The estimate is never compared with itself.

// modelTolerance is how far the estimate may be from the heap, as a fraction of it.
// The shapes below are within 2 %; five leaves room for the runtime (the
// allocator, a different Go version) without letting a missing term through.
const modelTolerance = 0.05

// own makes a string that has its own block of memory, as a driver does.
func own(text string) string { return string(append([]byte(nil), text...)) }

// shape is a result of a kind: rows by columns, and the text of each cell.
type shape struct {
	name       string
	rows, cols int
	cell       func(row, column int) string
}

func (s shape) records() [][]string { return s.first(s.rows) }

// first is the header and the first rows of the shape, and nothing else is kept.
func (s shape) first(rows int) [][]string {
	records := make([][]string, 0, rows+1)

	header := make([]string, s.cols)
	for column := range header {
		header[column] = own(fmt.Sprintf("column_%d", column))
	}

	records = append(records, header)

	for row := 1; row <= rows; row++ {
		line := make([]string, s.cols)
		for column := range line {
			line[column] = s.cell(row, column)
		}

		records = append(records, line)
	}

	return records
}

func shapes() []shape {
	return []shape{
		{"mixed 1000 x 30", 1000, 30, func(r, c int) string { return fakeCell(r, c) }},
		{"mixed 10000 x 30", 10_000, 30, func(r, c int) string { return fakeCell(r, c) }},
		{"mixed 50000 x 10", 50_000, 10, func(r, c int) string { return fakeCell(r, c) }},
		{"mixed 10000 x 100", 10_000, 100, func(r, c int) string { return fakeCell(r, c) }},
		{"short numbers 20000 x 6", 20_000, 6, func(r, c int) string { return own(fmt.Sprint(r + c)) }},
		{"long text 200 characters", 5000, 10, func(r, c int) string { return own(strings.Repeat("abcdefghij", 20) + fmt.Sprint(r)) }},
		{"long text 5000 characters", 300, 10, func(r, c int) string { return own(strings.Repeat("abcdefghij", 500) + fmt.Sprint(r)) }},
		{"all NULL", 10_000, 30, func(r, c int) string { return cellmark.Null }},
		{"all empty strings", 10_000, 30, func(r, c int) string { return "" }},
		{"unicode", 10_000, 10, func(r, c int) string { return own("ünï日本語-" + fmt.Sprint(r)) }},
		{"JSON", 10_000, 10, func(r, c int) string { return own(fmt.Sprintf(`{"id":%d,"tags":["a",%d,null]}`, r, c)) }},
		{"many columns, few rows", 100, 400, func(r, c int) string { return own(fmt.Sprint(r*c + 100000)) }},
		{"one row of 3000 columns", 1, 3000, func(r, c int) string { return own(fmt.Sprint(r*c + 100000)) }},
		{"three rows of 1000 columns", 3, 1000, func(r, c int) string { return own(fmt.Sprint(r*c + 100000)) }},
		{"few columns, many rows", 100_000, 3, func(r, c int) string { return own(fmt.Sprint(r*7 + c)) }},
		{"mixed types", 20_000, 8, func(r, c int) string {
			switch c % 4 {
			case 0:
				return own(fmt.Sprint(r))
			case 1:
				return cellmark.Null
			case 2:
				return own(fmt.Sprintf("name %d with some text", r))
			default:
				return own(fmt.Sprintf(`{"k":[%d]}`, r))
			}
		}},
	}
}

// streamed puts the records in a table the way a stream does: the first batch has
// the columns, and each holds up to 100 rows.
func streamed(records [][]string) *ResultsTable {
	table := newPerfTable()

	body := records[1:]
	for start := 0; start < len(body) || start == 0; start += 100 {
		end := min(start+100, len(body))
		batch := drivers.QueryBatch{Rows: body[start:end]}

		if start == 0 {
			batch.Columns = records[0]
		}

		table.appendEditorQueryBatch(batch)
	}

	return table
}

// estimated is the estimate for the records of a result, as the budget counts it:
// the columns, then each row.
func estimated(records [][]string) int64 {
	measure := resultbudget.NewMeasure(resultLayout())

	size := measure.ColumnsSize(records[0])
	for _, row := range records[1:] {
		size += measure.RowSize(row)
	}

	return size
}

// kept is what stays alive of a result made from the shape and put in a table.
func kept(s shape) (heap, estimate int64) {
	var records [][]string

	heap = int64(retainedBytes(func() any {
		records = s.records()
		table := streamed(records)

		return []any{records, table}
	}))

	return heap, estimated(records)
}

func TestTheEstimateOfAResultAgreesWithTheHeap(t *testing.T) {
	for _, s := range shapes() {
		t.Run(s.name, func(t *testing.T) {
			heap, estimate := kept(s)

			difference := float64(estimate-heap) / float64(heap)
			t.Logf("heap %.2f MB, estimate %.2f MB (%+.1f %%); the text alone, as it was counted before: %.2f MB",
				float64(heap)/1e6, float64(estimate)/1e6, 100*difference, float64(oldEstimate(s.records()))/1e6)

			if difference > modelTolerance || difference < -modelTolerance {
				t.Fatalf("the estimate is %+.1f %% from the heap (%d against %d bytes): more than %.0f %%", 100*difference, estimate, heap, 100*modelTolerance)
			}
		})
	}
}

// oldEstimate is what the budget counted before: the text and the headers.
func oldEstimate(records [][]string) int64 {
	var size int64
	for _, row := range records {
		size += resultbudget.RowSize(row)
	}

	return size
}

// The old count was a small part of the heap, whatever the shape: this is the bug.
func TestTheTextAloneWasFarFromTheHeap(t *testing.T) {
	s := shapes()[1] // 10,000 x 30 of mixed text, the example of the report

	heap, _ := kept(s)
	text := oldEstimate(s.records())

	if ratio := float64(heap) / float64(text); ratio < 5 {
		t.Fatalf("the heap is %.1f times the text, expected the 7 of the report", ratio)
	}
}

// What is kept grows with the rows, and the estimate with it.
func TestTheEstimateGrowsWithTheRowsAsTheHeapDoes(t *testing.T) {
	base := shape{"mixed", 2000, 30, func(r, c int) string { return fakeCell(r, c) }}

	var previousHeap, previousEstimate int64

	for _, factor := range []int{1, 2, 4, 8} {
		s := base
		s.rows = base.rows * factor

		heap, estimate := kept(s)

		if previousHeap > 0 {
			heapGrowth := float64(heap) / float64(previousHeap)
			estimateGrowth := float64(estimate) / float64(previousEstimate)

			if heapGrowth < 1.8 || heapGrowth > 2.2 || estimateGrowth < 1.9 || estimateGrowth > 2.1 {
				t.Fatalf("doubling the rows made the heap %.2f times and the estimate %.2f times", heapGrowth, estimateGrowth)
			}
		}

		previousHeap, previousEstimate = heap, estimate
	}
}

// The structure of a result is part of the estimate: a result of the same text in a
// different number of columns has a different use, and so has the estimate.
func TestStructureIsCountedWhenTheTextIsTheSame(t *testing.T) {
	text := func(r, c int) string { return own("0123456789") }

	tall := shape{"tall", 12_000, 5, text}
	wide := shape{"wide", 1000, 60, text}

	tallHeap, tallEstimate := kept(tall)
	wideHeap, wideEstimate := kept(wide)

	// The same 60,000 cells and the same 10 characters, laid out differently.
	if tallEstimate <= 0 || wideEstimate <= 0 {
		t.Fatal("no estimate")
	}

	for name, pair := range map[string][2]int64{"tall": {tallHeap, tallEstimate}, "wide": {wideHeap, wideEstimate}} {
		if difference := float64(pair[1]-pair[0]) / float64(pair[0]); difference > modelTolerance || difference < -modelTolerance {
			t.Errorf("%s: estimate %+.1f %% from the heap", name, 100*difference)
		}
	}

	// And a cell costs the cell object whatever it holds: 60,000 cells of NULL and 60,000
	// of text are within a fifth of each other, where the text alone differed by 5 times.
	nulls := shape{"nulls", 12_000, 5, func(r, c int) string { return cellmark.Null }}
	nullHeap, _ := kept(nulls)

	if ratio := float64(tallHeap) / float64(nullHeap); ratio > 1.3 || ratio < 0.8 {
		t.Errorf("60,000 cells of text take %.2f times what 60,000 NULLs do", ratio)
	}
}

// The classes of the allocator, which the model rounds to, are the ones the heap has.
func TestSizeClassesAgreeWithTheHeap(t *testing.T) {
	for _, length := range []int{2, 3, 8, 16, 17, 24, 32, 33, 48, 64, 100, 200, 500, 1000, 5000, 40000} {
		const count = 20_000

		heap := retainedBytes(func() any {
			out := make([]string, count)

			for i := range out {
				b := []byte(strings.Repeat("x", length))
				b[0] = byte('a' + i%26)
				out[i] = string(b)
			}

			return out
		})

		perString := float64(heap)/count - 16 // less its place in the list
		model := float64(resultbudget.Payload(strings.Repeat("x", length)))

		// The model may be a little over (small strings share blocks of 16 bytes) and never under.
		if model < perString-1 || model > perString+2 {
			t.Errorf("a string of %d bytes keeps %.1f bytes, the model says %.0f", length, perString, model)
		}
	}

	// One byte, and nothing, are shared by the runtime.
	for _, text := range []string{"", "x"} {
		if resultbudget.Payload(text) != 0 {
			t.Errorf("the model keeps %d bytes for %q", resultbudget.Payload(text), text)
		}
	}

	const count = 20_000

	cells := retainedBytes(func() any {
		out := make([]*tview.TableCell, count)
		for i := range out {
			out[i] = tview.NewTableCell("x")
		}

		return out
	})

	if perCell, model := float64(cells)/count-8, float64(resultbudget.SizeClass(int64(unsafe.Sizeof(tview.TableCell{})))); perCell < model-1.5 || perCell > model+1.5 {
		t.Errorf("a table cell keeps %.1f bytes, the model says %.0f", perCell, model)
	}
}

// Text that has a tag in it is kept twice (escaped for the table): the model counts it,
// and the JSON shape above would be 15 % short otherwise.
func TestTextWithBracketsIsKeptTwice(t *testing.T) {
	with := shape{"with", 10_000, 6, func(r, c int) string { return own(fmt.Sprintf("[tag%d] and more text here, %d", c, r)) }}
	without := shape{"without", 10_000, 6, func(r, c int) string { return own(fmt.Sprintf("(tag%d) and more text here, %d", c, r)) }}

	withHeap, withEstimate := kept(with)
	withoutHeap, withoutEstimate := kept(without)

	if withHeap <= withoutHeap || withEstimate <= withoutEstimate {
		t.Fatalf("the brackets cost nothing: heap %d against %d, estimate %d against %d", withHeap, withoutHeap, withEstimate, withoutEstimate)
	}

	if difference := float64(withEstimate-withHeap) / float64(withHeap); difference > modelTolerance || difference < -modelTolerance {
		t.Errorf("with brackets the estimate is %+.1f %% from the heap", 100*difference)
	}
}

// admittedBy is how many rows of the records a budget of limit bytes takes, fed
// in batches of 100 as the stream does.
func admittedBy(records [][]string, limit int64) int {
	budget := resultbudget.NewMeasured(limit, resultbudget.NewMeasure(resultLayout()))
	budget.Account(records[0])

	taken := 0
	body := records[1:]

	for start := 0; start < len(body); start += 100 {
		end := min(start+100, len(body))

		n, exceeded := budget.Admit(body[start:end])
		taken += n

		if exceeded {
			break
		}
	}

	return taken
}

// A result that the budget stopped is as big as the budget, within the tolerance of
// the estimate: this is what the setting promises, measured on the heap.
func TestAResultStoppedByTheBudgetIsTheSizeOfTheBudget(t *testing.T) {
	const limit = 24 << 20

	for _, s := range []shape{
		{"mixed 30 columns", 100_000, 30, func(r, c int) string { return fakeCell(r, c) }},
		{"short numbers, 6 columns", 200_000, 6, func(r, c int) string { return own(fmt.Sprint(r + c)) }},
		{"long text", 20_000, 10, func(r, c int) string { return own(strings.Repeat("abcdefghij", 20) + fmt.Sprint(r)) }},
		{"wide", 20_000, 100, func(r, c int) string { return own(fmt.Sprint(r*c + 100000)) }},
		{"unicode and JSON", 100_000, 10, func(r, c int) string {
			if c%2 == 0 {
				return own("ünï日本語-" + fmt.Sprint(r))
			}

			return own(fmt.Sprintf(`{"id":%d,"tags":["a",%d]}`, r, c))
		}},
	} {
		t.Run(s.name, func(t *testing.T) {
			records := s.records()
			taken := admittedBy(records, limit)

			if taken == 0 || taken >= s.rows {
				t.Fatalf("the budget took %d of %d rows: it should stop in the middle", taken, s.rows)
			}

			// Made again, inside the measurement: the text of the rows is part of what is kept.
			heap := int64(retainedBytes(func() any {
				kept := s.first(taken)
				table := streamed(kept)

				return []any{kept, table}
			}))

			// The rows that were taken, with the table, on their own: they are the part of the
			// memory that the budget is for. What the rest of the records holds is not counted.
			fraction := float64(heap) / float64(limit)
			t.Logf("%d of %d rows taken; they keep %.2f MB of a budget of %.2f MB (%.1f %%)", taken, s.rows, float64(heap)/1e6, float64(limit)/1e6, 100*fraction)

			if fraction > 1+modelTolerance || fraction < 1-modelTolerance {
				t.Fatalf("the result keeps %.1f %% of the budget", 100*fraction)
			}
		})
	}
}

// A shape that is the other way round (wide against tall) takes a different number of
// rows for the same budget, as it should: that is the point of counting what is kept.
func TestTheSameBudgetTakesFewerWideRowsThanNarrowOnes(t *testing.T) {
	const limit = 16 << 20

	text := func(r, c int) string { return own("0123456789") }

	narrow := shape{"narrow", 100_000, 4, text}
	wide := shape{"wide", 20_000, 100, text}

	narrowRows := admittedBy(narrow.records(), limit)
	wideRows := admittedBy(wide.records(), limit)

	if wideRows*5 > narrowRows {
		t.Fatalf("%d wide rows and %d narrow ones: 25 times the columns should be about 25 times fewer rows", wideRows, narrowRows)
	}
}
