package vimedit

import (
	"strings"
	"unicode/utf8"
)

// insertKey handles a key press in Insert mode.
func (e *Editor) insertKey(k Key) {
	switch k.Code {
	case KeyEsc:
		e.leaveInsert()
	case KeyEnter:
		e.insertNewline()
	case KeyBackspace:
		e.insertBackspace()
	case KeyDelete:
		e.insertDelete()
	case KeyTab:
		e.insertIndent()
	case KeyBacktab:
		e.dedentLine()
	case KeyLeft:
		if k.Ctrl {
			e.cur = e.wordBackward(e.cur, false)
		} else {
			e.insertLeft()
		}
		e.setWant()
	case KeyRight:
		if k.Ctrl {
			e.cur = e.wordForward(e.cur, false)
		} else {
			e.insertRight()
		}
		e.setWant()
	case KeyUp:
		e.insertVertical(-1)
	case KeyDown:
		e.insertVertical(1)
	case KeyPageUp:
		e.insertVertical(-(e.pageSize - 2))
	case KeyPageDown:
		e.insertVertical(e.pageSize - 2)
	case KeyHome:
		e.cur.Col = 0
		e.setWant()
	case KeyEnd:
		e.cur.Col = len(e.line(e.cur.Row))
		e.setWant()
	case KeyRune:
		if k.Ctrl {
			e.insertCtrl(k.Rune)
			return
		}
		e.insertRune(k.Rune)
	}
}

// leaveInsert implements Esc in Insert mode.
func (e *Editor) leaveInsert() {
	if e.autoIndented == e.cur.Row && isBlankLine(e.line(e.cur.Row)) {
		e.setLine(e.cur.Row, "")
		e.cur.Col = 0
	}
	e.autoIndented = -1
	e.mode = Normal
	e.pend = pending{}
	line := e.line(e.cur.Row)
	if e.cur.Col > 0 {
		e.cur.Col = prevCol(line, min(e.cur.Col, len(line)))
	}
	e.clampNormal()
	e.setWant()
}

func (e *Editor) insertRune(r rune) {
	e.checkpoint()
	if isCaseBoundary(r) {
		e.applyAutoCase()
	}
	e.autoIndented = -1
	row := e.cur.Row
	line := e.lines[row]
	col := min(e.cur.Col, len(line))
	s := string(r)
	e.lines[row] = line[:col] + s + line[col:]
	e.cur.Col = col + len(s)
	e.touch()
	e.setWant()
}

func (e *Editor) insertNewline() {
	e.checkpoint()
	e.applyAutoCase()
	row := e.cur.Row
	line := e.lines[row]
	col := min(e.cur.Col, len(line))
	before, after := line[:col], line[col:]

	indent := leadingWhitespace(before)
	if e.autoIndented == row && isBlankLine(before) {
		// Nothing was typed after the automatic indent: drop it again.
		before = ""
	}
	e.lines[row] = before
	e.insertLines(row+1, []string{indent + after})
	e.cur = Pos{row + 1, len(indent)}
	e.autoIndented = -1
	if indent != "" {
		e.autoIndented = row + 1
	}
	e.setWant()
}

// insertBackspace deletes the character before the cursor. In leading
// indentation made of spaces it removes a whole indent unit, so Backspace
// undoes Tab.
func (e *Editor) insertBackspace() {
	row, col := e.cur.Row, e.cur.Col
	line := e.line(row)
	col = min(col, len(line))
	if col == 0 {
		if row == 0 {
			return
		}
		e.checkpoint()
		prev := e.lines[row-1]
		e.lines[row-1] = prev + line
		e.lines = append(e.lines[:row], e.lines[row+1:]...)
		e.cur = Pos{row - 1, len(prev)}
		e.touch()
		e.setWant()
		return
	}

	e.checkpoint()
	e.autoIndented = -1
	start := prevCol(line, col)
	before := line[:col]
	if n := len(e.indent); n > 0 && len(before) >= n && len(before)%n == 0 && strings.Trim(before, " ") == "" {
		start = col - n
	}
	e.lines[row] = line[:start] + line[col:]
	e.cur.Col = start
	e.touch()
	e.setWant()
}

func (e *Editor) insertDelete() {
	row := e.cur.Row
	line := e.line(row)
	col := min(e.cur.Col, len(line))
	switch {
	case col < len(line):
		e.checkpoint()
		e.lines[row] = line[:col] + line[nextCol(line, col):]
		e.touch()
	case row < e.lastRow():
		e.checkpoint()
		e.lines[row] = line + e.lines[row+1]
		e.lines = append(e.lines[:row+1], e.lines[row+2:]...)
		e.touch()
	}
}

// insertIndent implements Tab: it inserts one indent unit (two spaces).
func (e *Editor) insertIndent() {
	e.checkpoint()
	e.applyAutoCase()
	e.autoIndented = -1
	row := e.cur.Row
	line := e.lines[row]
	col := min(e.cur.Col, len(line))
	e.lines[row] = line[:col] + e.indent + line[col:]
	e.cur.Col = col + len(e.indent)
	e.touch()
	e.setWant()
}

// dedentLine implements Shift-Tab and Ctrl-D: it removes one indent unit
// from the start of the current line.
func (e *Editor) dedentLine() {
	row := e.cur.Row
	stripped, removed := e.removeIndent(e.lines[row])
	if removed == 0 {
		return
	}
	e.checkpoint()
	e.lines[row] = stripped
	e.cur.Col = max(e.cur.Col-removed, 0)
	e.touch()
	e.setWant()
}

func (e *Editor) indentLine() {
	row := e.cur.Row
	e.checkpoint()
	e.lines[row] = e.indent + e.lines[row]
	e.cur.Col += len(e.indent)
	e.touch()
	e.setWant()
}

func (e *Editor) insertLeft() {
	line := e.line(e.cur.Row)
	switch {
	case e.cur.Col > 0:
		e.cur.Col = prevCol(line, min(e.cur.Col, len(line)))
	case e.cur.Row > 0:
		e.cur.Row--
		e.cur.Col = len(e.line(e.cur.Row))
	}
}

func (e *Editor) insertRight() {
	line := e.line(e.cur.Row)
	switch {
	case e.cur.Col < len(line):
		e.cur.Col = nextCol(line, e.cur.Col)
	case e.cur.Row < e.lastRow():
		e.cur.Row++
		e.cur.Col = 0
	}
}

func (e *Editor) insertVertical(delta int) {
	row := min(max(e.cur.Row+delta, 0), e.lastRow())
	e.cur = Pos{row, e.colForWant(row)}
}

func (e *Editor) insertCtrl(r rune) {
	switch r {
	case 'w':
		e.deleteWordBack()
	case 'u':
		e.deleteToLineStart()
	case 'k':
		e.deleteToLineEnd()
	case 't':
		e.indentLine()
	case 'd':
		e.dedentLine()
	case 'h':
		e.insertBackspace()
	case 'j', 'm':
		e.insertNewline()
	}
}

func (e *Editor) deleteWordBack() {
	row := e.cur.Row
	line := e.line(row)
	col := min(e.cur.Col, len(line))
	if col == 0 {
		e.insertBackspace()
		return
	}
	start := col
	for start > 0 && classAt(line, prevCol(line, start), false) == classBlank {
		start = prevCol(line, start)
	}
	if start > 0 {
		cls := classAt(line, prevCol(line, start), false)
		for start > 0 && classAt(line, prevCol(line, start), false) == cls {
			start = prevCol(line, start)
		}
	}
	e.checkpoint()
	e.lines[row] = line[:start] + line[col:]
	e.cur.Col = start
	e.touch()
	e.setWant()
}

func (e *Editor) deleteToLineStart() {
	row := e.cur.Row
	line := e.line(row)
	col := min(e.cur.Col, len(line))
	if col == 0 {
		return
	}
	e.checkpoint()
	e.lines[row] = line[col:]
	e.cur.Col = 0
	e.touch()
	e.setWant()
}

func (e *Editor) deleteToLineEnd() {
	row := e.cur.Row
	line := e.line(row)
	col := min(e.cur.Col, len(line))
	if col >= len(line) {
		return
	}
	e.checkpoint()
	e.lines[row] = line[:col]
	e.touch()
}

// ---------------------------------------------------------------------------
// Auto-casing
// ---------------------------------------------------------------------------

// isCaseBoundary reports whether typing r finishes a word.
func isCaseBoundary(r rune) bool {
	switch r {
	case ' ', '\t', ';', ',', '(', ')', '\'', '"':
		return true
	}
	return false
}

// isWordStop reports whether r separates words when looking back for the word
// that was just typed.
func isWordStop(r rune) bool {
	switch r {
	case ' ', '\t', ';', ',', '(', ')', '\'', '"', '=', '<', '>', '!', '+', '-', '*', '/':
		return true
	}
	return false
}

// applyAutoCase lets the auto-case hook rewrite the word before the cursor.
// Nothing is rewritten inside a string literal or after a line comment.
func (e *Editor) applyAutoCase() {
	if e.autoCase == nil {
		return
	}
	row := e.cur.Row
	line := e.lines[row]
	end := min(e.cur.Col, len(line))
	start := end
	for start > 0 && !isWordStop(runeAt(line, prevCol(line, start))) {
		start = prevCol(line, start)
	}
	if start == end {
		return
	}
	head := line[:start]
	if strings.Count(head, "'")%2 == 1 || strings.Contains(head, "--") {
		return
	}
	repl, ok := e.autoCase(line[start:end])
	if !ok || repl == line[start:end] {
		return
	}
	e.lines[row] = head + repl + line[end:]
	e.cur.Col = start + len(repl)
	e.touch()
}

// Complete replaces the n bytes in front of the cursor with text, e.g. the
// word being typed with the chosen completion. It only works in Insert mode.
func (e *Editor) Complete(n int, text string) {
	if e.mode != Insert {
		return
	}
	e.checkpoint()
	row := e.cur.Row
	line := e.lines[row]
	col := min(e.cur.Col, len(line))
	from := min(max(col-n, 0), col)
	for from > 0 && from < len(line) && !utf8.RuneStart(line[from]) {
		from--
	}
	text = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(text)
	e.lines[row] = line[:from] + text + line[col:]
	e.cur.Col = from + len(text)
	e.autoIndented = -1
	e.touch()
	e.setWant()
}
