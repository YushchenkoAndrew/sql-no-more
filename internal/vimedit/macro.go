package vimedit

import "strconv"

// Macros: `qa` starts recording the keys that follow into register a, `q`
// stops it, `@a` plays register a, `3@a` plays it three times and `@@` plays
// the one that was played last. An upper-case register (`qA`) adds to the
// register in lower case.
//
// A macro is a list of Keys fed to Handle, so it does exactly what typing
// them does, in the same order, and nothing here reads a clock, a random
// number or the screen: the same text and the same keys always give the same
// result. What can be run is bounded, so that a macro that plays itself ends.

const (
	// maxMacroKeys is how many keys one run of `@` may feed, nested macros and
	// repeats included.
	maxMacroKeys = 100_000
	// maxMacroDepth is how many macros may be inside one another.
	maxMacroDepth = 32
	// maxRecordedKeys is the length of a macro. A longer recording is dropped.
	maxRecordedKeys = 10_000
)

// macroName says whether r names a register: a-z and 0-9.
func macroName(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
}

type macroState struct {
	registers map[rune][]Key

	// wait is 'q' or '@' when the name of the register is the next key.
	wait  rune
	count int // the count typed before @

	recording rune // the register being recorded, 0 when none
	appending bool // the recording is added to what the register holds
	recorded  []Key

	last rune // the register that was played last

	depth  int
	budget int
	// aborted is why the last run stopped before its end ("" when it did not).
	aborted string
}

// Recording returns the register that is being recorded, or 0.
func (e *Editor) Recording() rune { return e.macro.recording }

// Macro returns a copy of the keys of a register.
func (e *Editor) Macro(name rune) []Key {
	return append([]Key(nil), e.macro.registers[name]...)
}

// SetMacro puts keys into a register (an empty list clears it). Names that are
// not a-z or 0-9 are ignored.
func (e *Editor) SetMacro(name rune, keys []Key) {
	if !macroName(name) {
		return
	}

	if len(keys) == 0 {
		delete(e.macro.registers, name)

		return
	}

	if e.macro.registers == nil {
		e.macro.registers = map[rune][]Key{}
	}

	e.macro.registers[name] = append([]Key(nil), keys...)
}

// MacroAborted says why the last `@` stopped early: the macro was too long to
// go on or nested too deep. It is "" when the last run ended by itself.
func (e *Editor) MacroAborted() string { return e.macro.aborted }

// macroPending is the keys of an unfinished macro command, for Pending.
func (e *Editor) macroPending() string {
	if e.macro.wait == 0 {
		return ""
	}

	text := ""
	if e.macro.count > 0 {
		text = strconv.Itoa(e.macro.count)
	}

	return text + string(e.macro.wait)
}

// plainRune returns the character of a key with no modifier, or 0.
func plainRune(k Key) rune {
	if k.Code != KeyRune || k.Ctrl || k.Alt {
		return 0
	}

	return k.Rune
}

// macroKey handles the keys that belong to the macros: q and @, the name that
// follows them, and the q that ends a recording. It reports whether the key
// was one of them; then Handle does nothing more with it.
func (e *Editor) macroKey(k Key) (Result, bool) {
	m := &e.macro
	res := Result{Handled: true}

	if m.wait != 0 {
		if m.wait == '@' {
			e.record(k)
		}

		return e.macroName(k, res), true
	}

	if e.mode != Normal || e.pend.op != "" || e.pend.prefix != "" {
		return res, false
	}

	switch r := plainRune(k); {
	case r == 'q' && m.recording != 0 && e.pend.empty():
		e.stopRecording()

		return res, true
	case r == 'q' && e.pend.empty():
		m.wait, m.count = 'q', 0

		return res, true
	case r == '@':
		e.record(k)

		m.wait, m.count = '@', e.pend.count
		e.pend = pending{}

		return res, true
	}

	return res, false
}

// macroName takes the name that follows q or @.
func (e *Editor) macroName(k Key, res Result) Result {
	m := &e.macro
	wait, count := m.wait, m.count
	m.wait, m.count = 0, 0

	r := plainRune(k)

	switch wait {
	case 'q':
		switch {
		case macroName(r):
			m.recording, m.appending, m.recorded = r, false, nil
		case r >= 'A' && r <= 'Z':
			m.recording, m.appending, m.recorded = r-'A'+'a', true, nil
		}
	case '@':
		if r == ':' {
			e.record(k)
			e.repeatCommand(count)

			return res
		}

		name := r
		if r == '@' {
			name = m.last
		}

		if macroName(name) {
			res = e.playMacro(name, max(count, 1))
		}
	}

	return res
}

func (e *Editor) stopRecording() {
	m := &e.macro
	name := m.recording
	keys := m.recorded
	m.recording, m.recorded = 0, nil

	if m.appending {
		keys = append(append([]Key(nil), m.registers[name]...), keys...)
	}

	if len(keys) > maxRecordedKeys {
		return
	}

	e.SetMacro(name, keys)
}

// record adds a key typed while recording. A recording that gets too long is
// dropped, and with it the register is left as it was.
func (e *Editor) record(k Key) {
	m := &e.macro
	if m.recording == 0 || m.depth > 0 {
		return
	}

	if len(m.recorded) >= maxRecordedKeys {
		m.recording, m.recorded = 0, nil

		return
	}

	m.recorded = append(m.recorded, k)
}

// playMacro feeds a register to the editor count times. A pass that changes
// nothing (the text, the cursor and the mode are as they were) ends the
// repeats: the next pass would do the same.
func (e *Editor) playMacro(name rune, count int) Result {
	m := &e.macro
	m.last = name

	if m.depth == 0 {
		m.budget, m.aborted = maxMacroKeys, ""
	}

	keys := m.registers[name]
	if len(keys) == 0 {
		return Result{Handled: true}
	}

	if m.depth >= maxMacroDepth {
		m.aborted = "macros are nested too deep"

		return Result{Handled: true}
	}

	revBefore, curBefore, modeBefore := e.rev, e.cur, e.mode

	m.depth++
	defer func() { m.depth-- }()

	for range count {
		rev, cur, mode := e.rev, e.cur, e.mode

		for _, k := range keys {
			if m.budget <= 0 {
				m.aborted = "the macro ran for too long"

				return e.macroResult(revBefore, curBefore, modeBefore)
			}

			m.budget--
			e.Handle(k)

			// A command that fails ends the macro, as in vim: a macro that
			// plays itself until a search or a substitution finds nothing is
			// the way to run it over a whole text.
			if e.out.err != "" && m.aborted == "" {
				m.aborted = e.out.err
			}

			if m.aborted != "" {
				return e.macroResult(revBefore, curBefore, modeBefore)
			}
		}

		if e.rev == rev && e.cur == cur && e.mode == mode {
			break
		}
	}

	return e.macroResult(revBefore, curBefore, modeBefore)
}

func (e *Editor) macroResult(rev int, cur Pos, mode Mode) Result {
	// Esc in Normal mode inside a macro does not ask to leave the editor.
	return Result{Handled: true, Changed: e.rev != rev, Moved: e.cur != cur || e.mode != mode}
}
