package components

import "time"

// wheelProfile says how a scroll gathers speed: it starts at slow units a tick
// (rows or columns), reaches fast units a tick after ramp ticks in a row, and
// starts over after a pause of idle.
type wheelProfile struct {
	slow, fast float64
	ramp       int
	idle       time.Duration
}

var (
	// The results move sideways by characters. A touchpad sends a tick for every
	// few pixels of a swipe: a character a tick at first, and more the longer
	// the swipe goes.
	sidewaysProfile = wheelProfile{slow: 1, fast: 6, ramp: 40, idle: 250 * time.Millisecond}
	// The rows go one by one for a notch of a wheel, and faster for a long spin.
	verticalProfile = wheelProfile{slow: 1, fast: 5, ramp: 12, idle: 200 * time.Millisecond}
)

// wheelAccel turns ticks of a wheel into a number of rows or columns to move.
// The first tick of a swipe always moves one, so a single turn of a wheel is
// never lost; after that the speed grows with the number of ticks in a row.
type wheelAccel struct {
	last   time.Time
	dir    int
	streak int
	carry  float64
}

// step is how many units to move for a tick in the direction dir (-1 or 1).
func (w *wheelAccel) step(dir int, now time.Time, p wheelProfile) int {
	if w.streak == 0 || dir != w.dir || now.Sub(w.last) > p.idle {
		w.streak, w.carry = 0, 0
	}

	w.dir, w.last = dir, now

	first := w.streak == 0
	w.streak++

	if first {
		return 1
	}

	ramp := max(p.ramp, 1)
	progress := min(float64(w.streak)/float64(ramp), 1)

	w.carry += p.slow + (p.fast-p.slow)*progress
	units := int(w.carry)
	w.carry -= float64(units)

	return units
}
