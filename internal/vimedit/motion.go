package vimedit

import "strings"

// motion is the result of evaluating a cursor motion.
type motion struct {
	to        Pos
	linewise  bool // the motion covers whole lines when used with an operator
	inclusive bool // the character under `to` belongs to the operated text
	vertical  bool // keep the remembered column
	toEnd     bool // sticky end of line ($)
}

// region is the text an operator works on. A charwise region is [a, b); a
// linewise region covers the rows a.Row..b.Row inclusive.
type region struct {
	a, b     Pos
	linewise bool
}

// evalMotion evaluates the motion named key relative to the cursor.
//
// known is false when key is not a motion at all. ok is false when the motion
// cannot move, which cancels a pending operator. op is the pending operator
// ("" when none): operators change how a few motions behave.
func (e *Editor) evalMotion(key string, count int, hasCount bool, op string) (m motion, known, ok bool) {
	cur := e.cur
	line := e.line(cur.Row)
	n := max(count, 1)

	switch key {
	case "h", "\b":
		col := retreat(line, cur.Col, n)
		if col == cur.Col {
			return m, true, false
		}
		return motion{to: Pos{cur.Row, col}}, true, true

	case "l", " ":
		limit := lastRuneCol(line)
		if op != "" {
			limit = len(line)
		}
		col := min(advance(line, cur.Col, n), limit)
		if col == cur.Col {
			return m, true, false
		}
		return motion{to: Pos{cur.Row, col}}, true, true

	case "j", "k":
		row := cur.Row + n
		if key == "k" {
			row = cur.Row - n
		}
		if (key == "j" && cur.Row >= e.lastRow()) || (key == "k" && cur.Row <= 0) {
			return m, true, false
		}
		row = min(max(row, 0), e.lastRow())
		return motion{to: Pos{row, e.colForWant(row)}, linewise: true, vertical: true}, true, true

	case "0":
		return motion{to: Pos{cur.Row, 0}}, true, true

	case "^":
		col := min(firstNonBlank(line), lastRuneCol(line))
		if op != "" {
			col = firstNonBlank(line)
		}
		return motion{to: Pos{cur.Row, col}}, true, true

	case "$":
		row := min(cur.Row+n-1, e.lastRow())
		target := e.line(row)
		return motion{to: Pos{row, lastRuneCol(target)}, inclusive: true, toEnd: true}, true, true

	case "w", "W":
		big := key == "W"
		to := cur
		for i := 0; i < n; i++ {
			next := e.wordForward(to, big)
			if op != "" && i == n-1 && next.Row > to.Row {
				// "dw" on the last word of a line must not join the next line.
				next = Pos{to.Row, len(e.line(to.Row))}
			}
			to = next
		}
		if to == cur {
			return m, true, false
		}
		return motion{to: to}, true, true

	case "b", "B":
		big := key == "B"
		to := cur
		for i := 0; i < n; i++ {
			to = e.wordBackward(to, big)
		}
		if to == cur {
			return m, true, false
		}
		return motion{to: to}, true, true

	case "e", "E":
		big := key == "E"
		to := cur
		for i := 0; i < n; i++ {
			to = e.wordEnd(to, big)
		}
		if to == cur {
			return m, true, false
		}
		return motion{to: to, inclusive: true}, true, true

	case "gg", "G":
		row := e.lastRow()
		if key == "gg" {
			row = 0
		}
		if hasCount {
			row = min(count-1, e.lastRow())
		}
		row = max(row, 0)
		return motion{to: e.firstNonBlankPos(row), linewise: true}, true, true

	case "+", "-":
		row := cur.Row + n
		if key == "-" {
			row = cur.Row - n
		}
		if row < 0 || row > e.lastRow() {
			return m, true, false
		}
		return motion{to: e.firstNonBlankPos(row), linewise: true}, true, true

	case "}", "{":
		to := cur
		for i := 0; i < n; i++ {
			to = e.paragraphJump(to, key == "}")
		}
		if to == cur {
			return m, true, false
		}
		return motion{to: to}, true, true

	case "%":
		to, found := e.matchBracket(cur)
		if !found {
			return m, true, false
		}
		return motion{to: to, inclusive: true}, true, true

	case ";", ",":
		if e.find.kind == 0 {
			return m, true, false
		}
		kind := e.find.kind
		if key == "," {
			kind = swapFindDirection(kind)
		}
		fm, found := e.evalFind(kind, e.find.char, n, true)
		return fm, true, found
	}
	return m, false, false
}

func swapFindDirection(kind rune) rune {
	switch kind {
	case 'f':
		return 'F'
	case 'F':
		return 'f'
	case 't':
		return 'T'
	default:
		return 't'
	}
}

// evalFind implements f, F, t and T. repeat is set for ; and , so that a
// repeated t/T does not get stuck in front of the character it stopped at.
func (e *Editor) evalFind(kind, ch rune, count int, repeat bool) (motion, bool) {
	line := e.line(e.cur.Row)
	forward := kind == 'f' || kind == 't'
	till := kind == 't' || kind == 'T'
	n := max(count, 1)

	start := e.cur.Col
	if repeat && till {
		if forward {
			start = nextCol(line, start)
		} else {
			start = prevCol(line, start)
		}
	}

	target, found, pos := -1, 0, start
	if forward {
		for {
			pos = nextCol(line, pos)
			if pos >= len(line) {
				break
			}
			if runeAt(line, pos) == ch {
				found++
				if found == n {
					target = pos
					break
				}
			}
		}
	} else {
		for pos > 0 {
			pos = prevCol(line, pos)
			if runeAt(line, pos) == ch {
				found++
				if found == n {
					target = pos
					break
				}
			}
		}
	}
	if target < 0 {
		return motion{}, false
	}
	if till {
		if forward {
			target = prevCol(line, target)
		} else {
			target = nextCol(line, target)
		}
	}
	return motion{to: Pos{e.cur.Row, target}, inclusive: forward}, true
}

func (e *Editor) firstNonBlankPos(row int) Pos {
	line := e.line(row)
	return Pos{row, min(firstNonBlank(line), lastRuneCol(line))}
}

// wordForward implements the w and W motions. The end of a line counts as
// white space, except that an empty line is a word of its own.
func (e *Editor) wordForward(p Pos, big bool) Pos {
	line := e.line(p.Row)
	if p.Col < len(line) {
		if cls := classAt(line, p.Col, big); cls != classBlank {
			for p.Col < len(line) && classAt(line, p.Col, big) == cls {
				p.Col = nextCol(line, p.Col)
			}
		}
	}
	for {
		line = e.line(p.Row)
		if p.Col >= len(line) {
			if p.Row >= e.lastRow() {
				return Pos{p.Row, len(line)}
			}
			p = Pos{p.Row + 1, 0}
			if e.line(p.Row) == "" {
				return p
			}
			continue
		}
		if classAt(line, p.Col, big) != classBlank {
			return p
		}
		p.Col = nextCol(line, p.Col)
	}
}

// wordBackward implements the b and B motions.
func (e *Editor) wordBackward(p Pos, big bool) Pos {
	for {
		line := e.line(p.Row)
		if p.Col == 0 {
			if p.Row == 0 {
				return p
			}
			p.Row--
			p.Col = len(e.line(p.Row))
			if p.Col == 0 {
				return p
			}
			continue
		}
		prev := prevCol(line, p.Col)
		if classAt(line, prev, big) != classBlank {
			break
		}
		p.Col = prev
	}
	line := e.line(p.Row)
	cls := classAt(line, prevCol(line, p.Col), big)
	for p.Col > 0 && classAt(line, prevCol(line, p.Col), big) == cls {
		p.Col = prevCol(line, p.Col)
	}
	return p
}

// wordEnd implements the e and E motions.
func (e *Editor) wordEnd(p Pos, big bool) Pos {
	p.Col = nextCol(e.line(p.Row), p.Col)
	var line string
	for {
		line = e.line(p.Row)
		if p.Col >= len(line) {
			if p.Row >= e.lastRow() {
				return Pos{p.Row, lastRuneCol(line)}
			}
			p = Pos{p.Row + 1, 0}
			continue
		}
		if classAt(line, p.Col, big) != classBlank {
			break
		}
		p.Col = nextCol(line, p.Col)
	}
	cls := classAt(line, p.Col, big)
	for {
		next := nextCol(line, p.Col)
		if next < len(line) && classAt(line, next, big) == cls {
			p.Col = next
			continue
		}
		return p
	}
}

// changeWordEnd is the end used by "cw": the change stops at the end of the
// word under the cursor rather than at the start of the next one.
func (e *Editor) changeWordEnd(count int, big bool) Pos {
	line := e.line(e.cur.Row)
	p := e.cur
	cls := classAt(line, p.Col, big)
	for {
		next := nextCol(line, p.Col)
		if next < len(line) && classAt(line, next, big) == cls {
			p.Col = next
			continue
		}
		break
	}
	for i := 1; i < count; i++ {
		p = e.wordEnd(p, big)
	}
	return p
}

// paragraphJump implements { and }.
func (e *Editor) paragraphJump(p Pos, forward bool) Pos {
	row := p.Row
	if forward {
		for row <= e.lastRow() && isBlankLine(e.lines[row]) {
			row++
		}
		for row <= e.lastRow() && !isBlankLine(e.lines[row]) {
			row++
		}
		if row > e.lastRow() {
			return Pos{e.lastRow(), len(e.lines[e.lastRow()])}
		}
		return Pos{row, 0}
	}
	for row >= 0 && isBlankLine(e.lines[row]) {
		row--
	}
	for row >= 0 && !isBlankLine(e.lines[row]) {
		row--
	}
	if row < 0 {
		return Pos{0, 0}
	}
	return Pos{row, 0}
}

const bracketChars = "()[]{}"

// matchBracket implements %: it finds the first bracket at or after the
// cursor on the line and returns the position of its partner.
func (e *Editor) matchBracket(p Pos) (Pos, bool) {
	line := e.line(p.Row)
	col := p.Col
	for col < len(line) && !strings.ContainsRune(bracketChars, rune(line[col])) {
		col++
	}
	if col >= len(line) {
		return p, false
	}
	open := rune(line[col])
	var partner rune
	forward := true
	switch open {
	case '(':
		partner = ')'
	case '[':
		partner = ']'
	case '{':
		partner = '}'
	case ')':
		partner, open, forward = '(', ')', false
	case ']':
		partner, open, forward = '[', ']', false
	default:
		partner, open, forward = '{', '}', false
	}
	return e.scanBracket(Pos{p.Row, col}, open, partner, forward)
}

// scanBracket walks from start (exclusive) to the bracket that balances the
// one at start.
func (e *Editor) scanBracket(start Pos, open, partner rune, forward bool) (Pos, bool) {
	depth := 0
	row, col := start.Row, start.Col
	for {
		line := e.line(row)
		if forward {
			col++
			for col >= len(line) {
				row++
				if row > e.lastRow() {
					return start, false
				}
				line = e.line(row)
				col = 0
				if line != "" {
					break
				}
			}
		} else {
			col--
			for col < 0 {
				row--
				if row < 0 {
					return start, false
				}
				line = e.line(row)
				col = len(line) - 1
			}
		}
		if col < 0 || col >= len(line) {
			continue
		}
		switch rune(line[col]) {
		case open:
			depth++
		case partner:
			if depth == 0 {
				return Pos{row, col}, true
			}
			depth--
		}
	}
}

// ---------------------------------------------------------------------------
// Text objects
// ---------------------------------------------------------------------------

// textObject returns the region for the object ch ("w", "\"", "(" ...).
func (e *Editor) textObject(inner bool, ch rune) (region, bool) {
	switch ch {
	case 'w':
		return e.wordObject(inner, false)
	case 'W':
		return e.wordObject(inner, true)
	case '"', '\'', '`':
		return e.quoteObject(inner, ch)
	case '(', ')', 'b':
		return e.bracketObject(inner, '(', ')')
	case '[', ']':
		return e.bracketObject(inner, '[', ']')
	case '{', '}', 'B':
		return e.bracketObject(inner, '{', '}')
	case 'p':
		return e.paragraphObject(inner)
	}
	return region{}, false
}

func (e *Editor) wordObject(inner, big bool) (region, bool) {
	row := e.cur.Row
	line := e.line(row)
	if line == "" {
		return region{a: e.cur, b: e.cur}, true
	}
	col := min(e.cur.Col, lastRuneCol(line))
	cls := classAt(line, col, big)

	start := col
	for start > 0 && classAt(line, prevCol(line, start), big) == cls {
		start = prevCol(line, start)
	}
	end := col
	for end < len(line) && classAt(line, end, big) == cls {
		end = nextCol(line, end)
	}
	if inner {
		return region{a: Pos{row, start}, b: Pos{row, end}}, true
	}

	if cls == classBlank {
		// Blanks plus the word that follows them.
		if end < len(line) {
			next := classAt(line, end, big)
			for end < len(line) && classAt(line, end, big) == next {
				end = nextCol(line, end)
			}
		}
		return region{a: Pos{row, start}, b: Pos{row, end}}, true
	}
	// The word plus trailing blanks, or leading blanks when there are none.
	trail := end
	for trail < len(line) && classAt(line, trail, big) == classBlank {
		trail = nextCol(line, trail)
	}
	if trail == end {
		for start > 0 && classAt(line, prevCol(line, start), big) == classBlank {
			start = prevCol(line, start)
		}
	}
	return region{a: Pos{row, start}, b: Pos{row, trail}}, true
}

func (e *Editor) quoteObject(inner bool, q rune) (region, bool) {
	row := e.cur.Row
	line := e.line(row)

	var quotes []int
	for i, r := range line {
		if r == q && (i == 0 || line[i-1] != '\\') {
			quotes = append(quotes, i)
		}
	}
	col := e.cur.Col
	open, closeAt := -1, -1
	for i := 0; i+1 < len(quotes); i += 2 {
		if quotes[i] <= col && col <= quotes[i+1] {
			open, closeAt = quotes[i], quotes[i+1]
			break
		}
		if quotes[i] > col {
			open, closeAt = quotes[i], quotes[i+1]
			break
		}
	}
	if open < 0 {
		return region{}, false
	}
	if inner {
		return region{a: Pos{row, nextCol(line, open)}, b: Pos{row, closeAt}}, true
	}
	end := nextCol(line, closeAt)
	trail := end
	for trail < len(line) && (line[trail] == ' ' || line[trail] == '\t') {
		trail++
	}
	start := open
	if trail == end {
		for start > 0 && (line[start-1] == ' ' || line[start-1] == '\t') {
			start--
		}
	}
	return region{a: Pos{row, start}, b: Pos{row, trail}}, true
}

func (e *Editor) bracketObject(inner bool, open, closeCh rune) (region, bool) {
	openPos := e.cur
	if runeAt(e.line(e.cur.Row), e.cur.Col) != open {
		// Walk backwards to the opening bracket that encloses the cursor.
		p, found := e.scanBracket(e.cur, closeCh, open, false)
		if !found {
			return region{}, false
		}
		openPos = p
	}
	closePos, ok := e.scanBracket(openPos, open, closeCh, true)
	if !ok {
		return region{}, false
	}
	if !inner {
		return region{a: openPos, b: Pos{closePos.Row, closePos.Col + 1}}, true
	}

	a := Pos{openPos.Row, openPos.Col + 1}
	b := closePos
	if a.Row < b.Row {
		if a.Col >= len(e.line(a.Row)) {
			a = Pos{a.Row + 1, 0}
		}
		if isBlankLine(e.line(b.Row)[:b.Col]) && b.Row > a.Row {
			b = Pos{b.Row - 1, len(e.line(b.Row - 1))}
		}
	}
	if b.less(a) {
		return region{a: a, b: a}, true
	}
	if a.Col == 0 && b.Col == len(e.line(b.Row)) && b.Row > openPos.Row {
		return region{a: a, b: b, linewise: true}, true
	}
	return region{a: a, b: b}, true
}

func (e *Editor) paragraphObject(inner bool) (region, bool) {
	row := e.cur.Row
	blank := isBlankLine(e.lines[row])
	start := row
	for start > 0 && isBlankLine(e.lines[start-1]) == blank {
		start--
	}
	end := row
	for end < e.lastRow() && isBlankLine(e.lines[end+1]) == blank {
		end++
	}
	if !inner {
		if end < e.lastRow() {
			k := end + 1
			kBlank := isBlankLine(e.lines[k])
			for k < e.lastRow() && isBlankLine(e.lines[k+1]) == kBlank {
				k++
			}
			end = k
		} else if !blank && start > 0 {
			k := start - 1
			for k > 0 && isBlankLine(e.lines[k-1]) {
				k--
			}
			start = k
		}
	}
	return region{a: Pos{start, 0}, b: Pos{end, 0}, linewise: true}, true
}
