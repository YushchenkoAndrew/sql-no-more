package components

import (
	"testing"
	"time"
)

func newTestGlide(limit int) *glide {
	return &glide{limit: limit, tau: 60 * time.Millisecond}
}

func drain(g *glide, frame time.Duration) (total, frames int) {
	for more := true; more; frames++ {
		var n int

		n, more = g.take(frame)
		total += n
	}

	return total, frames
}

func TestGlideSpreadsWhatIsAdded(t *testing.T) {
	g := newTestGlide(100)

	if !g.add(20) {
		t.Fatal("the first add has to start the glide")
	}

	if g.add(5) {
		t.Fatal("an add while the glide runs must not start another")
	}

	previous := 1 << 30
	total := 0
	frames := 0

	for more := true; more; frames++ {
		var n int

		n, more = g.take(16 * time.Millisecond)
		total += n

		if n > previous {
			t.Fatalf("the step grew from %d to %d", previous, n)
		}

		previous = n
	}

	if total != 25 {
		t.Fatalf("moved %d rows, expected 25", total)
	}

	if frames < 3 {
		t.Fatalf("all of it moved in %d frames, expected it to spread", frames)
	}

	if !g.add(-3) {
		t.Fatal("a glide that has ended starts again")
	}

	if n, more := g.take(16 * time.Millisecond); n != -1 || !more {
		t.Fatalf("got %d, %v", n, more)
	}
}

func TestGlideKeepsWithinLimit(t *testing.T) {
	g := newTestGlide(10)
	g.add(500)

	if total, _ := drain(g, 16*time.Millisecond); total != 10 {
		t.Fatalf("moved %d, expected the limit 10", total)
	}
}

func TestGlideKeepsItsSpeedWhenFramesAreSlow(t *testing.T) {
	fast, slow := newTestGlide(100), newTestGlide(100)
	fast.add(60)
	slow.add(60)

	// The same time passes: 480 ms in frames of 16 ms and in frames of 48 ms.
	var fastMoved, slowMoved int

	for range 30 {
		n, _ := fast.take(16 * time.Millisecond)
		fastMoved += n
	}

	for range 10 {
		n, _ := slow.take(48 * time.Millisecond)
		slowMoved += n
	}

	if diff := fastMoved - slowMoved; diff < -6 || diff > 6 {
		t.Fatalf("in the same time %d rows moved in fast frames and %d in slow ones", fastMoved, slowMoved)
	}

	// and the slow one does it in fewer frames.
	_, fastFrames := drain(newTestGlide(100).addTo(60), 16*time.Millisecond)
	_, slowFrames := drain(newTestGlide(100).addTo(60), 48*time.Millisecond)

	if slowFrames >= fastFrames {
		t.Fatalf("slow frames %d, fast frames %d", slowFrames, fastFrames)
	}
}

func (g *glide) addTo(n int) *glide {
	g.add(n)

	return g
}
