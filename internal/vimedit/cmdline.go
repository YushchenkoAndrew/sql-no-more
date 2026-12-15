package vimedit

import (
	"strings"
	"unicode/utf8"
)

// The command line: `:` in Normal mode (and in Visual mode, where it starts
// with the selected lines as the range) opens a line on which an ex-style command
// is typed and run with Enter. What the command does to the text is done here.
// What it asks of the program around the editor (run the query, sort the
// results, export them, leave) is not done here: it comes out as an Effect in
// the Result, for the caller to carry out. The editor knows nothing of tview.

const (
	maxCommandLength  = 1000
	maxCommandHistory = 100
	maxEffects        = 16
)

// EffectKind is what an Effect asks of the program.
type EffectKind uint8

const (
	// EffectRun asks to run Text as a query.
	EffectRun EffectKind = iota + 1
	// EffectLeave asks to leave the editor.
	EffectLeave
	// EffectSortResults asks to sort the rows of the results by the column
	// Column, descending when Desc.
	EffectSortResults
	// EffectSearchResults asks to narrow the rows of the results down to those
	// that match Text; an empty Text brings every row back.
	EffectSearchResults
	// EffectExport asks to export the results; Text is the path, possibly empty.
	EffectExport
	// EffectHelp asks to show the help of the commands.
	EffectHelp
)

func (k EffectKind) String() string {
	switch k {
	case EffectRun:
		return "run"
	case EffectLeave:
		return "leave"
	case EffectSortResults:
		return "sort results"
	case EffectSearchResults:
		return "search results"
	case EffectExport:
		return "export"
	case EffectHelp:
		return "help"
	}

	return "?"
}

// Effect is a request that a command makes of the program that holds the
// editor. It is data: the editor never carries it out.
type Effect struct {
	Kind   EffectKind
	Text   string
	Column string
	Desc   bool
}

// output is what the commands of one key press have to say.
type output struct {
	effects []Effect
	message string
	err     string
}

func (o *output) take() (effects []Effect, message, err string) {
	effects, message, err = o.effects, o.message, o.err
	*o = output{}

	return effects, message, err
}

// emit adds an effect. Only one query may be run by one key press, and the
// number of effects is limited, so a macro cannot flood the program.
func (e *Editor) emit(effect Effect) bool {
	if len(e.out.effects) >= maxEffects {
		e.fail("too many commands for one key press")

		return false
	}

	if effect.Kind == EffectRun {
		for _, other := range e.out.effects {
			if other.Kind == EffectRun {
				e.fail("only one query is run for a key press")

				return false
			}
		}
	}

	e.out.effects = append(e.out.effects, effect)

	return true
}

func (e *Editor) say(message string) { e.out.message = message }

func (e *Editor) fail(message string) { e.out.err = message }

type commandLine struct {
	active bool
	text   []rune
	at     int // the cursor, in runes

	history []string
	browse  int // the place in history while browsing; len(history) when not
	typed   string

	last string // the last command that was run
}

// CommandLine returns the text of the command line, without the colon, and
// whether it is open.
func (e *Editor) CommandLine() (text string, active bool) {
	return string(e.cl.text), e.cl.active
}

// CommandCursor is the place of the cursor in the command line, in runes.
func (e *Editor) CommandCursor() int { return e.cl.at }

// openCommandLine opens the command line with text already on it.
func (e *Editor) openCommandLine(text string) {
	e.pend = pending{}
	e.cl.active = true
	e.cl.text = []rune(text)
	e.cl.at = len(e.cl.text)
	e.cl.browse = len(e.cl.history)
	e.cl.typed = ""
}

func (e *Editor) closeCommandLine() {
	e.cl.active = false
	e.cl.text = nil
	e.cl.at = 0
}

// commandLinePending is the command line as the keys that are pending.
func (e *Editor) commandLinePending() string {
	if !e.cl.active {
		return ""
	}

	return ":" + string(e.cl.text)
}

// commandLineKey handles a key while the command line is open.
func (e *Editor) commandLineKey(k Key) Result {
	revBefore, curBefore, modeBefore := e.rev, e.cur, e.mode
	cl := &e.cl

	switch {
	case k.Code == KeyEsc || (k.Ctrl && k.Code == KeyRune && (k.Rune == 'c' || k.Rune == '[')):
		e.closeCommandLine()
	case k.Code == KeyEnter:
		line := string(cl.text)
		e.closeCommandLine()
		e.rememberCommand(line)
		e.runCommand(line)
	case k.Code == KeyBackspace || (k.Ctrl && k.Rune == 'h'):
		if len(cl.text) == 0 {
			e.closeCommandLine()

			break
		}

		if cl.at > 0 {
			cl.text = append(cl.text[:cl.at-1], cl.text[cl.at:]...)
			cl.at--
		}
	case k.Code == KeyDelete:
		if cl.at < len(cl.text) {
			cl.text = append(cl.text[:cl.at], cl.text[cl.at+1:]...)
		}
	case k.Code == KeyLeft, k.Ctrl && k.Rune == 'b':
		cl.at = max(cl.at-1, 0)
	case k.Code == KeyRight, k.Ctrl && k.Rune == 'f':
		cl.at = min(cl.at+1, len(cl.text))
	case k.Code == KeyHome, k.Ctrl && k.Rune == 'a':
		cl.at = 0
	case k.Code == KeyEnd, k.Ctrl && k.Rune == 'e':
		cl.at = len(cl.text)
	case k.Code == KeyUp, k.Ctrl && k.Rune == 'p':
		e.browseCommands(-1)
	case k.Code == KeyDown, k.Ctrl && k.Rune == 'n':
		e.browseCommands(1)
	case k.Ctrl && k.Rune == 'u':
		cl.text = cl.text[cl.at:]
		cl.at = 0
	case k.Ctrl && k.Rune == 'w':
		start := cl.at
		for start > 0 && cl.text[start-1] == ' ' {
			start--
		}

		for start > 0 && cl.text[start-1] != ' ' {
			start--
		}

		cl.text = append(cl.text[:start], cl.text[cl.at:]...)
		cl.at = start
	case k.Code == KeyRune && !k.Ctrl && !k.Alt && k.Rune >= ' ' && k.Rune != 0x7f:
		if len(cl.text) < maxCommandLength {
			cl.text = append(cl.text[:cl.at], append([]rune{k.Rune}, cl.text[cl.at:]...)...)
			cl.at++
		}
	case k.Code == KeyTab:
		if len(cl.text) < maxCommandLength {
			cl.text = append(cl.text[:cl.at], append([]rune{' '}, cl.text[cl.at:]...)...)
			cl.at++
		}
	}

	return Result{Handled: true, Changed: e.rev != revBefore, Moved: e.cur != curBefore || e.mode != modeBefore}
}

func (e *Editor) rememberCommand(line string) {
	cl := &e.cl
	if strings.TrimSpace(line) == "" {
		return
	}

	cl.last = line

	if n := len(cl.history); n == 0 || cl.history[n-1] != line {
		cl.history = append(cl.history, line)
		if len(cl.history) > maxCommandHistory {
			cl.history = append(cl.history[:0], cl.history[len(cl.history)-maxCommandHistory:]...)
		}
	}
}

// browseCommands moves through the commands that were run, older (-1) or newer (1).
func (e *Editor) browseCommands(step int) {
	cl := &e.cl
	if len(cl.history) == 0 {
		return
	}

	if cl.browse >= len(cl.history) {
		cl.typed = string(cl.text)
		cl.browse = len(cl.history)
	}

	cl.browse = min(max(cl.browse+step, 0), len(cl.history))

	text := cl.typed
	if cl.browse < len(cl.history) {
		text = cl.history[cl.browse]
	}

	cl.text = []rune(text)
	cl.at = len(cl.text)
}

// CommandHistory returns the commands that were run, the oldest first.
func (e *Editor) CommandHistory() []string {
	return append([]string(nil), e.cl.history...)
}

// RunCommand runs a command as if it was typed on the command line and
// confirmed. The text is the command without the colon.
func (e *Editor) RunCommand(line string) Result {
	e.calls++
	revBefore, curBefore, modeBefore := e.rev, e.cur, e.mode

	e.rememberCommand(line)
	e.runCommand(line)

	res := Result{Handled: true, Changed: e.rev != revBefore, Moved: e.cur != curBefore || e.mode != modeBefore}

	e.calls--
	if e.calls == 0 {
		res.Effects, res.Message, res.Error = e.out.take()
	}

	return res
}

// repeatCommand runs the last command again, count times (@:).
func (e *Editor) repeatCommand(count int) {
	line := e.cl.last
	if line == "" {
		e.fail("No previous command line")

		return
	}

	for range max(count, 1) {
		e.runCommand(line)

		if e.out.err != "" {
			return
		}
	}
}

// ParseKeys reads a key script: characters are typed as they are, and
// <Esc> <CR> <BS> <Del> <Tab> <S-Tab> <Left> <Right> <Up> <Down> <Home> <End>
// <PageUp> <PageDown> <C-x> and <lt> (for "<") are the special keys.
func ParseKeys(script string) ([]Key, error) {
	named := map[string]Key{
		"Esc": {Code: KeyEsc}, "CR": {Code: KeyEnter}, "BS": {Code: KeyBackspace}, "Del": {Code: KeyDelete},
		"Tab": {Code: KeyTab}, "S-Tab": {Code: KeyBacktab}, "Left": {Code: KeyLeft}, "Right": {Code: KeyRight},
		"Up": {Code: KeyUp}, "Down": {Code: KeyDown}, "Home": {Code: KeyHome}, "End": {Code: KeyEnd},
		"PageUp": {Code: KeyPageUp}, "PageDown": {Code: KeyPageDown}, "lt": RuneKey('<'),
	}

	var keys []Key

	for len(script) > 0 {
		r, size := utf8.DecodeRuneInString(script)

		if r == '<' {
			if end := strings.IndexByte(script, '>'); end > 0 {
				name := script[1:end]

				if key, ok := named[name]; ok {
					keys = append(keys, key)
					script = script[end+1:]

					continue
				}

				if len(name) == 3 && name[:2] == "C-" {
					keys = append(keys, CtrlKey(rune(name[2])))
					script = script[end+1:]

					continue
				}

				return nil, &keyError{name}
			}
		}

		keys = append(keys, RuneKey(r))
		script = script[size:]
	}

	return keys, nil
}

type keyError struct{ name string }

func (err *keyError) Error() string { return "unknown key <" + err.name + ">" }
