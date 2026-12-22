package resultbudget

import (
	"math"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

// sizeClasses are the sizes of the blocks that Go's memory allocator hands out
// for objects up to 32 KiB (runtime/sizeclasses.go). An object of n bytes takes the
// smallest class that holds it; one of more than 32 KiB takes whole pages of 8 KiB.
// The numbers have not changed in many releases; the test that measures the heap
// (TestSizeClassesAgreeWithTheHeap in components) fails if they ever do.
var sizeClasses = [...]int64{
	8, 16, 24, 32, 48, 64, 80, 96, 112, 128, 144, 160, 176, 192, 208, 224, 240, 256,
	288, 320, 352, 384, 416, 448, 480, 512, 576, 640, 704, 768, 896, 1024, 1152, 1280,
	1408, 1536, 1792, 2048, 2304, 2688, 3072, 3200, 3456, 4096, 4864, 5376, 6144, 6528,
	6784, 6912, 8192, 9472, 9728, 10240, 10880, 12288, 13568, 14336, 16384, 18432, 19072,
	20480, 21760, 24576, 27264, 28672, 32768,
}

const pageSize = 8192

// smallClasses is SizeClass for the sizes that cells are, up to 1 KiB, by lookup: it is
// asked for every cell of every row.
var smallClasses = func() (table [1025]uint16) {
	for n := range table {
		table[n] = uint16(searchClass(int64(n)))
	}

	return table
}()

// SizeClass is the bytes that the allocator takes for an object of n bytes. It is 0
// for n <= 0.
func SizeClass(n int64) int64 {
	if n <= 0 {
		return 0
	}

	last := sizeClasses[len(sizeClasses)-1]
	if n > math.MaxInt64-pageSize {
		return math.MaxInt64 // rounding up to a page would wrap
	}

	if n > last {
		return (n + pageSize - 1) / pageSize * pageSize
	}

	if n < int64(len(smallClasses)) {
		return int64(smallClasses[n])
	}

	return searchClass(n)
}

// searchClass is the first class that holds n bytes, by search; n is above 0 and
// not above the largest class.
func searchClass(n int64) int64 {
	if n > sizeClasses[len(sizeClasses)-1] {
		return (n + pageSize - 1) / pageSize * pageSize
	}

	low, high := 0, len(sizeClasses)-1
	for low < high {
		middle := (low + high) / 2
		if sizeClasses[middle] >= n {
			high = middle
		} else {
			low = middle + 1
		}
	}

	return sizeClasses[low]
}

// Payload is the bytes that the text of a cell keeps alive, apart from its string
// header. An empty string and a string of one byte keep nothing (the runtime shares
// the one byte strings), and neither do the markers of NULL, an empty value and
// DEFAULT, which are constants. Any other text is a block of its own; the smallest
// is 16 bytes in practice, because the allocator does not hand out less to a string
// that the driver built from bytes.
func Payload(text string) int64 {
	if len(text) <= 1 || cellmark.Is(text) {
		return 0
	}

	return max(SizeClass(int64(len(text))), 16)
}

const (
	// stringHeader is the size of a string value: a pointer and a length.
	stringHeader = 16
	// pointer is the size of a pointer.
	pointer = 8
	// rowSlot is what a list of rows keeps for one row: its slice header. The result
	// is kept in two lists, the rows of text and the rows of cells of the table.
	rowSlot = 24
	// listSlack is a quarter more for the room that a list that grows by appending
	// has in it; it grows by a quarter at most (by half again for a small one).
	listSlack = 4
	// boxed is a string held in an interface: the reference of a cell that is a
	// marker is one, and the runtime makes a block of its own for it.
	boxed = 16
	// markerLabel is the text that is shown for NULL and DEFAULT, made for each
	// cell.
	markerLabel = 8
)

// Layout is what a result keeps in memory besides the text of its cells. The
// table makes one object for every cell, and its size is the one thing here that
// depends on the user interface; whoever builds the table tells it (see
// components.resultLayout, which gives unsafe.Sizeof of the cell of the table).
type Layout struct {
	// Cell is the size, in bytes, of the object that the table makes for a cell.
	Cell int64
	// Column is what the table keeps for each column of the result besides its
	// cells: the statistics that size it.
	Column int64
}

// Measure is a Layout with what is worked out once for a result of the same
// width: the sizes of what a row of that many cells takes.
type Measure struct {
	cell   int64
	column int64

	columns     int
	rowOfValues int64
	rowOfCells  int64
}

// NewMeasure makes the way of measuring rows of a layout.
func NewMeasure(layout Layout) *Measure {
	return &Measure{cell: SizeClass(layout.Cell), column: max(layout.Column, 0), columns: -1}
}

// grown is the bytes of a slice of n elements of size element, built by appending
// them one at a time, as the table does with the cells of a row: the capacity
// doubles until 256 elements, then grows by a quarter and 192, and every capacity
// is the one the allocator rounds it up to.
func grown(n int, element int64) int64 {
	capacity := int64(0)

	for int64(n) > capacity {
		switch {
		case capacity == 0:
			capacity = 1
		case capacity < 256:
			capacity *= 2
		default:
			capacity += (capacity + 3*256) / 4
		}

		capacity = SizeClass(capacity*element) / element
	}

	return capacity * element
}

// RowSize is the estimate of the bytes that a row of the result keeps, with its
// cells in the table: the row in the list of rows, the string headers of its values,
// the text of each, the object of each cell and the pointers to them. The text that a
// cell shows is the text of the row (no second copy) unless it holds both [ and ],
// when the table keeps an escaped copy of it too.
func (m *Measure) RowSize(row []string) int64 {
	if len(row) != m.columns {
		m.columns = len(row)
		m.rowOfValues = SizeClass(int64(len(row)) * stringHeader)
		m.rowOfCells = grown(len(row), pointer)
	}

	size := 2*rowSlot + 2*rowSlot/listSlack + m.rowOfValues + m.rowOfCells + int64(len(row))*m.cell
	saturated := false

	for _, text := range row {
		switch {
		case text == "" || text == cellmark.Empty:
			size += boxed
		case text == cellmark.Null || text == cellmark.Default:
			size += boxed + markerLabel
		default:
			payload := Payload(text)

			if payload > 0 && hasBrackets(text) {
				payload *= 2
			}

			if size > math.MaxInt64-payload || payload < 0 {
				saturated = true
			}

			size += payload
		}
	}

	if saturated || size < 0 {
		return math.MaxInt64
	}

	return size
}

// ColumnsSize is the estimate of what the header of a result keeps: its row, like
// any other, and what the table keeps for each column.
func (m *Measure) ColumnsSize(columns []string) int64 {
	size := m.RowSize(columns)
	if extra := int64(len(columns)) * m.column; extra < math.MaxInt64-size {
		return size + extra
	}

	return math.MaxInt64
}

// hasBrackets tells whether the text holds both [ and ]. Most text holds neither, so
// the search for the first is the one that is paid for, and it is a vector search.
func hasBrackets(text string) bool {
	return strings.IndexByte(text, '[') >= 0 && strings.IndexByte(text, ']') >= 0
}
