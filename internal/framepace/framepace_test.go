package framepace

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

type clock struct {
	now   time.Time
	timer func()
	delay time.Duration
	sets  int
}

func newTestPacer(redraws *int) (*Pacer, *clock) {
	c := &clock{now: time.Unix(1000, 0)}
	p := New(func() { *redraws++ })
	p.now = func() time.Time { return c.now }
	p.later = func(d time.Duration, f func()) {
		c.timer, c.delay = f, d
		c.sets++
	}

	return p, c
}

func TestFramesFarApartAreNeverHeld(t *testing.T) {
	redraws := 0
	p, c := newTestPacer(&redraws)

	for i := 0; i < 5; i++ {
		if p.Hold() {
			t.Fatalf("frame %d was held though the last one ended long ago", i)
		}

		p.Ended()
		c.now = c.now.Add(Gap)
	}

	if c.sets != 0 {
		t.Fatal("a timer was set without a frame being held")
	}
}

func TestFramesRightAfterAFrameAreHeldAndOneFollows(t *testing.T) {
	redraws := 0
	p, c := newTestPacer(&redraws)

	if p.Hold() {
		t.Fatal("first frame held")
	}

	p.Ended()

	// Events that were waiting while the frame was drawn come one after the
	// other, and so do their frames.
	for i := 0; i < 10; i++ {
		c.now = c.now.Add(time.Millisecond)

		if !p.Hold() {
			t.Fatalf("frame %d inside the gap was drawn", i)
		}
	}

	if c.sets != 1 {
		t.Fatalf("expected one timer for all the held frames, got %d", c.sets)
	}

	if c.delay <= 0 || c.delay > Gap {
		t.Fatalf("the timer waits %v, expected up to %v", c.delay, Gap)
	}

	// The timer fires: a frame is asked for, and it is drawn.
	c.now = c.now.Add(c.delay)
	c.timer()

	if redraws != 1 {
		t.Fatalf("expected one frame to be asked for, got %d", redraws)
	}

	if p.Hold() {
		t.Fatal("the frame after the gap was held")
	}

	p.Ended()

	// The frame is spent: the next one is held again if it comes too soon.
	c.now = c.now.Add(time.Millisecond)

	if !p.Hold() {
		t.Fatal("a frame right after the due one was drawn")
	}
}

func TestFrameAfterTheGapIsDrawnEvenIfTheTimerIsLate(t *testing.T) {
	redraws := 0
	p, c := newTestPacer(&redraws)

	p.Hold()
	p.Ended()

	c.now = c.now.Add(Gap + time.Millisecond)

	if p.Hold() {
		t.Fatal("a frame after the gap was held")
	}
}

func TestScreenLeavesAHeldFrameAlone(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()

	redraws := 0
	p, c := newTestPacer(&redraws)
	screen := NewScreen(sim, p)

	observed := 0
	screen.Observe = func(_, _ time.Duration) { observed++ }

	box := tview.NewBox()
	root := Root{Primitive: box}

	draws := 0
	box.SetDrawFunc(func(_ tcell.Screen, x, y, w, h int) (int, int, int, int) {
		draws++

		return x, y, w, h
	})

	frame := func() {
		screen.Clear()
		root.Draw(screen)
		screen.Show()
	}

	frame() // drawn
	c.now = c.now.Add(time.Millisecond)
	frame() // held

	if draws != 1 || observed != 1 {
		t.Fatalf("expected the held frame not to draw or be observed, drew %d, observed %d", draws, observed)
	}

	if screen.Held() {
		t.Fatal("Show did not end the held frame")
	}

	c.now = c.now.Add(Gap)
	c.timer()
	frame()

	if draws != 2 || observed != 2 {
		t.Fatalf("expected the frame after the gap to draw, drew %d, observed %d", draws, observed)
	}
}
