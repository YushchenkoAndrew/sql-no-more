package components

import (
	"math"
	"sync"
	"time"

	"github.com/jorgerojas26/lazysql/app"
)

// glideFrame is the time between two steps of a glide: about 60 in a second.
const glideFrame = 16 * time.Millisecond

// glide spreads a scroll over the frames. A touchpad sends its ticks in bursts
// with gaps between them, and moving the view for every tick as it comes shows
// as jerks. The ticks are added up instead, and every frame the view moves a
// share of what is left to go: fast at first, then slower as it arrives, so a
// swipe ends smoothly and the speed of the view does not follow the jitter of
// the ticks.
//
// The share that moves in a frame follows the time since the last one, not the
// number of frames: a frame of a big window takes longer to draw, and the view
// then moves further in it, so it keeps its speed and only gets less fine.
type glide struct {
	mu      sync.Mutex
	pending int
	running bool
	limit   int           // the most that can wait to be moved, so a swipe does not run on
	tau     time.Duration // the time in which the view covers about two thirds of what is left
}

// add puts delta to the amount that is left to move. It reports whether the
// caller has to run the glide: false when one is already running.
func (g *glide) add(delta int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.pending = min(max(g.pending+delta, -g.limit), g.limit)

	if g.running || g.pending == 0 {
		return false
	}

	g.running = true

	return true
}

// take is the move for a frame that comes elapsed after the last one, and
// whether more is left after it. When nothing is left the glide is over and the
// next add starts a new one.
func (g *glide) take(elapsed time.Duration) (n int, more bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.pending == 0 {
		g.running = false

		return 0, false
	}

	share := 1 - math.Exp(-float64(max(elapsed, 0))/float64(max(g.tau, time.Millisecond)))
	size := min(max(int(math.Ceil(float64(abs(g.pending))*share)), 1), abs(g.pending))

	n = size
	if g.pending < 0 {
		n = -size
	}

	g.pending -= n

	if g.pending == 0 {
		g.running = false

		return n, false
	}

	return n, true
}

// run moves the view for the first frame now, which has to be on the loop of
// the application, and for the next ones every glideFrame, until it arrives.
func (g *glide) run(move func(n int)) {
	n, more := g.take(glideFrame)
	if n != 0 {
		move(n)
	}

	if !more {
		return
	}

	go func() {
		last := time.Now()

		for more {
			time.Sleep(glideFrame)

			app.App.QueueUpdateDraw(func() {
				var n int

				now := time.Now()
				n, more = g.take(now.Sub(last))
				last = now

				if n != 0 {
					move(n)
				}
			})
		}
	}()
}

func abs(n int) int {
	if n < 0 {
		return -n
	}

	return n
}
