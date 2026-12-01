package keymap

import (
	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/commands"
)

// Map is a collection of keybinds
type Map []Bind

// Resolve translates a tcell.EventKey to a
// command based on the bindings in the map.
//
// If no binding could be found. commands.Noop is returned.
func (m Map) Resolve(event *tcell.EventKey) commands.Command {
	for _, bind := range m {
		if bind.Key.Matches(event) {
			return bind.Cmd
		}
	}

	return commands.Noop
}

// Matches reports whether the event is this key.
//
// Characters match only the exact character and Alt state, so Alt-h is never
// mistaken for h. Special keys are matched by code and never by the empty
// character, so Ctrl-Space cannot trigger the binding of a letter. A binding
// without modifiers still accepts the key when Shift or Ctrl is reported on
// top of it, which terminals do differently for the arrow keys.
func (k Key) Matches(event *tcell.EventKey) bool {
	if event.Key() == tcell.KeyRune {
		return k.Code == 0 && k.Char != 0 && k.Char == event.Rune() &&
			k.Mod&tcell.ModAlt == event.Modifiers()&tcell.ModAlt
	}

	if k.Char != 0 || k.Code != event.Key() {
		return false
	}

	const mask = tcell.ModAlt | tcell.ModShift
	if k.Mod != 0 {
		return k.Mod&mask == event.Modifiers()&mask
	}

	// A plain binding still fires for Shift/Ctrl reported on top of the key,
	// but not when Alt is held: Alt-Up must not act as Up.
	return event.Modifiers()&tcell.ModAlt == 0
}
