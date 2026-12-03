package components

import (
	"reflect"
	"testing"
)

func TestSortRowsByColumn(t *testing.T) {
	rows := [][]string{{"id", "name"}, {"10", "b"}, {"9", "c"}, {"100", "a"}}

	got := sortRowsByColumn(rows, 0, false)
	want := [][]string{{"id", "name"}, {"9", "c"}, {"10", "b"}, {"100", "a"}}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("ascending numbers: %v", got)
	}

	got = sortRowsByColumn(rows, 1, true)
	want = [][]string{{"id", "name"}, {"9", "c"}, {"10", "b"}, {"100", "a"}}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("descending text: %v", got)
	}

	if rows[1][0] != "10" {
		t.Error("the rows that were given were changed")
	}
}

func TestSortRowsByColumnKeepsOrderOfEqualValues(t *testing.T) {
	rows := [][]string{{"k", "n"}, {"a", "1"}, {"a", "2"}, {"a", "3"}}

	for _, descending := range []bool{false, true} {
		got := sortRowsByColumn(rows, 0, descending)
		if !reflect.DeepEqual(got, rows) {
			t.Errorf("descending=%v: %v", descending, got)
		}
	}
}

func TestSortRowsByColumnLeavesShortInputAlone(t *testing.T) {
	rows := [][]string{{"id"}, {"1"}}
	if got := sortRowsByColumn(rows, 0, true); !reflect.DeepEqual(got, rows) {
		t.Errorf("%v", got)
	}
}
