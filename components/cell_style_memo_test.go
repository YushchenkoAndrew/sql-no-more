package components

import (
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

// The color of NULL is remembered, and the memory follows the theme: a theme that is
// changed gives the color that the new theme asks for, not the one of the old.
func TestTheColorOfNullFollowsTheTheme(t *testing.T) {
	saved := app.Styles
	t.Cleanup(func() { app.Styles = saved })

	dark, light := tcell.NewRGBColor(0x10, 0x10, 0x18), tcell.NewRGBColor(0xf8, 0xf8, 0xf0)

	app.Styles.PrimitiveBackgroundColor = dark
	onDark := semanticColor(cellmark.IsNull)

	if again := semanticColor(cellmark.IsNull); again != onDark {
		t.Fatalf("the same theme gave %v and then %v", onDark, again)
	}

	app.Styles.PrimitiveBackgroundColor = light
	onLight := semanticColor(cellmark.IsNull)

	if onLight == onDark {
		t.Fatalf("NULL is %v on a dark and on a light background: the color of the old theme was kept", onDark)
	}

	// and it is what the computation says, not what was remembered.
	if want := computeSemanticColor(cellmark.IsNull); onLight != want {
		t.Fatalf("remembered %v, computed %v", onLight, want)
	}
}
