package components

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// jsonFoldAbove is how many items an array has to have to be folded: an array
// of more than this many items is long.
const jsonFoldAbove = 20

// jsonNode is a value of the JSON that is shown: a scalar, an object or an array.
type jsonNode struct {
	key      string
	hasKey   bool
	scalar   string // the value of a scalar as JSON
	open     string // "{" or "[" for an object or an array, else empty
	children []*jsonNode
	// long is an array that can be folded.
	long bool
}

func (n *jsonNode) isContainer() bool { return n.open != "" }

func (n *jsonNode) closing() string {
	if n.open == "{" {
		return "}"
	}

	return "]"
}

// newJSONNode builds the nodes of the data that the JSON viewer holds: what
// encoding/json gives (with the numbers kept as written), in the order of the
// sorted keys. The top node is never long, so the list of rows stays open.
func newJSONNode(top bool, key string, hasKey bool, value any) *jsonNode {
	node := &jsonNode{key: key, hasKey: hasKey}

	switch v := value.(type) {
	case map[string]any:
		node.open = "{"

		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}

		sort.Strings(keys)

		for _, k := range keys {
			node.children = append(node.children, newJSONNode(false, k, true, v[k]))
		}
	case []any:
		node.open = "["

		for _, item := range v {
			node.children = append(node.children, newJSONNode(false, "", false, item))
		}

		node.long = !top && len(v) > jsonFoldAbove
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

// jsonLine is a line of the shown JSON. The folded arrays are the ones that
// have a note: a line is the head, the dots, the tail and the note.
type jsonLine struct {
	head string
	// dots is what stands for the items of a folded array.
	dots string
	tail string
	// note says how many items were folded.
	note string
}

// text is the line as plain text.
func (l jsonLine) text() string { return l.head + l.dots + l.tail + l.note }

// jsonTree is the JSON of the viewer, with its long arrays folded or not.
type jsonTree struct {
	root   *jsonNode
	folded bool
	lines  []jsonLine
	// longArrays is how many arrays can be folded.
	longArrays int
}

func newJSONTree(data any) *jsonTree {
	tree := &jsonTree{root: newJSONNode(true, "", false, data), folded: true}
	tree.longArrays = countLongArrays(tree.root)
	tree.rebuild()

	return tree
}

func countLongArrays(node *jsonNode) int {
	count := 0
	if node.long {
		count++
	}

	for _, child := range node.children {
		count += countLongArrays(child)
	}

	return count
}

// toggle folds the long arrays, or opens them. It reports whether there are any.
func (t *jsonTree) toggle() bool {
	if t.longArrays == 0 {
		return false
	}

	t.folded = !t.folded
	t.rebuild()

	return true
}

// rebuild makes the lines again, after a fold.
func (t *jsonTree) rebuild() {
	t.lines = t.lines[:0]
	t.addLines(t.root, 0, false)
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
		t.lines = append(t.lines, jsonLine{head: head + node.scalar + tail})
	case len(node.children) == 0:
		t.lines = append(t.lines, jsonLine{head: head + node.open + node.closing() + tail})
	case node.long && t.folded:
		t.lines = append(t.lines, jsonLine{
			head: head + node.open,
			dots: "...",
			tail: node.closing() + tail,
			note: fmt.Sprintf(" // %d items", len(node.children)),
		})
	default:
		t.lines = append(t.lines, jsonLine{head: head + node.open})

		for i, child := range node.children {
			t.addLines(child, depth+1, i < len(node.children)-1)
		}

		t.lines = append(t.lines, jsonLine{head: indent + node.closing() + tail})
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
