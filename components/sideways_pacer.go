package components

import "time"

const (
	// sidewaysEvents is how many ticks of the wheel to the side it takes to
	// move the results by one column. A touchpad sends a tick for every few
	// pixels of a swipe, and a column is much wider than that.
	sidewaysEvents = 3
	// sidewaysIdle is the pause after which a new swipe starts.
	sidewaysIdle = 250 * time.Millisecond
)

// sidewaysPacer lets one tick in a few through. The first tick of a swipe
// always moves, so a single turn of a mouse wheel is never lost.
type sidewaysPacer struct {
	count int
	right bool
	last  time.Time
}

func (p *sidewaysPacer) allow(right bool, now time.Time) bool {
	if p.count == 0 || right != p.right || now.Sub(p.last) > sidewaysIdle {
		p.count = 0
	}

	p.right, p.last = right, now
	move := p.count%sidewaysEvents == 0
	p.count++

	return move
}
