// Package resultbudget bounds the memory that the rows of an interactive result
// may take. The rows of a query are kept as text for as long as the result is
// shown; a limit on their number alone does not bound that (one row can be
// megabytes), and "no limit" on their number would let one query use all of
// the memory of the machine.
//
// The package has no dependency but the standard library.
package resultbudget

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
}

// New makes a budget of limit bytes. A limit that is not positive is no limit.
func New(limit int64) *Budget {
	return &Budget{limit: limit}
}

// Admit takes the rows that fit in what is left and says how many that is. The
// first row of a result is always taken, even when it is bigger than the whole
// budget: it is in memory already, and a result with no rows would say less than
// the truth. Rows are taken in order, so the ones that are not taken are the
// last ones; once a row is refused no later call takes any row.
func (b *Budget) Admit(rows [][]string) (admitted int, exceeded bool) {
	if b.limit <= 0 {
		for _, row := range rows {
			b.used += RowSize(row)
		}

		return len(rows), false
	}

	if b.used > b.limit {
		return 0, true
	}

	for _, row := range rows {
		size := RowSize(row)
		if b.used > 0 && b.used+size > b.limit {
			// Nothing is taken after this: a row that was left out must
			// not be followed by a row that is shown.
			b.used = b.limit + 1

			return admitted, true
		}

		b.used += size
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
