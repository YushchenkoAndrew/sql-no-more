// Package framepace keeps the screen from being redrawn faster than the
// terminal can show it.
//
// tview draws the whole screen after every event. A touchpad sends a tick of
// the wheel for every few pixels of a swipe, a hundred or more in a second,
// and a key held down repeats about thirty times a second. When a frame takes
// longer than the time between two events the events pile up behind the
// drawing, and the view runs behind the fingers. The state of the view is
// changed for every event, so nothing is lost; what is held back is the
// drawing. A frame that begins too soon after the last one has ended is left
// out, and one frame is drawn when the gap is over, so the last position is
// always shown. Events that are far enough apart are never held.
package framepace

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// Gap is the shortest time between the end of a frame and the start of the
// next one: about 80 frames in a second at most.
const Gap = 12 * time.Millisecond

// Pacer decides which frames are drawn.
type Pacer struct {
	mu sync.Mutex

	forced  bool // the frame at the end of the gap is due and is not to be held
	waiting bool // the timer of that frame is set
	ended   time.Time

	gap    time.Duration
	now    func() time.Time
	later  func(d time.Duration, f func())
	redraw func()
}

// New makes a Pacer. redraw asks for a frame, from any goroutine, and is
// called when the gap after a held frame is over.
func New(redraw func()) *Pacer {
	return &Pacer{
		gap:    Gap,
		now:    time.Now,
		later:  func(d time.Duration, f func()) { time.AfterFunc(d, f) },
		redraw: redraw,
	}
}

// Hold is asked when a frame begins. It says whether the frame is left out.
func (p *Pacer) Hold() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.forced {
		p.forced = false

		return false
	}

	wait := p.gap - p.now().Sub(p.ended)
	if wait <= 0 {
		return false
	}

	if !p.waiting {
		p.waiting = true

		p.later(wait, p.due)
	}

	return true
}

// Ended tells the Pacer that a frame has been put on the screen.
func (p *Pacer) Ended() {
	p.mu.Lock()
	p.ended = p.now()
	p.mu.Unlock()
}

// due runs when the gap after a held frame is over.
func (p *Pacer) due() {
	p.mu.Lock()
	p.waiting = false
	p.forced = true
	p.mu.Unlock()

	if p.redraw != nil {
		p.redraw()
	}
}

// Screen is the screen of the application. A frame that is held does not
// clear the screen and is not shown, so what the terminal has stays.
type Screen struct {
	tcell.Screen

	pacer *Pacer
	held  atomic.Bool

	// Observe, when it is set, is told how long a frame took to build and how
	// long it took to show, for every frame that is drawn.
	Observe func(built, shown time.Duration)

	began time.Time
}

// NewScreen puts the Pacer between the application and the screen.
func NewScreen(screen tcell.Screen, pacer *Pacer) *Screen {
	return &Screen{Screen: screen, pacer: pacer}
}

// Clear begins a frame, which is the moment to leave it out.
func (s *Screen) Clear() {
	held := s.pacer.Hold()
	s.held.Store(held)

	if !held {
		if s.Observe != nil {
			s.began = time.Now()
		}

		s.Screen.Clear()
	}
}

// Show ends the frame.
func (s *Screen) Show() {
	if s.held.Swap(false) {
		return
	}

	if s.Observe == nil {
		s.Screen.Show()
		s.pacer.Ended()

		return
	}

	built := time.Since(s.began)
	start := time.Now()

	s.Screen.Show()
	s.pacer.Ended()
	s.Observe(built, time.Since(start))
}

// Held tells whether the frame that is being drawn is left out.
func (s *Screen) Held() bool {
	return s.held.Load()
}

// Root is the root of the application: it does not draw the primitives for a
// frame that is held, which is where the time of a frame goes.
type Root struct {
	tview.Primitive
}

// Draw draws the primitives unless the frame is held.
func (r Root) Draw(screen tcell.Screen) {
	if paced, ok := screen.(*Screen); ok && paced.Held() {
		return
	}

	r.Primitive.Draw(screen)
}
