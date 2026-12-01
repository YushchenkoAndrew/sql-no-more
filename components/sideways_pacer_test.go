package components

import (
	"testing"
	"time"
)

func TestSidewaysPacer(t *testing.T) {
	var pacer sidewaysPacer

	now := time.Now()
	tick := func(right bool) bool {
		now = now.Add(10 * time.Millisecond)
		return pacer.allow(right, now)
	}

	var got []bool
	for i := 0; i < 7; i++ {
		got = append(got, tick(true))
	}

	want := []bool{true, false, false, true, false, false, true}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ticks = %v, want %v", got, want)
		}
	}

	// Another way starts again with a move.
	if !tick(false) || tick(false) {
		t.Error("a swipe the other way must start with a move")
	}

	// So does a pause.
	now = now.Add(sidewaysIdle + time.Millisecond)
	if !pacer.allow(false, now) {
		t.Error("a swipe after a pause must start with a move")
	}
}
