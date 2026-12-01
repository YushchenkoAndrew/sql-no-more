package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestTidyTreeLines(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()

	screen.SetSize(20, 8)

	// The tree view draws a corner of a last child everywhere.
	rows := []string{
		"db",
		"╰───tables",
		"│   ╰───users",
		"│   ╰───orders",
		"╰───views",
		"    ╰───v1",
	}

	for y, row := range rows {
		for x, r := range []rune(row) {
			screen.SetContent(x, y, r, nil, tcell.StyleDefault)
		}
	}

	tidyTreeLines(screen, 0, 0, 20, 7)

	want := []string{"db", "├── tables", "│   ├── users", "│   ╰── orders", "╰── views", "    ╰── v1"}

	for y := range rows {
		var got strings.Builder

		for x := 0; x < len([]rune(want[y])); x++ {
			r, _, _, _ := screen.GetContent(x, y)
			got.WriteRune(r)
		}

		if got.String() != want[y] {
			t.Errorf("row %d = %q, want %q", y, got.String(), want[y])
		}
	}
}

func TestTidyTreeLinesAtTheBottomOfTheScreen(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()

	screen.SetSize(10, 2)

	for x, r := range []rune("╰───a") {
		screen.SetContent(x, 1, r, nil, tcell.StyleDefault)
	}

	// The tree goes on under the last row, so its branch is a tee.
	tidyTreeLines(screen, 0, 1, 10, 1)

	var got strings.Builder

	for x := 0; x < 5; x++ {
		r, _, _, _ := screen.GetContent(x, 1)
		got.WriteRune(r)
	}

	if got.String() != "├── a" {
		t.Errorf("got %q", got.String())
	}
}
