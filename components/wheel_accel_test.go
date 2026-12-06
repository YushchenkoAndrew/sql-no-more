package components

import (
	"testing"
	"time"
)

func ticks(w *wheelAccel, dir, count int, gap time.Duration, now *time.Time, p wheelProfile) []int {
	var got []int

	for i := 0; i < count; i++ {
		*now = now.Add(gap)
		got = append(got, w.step(dir, *now, p))
	}

	return got
}

func sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}

	return total
}

func TestWheelFirstTickAlwaysMoves(t *testing.T) {
	var w wheelAccel

	now := time.Now()

	if got := w.step(1, now, sidewaysProfile); got != 1 {
		t.Errorf("first tick moved %d", got)
	}
}

func TestWheelSidewaysStartsSlowAndSpeedsUp(t *testing.T) {
	var w wheelAccel

	now := time.Now()
	swipe := ticks(&w, 1, 90, 10*time.Millisecond, &now, sidewaysProfile)

	early, late := sum(swipe[1:31]), sum(swipe[60:90])

	// The start is a character or two a tick, the end more than five.
	if early < 40 || early > 110 {
		t.Errorf("slow part moved %d characters in 30 ticks", early)
	}

	if late < 150 || late <= early {
		t.Errorf("the swipe did not speed up: %d then %d", early, late)
	}
}

func TestWheelVerticalNotchesMoveOneRow(t *testing.T) {
	var w wheelAccel

	now := time.Now()

	// One notch now and then, a pause between them, is one row each.
	for i := 0; i < 5; i++ {
		now = now.Add(400 * time.Millisecond)

		if got := w.step(1, now, verticalProfile); got != 1 {
			t.Fatalf("notch %d moved %d rows", i, got)
		}
	}
}

func TestWheelVerticalLongSpinGoesFaster(t *testing.T) {
	var w wheelAccel

	now := time.Now()
	spin := ticks(&w, -1, 40, 15*time.Millisecond, &now, verticalProfile)

	if spin[len(spin)-1] < 3 {
		t.Errorf("a long spin still moves %d rows a tick", spin[len(spin)-1])
	}

	for _, v := range spin {
		if v > 5 {
			t.Fatalf("a tick moved %d rows, over the top speed", v)
		}
	}
}

func TestWheelOtherWayOrPauseStartsAgain(t *testing.T) {
	var w wheelAccel

	now := time.Now()
	ticks(&w, 1, 40, 10*time.Millisecond, &now, verticalProfile)

	now = now.Add(10 * time.Millisecond)
	if got := w.step(-1, now, verticalProfile); got != 1 {
		t.Errorf("the other way moved %d", got)
	}

	if next := w.step(-1, now.Add(10*time.Millisecond), verticalProfile); next != 1 {
		t.Errorf("the second tick of a new swipe moved %d, want the slow speed of 1", next)
	}

	ticks(&w, -1, 40, 10*time.Millisecond, &now, verticalProfile)
	now = now.Add(verticalProfile.idle + time.Millisecond)

	if got := w.step(-1, now, verticalProfile); got != 1 {
		t.Errorf("after a pause moved %d", got)
	}
}

func TestCapCellWidth(t *testing.T) {
	for configured, want := range map[int]int{-5: 0, 0: 0, 3: minCellWidth, 6: 6, 32: 32} {
		if got := capCellWidth(configured); got != want {
			t.Errorf("capCellWidth(%d) = %d, want %d", configured, got, want)
		}
	}
}
