package inspector

import (
	"fmt"
	"reflect"
	"testing"
)

func row(pairs ...string) []Field {
	fields := make([]Field, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		fields = append(fields, Field{Name: pairs[i], Text: pairs[i+1]})
	}

	return fields
}

func names(items []Item) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.Field.Name
	}

	return out
}

func TestInspectorRowNavigationKeepsTheField(t *testing.T) {
	rows := Rows{
		row("id", "1", "name", "ann", "mail", "a@x"),
		row("id", "2", "name", "bob", "mail", "b@x"),
		row("id", "3", "name", "cy", "mail", "c@x"),
	}

	in := New(rows, 0)
	in.SetCursor(2)

	if !in.Step(1) {
		t.Fatal("row 1 is there")
	}

	field, _ := in.Current()
	if in.Row() != 1 || field.Name != "mail" || field.Text != "b@x" {
		t.Errorf("row %d, field %+v: stepping keeps the field", in.Row(), field)
	}

	if in.Step(5); in.Row() != 2 {
		t.Errorf("stepping stops at the last row: %d", in.Row())
	}

	if in.Step(1) {
		t.Errorf("there is no row after the last")
	}

	if in.SetRow(-1) || in.SetRow(3) || in.SetRow(2) {
		t.Errorf("a row that is not there, or the same one, is not a move")
	}

	in.Step(-10)

	if in.Row() != 0 {
		t.Errorf("stepping stops at the first row: %d", in.Row())
	}
}

func TestInspectorKeepsTheCursorOfADuplicateName(t *testing.T) {
	// SELECT a.id, b.id: two fields with one name
	rows := Rows{row("id", "1", "id", "10"), row("id", "2", "id", "20")}

	in := New(rows, 0)
	in.SetCursor(1)
	in.Step(1)

	if field, _ := in.Current(); field.Text != "20" {
		t.Errorf("the second id stays the second id: %+v", field)
	}
}

func TestInspectorRowWithDifferentFields(t *testing.T) {
	rows := Rows{row("a", "1", "b", "2", "c", "3"), row("a", "1")}

	in := New(rows, 0)
	in.SetCursor(2)
	in.Step(1)

	if in.Cursor() != 0 || in.Len() != 1 {
		t.Errorf("the cursor goes to the nearest field: cursor %d of %d", in.Cursor(), in.Len())
	}

	if field, ok := in.Current(); !ok || field.Name != "a" {
		t.Errorf("current = %+v %v", field, ok)
	}
}

func TestInspectorFilter(t *testing.T) {
	rows := Rows{row("user_id", "1", "Name", "ann", "user_mail", "a@x", "created", "now")}

	in := New(rows, 0)
	in.SetCursor(2)
	in.SetFilter("USER")

	if got := names(in.Window(0, 10)); !reflect.DeepEqual(got, []string{"user_id", "user_mail"}) {
		t.Errorf("filtered: %v", got)
	}

	if field, _ := in.Current(); field.Name != "user_mail" {
		t.Errorf("the cursor stays on its field when it is shown: %+v", field)
	}

	in.SetFilter("zzz")

	if _, ok := in.Current(); ok || in.Len() != 0 || in.Total() != 4 {
		t.Errorf("nothing matches: ok=%v len=%d total=%d", ok, in.Len(), in.Total())
	}

	if got := in.Window(0, 10); got != nil {
		t.Errorf("nothing to show: %v", got)
	}

	in.SetFilter("")

	if in.Len() != 4 {
		t.Errorf("an empty filter shows all: %d", in.Len())
	}

	// the filter stays when the row changes
	two := Rows{row("a", "1", "b", "2"), row("a", "3", "b", "4")}
	in = New(two, 0)
	in.SetFilter("b")
	in.Step(1)

	if field, _ := in.Current(); field.Text != "4" || in.Len() != 1 {
		t.Errorf("the filter holds for the next row: %+v", field)
	}
}

func TestInspectorFilterOnTheName(t *testing.T) {
	// the filter is on the name, not on the value or the type
	rows := Rows{{{Name: "a", Text: "needle"}, {Name: "needle", Text: "x"}}}

	in := New(rows, 0)
	in.SetFilter("needle")

	if got := names(in.Window(0, 5)); !reflect.DeepEqual(got, []string{"needle"}) {
		t.Errorf("%v", got)
	}
}

func TestInspectorEmptySource(t *testing.T) {
	in := New(Rows{}, 0)

	if _, ok := in.Current(); ok || in.Len() != 0 || in.Rows() != 0 {
		t.Errorf("nothing to inspect")
	}

	in.Move(3)
	in.SetFilter("x")
	in.Step(1)

	if in.Row() != 0 {
		t.Errorf("row %d", in.Row())
	}

	// a row that is not there is the nearest one
	in = New(Rows{row("a", "1")}, 99)
	if in.Row() != 0 {
		t.Errorf("row %d", in.Row())
	}
}

func TestInspectorWindowAndFollow(t *testing.T) {
	fields := make([]Field, 1000)
	for i := range fields {
		fields[i] = Field{Name: fmt.Sprintf("c%d", i)}
	}

	in := New(Rows{fields}, 0)

	got := in.Window(10, 3)
	if len(got) != 3 || got[0].Position != 10 || got[0].Field.Name != "c10" || got[2].Field.Name != "c12" {
		t.Errorf("window: %+v", got)
	}

	if got := in.Window(998, 10); len(got) != 2 {
		t.Errorf("a window at the end is short: %d", len(got))
	}

	if in.Window(5, 0) != nil || in.Window(2000, 5) != nil {
		t.Errorf("no height or beyond the end is nothing")
	}

	if got := in.Window(-5, 2); len(got) != 2 || got[0].Position != 0 {
		t.Errorf("a negative offset is the start: %+v", got)
	}

	// scrolling only when the cursor leaves the window
	in.SetCursor(5)

	if got := in.Follow(0, 10); got != 0 {
		t.Errorf("the cursor is shown: offset %d", got)
	}

	in.SetCursor(10)

	if got := in.Follow(0, 10); got != 1 {
		t.Errorf("one line down: offset %d", got)
	}

	in.SetCursor(2)

	if got := in.Follow(50, 10); got != 2 {
		t.Errorf("up to the cursor: offset %d", got)
	}

	in.SetCursor(999)

	if got := in.Follow(0, 10); got != 990 {
		t.Errorf("the last window: offset %d", got)
	}

	if got := in.Follow(5, 0); got != 0 {
		t.Errorf("no height: %d", got)
	}
}

func TestInspectorMoveStopsAtTheEnds(t *testing.T) {
	in := New(Rows{row("a", "1", "b", "2")}, 0)

	in.Move(-3)

	if in.Cursor() != 0 {
		t.Errorf("cursor %d", in.Cursor())
	}

	in.Move(10)

	if in.Cursor() != 1 {
		t.Errorf("cursor %d", in.Cursor())
	}
}

type countingSource struct {
	rows  Rows
	reads int
}

func (c *countingSource) Len() int { return c.rows.Len() }

func (c *countingSource) Row(i int) []Field {
	c.reads++

	return c.rows.Row(i)
}

func TestInspectorReadsOneRowAtATime(t *testing.T) {
	source := &countingSource{rows: make(Rows, 100000)}
	for i := range source.rows {
		source.rows[i] = row("a", "1")
	}

	in := New(source, 50000)
	in.Step(1)
	in.Step(1)
	in.SetFilter("a")
	in.Move(1)

	if source.reads != 3 {
		t.Errorf("a result of a hundred thousand rows was read %d times; one for each row that was shown", source.reads)
	}
}
