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

	screen.SetSize(20, 4)

	rows := []string{
		"db",
		"├───tables",
		"│   ├───users",
		"│   ╰───orders",
	}

	for y, row := range rows {
		for x, r := range []rune(row) {
			screen.SetContent(x, y, r, nil, tcell.StyleDefault)
		}
	}

	tidyTreeLines(screen, 0, 0, 20, 4)

	want := []string{"db", "├── tables", "│   ├── users", "│   ╰── orders"}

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
