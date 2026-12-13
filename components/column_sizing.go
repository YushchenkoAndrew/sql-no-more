package components

import "strings"

// How wide a column of the results is, and why it stays that way.
//
// tview measures a column from the rows that are on the screen, so a column
// changed its width whenever a longer or a shorter value scrolled into view.
// The sizer fixes the width of every column once, from a bounded sample of the
// rows of the result, and the table draws every cell of the column at that
// width (see sizedCellWidth, paddedHeader and columnSpans):
//
//	width = clamp(minWidth, max(header, values), ceiling)
//
// The width of the values is a high percentile of the sampled widths, not the
// widest one, so a single long value does not decide the width of the column
// (it ends in an ellipsis; Ctrl-V shows it whole). The type of the column,
// when it is known, sets what the values need at least (a UUID is 36 wide, a
// timestamp 19) and at most. Rows that arrive later can make a column wider,
// never narrower.

const (
	// columnMinWidth is the narrowest a column is: wide enough for NULL.
	columnMinWidth = 4
	// sampleAllRows is how many of the first rows are all measured. The
	// results hold at most a thousand rows by default, and every one of them
	// is looked at then, so the width does not depend on the order of the rows.
	sampleAllRows = 1024
	// sampleStride and sampleBudget bound the work for a result that is
	// bigger: after sampleAllRows only every sampleStride-th row is measured,
	// and no more than sampleBudget rows in all.
	sampleStride = 16
	sampleBudget = 4096
	// noLimitMeasure is the widest that is told apart when the width of a
	// cell is not limited (MaxCellWidth = 0).
	noLimitMeasure = 1000
	// uuidWidth is the length of a UUID. It is shown whole even when
	// MaxCellWidth is smaller, because a cut identifier is of no use.
	uuidWidth = 36
	// sortArrowWidth is what the header of a table keeps free for the arrow
	// that marks the order, so sorting does not change a width.
	sortArrowWidth = 2
	// A value that is only a little wider than the percentile sets the width
	// itself; the slack is a fifth of the width, and two characters at least.
	slackDivisor = 5
	slackMin     = 2
)

// columnKind is what a database type is made of, without the names of the
// types of any one database.
type columnKind uint8

const (
	kindUnknown columnKind = iota
	kindBool
	kindInt
	kindDecimal
	kindDate
	kindTime
	kindTimestamp
	kindUUID
	kindJSON
	kindText
	kindString
)

// columnType is a column type as far as the sizing needs it.
type columnType struct {
	kind columnKind
	// length is the declared length of a text type, and the precision of a
	// number; scale is the digits after the point. 0 when it is not declared.
	length, scale int
}

// parseColumnType reads the name of a type as the databases say it:
// "character varying(20)", "numeric(10,2)", "Nullable(UUID)", "datetime2",
// "int unsigned". The first word that is known sets the kind; the numbers in
// the brackets are the length or the precision.
func parseColumnType(name string) columnType {
	var (
		t       columnType
		numbers []int
	)

	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_'
	})

	for _, word := range words {
		base := strings.TrimRight(word, "0123456789")
		if base == "" {
			number := 0

			for _, digit := range word {
				number = number*10 + int(digit-'0')

				if number > 1<<20 {
					break
				}
			}

			numbers = append(numbers, number)

			continue
		}

		if t.kind == kindUnknown {
			t.kind = kindOfWord(base)
		}
	}

	if len(numbers) > 0 {
		t.length = numbers[0]
	}

	if len(numbers) > 1 {
		t.scale = numbers[1]
	}

	// bit(1) is a flag; a longer bit string is text.
	if t.kind == kindBool && t.length > 1 {
		t.kind = kindString
	}

	return t
}

func kindOfWord(word string) columnKind {
	switch word {
	case "uuid", "uniqueidentifier":
		return kindUUID
	case "bool", "boolean", "bit":
		return kindBool
	case "int", "uint", "integer", "tinyint", "smallint", "mediumint", "bigint",
		"serial", "smallserial", "bigserial":
		return kindInt
	case "numeric", "decimal", "dec", "number", "float", "double", "real", "money", "smallmoney":
		return kindDecimal
	case "date":
		return kindDate
	case "time", "timetz":
		return kindTime
	case "timestamp", "timestamptz", "datetime", "smalldatetime", "datetimeoffset":
		return kindTimestamp
	case "json", "jsonb", "xml", "variant", "object", "array", "map", "tuple", "nested", "struct", "super":
		return kindJSON
	case "text", "tinytext", "mediumtext", "longtext", "ntext", "clob", "nclob",
		"blob", "tinyblob", "mediumblob", "longblob", "bytea", "image":
		return kindText
	case "char", "varchar", "nvarchar", "nchar", "character", "bpchar", "fixedstring", "string",
		"enum", "set", "citext", "interval", "binary", "varbinary", "name":
		return kindString
	}

	return kindUnknown
}

// percentile is the share of the sampled values that the width has to show.
func (k columnKind) percentile() int {
	switch k {
	case kindText:
		return 95
	case kindJSON, kindString, kindUnknown:
		return 90
	}

	// The values of the other kinds are all alike; the widest one is the
	// width.
	return 100
}

// valueFloor is what the values of a column need at least, whatever the
// sample says: the shape of the type. It keeps a column from growing when the
// row that is wider than the sample comes in.
func (t columnType) valueFloor() int {
	switch t.kind {
	case kindBool:
		return 5 // false
	case kindDate:
		return 10 // 2006-01-02
	case kindTime:
		return 8 // 15:04:05
	case kindTimestamp:
		return 19 // 2006-01-02 15:04:05
	case kindUUID:
		return uuidWidth
	case kindJSON:
		return 8
	case kindText:
		return 10
	case kindDecimal:
		if t.length > 0 {
			// digits, the point and the sign, but not a floor of a
			// numeric(38, 10)
			natural := t.length + 1
			if t.scale > 0 {
				natural++
			}

			return min(natural, 16)
		}
	}

	return 0
}

// valueCap is the most that the values of a column need, or 0 for no cap.
func (t columnType) valueCap() int {
	switch t.kind {
	case kindBool:
		return 5
	case kindInt:
		return 20 // -9223372036854775808
	case kindString:
		if t.length > 0 {
			return t.length
		}
	}

	return 0
}

// columnSizer holds the widths of the columns of one result. It is made from
// the header, fed with the rows (observe), and read for the widths (width).
// A column is only ever widened.
type columnSizer struct {
	names  []string
	header []int
	types  []columnType
	// limit is the ceiling of the columns: MaxCellWidth, 0 for none.
	limit int
	// reserve is what the header keeps free at its end.
	reserve int
	// top is the widest that is told apart, the last place of the histograms.
	top int

	// hist counts the sampled values by their width, per column; count is the
	// number of them; widest is the widest one.
	hist   [][]uint32
	count  []int
	widest []int
	// marker is the widest NULL, EMPTY or DEFAULT; uuids counts the values
	// that look like a UUID.
	marker []int
	uuids  []int

	widths  []int
	sampled int
}

// newColumnSizer starts the sizing of a result whose header is headers.
// limit is the width that no column exceeds (0 for none) and reserve what the
// header keeps free at its end.
func newColumnSizer(headers []string, limit, reserve int) *columnSizer {
	columns := len(headers)

	top := noLimitMeasure
	if limit > 0 {
		top = max(limit, uuidWidth)
	}

	s := &columnSizer{
		names:   append([]string(nil), headers...),
		header:  make([]int, columns),
		types:   make([]columnType, columns),
		limit:   limit,
		reserve: reserve,
		top:     top,
		hist:    make([][]uint32, columns),
		count:   make([]int, columns),
		widest:  make([]int, columns),
		marker:  make([]int, columns),
		uuids:   make([]int, columns),
		widths:  make([]int, columns),
	}

	for i, name := range headers {
		s.header[i] = min(displayWidth(name)+reserve, top)
		s.widths[i] = s.compute(i)
	}

	return s
}

// matches says whether the sizer is for a result with this header and limit.
func (s *columnSizer) matches(headers []string, limit, reserve int) bool {
	if s == nil || s.limit != limit || s.reserve != reserve || len(headers) != len(s.names) {
		return false
	}

	for i, name := range headers {
		if s.names[i] != name {
			return false
		}
	}

	return true
}

// width is the width of the column, 0 when it is not known.
func (s *columnSizer) width(column int) int {
	if s == nil || column < 0 || column >= len(s.widths) {
		return 0
	}

	return s.widths[column]
}

// isMarker says whether a cell stands for NULL, EMPTY or DEFAULT.
func isMarker(raw string) bool {
	return raw == "NULL&" || raw == "EMPTY&" || raw == "DEFAULT&"
}

// looksLikeUUID is the form 8-4-4-4-12 of hexadecimal digits.
func looksLikeUUID(text string) bool {
	if len(text) != uuidWidth {
		return false
	}

	for i := 0; i < len(text); i++ {
		c := text[i]

		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
				return false
			}
		}
	}

	return true
}

// sampleRow says whether row i is measured.
func (s *columnSizer) sampleRow(i int) bool {
	if i <= sampleAllRows {
		return true
	}

	return s.sampled < sampleBudget && i%sampleStride == 0
}

// observe measures the sample of the rows[first:] (rows[0] is the header)
// with measure, the width of a cell as it is drawn, and returns the columns
// that became wider.
func (s *columnSizer) observe(rows [][]string, first int, measure func(string) int) []int {
	first = max(first, 1)

	touched := false

	for i := first; i < len(rows); i++ {
		if !s.sampleRow(i) {
			continue
		}

		s.sampled++
		touched = true

		for column, raw := range rows[i] {
			if column >= len(s.hist) {
				break
			}

			if isMarker(raw) {
				s.marker[column] = max(s.marker[column], len(raw)-1)

				continue
			}

			width := min(measure(raw), s.top)

			if s.hist[column] == nil {
				s.hist[column] = make([]uint32, s.top+1)
			}

			s.hist[column][width]++
			s.count[column]++
			s.widest[column] = max(s.widest[column], width)

			if looksLikeUUID(raw) {
				s.uuids[column]++
			}
		}
	}

	if !touched {
		return nil
	}

	return s.refresh()
}

// setTypes tells the sizer the types of the columns, by the name of the
// column, and returns the columns that became wider.
func (s *columnSizer) setTypes(byName map[string]columnType) []int {
	changed := false

	for i, name := range s.names {
		if t, ok := byName[name]; ok && t != s.types[i] {
			s.types[i] = t
			changed = true
		}
	}

	if !changed {
		return nil
	}

	return s.refresh()
}

// refresh works out the widths again and keeps the ones that are wider than
// before. It returns the columns that changed.
func (s *columnSizer) refresh() []int {
	var grown []int

	for column := range s.widths {
		if width := s.compute(column); width > s.widths[column] {
			s.widths[column] = width
			grown = append(grown, column)
		}
	}

	return grown
}

// percentileWidth is the smallest width that at least pct percent of the
// sampled values of the column fit in (the nearest rank).
func (s *columnSizer) percentileWidth(column, pct int) int {
	n := s.count[column]
	if n == 0 {
		return 0
	}

	rank := (n*pct + 99) / 100
	seen := 0

	for width, count := range s.hist[column] {
		seen += int(count)

		if seen >= rank {
			return width
		}
	}

	return s.widest[column]
}

// kindOf is the kind of the column: the declared one, or a UUID when every
// value that was sampled is one.
func (s *columnSizer) kindOf(column int) columnType {
	t := s.types[column]

	if t.kind == kindUnknown && s.count[column] > 0 && s.uuids[column] == s.count[column] {
		t.kind = kindUUID
	}

	return t
}

// ceiling is the widest the column is.
func (s *columnSizer) ceiling(t columnType) int {
	if s.limit <= 0 {
		return s.top
	}

	if t.kind == kindUUID {
		return max(s.limit, uuidWidth)
	}

	return s.limit
}

// compute is the width of the column from what has been sampled so far.
func (s *columnSizer) compute(column int) int {
	t := s.kindOf(column)

	values := 0

	if s.count[column] > 0 {
		p := s.percentileWidth(column, t.kind.percentile())
		values = p

		// A value that is not much wider than the percentile is not an
		// outlier, and is shown whole.
		if widest := s.widest[column]; widest <= p+max(slackMin, p/slackDivisor) {
			values = widest
		}
	}

	values = max(values, s.marker[column], t.valueFloor())

	if limit := t.valueCap(); limit > 0 {
		values = min(values, limit)
	}

	ceiling := s.ceiling(t)

	return min(max(s.header[column], values, columnMinWidth), max(ceiling, columnMinWidth))
}

// measureCell is how wide a value of the results is drawn: the text that the
// cell holds (escaped for tview, as addRowsFrom makes it), measured by the
// width that tview gives it, which counts wide, combining and control
// characters the way the screen shows them. The text is cut first, so a
// value of megabytes costs no more than one of a few hundred bytes.
func measureCell(raw string) int {
	return displayWidth(escapeText(cutText(raw, displayBytes(noLimitMeasure))))
}
