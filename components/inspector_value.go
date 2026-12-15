package components

import (
	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/inspector"
)

// What the value pane of the Inspector shows, as data: the text that is laid
// out, the tree of a JSON value, the matches of a search and where the cursor
// is. It has nothing of the screen in it, so the rules (what a mode shows, how a
// search moves) are tested without one.

// inspectorValue is the value of the field that is shown.
type inspectorValue struct {
	field inspector.Field

	raw  bool // the value as stored, not formatted
	tree bool // a JSON value as a tree
	wrap bool

	text  string
	jtree *jsonTree

	lines  []inspector.Line
	layout struct {
		width int
		wrap  bool
		ready bool
	}

	// top is the first line that is shown; cursor the line that the keys act
	// on (the line of the tree whose path is copied).
	top, cursor int

	query      string
	matches    []inspector.Match
	moreMatch  bool
	matchIndex int
}

// canTree says whether the value is a JSON document that can be shown as a tree.
func (v *inspectorValue) canTree() bool {
	if v.field.Null {
		return false
	}

	_, err := parseJSONValueOrDocument(v.field)

	return err == nil
}

// parseJSONValueOrDocument reads the value the way the JSON viewer does for the
// column.
func parseJSONValueOrDocument(field inspector.Field) (*jsonNode, error) {
	if field.Type.Kind() == coltype.KindJSON {
		return parseJSONValue(field.Text)
	}

	return parseJSONDocument(field.Text)
}

// set shows another field. The modes the person chose stay (raw, tree, wrap);
// the scroll, the cursor and the search start again, and a search that was made
// is made again in the new value, so n and N still mean something.
func (v *inspectorValue) set(field inspector.Field) {
	previous := v.query

	v.field = field
	v.top, v.cursor = 0, 0
	v.layout.ready = false
	v.query, v.matches, v.matchIndex, v.moreMatch = "", nil, 0, false

	v.rebuild()

	if previous != "" {
		v.search(previous)
	}
}

// rebuild makes the text that the mode shows.
func (v *inspectorValue) rebuild() {
	v.jtree = nil
	v.layout.ready = false

	switch {
	case v.field.Null:
		v.text = "NULL"
	case v.tree && v.canTree():
		node, _ := parseJSONValueOrDocument(v.field)
		v.jtree = newJSONTreeOf(node)
		v.text = v.jtree.plain()
	case v.raw:
		v.text = v.field.Raw()
	default:
		v.text = v.field.Formatted()
	}

	if v.query != "" {
		v.search(v.query)
	}
}

// setMode changes raw, tree or wrap, and keeps what it can of the place.
func (v *inspectorValue) setMode(raw, tree, wrap bool) {
	changed := v.raw != raw || v.tree != tree

	v.raw, v.tree, v.wrap = raw, tree, wrap

	if changed {
		v.top, v.cursor = 0, 0
		v.rebuild()
	}

	v.layout.ready = false
}

// ensureLayout lays the text out for the width, when it is not already.
func (v *inspectorValue) ensureLayout(width int, runeWidth func(rune) int) {
	// A tree has a line of the text for each line of the tree, so that the
	// cursor of the one is the line of the other: it is never wrapped.
	wrap := v.wrap && v.jtree == nil

	if v.layout.ready && v.layout.width == width && v.layout.wrap == wrap {
		return
	}

	v.lines = inspector.Layout(v.text, width, wrap, runeWidth)
	v.layout.width, v.layout.wrap, v.layout.ready = width, wrap, true

	v.top = max(min(v.top, len(v.lines)-1), 0)
	v.cursor = max(min(v.cursor, len(v.lines)-1), 0)
}

// move moves the cursor by lines and keeps it in the window of the height.
func (v *inspectorValue) move(delta, height int) {
	v.cursor = max(min(v.cursor+delta, len(v.lines)-1), 0)
	v.follow(height)
}

// toLine puts the cursor on the line (the last one for a line that is beyond).
func (v *inspectorValue) toLine(line, height int) {
	v.cursor = max(min(line, len(v.lines)-1), 0)
	v.follow(height)
}

func (v *inspectorValue) follow(height int) {
	if height <= 0 {
		return
	}

	switch {
	case v.cursor < v.top:
		v.top = v.cursor
	case v.cursor >= v.top+height:
		v.top = v.cursor - height + 1
	}

	v.top = max(min(v.top, len(v.lines)-height), 0)
}

// search finds the text in the value, ignoring the case, and goes to the first
// match from the cursor. It says how many matches there are.
func (v *inspectorValue) search(query string) int {
	v.query = query
	v.matches, v.moreMatch = inspector.Find(v.text, query, true)
	v.matchIndex = 0

	if len(v.matches) == 0 {
		return 0
	}

	// The first match from the line of the cursor, so a search starts where
	// the person is looking and not at the top of a long value.
	if v.layout.ready && len(v.lines) > 0 {
		start := v.lines[min(v.cursor, len(v.lines)-1)].Start

		for i, match := range v.matches {
			if match.Offset >= start {
				v.matchIndex = i

				break
			}
		}
	}

	return len(v.matches)
}

// step goes to the next (or, with a negative delta, the previous) match, round
// the end, and puts the cursor on its line. It says whether there is one.
func (v *inspectorValue) step(delta, height int) bool {
	if len(v.matches) == 0 {
		return false
	}

	v.matchIndex = ((v.matchIndex+delta)%len(v.matches) + len(v.matches)) % len(v.matches)

	if v.layout.ready {
		v.toLine(inspector.LineAt(v.lines, v.matches[v.matchIndex].Offset), height)
	}

	return true
}

// treePath is the JSON path of the line that the cursor is on, for a tree; false
// when the value is not shown as a tree.
func (v *inspectorValue) treePath() ([]inspector.Step, bool) {
	if v.jtree == nil || v.cursor < 0 || v.cursor >= len(v.jtree.lines) {
		return nil, false
	}

	node := v.jtree.lines[v.cursor].node
	if node == nil {
		return nil, false
	}

	return node.path(), true
}

// fold opens the long arrays of the tree or folds them, and keeps the cursor on
// the same node when it is still shown. It says whether there was anything to
// fold.
func (v *inspectorValue) fold() bool {
	if v.jtree == nil {
		return false
	}

	var node *jsonNode

	if v.cursor < len(v.jtree.lines) {
		node = v.jtree.lines[v.cursor].node
	}

	if !v.jtree.toggle() {
		return false
	}

	v.text = v.jtree.plain()
	v.layout.ready = false

	v.cursor = 0

	for i, line := range v.jtree.lines {
		if line.node == node {
			v.cursor = i

			break
		}
	}

	v.top = max(min(v.top, v.cursor), 0)

	return true
}
