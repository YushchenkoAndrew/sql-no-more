package objnav

import "strconv"

// Row is a line of the palette: a heading, or an item that can be chosen.
type Row struct {
	// Heading is the text of a heading; empty for an item.
	Heading string
	Item    Item
}

// IsItem says that the row can be chosen.
func (r Row) IsItem() bool { return r.Heading == "" }

// Rows are the items as the palette lists them: with nothing typed, under a
// heading for each group, with the number in it; with something typed, in one
// list, as ranked.
func Rows(items []Item, typed bool) []Row {
	if typed {
		rows := make([]Row, len(items))
		for i, item := range items {
			rows[i] = Row{Item: item}
		}

		return rows
	}

	rows := make([]Row, 0, len(items)+4)

	for i, item := range items {
		if i == 0 || item.Group != items[i-1].Group {
			rows = append(rows, Row{Heading: "…"})
		}

		rows = append(rows, Row{Item: item})
	}

	return countHeadings(rows)
}

// countHeadings gives each heading its group's name and its size.
func countHeadings(rows []Row) []Row {
	for i := 0; i < len(rows); i++ {
		if rows[i].IsItem() {
			continue
		}

		n := 0
		group := GroupAll

		for j := i + 1; j < len(rows) && rows[j].IsItem(); j++ {
			n++
			group = rows[j].Item.Group
		}

		rows[i].Heading = headingFor(group, n)
	}

	return rows
}

func headingFor(group Group, n int) string {
	return group.String() + " · " + strconv.Itoa(n)
}

// First is the first row that can be chosen, or -1.
func First(rows []Row) int {
	for i, r := range rows {
		if r.IsItem() {
			return i
		}
	}

	return -1
}

// Last is the last row that can be chosen, or -1.
func Last(rows []Row) int {
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].IsItem() {
			return i
		}
	}

	return -1
}

// Step moves the cursor by steps items (negative is up), over headings, and stops
// at the first and the last. It does not wrap: a list that goes round is easy to
// lose your place in. at may be -1 (nothing chosen).
func Step(rows []Row, at, steps int) int {
	if First(rows) < 0 {
		return -1
	}

	if at < 0 || at >= len(rows) || !rows[at].IsItem() {
		at = First(rows)
		if steps > 0 {
			steps--
		}
	}

	direction := 1
	if steps < 0 {
		direction = -1
		steps = -steps
	}

	for ; steps > 0; steps-- {
		next := at + direction

		for next >= 0 && next < len(rows) && !rows[next].IsItem() {
			next += direction
		}

		if next < 0 || next >= len(rows) {
			break
		}

		at = next
	}

	return at
}

// Find is the row of the item with the key, or -1.
func Find(rows []Row, key string) int {
	for i, r := range rows {
		if r.IsItem() && r.Item.Key() == key {
			return i
		}
	}

	return -1
}
