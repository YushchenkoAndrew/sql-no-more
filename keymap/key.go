package keymap

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
)

// Key is a structure that represents a key that can be bound
// to an command
type Key struct {
	Code tcell.Key     // Special character codes.
	Char rune          // used when the key represents a single ascii char like "a" or "2".
	Mod  tcell.ModMask // Alt or Shift held together with the key. Ctrl is part of Code for Ctrl-A..Ctrl-Z.
}

func (k Key) String() string {
	prefix := ""
	if k.Mod&tcell.ModAlt != 0 {
		prefix += "Alt-"
	}
	if k.Mod&tcell.ModShift != 0 && k.Char == 0 {
		prefix += "Shift-"
	}

	if k.Char == ' ' {
		return "<" + prefix + "Space>"
	}

	if k.Char != 0 {
		if prefix != "" {
			return "<" + prefix + string(k.Char) + ">"
		}
		return string(k.Char)
	}

	if k.Code == tcell.KeyCtrlH {
		// Ctrl-H and Backspace are the same code, Backspace2 is the real key.
		return "<" + prefix + "Ctrl-H>"
	}

	if desc, ok := tcell.KeyNames[k.Code]; ok {
		return "<" + prefix + desc + ">"
	}
	return ""
}

// keyAliases are the extra spellings accepted in the config file.
var keyAliases = map[string]tcell.Key{
	"escape":   tcell.KeyEscape,
	"esc":      tcell.KeyEscape,
	"return":   tcell.KeyEnter,
	"enter":    tcell.KeyEnter,
	"tab":      tcell.KeyTab,
	"backtab":  tcell.KeyBacktab,
	"delete":   tcell.KeyDelete,
	"del":      tcell.KeyDelete,
	"up":       tcell.KeyUp,
	"down":     tcell.KeyDown,
	"left":     tcell.KeyLeft,
	"right":    tcell.KeyRight,
	"home":     tcell.KeyHome,
	"end":      tcell.KeyEnd,
	"pageup":   tcell.KeyPgUp,
	"pgup":     tcell.KeyPgUp,
	"pagedown": tcell.KeyPgDn,
	"pgdn":     tcell.KeyPgDn,
}

// keyNames maps the names tcell uses (and their lowercase form) to key codes.
var keyNames = func() map[string]tcell.Key {
	names := make(map[string]tcell.Key, len(tcell.KeyNames)*2)
	for code, name := range tcell.KeyNames {
		names[name] = code
		names[strings.ToLower(name)] = code
	}
	return names
}()

// Parse converts a key written in the config file into a Key.
//
// Accepted forms are a single character ("q", "/"), a key name ("Enter",
// "Esc", "F10", "<Space>"), and a name or character with modifiers
// ("Ctrl-H", "Alt-x", "Shift-Tab"). Names are not case sensitive.
func Parse(s string) (Key, error) {
	if s == "" {
		return Key{}, fmt.Errorf("unknown key: %s", s)
	}

	runes := []rune(s)
	if len(runes) == 1 {
		return Key{Char: runes[0]}, nil
	}

	name := strings.TrimSuffix(strings.TrimPrefix(s, "<"), ">")
	if strings.EqualFold(name, "space") {
		return Key{Char: ' '}, nil
	}

	// Plain key names first, so "Ctrl-S" and friends keep their tcell codes.
	if code, ok := keyNames[name]; ok {
		return Key{Code: code}, nil
	}
	if code, ok := keyAliases[strings.ToLower(name)]; ok {
		return Key{Code: code}, nil
	}

	var mod tcell.ModMask
	ctrl := false
	rest := name
	for {
		i := strings.IndexByte(rest, '-')
		if i <= 0 || i == len(rest)-1 {
			break
		}
		switch strings.ToLower(rest[:i]) {
		case "ctrl", "c":
			ctrl = true
		case "alt", "a", "meta", "m":
			mod |= tcell.ModAlt
		case "shift", "s":
			mod |= tcell.ModShift
		default:
			return Key{}, fmt.Errorf("unknown key: %s", s)
		}
		rest = rest[i+1:]
	}

	if rest == name {
		return Key{}, fmt.Errorf("unknown key: %s", s)
	}

	base, err := parseBase(rest, ctrl, &mod)
	if err != nil {
		return Key{}, fmt.Errorf("unknown key: %s", s)
	}

	base.Mod = mod
	return base, nil
}

// parseBase resolves what is left of a key once the modifiers are removed.
func parseBase(s string, ctrl bool, mod *tcell.ModMask) (Key, error) {
	runes := []rune(s)

	if ctrl {
		if len(runes) == 1 && unicode.IsLetter(runes[0]) && runes[0] < unicode.MaxASCII {
			// Ctrl-H is the same byte as Backspace, tcell reports both as one code.
			return Key{Code: tcell.KeyCtrlA + tcell.Key(unicode.ToLower(runes[0])-'a')}, nil
		}
		if len(runes) == 1 && runes[0] == ' ' {
			return Key{Code: tcell.KeyCtrlSpace}, nil
		}
		if strings.EqualFold(s, "space") {
			return Key{Code: tcell.KeyCtrlSpace}, nil
		}
		return Key{}, fmt.Errorf("unsupported ctrl key")
	}

	if len(runes) == 1 {
		return Key{Char: runes[0]}, nil
	}
	if strings.EqualFold(s, "space") {
		return Key{Char: ' '}, nil
	}

	if strings.EqualFold(s, "tab") && *mod&tcell.ModShift != 0 {
		*mod &^= tcell.ModShift
		return Key{Code: tcell.KeyBacktab}, nil
	}

	if code, ok := keyNames[s]; ok {
		return Key{Code: code}, nil
	}
	if code, ok := keyAliases[strings.ToLower(s)]; ok {
		return Key{Code: code}, nil
	}

	return Key{}, fmt.Errorf("unknown key")
}
