// Package vimedit implements a small, self-contained modal text editor core.
//
// It knows nothing about the terminal or the UI toolkit: callers translate
// their native key events into Key values, feed them to Editor.Handle and
// render the buffer, cursor and mode it exposes. Keeping the state machine
// free of tview and tcell makes every keystroke path unit-testable.
package vimedit

// KeyCode identifies a non-printable key. Printable keys use KeyRune.
type KeyCode int

const (
	KeyRune KeyCode = iota
	KeyEsc
	KeyEnter
	KeyBackspace
	KeyDelete
	KeyTab
	KeyBacktab
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown
)

// Key is a single key press.
//
// For KeyRune, Rune holds the character. Ctrl together with KeyRune means a
// Ctrl+letter chord and Rune is the lowercase letter (Ctrl+R is {Rune: 'r'}).
type Key struct {
	Code  KeyCode
	Rune  rune
	Ctrl  bool
	Alt   bool
	Shift bool
}

// RuneKey returns the key for a printable character.
func RuneKey(r rune) Key {
	return Key{Code: KeyRune, Rune: r}
}

// CtrlKey returns the key for Ctrl+letter.
func CtrlKey(r rune) Key {
	return Key{Code: KeyRune, Rune: r, Ctrl: true}
}

// Mode is the editor's current vim mode.
type Mode int

const (
	Insert Mode = iota
	Normal
	Visual
	VisualLine
)

// String returns the conventional vim mode label.
func (m Mode) String() string {
	switch m {
	case Insert:
		return "-- INSERT --"
	case Normal:
		return "-- NORMAL --"
	case Visual:
		return "-- VISUAL --"
	case VisualLine:
		return "-- VISUAL LINE --"
	default:
		return ""
	}
}

// Pos is a position in the buffer. Col is a byte offset that always sits on a
// rune boundary.
type Pos struct {
	Row, Col int
}

// less reports whether p comes before o.
func (p Pos) less(o Pos) bool {
	return p.Row < o.Row || (p.Row == o.Row && p.Col < o.Col)
}

// Result describes what a call to Handle did.
type Result struct {
	// Handled is true when the editor consumed the key.
	Handled bool
	// Leave is true when the user asked to leave the editor (Esc in Normal
	// mode with nothing pending).
	Leave bool
	// Changed is true when the buffer text was modified.
	Changed bool
	// Moved is true when the cursor or the mode changed.
	Moved bool

	// Effects are what the commands of the command line ask of the program, in
	// the order they were given; the editor does none of them. Message says
	// what a command did ("3 substitutions on 2 lines") and Error why it could
	// not. They come with the key that ended the command (or the macro that ran it).
	Effects []Effect
	Message string
	Error   string
}
