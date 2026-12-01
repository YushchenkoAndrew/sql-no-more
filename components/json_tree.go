package components

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// jsonFoldAbove is how many items an array has to have to start folded.
const jsonFoldAbove = 10

// jsonNode is a value of the JSON that is shown: a scalar, or an object or an
// array that can be folded.
type jsonNode struct {
	parent   *jsonNode
	key      string
	hasKey   bool
	scalar   string // the value of a scalar as JSON
	open     string // "{" or "[" for an object or an array, else empty
	children []*jsonNode
	folded   bool
}

func (n *jsonNode) isContainer() bool { return n.open != "" }

func (n *jsonNode) closing() string {
	if n.open == "{" {
		return "}"
	}

	return "]"
}

// summary says what a folded node holds.
func (n *jsonNode) summary() string {
	count := len(n.children)

	switch {
	case n.open == "[" && count == 1:
		return " … 1 item "
	case n.open == "[":
		return fmt.Sprintf(" … %d items ", count)
	case count == 1:
		return " … 1 key "
	}

	return fmt.Sprintf(" … %d keys ", count)
}

// newJSONNode builds the nodes of the data that the JSON viewer holds: what
// encoding/json gives (with the numbers kept as written), in the order of the
// sorted keys. An array that is long starts folded, except the top one.
func newJSONNode(parent *jsonNode, key string, hasKey bool, value any) *jsonNode {
	node := &jsonNode{parent: parent, key: key, hasKey: hasKey}

	switch v := value.(type) {
	case map[string]any:
		node.open = "{"

		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}

		sort.Strings(keys)

		for _, k := range keys {
			node.children = append(node.children, newJSONNode(node, k, true, v[k]))
		}
	case []any:
		node.open = "["

		for _, item := range v {
			node.children = append(node.children, newJSONNode(node, "", false, item))
		}

		node.folded = parent != nil && len(v) > jsonFoldAbove
	default:
		node.scalar = encodeJSONScalar(v)
	}

	return node
}

// encodeJSONScalar writes a string, a number, true, false or null.
func encodeJSONScalar(value any) string {
	var buffer bytes.Buffer

	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(value); err != nil {
		return fmt.Sprintf("%q", fmt.Sprint(value))
	}

	return strings.TrimRight(buffer.String(), "\n")
}

// jsonLine is a line of the shown JSON. The summary is only there for a node
// that is folded, and sits between the head and the tail.
type jsonLine struct {
	node    *jsonNode // the value the line is a part of
	head    string
	summary string
	tail    string
}

// text is the line as plain text.
func (l jsonLine) text() string { return l.head + l.summary + l.tail }

// jsonTree is the JSON of the viewer with the folds and the cursor.
type jsonTree struct {
	root   *jsonNode
	lines  []jsonLine
	cursor int
}

func newJSONTree(data any) *jsonTree {
	tree := &jsonTree{root: newJSONNode(nil, "", false, data)}
	tree.rebuild()

	return tree
}

// rebuild makes the lines again from the nodes, after a fold.
func (t *jsonTree) rebuild() {
	t.lines = t.lines[:0]
	t.addLines(t.root, 0, false)

	t.cursor = min(max(t.cursor, 0), len(t.lines)-1)
}

func (t *jsonTree) addLines(node *jsonNode, depth int, comma bool) {
	indent := strings.Repeat("  ", depth)
	tail := ""

	if comma {
		tail = ","
	}

	head := indent
	if node.hasKey {
		head += encodeJSONScalar(node.key) + ": "
	}

	switch {
	case !node.isContainer():
		t.lines = append(t.lines, jsonLine{node: node, head: head + node.scalar + tail})
	case len(node.children) == 0:
		t.lines = append(t.lines, jsonLine{node: node, head: head + node.open + node.closing() + tail})
	case node.folded:
		t.lines = append(t.lines, jsonLine{node: node, head: head + node.open, summary: node.summary(), tail: node.closing() + tail})
	default:
		t.lines = append(t.lines, jsonLine{node: node, head: head + node.open})

		for i, child := range node.children {
			t.addLines(child, depth+1, i < len(node.children)-1)
		}

		t.lines = append(t.lines, jsonLine{node: node, head: indent + node.closing() + tail})
	}
}

// move puts the cursor delta lines down, or up when it is negative.
func (t *jsonTree) move(delta int) {
	t.cursor = min(max(t.cursor+delta, 0), len(t.lines)-1)
}

// moveTo puts the cursor on the first or on the last line.
func (t *jsonTree) moveTo(last bool) {
	t.cursor = 0
	if last {
		t.cursor = len(t.lines) - 1
	}
}

// foldTarget is the node that a fold at the cursor acts on: the object or the
// array of the line, or the one around a value.
func (t *jsonTree) foldTarget() *jsonNode {
	node := t.lines[t.cursor].node

	for node != nil && (!node.isContainer() || len(node.children) == 0) {
		node = node.parent
	}

	return node
}

// toggle folds the array or object at the cursor, or opens it, and leaves the
// cursor on its first line. It reports whether there was one.
func (t *jsonTree) toggle() bool {
	node := t.foldTarget()
	if node == nil {
		return false
	}

	node.folded = !node.folded
	t.rebuild()
	t.cursorTo(node)

	return true
}

// cursorTo puts the cursor on the first line of the node.
func (t *jsonTree) cursorTo(node *jsonNode) {
	for i, line := range t.lines {
		if line.node == node {
			t.cursor = i
			return
		}
	}
}

// setAllFolded folds or opens every object and array below the top one.
func (t *jsonTree) setAllFolded(folded bool) {
	current := t.lines[t.cursor].node

	var walk func(n *jsonNode)
	walk = func(n *jsonNode) {
		for _, child := range n.children {
			if child.isContainer() && len(child.children) > 0 {
				child.folded = folded
			}

			walk(child)
		}
	}
	walk(t.root)

	t.rebuild()
	t.cursor = 0

	// Stay on the value that was selected, or on what is shown of it.
	for current != nil {
		for i, line := range t.lines {
			if line.node == current {
				t.cursor = i
				return
			}
		}

		current = current.parent
	}
}

// plain is the shown JSON as text, with the folds.
func (t *jsonTree) plain() string {
	lines := make([]string, len(t.lines))
	for i, line := range t.lines {
		lines[i] = line.text()
	}

	return strings.Join(lines, "\n")
}
