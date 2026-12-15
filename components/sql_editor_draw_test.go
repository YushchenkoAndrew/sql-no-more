package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// recordingScreen keeps what was drawn. The embedded interface stays nil: the
// editor only uses the methods overridden here.
type recordingScreen struct {
	tcell.Screen
	cells map[[2]int]rune

	cursorShown bool
	cursorX     int
	cursorY     int
	cursorStyle tcell.CursorStyle
}

func newRecordingScreen() *recordingScreen {
	return &recordingScreen{cells: map[[2]int]rune{}}
}

func (s *recordingScreen) SetContent(x, y int, mainc rune, _ []rune, _ tcell.Style) {
	s.cells[[2]int{x, y}] = mainc
}

func (s *recordingScreen) ShowCursor(x, y int) {
	s.cursorShown, s.cursorX, s.cursorY = true, x, y
}

func (s *recordingScreen) HideCursor() {
	s.cursorShown = false
}

func (s *recordingScreen) SetCursorStyle(style tcell.CursorStyle) {
	s.cursorStyle = style
}

// Size is a large screen: tview clamps what it draws to it.
func (s *recordingScreen) Size() (int, int) {
	return 200, 100
}

func (s *recordingScreen) GetContent(x, y int) (rune, []rune, tcell.Style, int) {
	return s.cells[[2]int{x, y}], nil, tcell.StyleDefault, 1
}

func (s *recordingScreen) row(y, width int) string {
	var b strings.Builder
	for x := 0; x < width; x++ {
		r, ok := s.cells[[2]int{x, y}]
		if !ok || r == 0 {
			r = ' '
		}
		b.WriteRune(r)
	}
	return b.String()
}

// inner is the text of a line of the editor between its border, without the
// blanks at the end. The line is counted from the first one under the title.
func (s *recordingScreen) inner(line, width int) string {
	runes := []rune(s.row(line+1, width))
	if len(runes) < 2 {
		return ""
	}

	return strings.TrimRight(string(runes[1:len(runes)-1]), " ")
}

func newDrawnEditor(width, height int) (*SQLEditor, *recordingScreen) {
	editor := NewSQLEditor("")
	editor.SetRect(0, 0, width, height)
	editor.Focus(func(_ tview.Primitive) {})
	return editor, newRecordingScreen()
}

func TestEditorDrawShowsTextAndModeBadge(t *testing.T) {
	editor, screen := newDrawnEditor(40, 6)
	typeEditor(editor, "SELECT 1")
	editor.Draw(screen)

	if got := screen.inner(0, 40); got != "SELECT 1" {
		t.Fatalf("row 0 = %q", got)
	}
	if status := screen.row(4, 40); !strings.Contains(status, "INSERT") || !strings.Contains(status, "Ln 1, Col 9") {
		t.Fatalf("status bar = %q", status)
	}

	pressEditor(editor, editorKey(tcell.KeyEscape), editorRune('2'), editorRune('d'))
	editor.Draw(screen)
	if status := screen.row(4, 40); !strings.Contains(status, "NORMAL") || !strings.Contains(status, "2d") {
		t.Fatalf("status bar = %q, want the mode and the pending keys", status)
	}
}

func TestEditorDrawInsertCursorIsATerminalBar(t *testing.T) {
	editor, screen := newDrawnEditor(40, 6)
	typeEditor(editor, "ab")
	editor.Draw(screen)

	// Insert mode uses the terminal cursor as a vertical bar behind the text.
	if !screen.cursorShown || screen.cursorX != 3 || screen.cursorY != 1 {
		t.Fatalf("cursor shown=%v at (%d,%d), want it at (3,1), inside the border", screen.cursorShown, screen.cursorX, screen.cursorY)
	}
	if screen.cursorStyle != tcell.CursorStyleSteadyBar {
		t.Fatalf("cursor style = %v, want a steady bar", screen.cursorStyle)
	}
	if got := screen.inner(0, 40); got != "ab" {
		t.Fatalf("row = %q, the bar must not hide text", got)
	}
}

func TestEditorDrawNormalCursorIsABlockCell(t *testing.T) {
	editor, screen := newDrawnEditor(40, 6)
	typeEditor(editor, "ab")
	pressEditor(editor, editorKey(tcell.KeyEscape))
	editor.Draw(screen)

	if screen.cursorShown {
		t.Fatal("Normal mode draws its own block and hides the terminal cursor")
	}
	if r := screen.cells[[2]int{2, 1}]; r != 'b' {
		t.Fatalf("cursor cell = %q, want the character under the cursor", r)
	}
}

func TestEditorDrawHandlesLongLinesTabsWideTextAndPopup(_ *testing.T) {
	editor, screen := newDrawnEditor(20, 8)
	editor.SetTables([]string{"users", "orders", "payments"})
	editor.SetText("\tSELECT 'héllo wörld 😀' -- "+strings.Repeat("x", 80)+"\nline two\n\n\nline five", true)
	typeEditor(editor, " us")
	editor.Draw(screen)

	pressEditor(editor, editorKey(tcell.KeyEscape), editorRune('g'), editorRune('g'), editorRune('V'), editorRune('G'))
	editor.Draw(screen)
	pressEditor(editor, editorKey(tcell.KeyEscape), editorRune('$'))
	editor.Draw(screen)
}

func TestEditorScrollsSidewaysAndStaysThere(t *testing.T) {
	editor, screen := newDrawnEditor(20, 4)
	typeEditor(editor, "0123456789abcdefghijklmnopqrstuvwxyz")
	pressEditor(editor, editorKey(tcell.KeyEscape), editorRune('0'))
	editor.Draw(screen)
	if got := screen.inner(0, 20); !strings.HasPrefix(got, "0123") {
		t.Fatalf("row = %q, want the start of the line", got)
	}

	editor.scrollSideways(editorSideStep)
	editor.Draw(screen)
	moved := "0123456789"[editorSideStep : editorSideStep+4]
	if got := screen.inner(0, 20); !strings.HasPrefix(got, moved) {
		t.Fatalf("row = %q, want the text moved by %d columns", got, editorSideStep)
	}

	// Drawing again must not snap the view back to the cursor.
	editor.Draw(screen)
	if got := screen.inner(0, 20); !strings.HasPrefix(got, moved) {
		t.Fatalf("row = %q, the view came back to the cursor", got)
	}

	editor.scrollSideways(-100)
	editor.Draw(screen)
	if got := screen.inner(0, 20); !strings.HasPrefix(got, "0123") {
		t.Fatalf("row = %q, the view must stop at the start", got)
	}

	editor.scrollSideways(editorSideStep)
	pressEditor(editor, editorRune('l'))
	editor.Draw(screen)
	if got := screen.inner(0, 20); !strings.HasPrefix(got, "0123") {
		t.Fatalf("row = %q, a key must bring the view back to the cursor", got)
	}
}

func TestEditorStatusBarShowsTheRegisterBeingRecordedAndTheMacroRuns(t *testing.T) {
	editor, screen := newDrawnEditor(50, 6)
	editor.SetText("a\nb\nc", false)
	pressEditor(editor, editorKey(tcell.KeyEscape), editorRune('g'), editorRune('g'))
	pressEditor(editor, editorRune('q'), editorRune('a'), editorRune('A'), editorRune('!'), editorKey(tcell.KeyEscape), editorRune('j'))
	editor.Draw(screen)

	if status := screen.row(4, 50); !strings.Contains(status, "recording @a") {
		t.Fatalf("status bar = %q, want the register that is recorded", status)
	}

	pressEditor(editor, editorRune('q'))
	editor.Draw(screen)

	if status := screen.row(4, 50); strings.Contains(status, "recording") {
		t.Fatalf("status bar = %q: q stopped the recording", status)
	}

	pressEditor(editor, editorRune('@'), editorRune('a'))

	if got := editor.GetText(); got != "a!\nb!\nc" {
		t.Fatalf("@a on the editor: %q", got)
	}
}
