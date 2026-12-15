package resultdiff

import (
	"strings"
	"testing"
)

func TestEntriesRowsAndText(t *testing.T) {
	before := snap(t, rows("id", "name", "age"),
		rows("1", "ann", "30"), rows("2", "bob", "40"), rows("3", "cy", "50"))
	after := [][]string{rows("age", "id", "name", "extra"),
		rows("31", "1", "ann", "x"), rows("50", "3", "cy", "x"), rows("20", "4", "dee", "x")}

	d, err := Compare(before, after, Options{Key: []string{"id"}})
	if err != nil {
		t.Fatal(err)
	}

	entries := d.Entries()
	if len(entries) != 3 || entries[0].Kind != Modified || entries[1].Kind != Added || entries[2].Kind != Removed {
		t.Fatalf("entries = %+v", entries)
	}

	// The columns are those of the new result, without the one only it has.
	if got := strings.Join(d.Row(entries[0]), ","); got != "31,1,ann" {
		t.Fatalf("modified row = %s", got)
	}
	if got := strings.Join(d.Old(entries[0]), ","); got != "30,1,ann" {
		t.Fatalf("old row = %s", got)
	}
	if got := strings.Join(d.Row(entries[2]), ","); got != "40,2,bob" {
		t.Fatalf("removed row = %s", got)
	}
	if d.Old(entries[1]) != nil {
		t.Fatal("an added row has no old row")
	}

	text := d.Text(func(c string) string { return c + "!" })
	for _, want := range []string{
		"+1 added · -1 removed · ~1 modified",
		"matched by id (chosen key)",
		"columns only in the new result: extra",
		"~ 31! (was 30!)\t1!\tann!",
		"+ 20!\t4!\tdee!",
		"- 40!\t2!\tbob!",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestKindMarks(t *testing.T) {
	if Added.Mark() != "+" || Removed.Mark() != "-" || Modified.Mark() != "~" {
		t.Fatal("marks")
	}
}
