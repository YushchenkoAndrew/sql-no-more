package components

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// sortRowsByColumn returns the rows ordered by the column, the header row
// (rows[0]) staying first. The sort is stable, so rows with equal values keep
// their order, and it does not change the rows that are given.
//
// How the values are compared is decided once for the whole column, never for
// a pair: when every value is a plain decimal number the column is sorted by
// the number (exactly, with no float in between, so 9007199254740993 comes after
// 9007199254740992); else when every value is a number in any other form
// (1e5) by the float; else when every value is a date or a timestamp (all with a
// time zone or all without) by the instant, so 10:00+02:00 comes before 09:00Z;
// else as text, byte by byte. Deciding for each pair would not be an order at
// all ("10" < "1a" < "9" < "10").
//
// NULL goes where the database puts it, so the rows of a query look as they
// would with ORDER BY: first in ascending order for MySQL, SQLite and SQL
// Server, last for PostgreSQL, and always last for ClickHouse. EMPTY is the empty
// string.
func sortRowsByColumn(dialect sqlstmt.Dialect, rows [][]string, column int, descending bool) [][]string {
	return sortRowsByKind(dialect, rows, column, descending, coltype.KindUnknown)
}

// sortRowsByKind is sortRowsByColumn for a column whose type the driver said.
// A declared kind narrows how the values may be read: the values of a text
// column are text, whatever they look like ("10" is before "9" in a varchar
// column, as ORDER BY has it, and "007" is not 7), and the values of a column of
// numbers or of dates are never read as anything else. KindUnknown reads the
// values and decides, as sortRowsByColumn always did. A column whose declared
// kind does not read all of its values (a numeric column that holds NaN) is
// ordered as text, like one of an unknown kind.
func sortRowsByKind(dialect sqlstmt.Dialect, rows [][]string, column int, descending bool, declared coltype.Kind) [][]string {
	if len(rows) < 3 || column < 0 {
		return rows
	}

	body := rows[1:]
	keys := make([]sortKey, len(body))

	for i, row := range body {
		keys[i] = newSortKey(cellOf(row, column))
	}

	kind := columnSortKind(keys, declared)

	nulls := nullOrderOf(dialect)
	order := make([]int, len(body))

	for i := range order {
		order[i] = i
	}

	sort.SliceStable(order, func(i, j int) bool {
		a, b := &keys[order[i]], &keys[order[j]]

		switch {
		case a.null && b.null:
			return false
		case a.null:
			return nulls.first(descending)
		case b.null:
			return !nulls.first(descending)
		}

		if descending {
			return compareKeys(kind, b, a) < 0
		}

		return compareKeys(kind, a, b) < 0
	})

	sorted := make([][]string, len(rows))
	sorted[0] = rows[0]

	for i, at := range order {
		sorted[i+1] = body[at]
	}

	return sorted
}

func cellOf(row []string, column int) string {
	if column < len(row) {
		return row[column]
	}

	return ""
}

// nullOrder says where NULL goes among the values.
type nullOrder int

const (
	// nullsSmallest: NULL is below every value (first in ascending order).
	nullsSmallest nullOrder = iota
	// nullsLargest: NULL is above every value (last in ascending order).
	nullsLargest
	// nullsLast: NULL is last, whichever the direction.
	nullsLast
)

func nullOrderOf(dialect sqlstmt.Dialect) nullOrder {
	switch dialect {
	case sqlstmt.Postgres:
		return nullsLargest
	case sqlstmt.ClickHouse:
		return nullsLast
	default:
		return nullsSmallest
	}
}

// first says whether NULL goes before the values in the direction.
func (o nullOrder) first(descending bool) bool {
	switch o {
	case nullsLast:
		return false
	case nullsLargest:
		return descending
	default:
		return !descending
	}
}

type sortKind int

const (
	sortAsText sortKind = iota
	sortAsDecimal
	sortAsFloat
	sortAsTime
)

// sortKey is a value of the column being sorted.
type sortKey struct {
	null bool
	text string

	decimal decimalNumber
	float   float64
	instant time.Time
}

func newSortKey(cell string) sortKey {
	text, kind := cellmark.Decode(cell)

	return sortKey{null: kind == cellmark.IsNull, text: text}
}

// columnSortKind is how the values of the column are compared, all of them the
// same way, and reads every value for it once. The first way that reads all the
// values of the column is the one; text reads anything. The declared kind of
// the column, when the driver said it, says which ways are tried.
func columnSortKind(keys []sortKey, declared coltype.Kind) sortKind {
	for _, kind := range sortKindsFor(declared) {
		if readColumnAs(keys, kind) {
			return kind
		}
	}

	return sortAsText
}

// sortKindsFor is the ways to read the values of a column of the declared kind,
// in the order they are tried.
func sortKindsFor(declared coltype.Kind) []sortKind {
	switch {
	case declared.Numeric():
		return []sortKind{sortAsDecimal, sortAsFloat}
	case declared.Temporal():
		return []sortKind{sortAsTime}
	case declared.Textual():
		return nil
	}

	return []sortKind{sortAsDecimal, sortAsFloat, sortAsTime}
}

func readColumnAs(keys []sortKey, kind sortKind) bool {
	zoned := -1 // time: 1 when the values have a zone, 0 when they have none

	for i := range keys {
		key := &keys[i]
		if key.null {
			continue
		}

		var ok bool

		switch kind {
		case sortAsDecimal:
			key.decimal, ok = parseDecimal(key.text)
		case sortAsFloat:
			key.float, ok = parseFloatValue(key.text)
		case sortAsTime:
			var hasZone bool

			key.instant, hasZone, ok = parseInstant(key.text)
			if ok {
				// A value with a zone and one without are not on the same
				// line: neither is before the other.
				switch {
				case zoned < 0 && hasZone:
					zoned = 1
				case zoned < 0:
					zoned = 0
				case (zoned == 1) != hasZone:
					ok = false
				}
			}
		}

		if !ok {
			return false
		}
	}

	return true
}

func compareKeys(kind sortKind, a, b *sortKey) int {
	switch kind {
	case sortAsDecimal:
		return compareDecimals(a.decimal, b.decimal)
	case sortAsFloat:
		switch {
		case a.float < b.float:
			return -1
		case a.float > b.float:
			return 1
		}

		return 0
	case sortAsTime:
		return a.instant.Compare(b.instant)
	default:
		return strings.Compare(a.text, b.text)
	}
}

// instantLayouts are the forms of a date or a timestamp that the databases
// write (ISO 8601 with a space or a T). The part after the seconds is read
// whatever the layout says: fractions of a second.
var instantLayouts = []struct {
	layout string
	zoned  bool
}{
	{"2006-01-02", false},
	{"2006-01-02 15:04", false},
	{"2006-01-02 15:04:05", false},
	{"2006-01-02T15:04", false},
	{"2006-01-02T15:04:05", false},
	{"2006-01-02 15:04:05Z07:00", true},
	{"2006-01-02 15:04:05Z07", true},
	{"2006-01-02 15:04:05Z0700", true},
	{"2006-01-02 15:04:05 Z07:00", true},
	{"2006-01-02 15:04Z07:00", true},
	{"2006-01-02T15:04:05Z07:00", true},
	{"2006-01-02T15:04:05Z0700", true},
	{"2006-01-02T15:04Z07:00", true},
}

// parseInstant reads a date or a timestamp, and says whether it has a zone. A
// value with no zone is read as UTC; the caller does not mix it with one that has
// a zone.
func parseInstant(text string) (instant time.Time, zoned, ok bool) {
	text = strings.TrimSpace(text)

	// A year of four digits at the start, a number or text otherwise: a
	// cheap check before the layouts are tried.
	if len(text) < 10 || text[4] != '-' || text[7] != '-' {
		return time.Time{}, false, false
	}

	for _, candidate := range instantLayouts {
		if value, err := time.Parse(candidate.layout, text); err == nil {
			return value.UTC(), candidate.zoned, true
		}
	}

	return time.Time{}, false, false
}

// parseFloatValue reads a number such as 1e5 or -.5. It does not read the
// words inf and nan that ParseFloat knows, or the hexadecimal form: a column of
// names is not a column of numbers because one of them is "Inf".
func parseFloatValue(text string) (float64, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, false
	}

	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c >= '0' && c <= '9', c == '.', c == '+', c == '-', c == 'e', c == 'E':
		default:
			return 0, false
		}
	}

	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(value, 0) || math.IsNaN(value) {
		return 0, false
	}

	return value, true
}

// decimalNumber is a plain decimal number, kept as its digits.
type decimalNumber struct {
	negative bool
	whole    string // no leading zeros; empty for zero
	fraction string // no trailing zeros
}

func (d decimalNumber) zero() bool { return d.whole == "" && d.fraction == "" }

// parseDecimal reads [+-]digits[.digits] or [+-].digits, with nothing around
// it but spaces.
func parseDecimal(text string) (decimalNumber, bool) {
	text = strings.TrimSpace(text)

	var number decimalNumber

	if text != "" && (text[0] == '+' || text[0] == '-') {
		number.negative = text[0] == '-'
		text = text[1:]
	}

	whole, fraction, hasPoint := strings.Cut(text, ".")
	if whole == "" && (!hasPoint || fraction == "") {
		return decimalNumber{}, false
	}

	if !allDigits(whole) || !allDigits(fraction) {
		return decimalNumber{}, false
	}

	number.whole = strings.TrimLeft(whole, "0")
	number.fraction = strings.TrimRight(fraction, "0")

	if number.zero() {
		number.negative = false
	}

	return number, true
}

func allDigits(text string) bool {
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}

	return true
}

func compareDecimals(a, b decimalNumber) int {
	if a.negative != b.negative {
		if a.negative {
			return -1
		}

		return 1
	}

	magnitude := compareMagnitudes(a, b)
	if a.negative {
		return -magnitude
	}

	return magnitude
}

func compareMagnitudes(a, b decimalNumber) int {
	if len(a.whole) != len(b.whole) {
		if len(a.whole) < len(b.whole) {
			return -1
		}

		return 1
	}

	if c := strings.Compare(a.whole, b.whole); c != 0 {
		return c
	}

	return strings.Compare(a.fraction, b.fraction)
}

// sortResults orders the rows of a result that has no table behind it, a
// query of the editor, in memory: there is no table to ask for a sorted page.
func (table *ResultsTable) sortResults(column int, direction string) {
	rows := table.GetRecords()
	if len(rows) < 3 {
		return
	}

	name := table.GetColumnNameByIndex(column)
	row, _ := table.GetSelection()
	sorted := sortRowsByKind(table.dialect(), rows, column, direction == sortDescending, table.columnKind(column))

	table.sizerKeep = true
	table.SetRecords(sorted)
	table.UpdateRows(sorted)
	table.updateSortHeader(name, direction)
	table.Select(row, column)
}
