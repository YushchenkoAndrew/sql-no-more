package objnav

import (
	"reflect"
	"testing"
)

func headings(rows []Row) []string {
	var out []string

	for _, r := range rows {
		if !r.IsItem() {
			out = append(out, r.Heading)
		}
	}

	return out
}

func TestRowsGroupTheIdleListUnderCountedHeadings(t *testing.T) {
	entries := []Entry{
		{Object: table("shop", "public", "carts"), Count: 1, Last: now, Pinned: true},
		{Object: table("shop", "public", "users"), Count: 1, Last: now},
	}

	items := Rank("", schema(), entries, Options{Now: now})
	rows := Rows(items, false)

	want := []string{"Favorites · 1", "Recent · 1", "All objects · 4"}
	if got := headings(rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}

	if rows[0].IsItem() || !rows[1].IsItem() || rows[1].Item.Name != "carts" {
		t.Fatalf("%+v", rows[:3])
	}

	if len(rows) != len(items)+3 {
		t.Fatalf("%d rows for %d items", len(rows), len(items))
	}
}

func TestRowsOfAQueryHaveNoHeadings(t *testing.T) {
	rows := Rows(Rank("us", schema(), nil, Options{Now: now}), true)

	if len(headings(rows)) != 0 || len(rows) == 0 {
		t.Fatalf("%v", rows)
	}

	if len(Rows(nil, false)) != 0 || len(Rows(nil, true)) != 0 {
		t.Fatal("no items, no rows")
	}
}

func TestStepSkipsHeadingsAndStopsAtTheEnds(t *testing.T) {
	rows := []Row{{Heading: "A"}, {Item: Item{Object: table("d", "s", "a")}}, {Item: Item{Object: table("d", "s", "b")}}, {Heading: "B"}, {Item: Item{Object: table("d", "s", "c")}}}

	cases := []struct{ at, steps, want int }{
		{1, 1, 2},
		{2, 1, 4}, // over the heading
		{4, 1, 4}, // the end stays
		{4, -1, 2},
		{2, -1, 1},
		{1, -1, 1},
		{1, 10, 4},
		{4, -10, 1},
		{-1, 1, 1}, // nothing chosen yet: the first
		{-1, 2, 2},
		{0, 1, 1}, // on a heading: the first item
	}

	for _, c := range cases {
		if got := Step(rows, c.at, c.steps); got != c.want {
			t.Errorf("Step(at=%d, %d) = %d, want %d", c.at, c.steps, got, c.want)
		}
	}

	if First(rows) != 1 || Last(rows) != 4 {
		t.Fatal("first and last")
	}

	if Step(nil, 0, 1) != -1 || First(nil) != -1 || Last(nil) != -1 || Step([]Row{{Heading: "x"}}, 0, 1) != -1 {
		t.Fatal("an empty list has nothing to choose")
	}

	if Find(rows, table("d", "s", "c").Key()) != 4 || Find(rows, "nope") != -1 {
		t.Fatal("find")
	}
}
