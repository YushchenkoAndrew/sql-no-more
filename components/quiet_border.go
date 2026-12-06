package components

import (
	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/app"
)

// quietBorder is the color of a border of the results area: the color it would
// have, mixed into the background so that the lines are seen less than the
// data. The border of the part that has the keyboard (active) keeps more of its
// color, so the focus can still be told.
func quietBorder(color tcell.Color, active bool) tcell.Color {
	background := app.Styles.PrimitiveBackgroundColor
	if background.Hex() < 0 {
		background = app.Styles.ContrastBackgroundColor
	}

	if background.Hex() < 0 || color.Hex() < 0 {
		return color
	}

	share := 0.6
	if active {
		share = 0.4
	}

	return app.BlendColors(color, background, share)
}
