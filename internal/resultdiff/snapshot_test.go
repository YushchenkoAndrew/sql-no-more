package resultdiff

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func records(n, width int) [][]string {
	out := [][]string{{"id", "text"}}
	for i := 0; i < n; i++ {
		out = append(out, []string{fmt.Sprint(i), strings.Repeat("x", width)})
	}

	return out
}

func TestNewSnapshotCopiesWhatItIsGiven(t *testing.T) {
	in := [][]string{{"id", "v"}, {"1", "a"}, {"2", "b"}}
	key := []string{"id"}
	s, err := NewSnapshot("select 1", in, key, time.Unix(5, 0))
	if err != nil {
		t.Fatal(err)
	}

	in[0][0], in[1][1], in[2] = "CHANGED", "CHANGED", []string{"9", "9"}
	key[0] = "CHANGED"

	if s.Columns[0] != "id" || s.Rows[0][1] != "a" || s.Rows[1][0] != "2" || s.Key[0] != "id" {
		t.Fatalf("the snapshot changed with what it was made from: %+v", s)
	}
	if len(s.Rows) != 2 || s.Label != "select 1" || !s.Taken.Equal(time.Unix(5, 0)) || s.Bytes <= 0 {
		t.Fatalf("snapshot = %+v", s)
	}

	for _, bad := range [][][]string{nil, {}, {{}}} {
		if _, err := NewSnapshot("", bad, nil, time.Time{}); !errors.Is(err, ErrNoColumns) {
			t.Fatalf("%v: err = %v", bad, err)
		}
	}

	headerOnly, err := NewSnapshot("", [][]string{{"a"}}, nil, time.Time{})
	if err != nil || len(headerOnly.Rows) != 0 {
		t.Fatalf("a result with no rows is a snapshot: %+v %v", headerOnly, err)
	}
}

func TestHistoryKeepsAFewAndDropsTheOldest(t *testing.T) {
	h := NewHistory(Limits{PerTab: 3, Bytes: 1 << 30})

	var ids []int
	for i := 0; i < 5; i++ {
		s, _ := NewSnapshot(fmt.Sprint(i), records(2, 1), nil, time.Unix(int64(i), 0))
		stored, dropped, err := h.Add(s)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, stored.ID)
		if want := map[int]int{3: 1, 4: 1}[i]; dropped != want {
			t.Fatalf("add %d dropped %d, want %d", i, dropped, want)
		}
	}

	if h.Len() != 3 {
		t.Fatalf("len = %d", h.Len())
	}
	list := h.List()
	if list[0].Label != "4" || list[2].Label != "2" {
		t.Fatalf("the newest comes first: %v %v", list[0].Label, list[2].Label)
	}
	if ids[0] != 1 || ids[4] != 5 {
		t.Fatalf("ids = %v: they count up and are not reused", ids)
	}
	if _, ok := h.Get(1); ok {
		t.Fatal("the oldest is gone")
	}
	if s, ok := h.Get(5); !ok || s.Label != "4" {
		t.Fatal("the newest is there")
	}
}

func TestHistoryHoldsToTheMemoryLimit(t *testing.T) {
	small, _ := NewSnapshot("small", records(100, 100), nil, time.Time{})
	h := NewHistory(Limits{PerTab: 100, Bytes: small.Bytes*2 + small.Bytes/2})

	for i := 0; i < 6; i++ {
		s, _ := NewSnapshot(fmt.Sprint(i), records(100, 100), nil, time.Time{})
		if _, _, err := h.Add(s); err != nil {
			t.Fatal(err)
		}
		if h.Bytes() > small.Bytes*2+small.Bytes/2 {
			t.Fatalf("after %d: %d bytes held", i, h.Bytes())
		}
	}
	if h.Len() != 2 {
		t.Fatalf("len = %d", h.Len())
	}
}

func TestASnapshotLargerThanTheAllowanceIsRefusedAndNothingIsDropped(t *testing.T) {
	h := NewHistory(Limits{PerTab: 5, Bytes: 10_000})
	ok, _ := NewSnapshot("ok", records(5, 10), nil, time.Time{})
	if _, _, err := h.Add(ok); err != nil {
		t.Fatal(err)
	}

	big, _ := NewSnapshot("big", records(1000, 100), nil, time.Time{})
	_, dropped, err := h.Add(big)

	var tooLarge *TooLargeError
	if !errors.As(err, &tooLarge) || dropped != 0 || h.Len() != 1 {
		t.Fatalf("err = %v, dropped %d, len %d", err, dropped, h.Len())
	}
	if !strings.Contains(err.Error(), "snapshot_memory_mb") || !strings.Contains(err.Error(), "1000 rows") {
		t.Fatalf("the message does not say what to change: %v", err)
	}
}

func TestHistoryLimitsThatAreNotPositiveAreTheDefault(t *testing.T) {
	got := NewHistory(Limits{PerTab: -1, Bytes: 0}).limits
	if got.PerTab != DefaultPerTab || got.Bytes != DefaultBytes {
		t.Fatalf("limits = %+v", got)
	}
}

func TestHistorySetLimitsDropsWhatNoLongerFits(t *testing.T) {
	h := NewHistory(Limits{PerTab: 5, Bytes: 1 << 30})
	for i := 0; i < 5; i++ {
		s, _ := NewSnapshot(fmt.Sprint(i), records(2, 1), nil, time.Time{})
		_, _, _ = h.Add(s)
	}

	if dropped := h.SetLimits(Limits{PerTab: 5, Bytes: 1 << 30}); dropped != 0 || h.Len() != 5 {
		t.Fatalf("the same limits drop nothing: %d, %d", dropped, h.Len())
	}
	if dropped := h.SetLimits(Limits{PerTab: 2, Bytes: 1 << 30}); dropped != 3 || h.Len() != 2 || h.List()[0].Label != "4" {
		t.Fatalf("dropped %d, len %d", dropped, h.Len())
	}
}

func TestHistoryRemove(t *testing.T) {
	h := NewHistory(Limits{})
	var ids []int
	for i := 0; i < 3; i++ {
		s, _ := NewSnapshot(fmt.Sprint(i), records(3, 5), nil, time.Time{})
		stored, _, _ := h.Add(s)
		ids = append(ids, stored.ID)
	}

	before := h.Bytes()
	if !h.Remove(ids[1]) || h.Remove(ids[1]) || h.Remove(99) {
		t.Fatal("a snapshot is removed once")
	}
	if h.Len() != 2 || h.Bytes() >= before {
		t.Fatalf("len %d bytes %d (was %d)", h.Len(), h.Bytes(), before)
	}
	if list := h.List(); list[0].ID != ids[2] || list[1].ID != ids[0] {
		t.Fatalf("list = %v", list)
	}

	h.Remove(ids[0])
	h.Remove(ids[2])
	if h.Len() != 0 || h.Bytes() != 0 {
		t.Fatalf("len %d bytes %d", h.Len(), h.Bytes())
	}
}

// A long run of adds and removes never leaves the books wrong.
func TestHistoryBooksStayRight(t *testing.T) {
	h := NewHistory(Limits{PerTab: 4, Bytes: 40_000})

	for i := 0; i < 200; i++ {
		s, _ := NewSnapshot("s", records(i%17, i%9+1), nil, time.Time{})
		if stored, _, err := h.Add(s); err == nil && i%5 == 0 {
			h.Remove(stored.ID)
		}

		var sum int64
		for _, s := range h.List() {
			sum += s.Bytes
		}
		if sum != h.Bytes() || h.Len() > 4 || h.Bytes() > 40_000 {
			t.Fatalf("step %d: sum %d, Bytes() %d, len %d", i, sum, h.Bytes(), h.Len())
		}
	}
}
