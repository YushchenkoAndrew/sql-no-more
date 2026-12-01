package vimedit

import (
	"strings"
	"testing"
)

// parseKeys turns a vim-like key script into keys: plain characters are
// typed as is, <Esc> <CR> <BS> <Tab> <S-Tab> <Del> <Left> <Right> <Up> <Down>
// <Home> <End> <PageUp> <PageDown> and <C-x> are special keys, <lt> is "<".
func parseKeys(t *testing.T, script string) []Key {
	t.Helper()
	var keys []Key
	rs := []rune(script)
	for i := 0; i < len(rs); i++ {
		if rs[i] != '<' {
			keys = append(keys, RuneKey(rs[i]))
			continue
		}
		end := -1
		for j := i + 1; j < len(rs); j++ {
			if rs[j] == '>' {
				end = j
				break
			}
		}
		if end < 0 {
			keys = append(keys, RuneKey('<'))
			continue
		}
		name := string(rs[i+1 : end])
		i = end
		switch name {
		case "Esc":
			keys = append(keys, Key{Code: KeyEsc})
		case "CR":
			keys = append(keys, Key{Code: KeyEnter})
		case "BS":
			keys = append(keys, Key{Code: KeyBackspace})
		case "Tab":
			keys = append(keys, Key{Code: KeyTab})
		case "S-Tab":
			keys = append(keys, Key{Code: KeyBacktab})
		case "Del":
			keys = append(keys, Key{Code: KeyDelete})
		case "Left":
			keys = append(keys, Key{Code: KeyLeft})
		case "Right":
			keys = append(keys, Key{Code: KeyRight})
		case "Up":
			keys = append(keys, Key{Code: KeyUp})
		case "Down":
			keys = append(keys, Key{Code: KeyDown})
		case "Home":
			keys = append(keys, Key{Code: KeyHome})
		case "End":
			keys = append(keys, Key{Code: KeyEnd})
		case "PageUp":
			keys = append(keys, Key{Code: KeyPageUp})
		case "PageDown":
			keys = append(keys, Key{Code: KeyPageDown})
		case "C-Left":
			keys = append(keys, Key{Code: KeyLeft, Ctrl: true})
		case "C-Right":
			keys = append(keys, Key{Code: KeyRight, Ctrl: true})
		case "lt":
			keys = append(keys, RuneKey('<'))
		default:
			if name == "C-/" {
				keys = append(keys, CtrlKey('/'))
				continue
			}
			if strings.HasPrefix(name, "C-") && len(name) == 3 {
				keys = append(keys, CtrlKey(rune(name[2])))
				continue
			}
			t.Fatalf("unknown key %q in script %q", name, script)
		}
	}
	return keys
}

// newNormal returns an editor holding text, in Normal mode at the start.
func newNormal(text string) *Editor {
	e := New()
	e.SetText(text, false)
	e.undo = nil
	e.mode = Normal
	return e
}

// press feeds a key script and returns the last Result.
func press(t *testing.T, e *Editor, script string) Result {
	t.Helper()
	var res Result
	for _, k := range parseKeys(t, script) {
		res = e.Handle(k)
	}
	return res
}

// check runs script on text (cursor at 0,0, Normal mode) and compares the
// buffer afterwards.
func check(t *testing.T, text, script, want string) *Editor {
	t.Helper()
	e := newNormal(text)
	press(t, e, script)
	if got := e.Text(); got != want {
		t.Fatalf("text %q, keys %q:\n got  %q\n want %q", text, script, got, want)
	}
	return e
}

func wantCursor(t *testing.T, e *Editor, row, col int) {
	t.Helper()
	r, c := e.Cursor()
	if r != row || c != col {
		t.Fatalf("cursor = (%d,%d), want (%d,%d)", r, c, row, col)
	}
}

func wantMode(t *testing.T, e *Editor, mode Mode) {
	t.Helper()
	if e.Mode() != mode {
		t.Fatalf("mode = %v, want %v", e.Mode(), mode)
	}
}
