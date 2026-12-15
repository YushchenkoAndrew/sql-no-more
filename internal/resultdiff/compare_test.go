package resultdiff

import (
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

func snap(t *testing.T, records ...[]string) Snapshot {
	t.Helper()

	s, err := NewSnapshot("q", records, nil, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func rows(r ...string) []string { return r }

func TestCompareWithAPrimaryKey(t *testing.T) {
	before := snap(t,
		rows("id", "name", "age"),
		rows("1", "ann", "30"),
		rows("2", "bob", "40"),
		rows("3", "cy", "50"),
		rows("4", "di", "60"),
	)
	after := [][]string{
		rows("id", "name", "age"),
		rows("1", "ann", "30"),
		rows("2", "bobby", "41"),
		rows("4", "di", "60"),
		rows("5", "ed", "70"),
	}

	d, err := Compare(before, after, Options{Prefer: []string{"id"}})
	if err != nil {
		t.Fatal(err)
	}

	if d.Source != KeyPrimary || !reflect.DeepEqual(d.KeyColumns, []string{"id"}) {
		t.Fatalf("key = %v %v", d.Source, d.KeyColumns)
	}
	if d.Unchanged != 2 || len(d.Added) != 1 || len(d.Removed) != 1 || len(d.Modified) != 1 {
		t.Fatalf("diff = %s", d.Summary())
	}
	if d.Added[0].Key[0] != "5" || d.Removed[0].Key[0] != "3" {
		t.Fatalf("added %v removed %v", d.Added[0].Key, d.Removed[0].Key)
	}
	m := d.Modified[0]
	if m.Key[0] != "2" || !reflect.DeepEqual(m.Cols, []int{1, 2}) || m.Ambiguous {
		t.Fatalf("modified = %+v", m)
	}
	if d.BeforeRows[m.Before][1] != "bob" || d.AfterRows[m.After][1] != "bobby" {
		t.Fatal("the rows the change points to are not the rows")
	}
	if d.Same() {
		t.Fatal("it is not the same")
	}
	if d.Summary() != "+1 added · -1 removed · ~1 modified · 2 same" {
		t.Fatalf("summary = %q", d.Summary())
	}
}

func TestCompareASameResultIsTheSame(t *testing.T) {
	records := [][]string{rows("id", "v"), rows("1", "a"), rows("2", "b")}
	d, err := Compare(snap(t, records...), records, Options{Prefer: []string{"id"}})
	if err != nil || !d.Same() || d.Unchanged != 2 {
		t.Fatalf("diff = %+v, %v", d, err)
	}

	// Also without a key.
	d, err = Compare(snap(t, records...), records, Options{})
	if err != nil || !d.Same() || d.Unchanged != 2 {
		t.Fatalf("no key: diff = %+v, %v", d, err)
	}
}

func TestNullAndEmptyAreNotTheSame(t *testing.T) {
	before := snap(t, rows("id", "v"), rows("1", cellmark.Null), rows("2", ""))
	after := [][]string{rows("id", "v"), rows("1", ""), rows("2", cellmark.Null)}

	d, err := Compare(before, after, Options{Key: []string{"id"}})
	if err != nil || len(d.Modified) != 2 {
		t.Fatalf("diff = %s, %v", d.Summary(), err)
	}
}

func TestWithoutAKeyAChangedRowIsRemovedAndAdded(t *testing.T) {
	before := snap(t, rows("a", "b"), rows("1", "x"), rows("2", "y"), rows("2", "y"))
	after := [][]string{rows("a", "b"), rows("1", "x"), rows("2", "z"), rows("2", "y")}

	d, err := Compare(before, after, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != KeyNone || len(d.KeyColumns) != 0 {
		t.Fatalf("source = %v", d.Source)
	}
	// One of the two equal rows is still there; the other became a different row.
	if d.Unchanged != 2 || len(d.Removed) != 1 || len(d.Added) != 1 || len(d.Modified) != 0 {
		t.Fatalf("diff = %s", d.Summary())
	}
	if d.Added[0].Ambiguous || d.Removed[0].Ambiguous {
		t.Fatal("without a key nothing is uncertain: it is all rows")
	}
	if d.AfterRows[d.Added[0].After][1] != "z" || d.BeforeRows[d.Removed[0].Before][1] != "y" {
		t.Fatalf("added %v removed %v", d.Added, d.Removed)
	}
}

func TestTheKeyThatWasChosenWinsAndAnIncompletePrimaryKeyIsNotUsed(t *testing.T) {
	before := snap(t, rows("id", "email", "v"), rows("1", "a@x", "p"), rows("2", "b@x", "q"))
	after := [][]string{rows("id", "email", "v"), rows("9", "a@x", "p2"), rows("2", "b@x", "q")}

	d, err := Compare(before, after, Options{Key: []string{"email"}, Prefer: []string{"id"}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != KeyChosen || len(d.Modified) != 1 || d.Modified[0].Key[0] != "a@x" || !reflect.DeepEqual(d.Modified[0].Cols, []int{0, 2}) {
		t.Fatalf("diff = %s, %+v", d.Summary(), d.Modified)
	}

	d, err = Compare(before, after, Options{Prefer: []string{"id", "tenant"}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != KeyNone {
		t.Fatalf("a primary key with a column that is not there must not be used: %v", d.Source)
	}

}

func TestAKeyColumnThatIsNotInBothResultsIsAnError(t *testing.T) {
	before := snap(t, rows("id", "old"), rows("1", "x"))
	after := [][]string{rows("id", "new"), rows("1", "x")}

	for _, tt := range []struct{ col, in string }{
		{"old", "new result"},
		{"new", "snapshot"},
		{"nope", "snapshot or the result"},
	} {
		_, err := Compare(before, after, Options{Key: []string{tt.col}})
		var km *KeyMissingError
		if !errors.As(err, &km) || km.Column != tt.col || km.In != tt.in {
			t.Fatalf("%s: err = %v", tt.col, err)
		}
		if !strings.Contains(err.Error(), tt.col) {
			t.Fatalf("the message does not name the column: %v", err)
		}
	}
}

func TestDuplicateKeysAreSaidAndTheirRowsAreMatchedByWhatTheyHold(t *testing.T) {
	before := snap(t,
		rows("k", "v"),
		rows("1", "a"), rows("1", "a"), rows("1", "b"), // key 1 three times
		rows("2", "x"),
		rows("3", "gone"), rows("3", "gone2"), // duplicated and gone
	)
	after := [][]string{
		rows("k", "v"),
		rows("1", "a"), rows("1", "c"), // key 1 twice: a stays, b is gone, a goes, c comes
		rows("2", "y"),
		rows("4", "n"), rows("4", "n2"), // new and duplicated
	}

	d, err := Compare(before, after, Options{Key: []string{"k"}})
	if err != nil {
		t.Fatal(err)
	}

	if len(d.Duplicates) != 3 {
		t.Fatalf("duplicates = %+v", d.Duplicates)
	}
	want := map[string][2]int{"1": {3, 2}, "3": {2, 0}, "4": {0, 2}}
	for _, dup := range d.Duplicates {
		if w, ok := want[dup.Key[0]]; !ok || w != [2]int{dup.Before, dup.After} {
			t.Fatalf("duplicate %+v", dup)
		}
	}

	// Key 2 is clean and was modified.
	if len(d.Modified) != 1 || d.Modified[0].Key[0] != "2" || d.Modified[0].Ambiguous {
		t.Fatalf("modified = %+v", d.Modified)
	}
	// Key 1: one "a" cancels; "a" and "b" are removed, "c" is added: all uncertain.
	ambiguous := func(list []Change) (n int) {
		for _, c := range list {
			if c.Ambiguous {
				n++
			}
		}

		return n
	}
	if d.Unchanged != 1 {
		t.Fatalf("unchanged = %d", d.Unchanged)
	}
	if len(d.Removed) != 4 || ambiguous(d.Removed) != 4 { // a, b of key 1; both of key 3
		t.Fatalf("removed = %+v", d.Removed)
	}
	if len(d.Added) != 3 || ambiguous(d.Added) != 3 { // c of key 1; both of key 4
		t.Fatalf("added = %+v", d.Added)
	}
}

func TestRowsWithANullKeyAreComparedAsWholeRows(t *testing.T) {
	before := snap(t, rows("id", "v"), rows(cellmark.Null, "a"), rows(cellmark.Null, "b"), rows("1", "x"))
	after := [][]string{rows("id", "v"), rows(cellmark.Null, "a"), rows(cellmark.Null, "c"), rows("1", "y")}

	d, err := Compare(before, after, Options{Key: []string{"id"}})
	if err != nil {
		t.Fatal(err)
	}
	if d.NullKeys.Before != 2 || d.NullKeys.After != 2 {
		t.Fatalf("null keys = %+v", d.NullKeys)
	}
	if len(d.Modified) != 1 || d.Unchanged != 1 || len(d.Removed) != 1 || len(d.Added) != 1 {
		t.Fatalf("diff = %s", d.Summary())
	}
}

func TestColumnsThatAreOnlyInOneResult(t *testing.T) {
	before := snap(t, rows("id", "a", "gone"), rows("1", "x", "g"))
	after := [][]string{rows("id", "a", "fresh"), rows("1", "y", "f")}

	d, err := Compare(before, after, Options{Prefer: []string{"id"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.ColumnsAdded, []string{"fresh"}) || !reflect.DeepEqual(d.ColumnsRemoved, []string{"gone"}) {
		t.Fatalf("columns +%v -%v", d.ColumnsAdded, d.ColumnsRemoved)
	}
	if !reflect.DeepEqual(d.Columns, []string{"id", "a"}) || len(d.Modified) != 1 || !reflect.DeepEqual(d.Modified[0].Cols, []int{1}) {
		t.Fatalf("diff = %+v", d)
	}
	if d.Same() {
		t.Fatal("a column that came or went is a difference")
	}

	same := snap(t, rows("id", "gone"), rows("1", "g"))
	d, _ = Compare(same, [][]string{rows("id", "fresh"), rows("1", "g")}, Options{})
	if d.Same() {
		t.Fatal("columns that differ are not the same, even when the rows agree")
	}

	if _, err := Compare(snap(t, rows("a"), rows("1")), [][]string{rows("b"), rows("1")}, Options{}); !errors.Is(err, ErrNoCommon) {
		t.Fatalf("err = %v", err)
	}
}

func TestColumnsWithTheSameNameAreMatchedByOrder(t *testing.T) {
	before := snap(t, rows("id", "id", "v"), rows("1", "10", "a"))
	after := [][]string{rows("id", "id", "v"), rows("1", "11", "a")}

	d, err := Compare(before, after, Options{Key: []string{"v"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Modified) != 1 || !reflect.DeepEqual(d.Modified[0].Cols, []int{1}) {
		t.Fatalf("modified = %+v", d.Modified)
	}
}

func TestAKeyOfSeveralColumnsCannotCollide(t *testing.T) {
	before := snap(t, rows("a", "b", "v"), rows("ab", "c", "1"), rows("a", "bc", "2"))
	after := [][]string{rows("a", "b", "v"), rows("ab", "c", "1"), rows("a", "bc", "2")}

	d, err := Compare(before, after, Options{Key: []string{"a", "b"}})
	if err != nil || !d.Same() || len(d.Duplicates) != 0 {
		t.Fatalf("diff = %s %+v, %v", d.Summary(), d.Duplicates, err)
	}
}

func TestShortRowsAreSafe(t *testing.T) {
	before := snap(t, rows("a", "b", "c"), rows("1"), rows("2", "x"))
	after := [][]string{rows("a", "b", "c"), rows("1", "y", "z"), rows("2")}

	d, err := Compare(before, after, Options{Key: []string{"a"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Modified) != 2 {
		t.Fatalf("diff = %s", d.Summary())
	}

	if _, err := Compare(before, after, Options{Key: []string{"c"}}); err != nil {
		t.Fatal(err)
	}
}

func TestTooManyRows(t *testing.T) {
	before := snap(t, rows("a"), rows("1"), rows("2"))
	_, err := Compare(before, [][]string{rows("a"), rows("1"), rows("3")}, Options{MaxRows: 3})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
	if _, err := Compare(before, [][]string{rows("a"), rows("1"), rows("3")}, Options{MaxRows: 4}); err != nil {
		t.Fatal(err)
	}
	if _, err := Compare(before, nil, Options{}); !errors.Is(err, ErrNoColumns) {
		t.Fatalf("err = %v", err)
	}
}

// Whatever the two results are, the diff turns the snapshot into the result.
func TestApplyingTheDiffToTheSnapshotGivesTheResult(t *testing.T) {
	r := rand.New(rand.NewSource(11))

	for run := 0; run < 300; run++ {
		makeRows := func(n int) [][]string {
			ids := r.Perm(30)[:n]
			out := [][]string{rows("id", "a", "b")}
			for _, id := range ids {
				out = append(out, rows(fmt.Sprint(id), fmt.Sprint(r.Intn(3)), fmt.Sprint(r.Intn(3))))
			}

			return out
		}

		beforeRows, afterRows := makeRows(r.Intn(20)), makeRows(r.Intn(20))
		before := snap(t, beforeRows...)

		d, err := Compare(before, afterRows, Options{Prefer: []string{"id"}})
		if err != nil {
			t.Fatal(err)
		}

		if got := d.Unchanged + len(d.Modified) + len(d.Removed); got != len(beforeRows)-1 {
			t.Fatalf("run %d: %d of the snapshot are accounted for, there were %d", run, got, len(beforeRows)-1)
		}
		if got := d.Unchanged + len(d.Modified) + len(d.Added); got != len(afterRows)-1 {
			t.Fatalf("run %d: %d of the result are accounted for, there were %d", run, got, len(afterRows)-1)
		}

		have := map[string]string{}
		for _, row := range beforeRows[1:] {
			have[row[0]] = strings.Join(row, ",")
		}
		for _, c := range d.Removed {
			delete(have, c.Key[0])
		}
		for _, c := range d.Modified {
			have[c.Key[0]] = strings.Join(d.AfterRows[c.After], ",")
		}
		for _, c := range d.Added {
			have[c.Key[0]] = strings.Join(d.AfterRows[c.After], ",")
		}

		var got, want []string
		for _, v := range have {
			got = append(got, v)
		}
		for _, row := range afterRows[1:] {
			want = append(want, strings.Join(row, ","))
		}
		sort.Strings(got)
		sort.Strings(want)

		if !reflect.DeepEqual(got, want) {
			t.Fatalf("run %d: applying the diff gave %v, want %v", run, got, want)
		}

		// Always the same answer.
		again, _ := Compare(before, afterRows, Options{Prefer: []string{"id"}})
		if !reflect.DeepEqual(d, again) {
			t.Fatalf("run %d: two comparisons differ", run)
		}
	}
}

func TestAKeyOfTwoColumns(t *testing.T) {
	before := snap(t, rows("a", "b", "v"), rows("1", "x", "p"), rows("1", "y", "q"))
	after := [][]string{rows("a", "b", "v"), rows("1", "x", "p"), rows("1", "y", "Q")}

	d, err := Compare(before, after, Options{Key: []string{"a", "b", "a"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(d.KeyColumns, []string{"a", "b"}) || d.Unchanged != 1 || len(d.Modified) != 1 || !reflect.DeepEqual(d.Modified[0].Key, []string{"1", "y"}) {
		t.Fatalf("diff = %s key %v modified %+v", d.Summary(), d.KeyColumns, d.Modified)
	}
}
