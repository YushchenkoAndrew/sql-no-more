package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// countingScreen counts what is written to the screen under it.
type countingScreen struct {
	tcell.SimulationScreen

	writes int
}

func (s *countingScreen) SetContent(x, y int, mainc rune, combc []rune, style tcell.Style) {
	s.writes++

	s.SimulationScreen.SetContent(x, y, mainc, combc, style)
}

func newCountingScreen(width, height int) *countingScreen {
	return &countingScreen{SimulationScreen: drawnScreen(width, height)}
}

// sameScreens says where two screens differ: what every cell holds, its
// combining characters and its style.
func sameScreens(t *testing.T, got, want tcell.Screen, width, height int, when string) {
	t.Helper()

	for y := range height {
		for x := range width {
			gr, gc, gs, _ := got.GetContent(x, y)
			wr, wc, ws, _ := want.GetContent(x, y)

			if gr != wr || string(gc) != string(wc) || gs != ws {
				t.Fatalf("%s: cell (%d, %d) is %q %q %v, a fresh screen has %q %q %v", when, x, y, gr, string(gc), gs, wr, string(wc), ws)
			}
		}
	}
}

// Writing only what changed (see tableSurface.put) must leave the screen as it is
// when everything is written: after every step the screen that was drawn on again
// and again is the same as one that is drawn on for the first time.
func TestAScreenDrawnAgainHoldsWhatAFreshOneHolds(t *testing.T) {
	const width, height = 120, 30

	table := newPerfTable()
	table.addRowsFrom(fakeResult(500, 12), 0)
	table.SetRect(0, 0, width, height)
	table.Select(1, 0)

	kept := drawnScreen(width, height)
	defer kept.Fini()

	fresh := func() tcell.Screen {
		screen := drawnScreen(width, height)
		table.Draw(screen)

		return screen
	}

	steps := map[string]func(){
		"the first frame": func() {},
		"the cursor down": func() { table.Select(2, 0) },
		"the cursor far":  func() { table.Select(300, 7) },
		"a cell changed":  func() { table.GetCell(300, 7).SetText("changed") },
		"the cursor back": func() { table.Select(1, 0) },
		"smaller":         func() { table.SetRect(0, 0, 80, 20) },
		"bigger":          func() { table.SetRect(0, 0, width, height) },
	}

	for _, name := range []string{"the first frame", "the cursor down", "the cursor far", "a cell changed", "the cursor back", "smaller", "bigger"} {
		steps[name]()

		// The table settles its offsets while it is drawn: draw it where nobody looks,
		// so that every frame below is of the same state.
		for range 2 {
			scratch := drawnScreen(width, height)
			table.Draw(scratch)
			scratch.Fini()
		}

		// Once on a cleared screen, the way the application draws, and once on a
		// screen that still holds the last frame.
		kept.Clear()
		table.Draw(kept)

		want := fresh()
		sameScreens(t, kept, want, width, height, name+" (cleared first)")
		want.Fini()

		table.Draw(kept)

		want = fresh()
		sameScreens(t, kept, want, width, height, name+" (drawn over the last frame)")
		want.Fini()
	}
}

// A character that changed is written, and one that did not is not needed again.
func TestACellThatChangedIsOnTheScreenAfterTheNextFrame(t *testing.T) {
	table := newPerfTable()
	table.addRowsFrom(fakeResult(200, 8), 0)
	table.SetRect(0, 0, 100, 25)
	table.Select(1, 0)

	screen := newCountingScreen(100, 25)
	defer screen.Fini()

	text := func() string {
		var out []rune

		for y := range 25 {
			for x := range 100 {
				r, _, _, _ := screen.GetContent(x, y)
				out = append(out, r)
			}
		}

		return string(out)
	}

	table.Draw(screen)

	if strings.Contains(text(), "different") {
		t.Fatal("the text is on the screen before it is set")
	}

	table.GetCell(2, 1).SetText("different")
	table.Draw(screen)

	if !strings.Contains(text(), "different") {
		t.Fatal("a cell that changed is not on the screen after the next frame")
	}

	table.GetCell(2, 1).SetText("again")
	table.Draw(screen)

	if strings.Contains(text(), "different") || !strings.Contains(text(), "again") {
		t.Fatal("the old text of a cell stayed on the screen")
	}
}

// A frame costs the allocations of tview and not those of comparing cells that did
// not change: the cap is the measured number (16,800) with room. Without the
// check of tableSurface.put it is 36,000.
func TestAFrameAllocatesOnlyWhatTviewAllocates(t *testing.T) {
	if raceDetector {
		t.Skip("the race detector allocates more for the same work")
	}

	table := newPerfTable()
	table.addRowsFrom(fakeResult(10_000, 30), 0)
	table.SetRect(0, 0, 200, 50)
	table.Select(5000, 3)

	screen := drawnScreen(200, 50)
	defer screen.Fini()

	allocs := testing.AllocsPerRun(20, func() {
		screen.Clear()
		table.Draw(screen)
	})

	if allocs > 20_000 {
		t.Fatalf("a frame allocated %.0f times, want 20,000 at most (it was 36,000 before)", allocs)
	}
}
