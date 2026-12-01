package vimedit

import (
	"fmt"
	"math/rand"
	"testing"
	"unicode/utf8"
)

// stressAlphabet mixes every command family with multibyte text, brackets
// and quotes so that random sequences reach unusual states.
var stressAlphabet = []string{
	"h", "j", "k", "l", "w", "W", "b", "B", "e", "E", "0", "^", "$", "gg", "G", "%", "{", "}",
	"f,", "F,", "t,", "T,", ";", ",", "fé", "f(", "f'",
	"d", "c", "y", ">", "<", "gU", "gu", "g~", "dd", "cc", "yy", "dw", "cw", "diw", "ci(", "di'", "dap", "yip",
	"x", "X", "D", "C", "s", "S", "Y", "p", "P", "u", "U", "<C-r>", "<C-/>", ".", "J", "~", "r.", "rñ",
	"i", "a", "I", "A", "o", "O", "v", "V", "vip", "viw",
	"1", "2", "3", "0",
	"<Esc>", "<Esc>", "<CR>", "<BS>", "<Del>", "<Tab>", "<S-Tab>",
	"<Left>", "<Right>", "<Up>", "<Down>", "<Home>", "<End>", "<C-w>", "<C-u>", "<C-k>", "<C-t>", "<C-d>", "<C-Left>", "<C-Right>",
	"<PageUp>", "<PageDown>", "<C-f>", "<C-b>",
	"x", "é", "😀", " ", "(", ")", "'", "\"", ",", ";", "a", "SELECT", "\t",
}

const stressSeedText = "SELECT id, name\n  FROM users\n WHERE name = 'héllo (wörld)'\n\n-- comment 😀\n(a, (b, c))"

func assertInvariants(t *testing.T, e *Editor, trail string) {
	t.Helper()
	lines := e.Lines()
	if len(lines) == 0 {
		t.Fatalf("buffer has no lines after %s", trail)
	}
	for i, l := range lines {
		if !utf8.ValidString(l) {
			t.Fatalf("line %d is not valid UTF-8 (%q) after %s", i, l, trail)
		}
	}
	row, col := e.Cursor()
	if row < 0 || row >= len(lines) {
		t.Fatalf("cursor row %d out of range [0,%d) after %s", row, len(lines), trail)
	}
	line := lines[row]
	limit := len(line)
	if e.Mode() != Insert && len(line) > 0 {
		limit = lastRuneCol(line)
	}
	if col < 0 || col > limit {
		t.Fatalf("cursor col %d out of range [0,%d] on %q in mode %v after %s", col, limit, line, e.Mode(), trail)
	}
	if col < len(line) && !utf8.RuneStart(line[col]) {
		t.Fatalf("cursor col %d is inside a rune of %q after %s", col, line, trail)
	}
	if e.Mode() == Visual || e.Mode() == VisualLine {
		for r := 0; r < len(lines); r++ {
			from, to, _, ok := e.SelectionSpan(r)
			if ok && (from < 0 || to > len(lines[r]) || from > to) {
				t.Fatalf("bad selection span row %d: %d..%d after %s", r, from, to, trail)
			}
		}
	}
}

func TestStressRandomKeys(t *testing.T) {
	rng := rand.New(rand.NewSource(20261201)) //nolint:gosec // fixed seed: failures must be reproducible
	const sequences, perSequence = 4000, 60

	for s := 0; s < sequences; s++ {
		e := New()
		e.SetPageSize(4 + rng.Intn(10))
		if rng.Intn(2) == 0 {
			e.SetAutoCase(func(w string) (string, bool) {
				if w == "select" || w == "from" {
					return "UPPER", true
				}
				return "", false
			})
		}
		e.SetText(stressSeedText, rng.Intn(2) == 0)
		if rng.Intn(2) == 0 {
			e.Handle(Key{Code: KeyEsc})
		}

		trail := ""
		for i := 0; i < perSequence; i++ {
			tok := stressAlphabet[rng.Intn(len(stressAlphabet))]
			trail += tok
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("panic %v after keys %q (seq %d)", r, trail, s)
					}
				}()
				for _, k := range parseKeys(t, tok) {
					e.Handle(k)
				}
			}()
			assertInvariants(t, e, fmt.Sprintf("keys %q (seq %d)", trail, s))
		}
	}
}

func TestStressPasteAndSetText(t *testing.T) {
	rng := rand.New(rand.NewSource(7)) //nolint:gosec // fixed seed: failures must be reproducible
	pieces := []string{"a", "é", "\n", "\r\n", "😀", "(", " ", "SELECT 1;\n", ""}
	for s := 0; s < 500; s++ {
		e := New()
		for i := 0; i < 30; i++ {
			text := ""
			for j := rng.Intn(5); j > 0; j-- {
				text += pieces[rng.Intn(len(pieces))]
			}
			switch rng.Intn(4) {
			case 0:
				e.Paste(text)
			case 1:
				e.SetText(text, rng.Intn(2) == 0)
			case 2:
				e.Handle(Key{Code: KeyEsc})
			default:
				e.Handle(RuneKey('u'))
			}
			assertInvariants(t, e, fmt.Sprintf("paste/set seq %d step %d", s, i))
		}
	}
}
