// Package keyproto lets the application tell Ctrl-Enter from Enter.
//
// A terminal sends the same byte for both. Two protocols let it say more: the
// kitty keyboard protocol sends "ESC [ 13 ; 5 u" and xterm's modifyOtherKeys
// sends "ESC [ 27 ; 5 ; 13 ~". The terminal library does not know either, so
// the bytes are rewritten here into the older keys it knows: a key that has
// no old form of its own, like Ctrl-Enter, becomes the one it does know, Alt-Enter
// ("ESC CR"), and every other key becomes exactly what it was before.
package keyproto

import (
	"bytes"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// Enable asks the terminal to report keys that have no old form: the kitty
	// protocol (disambiguate escape codes, pushed on its stack) and
	// modifyOtherKeys level 1, which reports only the keys that would
	// otherwise be lost. A terminal that does not know them ignores them.
	Enable = "\x1b[>4;1m\x1b[>1u"
	// Disable undoes Enable.
	Disable = "\x1b[<u\x1b[>4;0m"
)

// Translate rewrites the keys of the two protocols that are in the input into
// the old keys. Everything else is passed on as it is. The result is never
// longer than the input.
func Translate(in []byte) []byte {
	if !bytes.Contains(in, []byte("\x1b[")) {
		return in
	}

	out := make([]byte, 0, len(in))

	for i := 0; i < len(in); {
		if in[i] != 0x1b || i+1 >= len(in) || in[i+1] != '[' {
			out = append(out, in[i])
			i++
			continue
		}

		end, ok := sequenceEnd(in, i+2)
		if !ok {
			out = append(out, in[i])
			i++
			continue
		}

		keys, handled := translateSequence(string(in[i+2:end]), in[end])
		if !handled {
			out = append(out, in[i:end+1]...)
		} else {
			out = append(out, keys...)
		}

		i = end + 1
	}

	return out
}

// sequenceEnd finds the final byte of a sequence that holds only numbers.
// Sequences with a private marker, like the mouse reports, are not keys.
func sequenceEnd(in []byte, from int) (int, bool) {
	for i := from; i < len(in); i++ {
		c := in[i]

		switch {
		case c >= '0' && c <= '9', c == ';', c == ':':
		case (c == 'u' || c == '~') && i > from:
			return i, true
		default:
			return 0, false
		}
	}

	return 0, false
}

// translateSequence returns the old bytes of a key. The second result is false
// when the sequence is not one of the keys of the protocols.
func translateSequence(params string, final byte) ([]byte, bool) {
	fields := strings.Split(params, ";")

	var code, shifted rune
	modifiers := 1

	switch final {
	case 'u':
		// code[:shifted[:base]] ; modifiers[:event] ; text
		codes := strings.Split(fields[0], ":")
		code = number(codes[0])
		if len(codes) > 1 {
			shifted = number(codes[1])
		}

		if len(fields) > 1 && fields[1] != "" {
			modifiers = int(number(strings.Split(fields[1], ":")[0]))
		}
	case '~':
		// 27 ; modifiers ; code
		if len(fields) != 3 || fields[0] != "27" {
			return nil, false
		}

		modifiers = int(number(fields[1]))
		code = number(fields[2])
	}

	if code <= 0 {
		return nil, false
	}

	return legacyKey(code, shifted, modifiers-1), true
}

func number(s string) rune {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}

	return rune(n)
}

const (
	modShift = 1 << iota
	modAlt
	modCtrl
	// The keys that are not shift, alt and control (super, hyper, meta) and
	// the lock keys have no old form.
	modOther = 0xff &^ (modShift | modAlt | modCtrl | 64 | 128)
)

// legacyKey is the old form of the key. Keys with no old form give nothing, a
// plain Ctrl-Enter gives Alt-Enter.
func legacyKey(code, shifted rune, mods int) []byte {
	if mods < 0 || mods&modOther != 0 {
		return nil
	}

	shift, alt, ctrl := mods&modShift != 0, mods&modAlt != 0, mods&modCtrl != 0

	var key []byte

	switch code {
	case 13:
		if ctrl || alt {
			return []byte("\x1b\r")
		}

		return []byte("\r")
	case 9:
		if shift {
			return []byte("\x1b[Z")
		}

		key = []byte("\t")
	case 27:
		key = []byte("\x1b")
	case 127, 8:
		// Ctrl-Backspace has no old form of its own: ^H is Ctrl-H, which
		// moves between the panes. It becomes Alt-Backspace, which deletes
		// a word in the editor.
		key = []byte("\x7f")
		if ctrl {
			alt = true
		}
	case ' ':
		key = []byte(" ")
		if ctrl {
			key = []byte{0}
		}
	default:
		if code < ' ' || (code >= 0x7f && code < 0xa0) || code >= 0xe000 && code <= 0xf8ff {
			// Control codes and the private use area (caps lock, keypad...).
			return nil
		}

		// Ctrl-Shift-V is the paste of the terminal. When one lets it through
		// as a key, it is dropped, so that it is never taken for Ctrl-V.
		if ctrl && shift && (code == 'v' || code == 'V') {
			return nil
		}

		r := code
		if shift {
			switch {
			case shifted > 0:
				r = shifted
			case unicode.IsLetter(r):
				r = unicode.ToUpper(r)
			}
		}

		if ctrl {
			control, ok := controlByte(r)

			switch {
			case ok:
				key = []byte{control}
			case r == '.':
				// Ctrl-. has no old form of its own. It becomes Alt-.
				key = []byte(".")
				alt = true
			default:
				return nil
			}
		} else {
			key = utf8.AppendRune(nil, r)
		}
	}

	if alt {
		key = append([]byte{0x1b}, key...)
	}

	return key
}

// controlByte is what a terminal sends for Ctrl and the character.
func controlByte(r rune) (byte, bool) {
	switch {
	case r >= 'a' && r <= 'z':
		return byte(r - 'a' + 1), true
	case r >= 'A' && r <= 'Z':
		return byte(r - 'A' + 1), true
	case r == '/' || r == '-':
		return 0x1f, true
	case r == '@':
		return 0, true
	case r >= '[' && r <= '_':
		return byte(r - '@'), true
	case r == '?':
		return 0x7f, true
	}

	return 0, false
}

// Read reads from r like r.Read does, and rewrites the keys on the way. A read
// that held nothing but keys without an old form is repeated, so the caller
// never takes an empty read for the end of the input.
func Read(r io.Reader, p []byte) (int, error) {
	for {
		n, err := r.Read(p)
		if n == 0 {
			return 0, err
		}

		n = copy(p, Translate(p[:n]))
		if n > 0 || err != nil {
			return n, err
		}
	}
}
