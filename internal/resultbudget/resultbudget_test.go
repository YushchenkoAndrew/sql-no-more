package resultbudget

import (
	"strings"
	"testing"
)

func TestRowSize(t *testing.T) {
	if got, want := RowSize(nil), int64(rowOverhead); got != want {
		t.Errorf("empty row = %d, want %d", got, want)
	}

	if got, want := RowSize([]string{"abc", ""}), int64(rowOverhead+2*cellOverhead+3); got != want {
		t.Errorf("row = %d, want %d", got, want)
	}
}

func rows(count, size int) [][]string {
	out := make([][]string, count)
	for i := range out {
		out[i] = []string{strings.Repeat("x", size)}
	}

	return out
}

func TestAdmitStopsAtTheLimit(t *testing.T) {
	one := RowSize([]string{strings.Repeat("x", 100)})
	budget := New(one*3 + 1)

	n, exceeded := budget.Admit(rows(5, 100))
	if n != 3 || !exceeded {
		t.Errorf("Admit = (%d, %v), want (3, true)", n, exceeded)
	}

	// Once a row was refused, the ones that come later are refused too, even
	// when they are smaller than the one that did not fit.
	if n, exceeded := budget.Admit(rows(1, 1)); n != 0 || !exceeded {
		t.Errorf("after the limit: (%d, %v), want (0, true)", n, exceeded)
	}
}

func TestAdmitInBatches(t *testing.T) {
	one := RowSize([]string{strings.Repeat("x", 10)})
	budget := New(one * 10)

	total := 0

	for batch := 0; batch < 10; batch++ {
		n, exceeded := budget.Admit(rows(4, 10))
		total += n

		if exceeded {
			break
		}
	}

	if total != 10 {
		t.Errorf("admitted %d rows, want 10", total)
	}

	if budget.Used() <= budget.Limit() {
		t.Errorf("used %d should be marked past the limit %d once a row is refused", budget.Used(), budget.Limit())
	}
}

func TestAdmitTakesTheFirstRowWhateverItsSize(t *testing.T) {
	budget := New(100)

	n, exceeded := budget.Admit(rows(3, 10000))
	if n != 1 || !exceeded {
		t.Errorf("Admit = (%d, %v), want (1, true)", n, exceeded)
	}
}

func TestAdmitExactFit(t *testing.T) {
	one := RowSize([]string{"abcd"})
	budget := New(one * 2)

	n, exceeded := budget.Admit([][]string{{"abcd"}, {"abcd"}})
	if n != 2 || exceeded {
		t.Errorf("Admit = (%d, %v), want (2, false)", n, exceeded)
	}

	if n, exceeded := budget.Admit([][]string{{"a"}}); n != 0 || !exceeded {
		t.Errorf("one more row: (%d, %v), want (0, true)", n, exceeded)
	}
}

func TestNoLimit(t *testing.T) {
	budget := New(0)

	n, exceeded := budget.Admit(rows(1000, 1000))
	if n != 1000 || exceeded {
		t.Errorf("Admit = (%d, %v), want (1000, false)", n, exceeded)
	}

	if budget.Used() == 0 {
		t.Error("the use is counted even with no limit")
	}

	if New(-5).Limit() != 0 {
		t.Error("a negative limit is no limit")
	}
}

func TestNoRows(t *testing.T) {
	budget := New(10)

	if n, exceeded := budget.Admit(nil); n != 0 || exceeded {
		t.Errorf("Admit(nil) = (%d, %v)", n, exceeded)
	}
}
