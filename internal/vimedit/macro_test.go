package vimedit

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func TestRecordAndPlayAMacro(t *testing.T) {
	e := newNormal("a\nb\nc")

	press(t, e, "qaA!<Esc>jq")

	if got := e.Text(); got != "a!\nb\nc" {
		t.Fatalf("recording does what typing does: %q", got)
	}

	if e.Recording() != 0 {
		t.Error("q stopped the recording")
	}

	press(t, e, "@a")

	if got := e.Text(); got != "a!\nb!\nc" {
		t.Fatalf("@a plays it: %q", got)
	}

	wantCursor(t, e, 2, 0)
}

func TestACountPlaysItThatManyTimesAndAtAtPlaysTheLastOne(t *testing.T) {
	e := newNormal("1\n2\n3\n4\n5")

	press(t, e, "qwA.<Esc>jq")
	press(t, e, "2@w")

	if got := e.Text(); got != "1.\n2.\n3.\n4\n5" {
		t.Fatalf("%q", got)
	}

	press(t, e, "@@")

	if got := e.Text(); got != "1.\n2.\n3.\n4.\n5" {
		t.Fatalf("@@: %q", got)
	}
}

func TestAPassThatChangesNothingEndsTheRepeats(t *testing.T) {
	e := newNormal("a\nb")

	// j at the last line does nothing, so 1000000@a ends at once.
	press(t, e, "qajq")
	press(t, e, "1000000@a")

	wantCursor(t, e, 1, 0)

	if e.MacroAborted() != "" {
		t.Errorf("it ended by itself: %q", e.MacroAborted())
	}
}

func TestAMacroThatPlaysItselfEnds(t *testing.T) {
	e := newNormal("x")

	// Record: append "!", then play register a (still empty while recording).
	press(t, e, "qaA!<Esc>@aq")

	before := e.Text()
	press(t, e, "@a")

	if e.MacroAborted() == "" {
		t.Fatalf("a macro that plays itself must be stopped (text %q)", e.Text())
	}

	if len(e.Text()) <= len(before) {
		t.Error("it ran until the stop")
	}

	// It is still usable afterwards.
	press(t, e, "u")
}

func TestAMacroIsBoundedByTheKeysItMayFeed(t *testing.T) {
	e := newNormal("x")
	press(t, e, "qaA.<Esc>q")

	press(t, e, "999999@a")

	if len(e.Text()) > maxMacroKeys {
		t.Errorf("more keys than the limit were fed: %d", len(e.Text()))
	}

	if e.MacroAborted() == "" {
		t.Error("the run was cut and says so")
	}
}

func TestUpperCaseAddsToTheRegister(t *testing.T) {
	e := newNormal("")

	press(t, e, "qaiab<Esc>q")
	press(t, e, "qAicd<Esc>q")

	if got := len(e.Macro('a')); got != 8 {
		t.Fatalf("the register has both: %d keys", got)
	}

	f := newNormal("")
	f.SetMacro('a', e.Macro('a'))
	press(t, f, "@a")

	if f.Text() != "acdb" {
		t.Errorf("ab typed, then cd typed before the b: %q", f.Text())
	}
}

func TestAnEmptyOrMissingRegisterDoesNothing(t *testing.T) {
	e := newNormal("abc")
	press(t, e, "@z@@3@q<Esc>")

	if e.Text() != "abc" {
		t.Errorf("%q", e.Text())
	}

	// A name that is not a register cancels the command and is not typed.
	press(t, e, "q!")

	if e.Recording() != 0 || e.Text() != "abc" {
		t.Error("q! does not start a recording")
	}

	press(t, e, "q<Esc>@<Esc>")
	if e.Pending() != "" {
		t.Errorf("Esc leaves nothing pending: %q", e.Pending())
	}
}

func TestPendingShowsTheMacroCommand(t *testing.T) {
	e := newNormal("abc")

	press(t, e, "q")
	if e.Pending() != "q" {
		t.Errorf("%q", e.Pending())
	}

	press(t, e, "a")

	if e.Recording() != 'a' {
		t.Fatal("recording")
	}

	press(t, e, "3@")

	if e.Pending() != "3@" {
		t.Errorf("%q", e.Pending())
	}
}

func TestQInInsertModeIsTextAndAfterAnOperatorIsNoMacro(t *testing.T) {
	e := newNormal("x")
	press(t, e, "iq<Esc>")

	if e.Text() != "qx" || e.Recording() != 0 {
		t.Errorf("%q", e.Text())
	}

	press(t, e, "dq")

	if e.Text() != "qx" || e.Recording() != 0 || e.Pending() != "" {
		t.Errorf("an operator does not take q: %q pending %q", e.Text(), e.Pending())
	}
}

func TestDotRepeatsTheLastChangeOfAMacro(t *testing.T) {
	e := newNormal("a b c d")

	press(t, e, "qaxwq")

	if e.Text() != " b c d" {
		t.Fatalf("%q", e.Text())
	}

	press(t, e, "@a")

	if e.Text() != "  c d" {
		t.Fatalf("%q", e.Text())
	}

	press(t, e, ".")

	if e.Text() != "   d" {
		t.Errorf("the x of the macro is what . repeats: %q", e.Text())
	}
}

func TestMacroPlaybackDoesNotLeaveTheEditor(t *testing.T) {
	e := newNormal("a")

	press(t, e, "qa<Esc>q")

	res := press(t, e, "@a")
	if res.Leave {
		t.Error("an Esc inside a macro does not ask to leave the editor")
	}

	if !res.Handled {
		t.Error("handled")
	}
}

func TestTheResultOfPlayingTellsWhatChanged(t *testing.T) {
	e := newNormal("a b")
	press(t, e, "qaxq")

	res := press(t, e, "@a")
	if !res.Changed {
		t.Errorf("%+v", res)
	}

	moved := newNormal("a\nb")
	press(t, moved, "qajq")
	moved.SetCursor(0, 0)

	res = press(t, moved, "@a")
	if res.Changed || !res.Moved {
		t.Errorf("%+v", res)
	}
}

func TestAMacroWithAnInsertAndUndoIsUndoneStepByStep(t *testing.T) {
	e := newNormal("a")

	press(t, e, "qaA1<Esc>A2<Esc>q")
	press(t, e, "@a")

	if e.Text() != "a1212" {
		t.Fatalf("%q", e.Text())
	}

	press(t, e, "u")

	if e.Text() != "a121" {
		t.Errorf("each change is an undo step, as in vim: %q", e.Text())
	}
}

func TestPlayingAMacroFromAnotherEditorGivesTheSameText(t *testing.T) {
	script := "qaI-<Esc>A+<Esc>jq3@a"

	run := func() (string, int, int) {
		e := newNormal("one\ntwo\nthree\nfour\nfive")
		press(t, e, script)
		row, col := e.Cursor()

		return e.Text(), row, col
	}

	text1, r1, c1 := run()
	text2, r2, c2 := run()

	if text1 != text2 || r1 != r2 || c1 != c2 {
		t.Errorf("the same keys on the same text must give the same result:\n%q\n%q", text1, text2)
	}
}

func TestSetMacroCopiesAndRejectsBadNames(t *testing.T) {
	e := newNormal("")
	keys := []Key{RuneKey('x')}

	e.SetMacro('a', keys)
	keys[0] = RuneKey('y')

	if e.Macro('a')[0].Rune != 'x' {
		t.Error("the register keeps its own copy")
	}

	got := e.Macro('a')
	got[0] = RuneKey('z')

	if e.Macro('a')[0].Rune != 'x' {
		t.Error("what is returned is a copy")
	}

	e.SetMacro('!', keys)
	e.SetMacro('A', keys)

	if len(e.Macro('!')) != 0 || len(e.Macro('A')) != 0 {
		t.Error("only a-z and 0-9 are registers")
	}

	e.SetMacro('a', nil)

	if len(e.Macro('a')) != 0 {
		t.Error("an empty list clears the register")
	}
}

func TestARecordingThatIsTooLongIsDropped(t *testing.T) {
	e := newNormal("")
	e.SetMacro('a', []Key{RuneKey('l')})

	press(t, e, "qa")

	for range maxRecordedKeys + 5 {
		e.Handle(RuneKey('l'))
	}

	press(t, e, "q")

	if got := len(e.Macro('a')); got != 1 {
		t.Errorf("the register is as it was: %d keys", got)
	}
}

func TestAMacroCanPlayAnotherAndTheNestingIsLimited(t *testing.T) {
	e := newNormal("x")

	press(t, e, "qbA2<Esc>q")
	press(t, e, "qaA1<Esc>@bq")

	e2 := newNormal("x")
	e2.SetMacro('a', e.Macro('a'))
	e2.SetMacro('b', e.Macro('b'))
	press(t, e2, "@a")

	if e2.Text() != "x12" {
		t.Errorf("a macro that plays another: %q", e2.Text())
	}

	// A chain longer than the limit stops with a reason.
	chain := newNormal("")

	for i := range maxMacroDepth + 5 {
		name := rune('a' + i%26)
		next := rune('a' + (i+1)%26)
		chain.SetMacro(name, []Key{RuneKey('@'), RuneKey(next)})
	}

	press(t, chain, "@a")

	if chain.MacroAborted() == "" {
		t.Error("a chain that is too deep says so")
	}
}

// Random scripts, run twice, must give the same text, and never panic.
func TestMacrosAreDeterministicOnRandomKeys(t *testing.T) {
	alphabet := []string{"j", "k", "l", "h", "x", "dd", "p", "u", "w", "b", "i", "a", "A", "o", "<Esc>", "q", "@", "a", "b", "1", "2", ".", "yy", "J", "$", "0", "cw", "r", "z"}

	for seed := range 300 {
		rng := rand.New(rand.NewSource(int64(seed)))

		var script strings.Builder

		for range 60 {
			script.WriteString(alphabet[rng.Intn(len(alphabet))])
		}

		run := func() string {
			e := newNormal("one two\nthree four\nfive six\nseven")
			for _, k := range parseKeys(t, script.String()) {
				e.Handle(k)
			}

			row, col := e.Cursor()

			return fmt.Sprintf("%q %d,%d %v %q", e.Text(), row, col, e.Mode(), e.MacroAborted())
		}

		if a, b := run(), run(); a != b {
			t.Fatalf("seed %d, keys %q:\n%s\n%s", seed, script.String(), a, b)
		}
	}
}

func BenchmarkMacroTenThousandKeys(b *testing.B) {
	for range b.N {
		e := New()
		e.SetText(strings.Repeat("word ", 40), false)
		e.mode = Normal
		e.SetMacro('a', parseKeysB("xwxwxwxwxw"))

		for range 1000 {
			e.Handle(RuneKey('@'))
			e.Handle(RuneKey('a'))
		}
	}
}

func parseKeysB(script string) []Key {
	keys := make([]Key, 0, len(script))
	for _, r := range script {
		keys = append(keys, RuneKey(r))
	}

	return keys
}
