package components

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestTreeSurfaceShiftsAndClips(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()

	screen.SetSize(30, 3)

	surface := &treeSurface{Screen: screen}
	surface.begin(5, 0, 10, 3, 4)

	// Letters from x = 5 to 24, as a wide tree view would draw them.
	for i := 0; i < 20; i++ {
		surface.SetContent(5+i, 1, rune('a'+i), nil, tcell.StyleDefault)
	}

	want := "efghijklmn"

	for i, r := range want {
		if got, _, _, _ := screen.GetContent(5+i, 1); got != r {
			t.Fatalf("column %d: got %q, want %q", i, got, r)
		}
	}

	// Nothing may land outside of the tree, on either side.
	for _, x := range []int{3, 4, 15, 16} {
		if got, _, _, _ := screen.GetContent(x, 1); got != ' ' {
			t.Fatalf("x=%d was drawn on: %q", x, got)
		}
	}

	if surface.extent != 20 {
		t.Fatalf("extent: got %d, want 20", surface.extent)
	}
}

func TestTreeSurfaceIsTransparentUntilBegun(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()

	screen.SetSize(10, 2)

	surface := &treeSurface{Screen: screen}
	surface.SetContent(2, 0, 'x', nil, tcell.StyleDefault)

	if got, _, _, _ := screen.GetContent(2, 0); got != 'x' {
		t.Fatalf("border was moved: %q", got)
	}
}
