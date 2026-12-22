// Package resultbudget bounds the memory that the rows of an interactive result
// may take. The rows of a query are kept as text for as long as the result is
// shown; a limit on their number alone does not bound that (one row can be
// megabytes), and "no limit" on their number would let one query use all of
// the memory of the machine.
//
// The package has no dependency but the standard library.
package resultbudget

import "math"

const (
	// rowOverhead is what a row costs besides its text: the slice header.
	rowOverhead = 24
	// cellOverhead is what a cell costs besides its text: the string header.
	cellOverhead = 16
)

// RowSize is an estimate of the bytes that a row takes in memory. It counts the
// text and the headers, not what the table makes of the text to draw it, so
// the real use is a few times this.
func RowSize(row []string) int64 {
	size := int64(rowOverhead)

	for _, cell := range row {
		size += int64(len(cell)) + cellOverhead
	}

	return size
}

// Budget counts the rows that were accepted. It is for one result and one
// goroutine at a time.
type Budget struct {
	limit int64
	used  int64
	// rows is how many rows were accepted; refused is set when one was not.
	rows    int
	refused bool
	// measure says what a row takes: the text and the headers when it is nil (the
	// size of the rows alone, see RowSize), else everything a result keeps in
	// memory (see Measure).
	measure *Measure
}

// New makes a budget of limit bytes that counts the rows as text (RowSize). A
// limit that is not positive is no limit.
func New(limit int64) *Budget {
	return &Budget{limit: limit}
}

// NewMeasured makes a budget of limit bytes that counts what a result keeps in
// memory, as measure says: the text, the rows, the objects of the table for every
// cell and the columns. A limit that is not positive is no limit.
func NewMeasured(limit int64, measure *Measure) *Budget {
	return &Budget{limit: limit, measure: measure}
}

func (b *Budget) sizeOf(row []string) int64 {
	if b.measure != nil {
		return b.measure.RowSize(row)
	}

	return RowSize(row)
}

// add counts bytes without letting the total overflow: a total that cannot be
// held is the largest one, which is past every limit.
func (b *Budget) add(size int64) {
	if size < 0 || b.used > math.MaxInt64-size {
		b.used = math.MaxInt64

		return
	}

	b.used += size
}

// Account counts the columns of the result. They are not refused, whatever their
// size: a result is shown with its header or not at all. Under a Measure they are
// the header row, its cells and what the table keeps for each column.
func (b *Budget) Account(columns []string) {
	if b.measure != nil {
		b.add(b.measure.ColumnsSize(columns))

		return
	}

	b.add(RowSize(columns))
}

// Admit takes the rows that fit in what is left and says how many that is. The
// first row of a result is always taken, even when it is bigger than the whole
// budget: it is in memory already, and a result with no rows would say less than
// the truth. Rows are taken in order, so the ones that are not taken are the
// last ones; once a row is refused no later call takes any row. The budget is
// checked before a row is taken, so what is kept never goes past the limit by
// more than that first row.
func (b *Budget) Admit(rows [][]string) (admitted int, exceeded bool) {
	if b.limit <= 0 {
		for _, row := range rows {
			b.add(b.sizeOf(row))
			b.rows++
		}

		return len(rows), false
	}

	if b.refused {
		return 0, true
	}

	for _, row := range rows {
		size := b.sizeOf(row)
		if b.rows > 0 && (size < 0 || b.used > b.limit-size) {
			// Nothing is taken after this: a row that was left out must
			// not be followed by a row that is shown.
			b.refused = true
			b.used = b.limit
			if b.limit < math.MaxInt64 {
				b.used++ // over the limit, as it is for whoever reads Used
			}

			return admitted, true
		}

		b.add(size)
		b.rows++
		admitted++
	}

	return admitted, false
}

// Used is the estimate of the bytes of the rows that were accepted.
func (b *Budget) Used() int64 { return b.used }

// Limit is the budget in bytes; zero is no limit.
func (b *Budget) Limit() int64 {
	if b.limit < 0 {
		return 0
	}

	return b.limit
}
