package inspector

import "strings"

// Source is the rows that the Inspector goes through. It is asked for one row
// at a time, so a result of a million rows is not copied to be inspected.
type Source interface {
	// Len is the number of rows.
	Len() int
	// Row is the fields of the row at the index (0 is the first row of data).
	Row(index int) []Field
}

// Rows is a Source made of rows that are already in memory.
type Rows [][]Field

func (r Rows) Len() int { return len(r) }

func (r Rows) Row(index int) []Field {
	if index < 0 || index >= len(r) {
		return nil
	}

	return r[index]
}

// Inspector is a row of a result, its fields filtered by name, with a cursor on
// one of them. Moving to another row does not close it and keeps the cursor on
// the same field, by name. It is not safe for use from more than one goroutine:
// the screen owns it.
type Inspector struct {
	source Source
	row    int
	fields []Field

	filter  string
	visible []int
	cursor  int
}

// New is the Inspector of the row at the index of the source. A row that is not
// there is the nearest one that is.
func New(source Source, row int) *Inspector {
	in := &Inspector{source: source}
	in.load(row, "", 0)

	return in
}

// load reads the row, and puts the cursor on the field with the name (the
// nth one with that name, when a name is there twice), or on the nearest index
// when the row has no such field.
func (in *Inspector) load(row int, name string, nth int) {
	count := in.source.Len()
	in.row = max(min(row, count-1), 0)

	in.fields = nil
	if count > 0 {
		in.fields = in.source.Row(in.row)
	}

	previous := in.cursor
	in.rebuild()

	if name != "" {
		seen := 0

		for position, index := range in.visible {
			if in.fields[index].Name != name {
				continue
			}

			if seen == nth {
				in.cursor = position

				return
			}

			seen++
		}
	}

	in.cursor = max(min(previous, len(in.visible)-1), 0)
}

// rebuild lists the fields whose name has the filter in it, in any case.
func (in *Inspector) rebuild() {
	in.visible = in.visible[:0]
	filter := strings.ToLower(in.filter)

	for i := range in.fields {
		if filter == "" || strings.Contains(strings.ToLower(in.fields[i].Name), filter) {
			in.visible = append(in.visible, i)
		}
	}
}

// Row is the index of the row that is inspected, and Rows how many there are.
func (in *Inspector) Row() int  { return in.row }
func (in *Inspector) Rows() int { return in.source.Len() }

// SetRow goes to the row. It says whether the row is another one: an index
// beyond the rows is not an error, it stays where it is.
func (in *Inspector) SetRow(row int) bool {
	if row < 0 || row >= in.source.Len() || row == in.row {
		return false
	}

	name, nth := in.currentName()
	in.load(row, name, nth)

	return true
}

// Step moves by rows, stopping at the first and the last.
func (in *Inspector) Step(delta int) bool {
	return in.SetRow(max(min(in.row+delta, in.source.Len()-1), 0))
}

// currentName is the name of the field of the cursor and which one with that
// name it is.
func (in *Inspector) currentName() (string, int) {
	field, ok := in.Current()
	if !ok {
		return "", 0
	}

	nth := 0

	for _, index := range in.visible {
		if index == in.visible[in.cursor] {
			break
		}

		if in.fields[index].Name == field.Name {
			nth++
		}
	}

	return field.Name, nth
}

// SetFilter shows only the fields whose name has the text in it, in any case.
// The cursor stays on its field when that field is still shown.
func (in *Inspector) SetFilter(filter string) {
	name, nth := in.currentName()
	in.filter = filter

	in.rebuild()
	in.cursor = 0

	if name != "" {
		seen := 0

		for position, index := range in.visible {
			if in.fields[index].Name == name {
				if seen == nth {
					in.cursor = position

					break
				}

				seen++
			}
		}
	}
}

// Filter is the text of the filter.
func (in *Inspector) Filter() string { return in.filter }

// Len is the number of fields that are shown, and Total how many the row has.
func (in *Inspector) Len() int   { return len(in.visible) }
func (in *Inspector) Total() int { return len(in.fields) }

// Cursor is the position of the cursor among the fields that are shown.
func (in *Inspector) Cursor() int { return in.cursor }

// SetCursor puts the cursor on the position, the nearest one that is there.
func (in *Inspector) SetCursor(position int) {
	in.cursor = max(min(position, len(in.visible)-1), 0)
}

// Move moves the cursor by fields and stops at the first and the last.
func (in *Inspector) Move(delta int) { in.SetCursor(in.cursor + delta) }

// Current is the field of the cursor; false when no field is shown.
func (in *Inspector) Current() (Field, bool) {
	if in.cursor < 0 || in.cursor >= len(in.visible) {
		return Field{}, false
	}

	return in.fields[in.visible[in.cursor]], true
}

// Item is a field that is shown, and its position among the fields that are
// shown.
type Item struct {
	Position int
	Field    Field
}

// Window is the fields from the position, at most height of them: what a screen
// of that height shows. Only these are made into anything on the screen, so a
// row of a thousand columns costs the same to draw as one of ten.
func (in *Inspector) Window(offset, height int) []Item {
	if height <= 0 || offset >= len(in.visible) {
		return nil
	}

	offset = max(offset, 0)
	end := min(offset+height, len(in.visible))
	items := make([]Item, 0, end-offset)

	for position := offset; position < end; position++ {
		items = append(items, Item{Position: position, Field: in.fields[in.visible[position]]})
	}

	return items
}

// Follow is the offset of a window of the height that shows the cursor, as near
// to the offset it has as possible, so the list scrolls only when it has to.
func (in *Inspector) Follow(offset, height int) int {
	if height <= 0 {
		return 0
	}

	switch {
	case in.cursor < offset:
		offset = in.cursor
	case in.cursor >= offset+height:
		offset = in.cursor - height + 1
	}

	return max(min(offset, len(in.visible)-height), 0)
}
