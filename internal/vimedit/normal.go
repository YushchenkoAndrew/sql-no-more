package vimedit

import (
	"strconv"
	"strings"
)

// pending collects the keys of a command that is not complete yet.
type pending struct {
	count   int    // count typed before the operator
	op      string // d, c, y, >, <, gu, gU or g~
	opCount int    // count typed after the operator
	prefix  string // g, f, F, t, T, r, i, a or "
	display []rune
}

func (p *pending) empty() bool {
	return len(p.display) == 0
}

func (p *pending) hasCount() bool {
	return p.count > 0 || p.opCount > 0
}

// effective returns the multiplied count of a command like 2d3w.
func (p *pending) effective() (count int, has bool) {
	switch {
	case p.count > 0 && p.opCount > 0:
		return p.count * p.opCount, true
	case p.count > 0:
		return p.count, true
	case p.opCount > 0:
		return p.opCount, true
	}
	return 0, false
}

// normalKey handles a key press in Normal mode.
func (e *Editor) normalKey(k Key, res *Result) {
	if k.Code == KeyEsc {
		if !e.pend.empty() {
			e.pend = pending{}
			return
		}
		res.Leave = true
		return
	}

	switch k.Code {
	case KeyPageDown:
		e.pend = pending{}
		e.moveRows(e.pageSize - 2)
		return
	case KeyPageUp:
		e.pend = pending{}
		e.moveRows(-(e.pageSize - 2))
		return
	}

	if k.Ctrl {
		e.normalCtrl(k)
		return
	}

	r, ok := commandRune(k)
	if !ok {
		e.pend = pending{}
		return
	}
	// Arguments of f, t, r, i, a ... must be real characters.
	if e.pend.prefix != "" && e.pend.prefix != "g" && k.Code != KeyRune {
		e.pend = pending{}
		return
	}
	e.normalRune(r)
}

// commandRune maps navigation keys onto the vim command they stand for.
func commandRune(k Key) (rune, bool) {
	switch k.Code {
	case KeyRune:
		return k.Rune, true
	case KeyLeft, KeyBackspace:
		return 'h', true
	case KeyRight:
		return 'l', true
	case KeyUp:
		return 'k', true
	case KeyDown:
		return 'j', true
	case KeyHome:
		return '0', true
	case KeyEnd:
		return '$', true
	case KeyDelete:
		return 'x', true
	case KeyEnter:
		return '+', true
	}
	return 0, false
}

func (e *Editor) normalCtrl(k Key) {
	p := &e.pend
	count, _ := p.effective()
	n := max(count, 1)
	*p = pending{}

	switch k.Rune {
	case 'r':
		e.redoN(n)
	case 'd':
		e.moveRows(n * max(e.pageSize/2, 1))
	case 'u':
		e.moveRows(-n * max(e.pageSize/2, 1))
	case 'f':
		e.moveRows(n * (e.pageSize - 2))
	case 'b':
		e.moveRows(-n * (e.pageSize - 2))
	}
}

// moveRows moves the cursor by delta rows, keeping the remembered column.
func (e *Editor) moveRows(delta int) {
	row := min(max(e.cur.Row+delta, 0), e.lastRow())
	e.cur = Pos{row, e.colForWant(row)}
}

func (e *Editor) normalRune(r rune) {
	p := &e.pend
	p.display = append(p.display, r)

	switch p.prefix {
	case "f", "F", "t", "T":
		e.runFind(rune(p.prefix[0]), r)
		return
	case "r":
		e.replaceChars(r)
		return
	case "i", "a":
		e.runObject(p.prefix == "i", r)
		return
	case "g":
		p.prefix = ""
		e.gCommand(r)
		return
	case "\"":
		// Only the unnamed register exists; the register name is ignored.
		p.prefix = ""
		return
	}

	if len(p.op) == 2 && rune(p.op[1]) == r {
		// guu, gUU and g~~ work on whole lines.
		count, _ := p.effective()
		op := p.op
		e.pend = pending{}
		e.lineOp(op, max(count, 1))
		return
	}

	if (r >= '1' && r <= '9') || (r == '0' && p.hasCount()) {
		if p.op != "" {
			p.opCount = p.opCount*10 + int(r-'0')
		} else {
			p.count = p.count*10 + int(r-'0')
		}
		return
	}

	switch r {
	case 'd', 'c', 'y', '>', '<':
		e.operatorKey(string(r))
		return
	case 'g', 'f', 'F', 't', 'T', '"':
		p.prefix = string(r)
		return
	case 'i', 'a':
		if p.op != "" {
			p.prefix = string(r)
			return
		}
	case 'r':
		if p.op == "" {
			p.prefix = "r"
			return
		}
	}

	count, hasCount := p.effective()
	if _, known, _ := e.evalMotion(string(r), count, hasCount, p.op); known {
		e.runMotion(string(r), count, hasCount)
		return
	}
	if p.op != "" {
		// Not a valid motion for the pending operator.
		e.pend = pending{}
		return
	}
	e.command(r, count, hasCount)
}

// runMotion evaluates a motion and either moves the cursor or applies the
// pending operator to the text it covers.
func (e *Editor) runMotion(key string, count int, hasCount bool) {
	op := e.pend.op
	var (
		m  motion
		ok bool
	)
	if op == "c" && (key == "w" || key == "W") && classAt(e.line(e.cur.Row), e.cur.Col, key == "W") != classBlank {
		// "cw" changes up to the end of the word, like "ce".
		m = motion{to: e.changeWordEnd(max(count, 1), key == "W"), inclusive: true}
		ok = true
	} else {
		m, _, ok = e.evalMotion(key, count, hasCount, op)
	}
	if !ok {
		e.pend = pending{}
		return
	}
	e.finishMotion(m, op)
}

func (e *Editor) finishMotion(m motion, op string) {
	e.pend = pending{}
	if op == "" {
		e.moveTo(m)
		return
	}
	e.applyOp(op, e.motionRegion(m))
}

// moveTo moves the cursor to the target of a motion.
func (e *Editor) moveTo(m motion) {
	e.cur = m.to
	e.clampNormal()
	if m.vertical {
		return
	}
	e.setWant()
	if m.toEnd {
		e.wantEnd = true
	}
}

// motionRegion converts a motion starting at the cursor into the region an
// operator works on.
func (e *Editor) motionRegion(m motion) region {
	a, b := e.cur, m.to
	if b.less(a) {
		a, b = b, a
	}
	if m.linewise {
		return region{a: a, b: b, linewise: true}
	}
	if m.inclusive {
		b.Col = nextCol(e.line(b.Row), b.Col)
		return region{a: a, b: b}
	}
	// An exclusive motion that ends in column 0 of a later line stops at the
	// end of the previous line; when it also starts at the first non-blank
	// the operation covers whole lines (":help o_v").
	if b.Col == 0 && b.Row > a.Row {
		b = Pos{b.Row - 1, len(e.line(b.Row - 1))}
		if a.Col <= firstNonBlank(e.line(a.Row)) {
			return region{a: a, b: b, linewise: true}
		}
	}
	return region{a: a, b: b}
}

func (e *Editor) runFind(kind, ch rune) {
	p := &e.pend
	count, _ := p.effective()
	op := p.op
	p.prefix = ""
	e.find = findState{kind: kind, char: ch}
	m, ok := e.evalFind(kind, ch, count, false)
	if !ok {
		e.pend = pending{}
		return
	}
	e.finishMotion(m, op)
}

func (e *Editor) runObject(inner bool, ch rune) {
	op := e.pend.op
	e.pend = pending{}
	rg, ok := e.textObject(inner, ch)
	if !ok || op == "" {
		return
	}
	e.applyOp(op, rg)
}

func (e *Editor) gCommand(r rune) {
	p := &e.pend
	switch r {
	case 'g':
		count, hasCount := p.effective()
		e.runMotion("gg", count, hasCount)
	case 'u', 'U', '~':
		op := "g" + string(r)
		switch p.op {
		case "":
			p.op = op
		case op:
			count, _ := p.effective()
			e.pend = pending{}
			e.lineOp(op, max(count, 1))
		default:
			e.pend = pending{}
		}
	default:
		e.pend = pending{}
	}
}

func (e *Editor) operatorKey(op string) {
	p := &e.pend
	if p.op == "" {
		p.op = op
		return
	}
	if p.op == op {
		count, _ := p.effective()
		e.pend = pending{}
		e.lineOp(op, max(count, 1))
		return
	}
	e.pend = pending{}
}

// lineOp applies op to n lines starting at the cursor (dd, yy, cc, >>, <<).
func (e *Editor) lineOp(op string, n int) {
	last := min(e.cur.Row+n-1, e.lastRow())
	e.applyOp(op, region{a: Pos{e.cur.Row, 0}, b: Pos{last, 0}, linewise: true})
}

// opMotion runs op over a motion as if the user had typed both keys.
func (e *Editor) opMotion(op, key string, count int, hasCount bool) {
	e.pend = pending{op: op, display: e.pend.display}
	e.runMotion(key, count, hasCount)
}

// ---------------------------------------------------------------------------
// Operators
// ---------------------------------------------------------------------------

func (e *Editor) applyOp(op string, rg region) {
	if !rg.linewise && rg.a == rg.b && op != "c" {
		return
	}
	switch op {
	case "y":
		e.yankRegion(rg)
		e.notifyYank()
		if rg.linewise {
			e.moveToRow(rg.a.Row)
		} else {
			e.cur = rg.a
		}
		e.clampNormal()
		e.setWant()
	case "d":
		e.checkpoint()
		e.yankRegion(rg)
		e.deleteRegion(rg)
		e.clampNormal()
		e.setWant()
	case "c":
		e.checkpoint()
		e.yankRegion(rg)
		e.changeRegion(rg)
	case ">", "<":
		e.checkpoint()
		e.shiftRows(rg.a.Row, rg.b.Row, op == ">")
		e.cur = e.firstNonBlankPos(rg.a.Row)
		e.clampNormal()
		e.setWant()
	case "gu", "gU", "g~":
		e.checkpoint()
		e.caseRegion(rg, op)
		if rg.linewise {
			e.moveToRow(rg.a.Row)
		} else {
			e.cur = rg.a
		}
		e.clampNormal()
		e.setWant()
	}
}

func (e *Editor) yankRegion(rg region) {
	if rg.linewise {
		e.yank(strings.Join(e.lines[rg.a.Row:rg.b.Row+1], "\n"), true)
		return
	}
	e.yank(e.textRange(rg.a, rg.b), false)
}

func (e *Editor) deleteRegion(rg region) {
	if rg.linewise {
		e.deleteLines(rg.a.Row, rg.b.Row)
		e.cur = e.firstNonBlankPos(min(rg.a.Row, e.lastRow()))
		return
	}
	e.deleteRange(rg.a, rg.b)
	e.cur = rg.a
}

func (e *Editor) changeRegion(rg region) {
	e.mode = Insert
	if rg.linewise {
		indent := leadingWhitespace(e.line(rg.a.Row))
		tail := append([]string{indent}, e.lines[rg.b.Row+1:]...)
		e.lines = append(e.lines[:rg.a.Row], tail...)
		e.touch()
		e.cur = Pos{rg.a.Row, len(indent)}
		e.autoIndented = -1
		if indent != "" {
			e.autoIndented = rg.a.Row
		}
		return
	}
	e.deleteRange(rg.a, rg.b)
	e.cur = rg.a
	e.autoIndented = -1
}

// shiftRows indents or dedents rows from..to.
func (e *Editor) shiftRows(from, to int, right bool) {
	for row := from; row <= to; row++ {
		line := e.lines[row]
		if right {
			if !isBlankLine(line) {
				e.setLine(row, e.indent+line)
			}
			continue
		}
		stripped, _ := e.removeIndent(line)
		e.setLine(row, stripped)
	}
}

// removeIndent strips one indent level from the start of line.
func (e *Editor) removeIndent(line string) (string, int) {
	if strings.HasPrefix(line, "\t") {
		return line[1:], 1
	}
	n := 0
	for n < len(e.indent) && n < len(line) && line[n] == ' ' {
		n++
	}
	return line[n:], n
}

func (e *Editor) caseRegion(rg region, op string) {
	convert := func(s string) string {
		switch op {
		case "gu":
			return strings.ToLower(s)
		case "gU":
			return strings.ToUpper(s)
		default:
			return toggleCase(s)
		}
	}
	for row := rg.a.Row; row <= rg.b.Row; row++ {
		line := e.lines[row]
		from, to := 0, len(line)
		if !rg.linewise {
			if row == rg.a.Row {
				from = rg.a.Col
			}
			if row == rg.b.Row {
				to = rg.b.Col
			}
		}
		e.setLine(row, line[:from]+convert(line[from:to])+line[to:])
	}
}

// ---------------------------------------------------------------------------
// Commands
// ---------------------------------------------------------------------------

// command runs a Normal mode command that is not a motion or an operator.
func (e *Editor) command(r rune, count int, hasCount bool) {
	e.pend = pending{}

	n := max(count, 1)
	line := e.line(e.cur.Row)

	switch r {
	case ':':
		// A count starts the range with that many lines from the cursor.
		prefill := ""
		if hasCount && count > 1 {
			prefill = ".,.+" + strconv.Itoa(count-1)
		}

		e.openCommandLine(prefill)
	case 'i':
		e.enterInsert()
	case 'a':
		if line != "" {
			e.cur.Col = nextCol(line, e.cur.Col)
		}
		e.enterInsert()
	case 'I':
		e.cur.Col = firstNonBlank(line)
		e.enterInsert()
	case 'A':
		e.cur.Col = len(line)
		e.enterInsert()
	case 'o':
		e.openLine(true)
	case 'O':
		e.openLine(false)

	case 'x':
		e.opMotion("d", "l", count, hasCount)
	case 'X':
		e.opMotion("d", "h", count, hasCount)
	case 'D':
		e.opMotion("d", "$", count, hasCount)
	case 'C':
		e.opMotion("c", "$", count, hasCount)
	case 's':
		e.opMotion("c", "l", count, hasCount)
	case 'S':
		e.lineOp("c", n)
	case 'Y':
		e.lineOp("y", n)

	case 'p':
		e.pasteRegister(true, n)
	case 'P':
		e.pasteRegister(false, n)

	case 'u':
		e.undoN(n)
	case 'U':
		e.redoN(n)
	case '.':
		e.repeatLastChange()

	case 'J':
		e.joinLines(e.cur.Row, max(n, 2))
	case '~':
		e.toggleUnderCursor(n)

	case 'v':
		e.enterVisual(Visual)
	case 'V':
		e.enterVisual(VisualLine)
	}
}

func (e *Editor) enterInsert() {
	e.mode = Insert
	e.pend = pending{}
	e.autoIndented = -1
}

// openLine implements o and O.
func (e *Editor) openLine(below bool) {
	e.checkpoint()
	indent := leadingWhitespace(e.line(e.cur.Row))
	at := e.cur.Row
	if below {
		at++
	}
	e.insertLines(at, []string{indent})
	e.cur = Pos{at, len(indent)}
	e.autoIndented = -1
	if indent != "" {
		e.autoIndented = at
	}
	e.mode = Insert
}

func (e *Editor) pasteRegister(after bool, n int) {
	if e.reg.text == "" && !e.reg.linewise {
		return
	}
	e.checkpoint()
	if e.reg.linewise {
		lines := strings.Split(e.reg.text, "\n")
		block := make([]string, 0, len(lines)*n)
		for i := 0; i < n; i++ {
			block = append(block, lines...)
		}
		at := e.cur.Row
		if after {
			at++
		}
		e.insertLines(at, block)
		e.cur = e.firstNonBlankPos(at)
		e.setWant()
		return
	}

	text := strings.Repeat(e.reg.text, n)
	line := e.line(e.cur.Row)
	col := e.cur.Col
	if after && col < len(line) {
		col = nextCol(line, col)
	}
	end := e.insertAt(Pos{e.cur.Row, col}, text)
	if strings.Contains(text, "\n") {
		e.cur = Pos{e.cur.Row, col}
	} else {
		e.cur = Pos{end.Row, prevCol(e.line(end.Row), end.Col)}
	}
	e.clampNormal()
	e.setWant()
}

func (e *Editor) repeatLastChange() {
	if e.replaying || len(e.lastChange) == 0 {
		return
	}
	keys := append([]Key(nil), e.lastChange...)
	e.pend = pending{}
	e.replaying = true
	for _, k := range keys {
		e.Handle(k)
	}
	e.replaying = false
	e.skipRecord = true
}

// joinLines joins n lines starting at row, like J.
func (e *Editor) joinLines(row, n int) {
	last := min(row+n-1, e.lastRow())
	if last <= row {
		return
	}
	e.checkpoint()
	joined := e.lines[row]
	joinCol := len(joined)
	for r := row + 1; r <= last; r++ {
		next := strings.TrimLeft(e.lines[r], " \t")
		sep := " "
		if next == "" || joined == "" || strings.HasPrefix(next, ")") ||
			strings.HasSuffix(joined, " ") || strings.HasSuffix(joined, "\t") {
			sep = ""
		}
		joinCol = len(joined)
		joined += sep + next
	}
	tail := append([]string{joined}, e.lines[last+1:]...)
	e.lines = append(e.lines[:row], tail...)
	e.touch()
	e.cur = Pos{row, joinCol}
	e.clampNormal()
	e.setWant()
}

// toggleUnderCursor implements ~.
func (e *Editor) toggleUnderCursor(n int) {
	line := e.line(e.cur.Row)
	if line == "" {
		return
	}
	end := advance(line, e.cur.Col, n)
	e.checkpoint()
	e.setLine(e.cur.Row, line[:e.cur.Col]+toggleCase(line[e.cur.Col:end])+line[end:])
	e.cur.Col = end
	e.clampNormal()
	e.setWant()
}

// replaceChars implements r{char}.
func (e *Editor) replaceChars(ch rune) {
	count, _ := e.pend.effective()
	n := max(count, 1)
	e.pend = pending{}

	line := e.line(e.cur.Row)
	end := advance(line, e.cur.Col, n)
	if runeIndex(line, end)-runeIndex(line, e.cur.Col) < n {
		return
	}
	e.checkpoint()
	e.setLine(e.cur.Row, line[:e.cur.Col]+strings.Repeat(string(ch), n)+line[end:])
	e.cur.Col = prevCol(e.line(e.cur.Row), e.cur.Col+len(strings.Repeat(string(ch), n)))
	e.clampNormal()
	e.setWant()
}

// moveToRow jumps to row while keeping the cursor on the same character
// index, so a byte column is never carried over to a line with other widths.
func (e *Editor) moveToRow(row int) {
	n := runeIndex(e.line(e.cur.Row), e.cur.Col)
	e.cur.Row = min(max(row, 0), e.lastRow())
	e.cur.Col = colOfRune(e.line(e.cur.Row), n)
}
