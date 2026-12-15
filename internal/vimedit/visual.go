package vimedit

import "strings"

func (e *Editor) enterVisual(mode Mode) {
	e.mode = mode
	e.anchor = e.cur
	e.pend = pending{}
}

func (e *Editor) exitVisual() {
	e.mode = Normal
	e.pend = pending{}
	e.clampNormal()
	e.setWant()
}

// visualRegion returns the selected text as a region.
func (e *Editor) visualRegion() region {
	a, b := e.anchor, e.cur
	if b.less(a) {
		a, b = b, a
	}
	if e.mode == VisualLine {
		return region{a: a, b: b, linewise: true}
	}
	b.Col = nextCol(e.line(b.Row), b.Col)
	return region{a: a, b: b}
}

// visualKey handles a key press in Visual and Visual Line mode.
func (e *Editor) visualKey(k Key) {
	if k.Code == KeyEsc {
		e.exitVisual()
		return
	}
	switch k.Code {
	case KeyPageDown:
		e.moveRows(e.pageSize - 2)
		return
	case KeyPageUp:
		e.moveRows(-(e.pageSize - 2))
		return
	}
	if k.Ctrl {
		count, _ := e.pend.effective()
		n := max(count, 1)
		e.pend = pending{}
		switch k.Rune {
		case 'd':
			e.moveRows(n * max(e.pageSize/2, 1))
		case 'u':
			e.moveRows(-n * max(e.pageSize/2, 1))
		case 'f':
			e.moveRows(n * (e.pageSize - 2))
		case 'b':
			e.moveRows(-n * (e.pageSize - 2))
		}
		return
	}
	if k.Code == KeyRune && k.Rune == ':' && e.pend.prefix == "" {
		// The lines that are selected are the range; the selection ends.
		e.marks.set = true
		e.marks.from, e.marks.to = min(e.anchor.Row, e.cur.Row), max(e.anchor.Row, e.cur.Row)
		e.exitVisual()
		e.openCommandLine("'<,'>")

		return
	}

	r, ok := commandRune(k)
	if !ok {
		e.pend = pending{}
		return
	}
	if e.pend.prefix != "" && e.pend.prefix != "g" && k.Code != KeyRune {
		e.pend = pending{}
		return
	}
	e.visualRune(r)
}

func (e *Editor) visualRune(r rune) {
	p := &e.pend
	p.display = append(p.display, r)

	switch p.prefix {
	case "f", "F", "t", "T":
		kind := rune(p.prefix[0])
		count, _ := p.effective()
		e.pend = pending{}
		e.find = findState{kind: kind, char: r}
		if m, ok := e.evalFind(kind, r, count, false); ok {
			e.moveTo(m)
		}
		return
	case "i", "a":
		inner := p.prefix == "i"
		e.pend = pending{}
		e.selectObject(inner, r)
		return
	case "r":
		e.pend = pending{}
		e.visualReplace(r)
		return
	case "g":
		p.prefix = ""
		e.visualG(r)
		return
	case "\"":
		p.prefix = ""
		return
	}

	if (r >= '1' && r <= '9') || (r == '0' && p.count > 0) {
		p.count = p.count*10 + int(r-'0')
		return
	}

	switch r {
	case 'g', 'f', 'F', 't', 'T', 'i', 'a', 'r', '"':
		p.prefix = string(r)
		return
	case 'v':
		if e.mode == Visual {
			e.exitVisual()
		} else {
			e.mode = Visual
			e.pend = pending{}
		}
		return
	case 'V':
		if e.mode == VisualLine {
			e.exitVisual()
		} else {
			e.mode = VisualLine
			e.pend = pending{}
		}
		return
	case 'o', 'O':
		e.anchor, e.cur = e.cur, e.anchor
		e.pend = pending{}
		e.setWant()
		return
	}

	count, hasCount := p.effective()
	if m, known, ok := e.evalMotion(string(r), count, hasCount, ""); known {
		e.pend = pending{}
		if ok {
			e.moveTo(m)
		}
		return
	}

	e.pend = pending{}
	e.visualCommand(r)
}

func (e *Editor) visualG(r rune) {
	p := &e.pend
	switch r {
	case 'g':
		count, hasCount := p.effective()
		e.pend = pending{}
		if m, _, ok := e.evalMotion("gg", count, hasCount, ""); ok {
			e.moveTo(m)
		}
	case 'u', 'U', '~':
		e.pend = pending{}
		e.visualOp("g" + string(r))
	default:
		e.pend = pending{}
	}
}

// visualCommand runs an operator on the selection.
func (e *Editor) visualCommand(r rune) {
	switch r {
	case 'd', 'x':
		e.visualOp("d")
	case 'y':
		e.visualOp("y")
	case 'c', 's':
		e.visualOp("c")
	case '>':
		e.visualOp(">")
	case '<':
		e.visualOp("<")
	case 'u':
		e.visualOp("gu")
	case 'U':
		e.visualOp("gU")
	case '~':
		e.visualOp("g~")
	case 'D', 'X':
		e.mode = VisualLine
		e.visualOp("d")
	case 'Y':
		e.mode = VisualLine
		e.visualOp("y")
	case 'C', 'S', 'R':
		e.mode = VisualLine
		e.visualOp("c")
	case 'J':
		rg := e.visualRegion()
		e.mode = Normal
		e.joinLines(rg.a.Row, max(rg.b.Row-rg.a.Row+1, 2))
	case 'p', 'P':
		e.visualPaste()
	}
}

// visualOp applies op to the selection and returns to Normal mode.
func (e *Editor) visualOp(op string) {
	rg := e.visualRegion()
	e.mode = Normal
	e.pend = pending{}
	e.applyOp(op, rg)
	if op == "y" && !rg.linewise {
		e.cur = rg.a
		e.clampNormal()
	}
}

// visualReplace implements r{char} on a selection.
func (e *Editor) visualReplace(ch rune) {
	rg := e.visualRegion()
	e.mode = Normal
	e.checkpoint()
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
		n := runeIndex(line, to) - runeIndex(line, from)
		e.setLine(row, line[:from]+strings.Repeat(string(ch), n)+line[to:])
	}
	e.cur = rg.a
	if rg.linewise {
		// The old column is a byte offset into text that was just replaced.
		e.cur.Col = 0
	}
	e.clampNormal()
	e.setWant()
}

// visualPaste replaces the selection with the register contents. The
// replaced text becomes the new register content, as in vim.
func (e *Editor) visualPaste() {
	if e.reg.text == "" && !e.reg.linewise {
		return
	}
	pasted := e.reg
	rg := e.visualRegion()
	total := len(e.lines)
	e.mode = Normal
	e.checkpoint()
	e.yankRegion(rg)
	deleted := e.reg
	e.deleteRegion(rg)

	e.reg = pasted
	if rg.linewise && pasted.linewise {
		// Deleting the last rows leaves nothing below to paste in front of.
		below := rg.a.Row > e.lastRow()
		e.cur = Pos{min(rg.a.Row, e.lastRow()), 0}
		e.pasteRegister(below, 1)
		if rg.a.Row == 0 && rg.b.Row == total-1 {
			// The whole buffer was replaced: drop the empty line deleteRegion left.
			e.deleteLines(e.lastRow(), e.lastRow())
		}
	} else {
		after := rg.a.Col >= len(e.line(rg.a.Row)) && rg.a.Col > 0
		e.cur = Pos{min(rg.a.Row, e.lastRow()), rg.a.Col}
		e.clampNormal()
		e.pasteRegister(after, 1)
	}
	e.reg = deleted
	e.clampNormal()
	e.setWant()
}

// selectObject extends the selection to cover a text object.
func (e *Editor) selectObject(inner bool, ch rune) {
	rg, ok := e.textObject(inner, ch)
	if !ok {
		return
	}
	if rg.linewise {
		e.mode = VisualLine
		e.anchor = Pos{rg.a.Row, 0}
		e.cur = Pos{rg.b.Row, 0}
		return
	}
	if rg.a == rg.b {
		return
	}
	end := rg.b
	if end.Col == 0 && end.Row > rg.a.Row {
		end = Pos{end.Row - 1, len(e.line(end.Row - 1))}
	}
	e.anchor = rg.a
	e.cur = Pos{end.Row, prevCol(e.line(end.Row), end.Col)}
	e.setWant()
}
