package vimedit

import "strings"

// commentMarker is what toggleComment puts in front of a line.
const commentMarker = "-- "

// toggleComment comments out the current line, or every selected line in
// Visual mode. When all the non-blank lines are already commented the marker
// is removed instead, so the same key undoes itself.
func (e *Editor) toggleComment() {
	from, to := e.cur.Row, e.cur.Row
	visual := e.mode == Visual || e.mode == VisualLine
	if visual {
		from, to = min(e.anchor.Row, e.cur.Row), max(e.anchor.Row, e.cur.Row)
	}

	indent, commented, found := -1, true, false
	for row := from; row <= to; row++ {
		line := e.lines[row]
		if isBlankLine(line) {
			continue
		}
		found = true
		lead := leadingBlankLen(line)
		if indent < 0 || lead < indent {
			indent = lead
		}
		if !strings.HasPrefix(line[lead:], "--") {
			commented = false
		}
	}

	e.pend = pending{}
	if found {
		e.checkpoint()
		for row := from; row <= to; row++ {
			line := e.lines[row]
			if isBlankLine(line) {
				continue
			}
			var updated string
			if commented {
				lead := leadingBlankLen(line)
				rest := strings.TrimPrefix(line[lead+2:], " ")
				updated = line[:lead] + rest
			} else {
				updated = line[:indent] + commentMarker + line[indent:]
			}
			if row == e.cur.Row && !visual {
				e.cur.Col = min(max(e.cur.Col+len(updated)-len(line), 0), len(updated))
			}
			e.setLine(row, updated)
		}
	}

	if visual {
		e.mode = Normal
		e.cur = Pos{from, 0}
		e.cur.Col = firstNonBlank(e.line(from))
	}
	if e.mode == Insert {
		e.clampInsert()
	} else {
		e.clampNormal()
	}
	e.setWant()
}
