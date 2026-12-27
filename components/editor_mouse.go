// The mouse in the SQL editor: a click puts the cursor where it lands, and a tap
// that comes in the middle of typing does not take the keyboard away.

package components

import (
	"time"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/vimedit"
)

// strayTapWindow is how soon after a typed key a click elsewhere is taken for
// the palm on the touchpad and dropped. A tap that moves the keyboard to the
// tree in the middle of a word turns the next letters into tree commands, and
// those close what is open in it.
const strayTapWindow = 500 * time.Millisecond

// popupArea is a rectangle of the screen.
type popupArea struct{ x, y, width, height int }

// MouseHandler places the cursor with the left button. The other actions, the
// wheel among them, are left to whoever else takes them.
func (e *SQLEditor) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return e.WrapMouseHandler(func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(tview.Primitive)) (bool, tview.Primitive) {
		x, y := event.Position()
		if !e.InRect(x, y) {
			return false, nil
		}

		switch action {
		case tview.MouseLeftDown:
			setFocus(e)
			e.clickAt(x, y)

			return true, nil
		case tview.MouseLeftUp, tview.MouseLeftClick, tview.MouseLeftDoubleClick:
			return true, nil
		}

		return false, nil
	})
}

// typingNow reports whether a key was typed in Insert mode a moment ago.
func (e *SQLEditor) typingNow() bool {
	return e.ed.Mode() == vimedit.Insert && time.Since(e.typedAt) < strayTapWindow
}

// clickAt takes a click at a place of the screen: a suggestion is accepted, and
// a place in the text gets the cursor. The border and the status line do nothing.
func (e *SQLEditor) clickAt(screenX, screenY int) {
	if e.acVisible && e.clickSuggestion(screenX, screenY) {
		return
	}

	x, y, width, height := e.GetInnerRect()
	textHeight := max(height-1, 1)

	if screenX < x || screenX >= x+width || screenY < y || screenY >= y+textHeight {
		return
	}

	lines := e.ed.Lines()
	row := min(e.oy+screenY-y, len(lines)-1)

	e.sideways = false
	e.notice = ""
	e.hideAutocomplete()
	e.ed.MoveTo(row, byteAtColumn(lines[row], e.ox+screenX-x))
	e.syncMode()
}

func (e *SQLEditor) clickSuggestion(x, y int) bool {
	area := e.popup
	if x < area.x || x >= area.x+area.width || y < area.y || y >= area.y+area.height {
		return false
	}

	index := e.acOffset + y - area.y - 1
	if y > area.y && y < area.y+area.height-1 && index >= 0 && index < len(e.acItems) {
		e.acSelected = index
		e.acceptCompletion()
	}

	return true
}

// byteAtColumn is the byte of the line that is drawn at a display column, with
// tabs and wide characters counted as they are drawn. Past the end it is the end.
func byteAtColumn(line string, column int) int {
	drawn := 0

	for offset := 0; offset < len(line); {
		r, size := utf8.DecodeRuneInString(line[offset:])

		if r == '\t' {
			drawn += editorTabWidth - drawn%editorTabWidth
		} else {
			drawn += max(runeWidth(r), 1)
		}

		if column < drawn {
			return offset
		}

		offset += size
	}

	return len(line)
}
