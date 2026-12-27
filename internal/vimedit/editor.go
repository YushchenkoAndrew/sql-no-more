package vimedit

import (
	"strings"
	"unicode/utf8"
)

const maxUndo = 200

type snapshot struct {
	lines []string
	cur   Pos
}

type register struct {
	text     string
	linewise bool
}

type findState struct {
	kind rune // 'f', 'F', 't' or 'T'; 0 when nothing was searched yet
	char rune
}

// Editor is a modal text buffer driven by Handle.
type Editor struct {
	lines []string
	cur   Pos
	// want is the desired column, in runes, kept across vertical motions.
	// wantEnd is the sticky "end of line" column set by $.
	want    int
	wantEnd bool

	mode   Mode
	anchor Pos // fixed end of the visual selection

	pend pending
	reg  register
	find findState

	undo     []snapshot
	redo     []snapshot
	grouping bool

	// Dot repeat.
	cmdKeys    []Key
	cmdChanged bool
	cmdValid   bool // the running command started from Normal mode
	lastChange []Key
	replaying  bool
	skipRecord bool

	// autoIndented is the row that received an automatic indent which the
	// user has not typed on yet; the indent is dropped again when they leave
	// the line without typing.
	autoIndented int

	macro macroState

	// The command line, what its commands have to say, the lines that were
	// selected last in Visual mode ('< and '>), the last pattern, and how many
	// calls of Handle are running (a macro calls it for each of its keys).
	cl    commandLine
	out   output
	marks struct {
		set      bool
		from, to int
	}
	search string
	calls  int

	rev int

	indent   string
	pageSize int
	autoCase func(word string) (string, bool)
	onYank   func(text string)
}

// New returns an empty editor in Insert mode.
func New() *Editor {
	return &Editor{
		lines:        []string{""},
		mode:         Insert,
		indent:       "  ",
		pageSize:     20,
		autoIndented: -1,
	}
}

// ---------------------------------------------------------------------------
// Configuration
// ---------------------------------------------------------------------------

// SetIndent sets the text inserted by Tab and used by the shift operators.
func (e *Editor) SetIndent(unit string) {
	if unit != "" {
		e.indent = unit
	}
}

// SetPageSize sets the number of lines moved by the page commands.
func (e *Editor) SetPageSize(n int) {
	e.pageSize = max(n, 2)
}

// SetAutoCase installs a hook that may rewrite the word just typed, for
// example to upper-case SQL keywords. It returns the replacement and true to
// change the word.
func (e *Editor) SetAutoCase(f func(word string) (string, bool)) {
	e.autoCase = f
}

// SetYankHook installs a callback that receives the text copied with y, e.g.
// to mirror it to the system clipboard. Deleted text stays in the register
// only, so editing never overwrites what the user copied elsewhere.
func (e *Editor) SetYankHook(f func(text string)) {
	e.onYank = f
}

// ---------------------------------------------------------------------------
// Read access
// ---------------------------------------------------------------------------

// Text returns the whole buffer.
func (e *Editor) Text() string {
	return strings.Join(e.lines, "\n")
}

// Lines returns the buffer lines. The slice must be treated as read-only.
func (e *Editor) Lines() []string {
	return e.lines
}

// Cursor returns the cursor position.
func (e *Editor) Cursor() (row, col int) {
	return e.cur.Row, e.cur.Col
}

// Mode returns the current mode.
func (e *Editor) Mode() Mode {
	return e.mode
}

// Revision increases whenever the buffer text changes.
func (e *Editor) Revision() int {
	return e.rev
}

// Pending returns the keys of an unfinished command, e.g. "2d" or "ci".
func (e *Editor) Pending() string {
	if pending := e.commandLinePending(); pending != "" {
		return pending
	}

	if pending := e.macroPending(); pending != "" {
		return pending
	}

	return string(e.pend.display)
}

// CursorOffset returns the byte offset of the cursor in Text().
func (e *Editor) CursorOffset() int {
	off := 0
	for i := 0; i < e.cur.Row && i < len(e.lines); i++ {
		off += len(e.lines[i]) + 1
	}
	return off + e.cur.Col
}

// SelectionSpan returns the half-open byte range [from, to) of row that is
// part of the visual selection. newline is true when the selection continues
// past the end of the line, so the line break itself should be highlighted.
func (e *Editor) SelectionSpan(row int) (from, to int, newline, ok bool) {
	if e.mode != Visual && e.mode != VisualLine {
		return 0, 0, false, false
	}
	if row < 0 || row >= len(e.lines) {
		return 0, 0, false, false
	}
	a, b := e.anchor, e.cur
	if b.less(a) {
		a, b = b, a
	}
	if row < a.Row || row > b.Row {
		return 0, 0, false, false
	}
	line := e.lines[row]
	if e.mode == VisualLine {
		return 0, len(line), row < b.Row || len(line) == 0, true
	}
	from, to = 0, len(line)
	if row == a.Row {
		from = a.Col
	}
	if row == b.Row {
		to = nextCol(line, b.Col)
	}
	newline = row < b.Row || (line == "" && row == b.Row)
	return from, to, newline, true
}

// SelectionText returns the text of the visual selection, or false when there
// is none.
func (e *Editor) SelectionText() (string, bool) {
	var (
		selected strings.Builder
		found    bool
	)

	for row, line := range e.lines {
		from, to, newline, ok := e.SelectionSpan(row)
		if !ok {
			continue
		}

		found = true
		from, to = min(from, len(line)), min(to, len(line))
		selected.WriteString(line[from:to])

		if newline {
			selected.WriteByte('\n')
		}
	}

	return selected.String(), found
}

// ---------------------------------------------------------------------------
// Write access
// ---------------------------------------------------------------------------

// SetText replaces the buffer. The previous content stays reachable through
// undo. With cursorAtEnd the cursor lands after the last character.
func (e *Editor) SetText(text string, cursorAtEnd bool) {
	e.pushUndo()
	e.lines = splitLines(text)
	if cursorAtEnd {
		e.cur.Row = len(e.lines) - 1
		e.cur.Col = len(e.lines[e.cur.Row])
	} else {
		e.cur = Pos{}
	}
	e.want = runeIndex(e.line(e.cur.Row), e.cur.Col)
	e.wantEnd = false
	e.pend = pending{}
	e.grouping = false
	e.autoIndented = -1
	if e.mode == Visual || e.mode == VisualLine {
		e.mode = Normal
	}
	if e.mode == Normal {
		e.clampNormal()
	}
	e.rev++
}

// MoveTo puts the cursor where the user pointed: a selection and a half typed
// command are dropped, the mode otherwise stays, and Up and Down keep to the
// new column.
func (e *Editor) MoveTo(row, col int) {
	if e.mode == Visual || e.mode == VisualLine {
		e.mode = Normal
	}

	e.pend = pending{}
	e.SetCursor(row, col)
	e.setWant()
}

// SetCursor moves the cursor to a line and a byte column of the buffer. What is
// out of the buffer is brought back into it, and a column in the middle of a
// character moves to the start of that character. The text and the undo
// history are not touched.
func (e *Editor) SetCursor(row, col int) {
	row = min(max(row, 0), e.lastRow())
	line := e.lines[row]
	col = min(max(col, 0), len(line))

	for col > 0 && col < len(line) && !utf8.RuneStart(line[col]) {
		col--
	}

	e.cur = Pos{row, col}
	if e.mode == Normal || e.mode == Visual || e.mode == VisualLine {
		e.clampNormal()
	}

	e.want = runeIndex(e.line(e.cur.Row), e.cur.Col)
	e.wantEnd = false
	e.pend = pending{}
}

// Paste inserts text verbatim at the cursor as a single undo step. It skips
// auto-indent and auto-casing.
func (e *Editor) Paste(text string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if text == "" {
		return
	}
	switch e.mode {
	case Visual, VisualLine:
		e.mode = Normal
		e.clampNormal()
	}
	e.pend = pending{}
	e.pushUndo()
	pos := e.cur
	if e.mode == Normal && pos.Col < len(e.line(pos.Row)) {
		pos.Col = nextCol(e.line(pos.Row), pos.Col)
	}
	end := e.insertAt(pos, text)
	e.cur = end
	if e.mode == Normal {
		e.cur.Col = prevCol(e.line(e.cur.Row), e.cur.Col)
	}
	e.autoIndented = -1
	e.touch()
	e.setWant()
}

// ---------------------------------------------------------------------------
// Key dispatch
// ---------------------------------------------------------------------------

// Handle processes one key press.
func (e *Editor) Handle(k Key) Result {
	e.calls++
	res := e.handle(k)
	e.calls--

	if e.calls == 0 {
		res.Effects, res.Message, res.Error = e.out.take()
	}

	return res
}

func (e *Editor) handle(k Key) Result {
	if !e.cl.active {
		if res, ok := e.macroKey(k); ok {
			return res
		}
	}

	e.record(k)

	if e.cl.active {
		return e.commandLineKey(k)
	}

	revBefore, curBefore, modeBefore := e.rev, e.cur, e.mode

	if !e.replaying {
		if e.idle() {
			e.cmdKeys = e.cmdKeys[:0]
			e.cmdChanged = false
			e.cmdValid = true
		}
		e.cmdKeys = append(e.cmdKeys, k)
	}

	res := Result{Handled: true}
	switch {
	case k.Code == KeyRune && k.Ctrl && k.Rune == '/':
		e.toggleComment()
	case e.mode == Insert:
		e.insertKey(k)
	case e.mode == Normal:
		e.normalKey(k, &res)
	default:
		e.visualKey(k)
	}

	if e.idle() {
		// Only a command that started in Normal mode can be replayed; text
		// typed in the Insert mode a fresh editor starts in cannot.
		if !e.replaying && e.cmdValid && e.cmdChanged && !e.skipRecord {
			e.lastChange = append(e.lastChange[:0], e.cmdKeys...)
		}
		e.cmdValid = false
		e.skipRecord = false
		e.grouping = false
	}

	if e.mode == Visual || e.mode == VisualLine {
		e.marks.set = true
		e.marks.from, e.marks.to = min(e.anchor.Row, e.cur.Row), max(e.anchor.Row, e.cur.Row)
	}

	res.Changed = e.rev != revBefore
	res.Moved = e.cur != curBefore || e.mode != modeBefore
	return res
}

// EnterNormal goes back to Normal mode from any mode, as Esc does, and drops a
// half typed command. Unlike Esc in Normal mode it never asks to leave.
func (e *Editor) EnterNormal() {
	if e.mode == Normal {
		e.pend = pending{}
		return
	}

	e.Handle(Key{Code: KeyEsc})
}

// idle reports whether the editor waits for the first key of a new command.
func (e *Editor) idle() bool {
	return e.mode == Normal && e.pend.empty()
}

// ---------------------------------------------------------------------------
// Undo / redo
// ---------------------------------------------------------------------------

func (e *Editor) snapshot() snapshot {
	return snapshot{lines: copyLines(e.lines), cur: e.cur}
}

// pushUndo records the current state unconditionally.
func (e *Editor) pushUndo() {
	e.undo = append(e.undo, e.snapshot())
	if len(e.undo) > maxUndo {
		e.undo = append(e.undo[:0], e.undo[len(e.undo)-maxUndo:]...)
	}
	e.redo = e.redo[:0]
}

// checkpoint records the state before the first modification of a command.
// Every later modification of the same command, including a whole insert
// session, shares that one undo step.
func (e *Editor) checkpoint() {
	if e.grouping {
		return
	}
	e.grouping = true
	e.pushUndo()
}

func (e *Editor) undoN(n int) {
	for i := 0; i < n && len(e.undo) > 0; i++ {
		e.redo = append(e.redo, e.snapshot())
		prev := e.undo[len(e.undo)-1]
		e.undo = e.undo[:len(e.undo)-1]
		e.lines, e.cur = prev.lines, prev.cur
		e.rev++
	}
	e.afterHistory()
}

func (e *Editor) redoN(n int) {
	for i := 0; i < n && len(e.redo) > 0; i++ {
		e.undo = append(e.undo, e.snapshot())
		next := e.redo[len(e.redo)-1]
		e.redo = e.redo[:len(e.redo)-1]
		e.lines, e.cur = next.lines, next.cur
		e.rev++
	}
	e.afterHistory()
}

func (e *Editor) afterHistory() {
	e.skipRecord = true
	e.grouping = false
	e.autoIndented = -1
	e.clampNormal()
	e.setWant()
}

// ---------------------------------------------------------------------------
// Buffer primitives
// ---------------------------------------------------------------------------

func (e *Editor) line(row int) string {
	if row < 0 || row >= len(e.lines) {
		return ""
	}
	return e.lines[row]
}

func (e *Editor) lastRow() int {
	return len(e.lines) - 1
}

// touch marks the buffer as modified by the running command.
func (e *Editor) touch() {
	e.rev++
	e.cmdChanged = true
}

// clampNormal keeps the cursor on a character, as Normal mode requires.
func (e *Editor) clampNormal() {
	e.cur.Row = min(max(e.cur.Row, 0), e.lastRow())
	line := e.lines[e.cur.Row]
	if e.cur.Col >= len(line) {
		e.cur.Col = lastRuneCol(line)
	}
	if e.cur.Col < 0 {
		e.cur.Col = 0
	}
}

// clampInsert allows the cursor to sit after the last character.
func (e *Editor) clampInsert() {
	e.cur.Row = min(max(e.cur.Row, 0), e.lastRow())
	e.cur.Col = min(max(e.cur.Col, 0), len(e.lines[e.cur.Row]))
}

// setWant remembers the current column for vertical motions.
func (e *Editor) setWant() {
	e.want = runeIndex(e.line(e.cur.Row), e.cur.Col)
	e.wantEnd = false
}

// colForWant maps the remembered column onto row.
func (e *Editor) colForWant(row int) int {
	line := e.line(row)
	if e.wantEnd {
		if e.mode == Insert {
			return len(line)
		}
		return lastRuneCol(line)
	}
	col := colOfRune(line, e.want)
	if e.mode != Insert && col >= len(line) {
		return lastRuneCol(line)
	}
	return col
}

// textRange returns the text in [a, b).
func (e *Editor) textRange(a, b Pos) string {
	if a.Row == b.Row {
		return e.line(a.Row)[a.Col:b.Col]
	}
	var sb strings.Builder
	sb.WriteString(e.line(a.Row)[a.Col:])
	for r := a.Row + 1; r < b.Row; r++ {
		sb.WriteByte('\n')
		sb.WriteString(e.lines[r])
	}
	sb.WriteByte('\n')
	sb.WriteString(e.line(b.Row)[:b.Col])
	return sb.String()
}

// deleteRange removes the text in [a, b).
func (e *Editor) deleteRange(a, b Pos) {
	if a == b {
		return
	}
	merged := e.lines[a.Row][:a.Col] + e.lines[b.Row][b.Col:]
	rest := append([]string{merged}, e.lines[b.Row+1:]...)
	e.lines = append(e.lines[:a.Row], rest...)
	e.touch()
}

// insertAt inserts text at p and returns the position after it.
func (e *Editor) insertAt(p Pos, text string) Pos {
	parts := strings.Split(text, "\n")
	line := e.lines[p.Row]
	before, after := line[:p.Col], line[p.Col:]
	if len(parts) == 1 {
		e.lines[p.Row] = before + parts[0] + after
		e.touch()
		return Pos{p.Row, p.Col + len(parts[0])}
	}
	last := parts[len(parts)-1]
	repl := make([]string, 0, len(parts))
	repl = append(repl, before+parts[0])
	repl = append(repl, parts[1:len(parts)-1]...)
	repl = append(repl, last+after)
	tail := append(repl, e.lines[p.Row+1:]...)
	e.lines = append(e.lines[:p.Row], tail...)
	e.touch()
	return Pos{p.Row + len(parts) - 1, len(last)}
}

// deleteLines removes rows from..to (inclusive) and returns them.
func (e *Editor) deleteLines(from, to int) []string {
	removed := copyLines(e.lines[from : to+1])
	e.lines = append(e.lines[:from], e.lines[to+1:]...)
	if len(e.lines) == 0 {
		e.lines = []string{""}
	}
	e.touch()
	return removed
}

// insertLines inserts lines before row at.
func (e *Editor) insertLines(at int, lines []string) {
	tail := append(copyLines(lines), e.lines[at:]...)
	e.lines = append(e.lines[:at], tail...)
	e.touch()
}

// setLine replaces one line.
func (e *Editor) setLine(row int, text string) {
	if e.lines[row] == text {
		return
	}
	e.lines[row] = text
	e.touch()
}

func (e *Editor) yank(text string, linewise bool) {
	e.reg = register{text: text, linewise: linewise}
}

// notifyYank hands the register to the yank hook.
func (e *Editor) notifyYank() {
	if e.onYank == nil {
		return
	}
	if e.reg.linewise {
		e.onYank(e.reg.text + "\n")
		return
	}
	e.onYank(e.reg.text)
}
