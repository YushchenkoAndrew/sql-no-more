package components

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/inspector"
)

// jsonFoldAbove is how many items an array has to have to be folded: an array
// of more than this many items is long.
const jsonFoldAbove = 20

// jsonMaxDepth is how deep a JSON text of a cell may nest. A text that nests
// deeper stays a string: it is not a document anyone reads, and the depth is
// what a hostile value would use to cost a lot of memory.
const jsonMaxDepth = 256

// jsonNode is a value of the JSON that is shown: a scalar, an object or an array.
type jsonNode struct {
	key      string
	hasKey   bool
	scalar   string // the value of a scalar as JSON
	open     string // "{" or "[" for an object or an array, else empty
	children []*jsonNode
	// long is an array that can be folded.
	long bool
	// parent and index say where the node is in the document: the node it is
	// a member or an element of, and its place among the children of it. They
	// are set when the tree is made (linkJSONNodes), and give the path of a
	// line without keeping a path for every line.
	parent *jsonNode
	index  int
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
	// node is the value that the line is, or the value that it closes.
	node *jsonNode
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
	return newJSONTreeOf(newJSONNode(true, "", false, data))
}

// newJSONTreeOf makes the tree of nodes that are already built. The top node is
// never long, so the list of rows, or the one value that is shown, stays open.
func newJSONTreeOf(root *jsonNode) *jsonTree {
	root.long = false

	linkJSONNodes(root)

	tree := &jsonTree{root: root, folded: true}
	tree.longArrays = countLongArrays(tree.root)
	tree.rebuild()

	return tree
}

// linkJSONNodes sets the parent and the place of every node under the node.
func linkJSONNodes(node *jsonNode) {
	for i, child := range node.children {
		child.parent, child.index = node, i

		linkJSONNodes(child)
	}
}

// path is the way from the top of the document to the node: a key for each
// member of an object and an index for each element of an array.
func (n *jsonNode) path() []inspector.Step {
	var reversed []inspector.Step

	for node := n; node.parent != nil; node = node.parent {
		if node.parent.open == "[" {
			reversed = append(reversed, inspector.Index(node.index))
		} else {
			reversed = append(reversed, inspector.Key(node.key))
		}
	}

	steps := make([]inspector.Step, len(reversed))
	for i, step := range reversed {
		steps[len(reversed)-1-i] = step
	}

	return steps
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
		t.lines = append(t.lines, jsonLine{node: node, head: head + node.scalar + tail})
	case len(node.children) == 0:
		t.lines = append(t.lines, jsonLine{node: node, head: head + node.open + node.closing() + tail})
	case node.long && t.folded:
		t.lines = append(t.lines, jsonLine{
			node: node,
			head: head + node.open,
			dots: "...",
			tail: node.closing() + tail,
			note: fmt.Sprintf(" // %d items", len(node.children)),
		})
	default:
		t.lines = append(t.lines, jsonLine{node: node, head: head + node.open})

		for i, child := range node.children {
			t.addLines(child, depth+1, i < len(node.children)-1)
		}

		t.lines = append(t.lines, jsonLine{node: node, head: indent + node.closing() + tail})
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

// fullText is the JSON with nothing folded.
func (t *jsonTree) fullText() string {
	folded := t.folded
	t.folded = false

	t.rebuild()

	text := t.plain()

	t.folded = folded
	t.rebuild()

	return text
}

// errNotJSON is the error of text that is not one JSON document.
var errNotJSON = errors.New("not a JSON document")

// parseJSONDocument reads the text of a cell that holds an object or an array.
// The nodes are in the order of the text, a name that is there twice is shown
// twice, and the numbers are the ones that were written, so a big number or a
// price is not changed on the way. Text of any other kind, a scalar included, is
// not read: with no type of the column to go by, "123" and "true" are text.
func parseJSONDocument(text string) (*jsonNode, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || (trimmed[0] != '{' && trimmed[0] != '[') {
		return nil, errNotJSON
	}

	return parseJSONText(trimmed)
}

// parseJSONValue is parseJSONDocument for a column that is declared JSON: the
// value may be a scalar too ("abc", 12, true, null), because that is what the
// column holds.
func parseJSONValue(text string) (*jsonNode, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, errNotJSON
	}

	return parseJSONText(trimmed)
}

func parseJSONText(trimmed string) (*jsonNode, error) {
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()

	node, err := readJSONNode(decoder, "", false, 0)
	if err != nil {
		return nil, err
	}

	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errNotJSON
	}

	return node, nil
}

func readJSONNode(decoder *json.Decoder, key string, hasKey bool, depth int) (*jsonNode, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}

	node := &jsonNode{key: key, hasKey: hasKey}

	switch value := token.(type) {
	case json.Delim:
		if depth >= jsonMaxDepth {
			return nil, errNotJSON
		}

		if value == '{' {
			node.open = "{"

			for decoder.More() {
				name, err := decoder.Token()
				if err != nil {
					return nil, err
				}

				text, ok := name.(string)
				if !ok {
					return nil, errNotJSON
				}

				child, err := readJSONNode(decoder, text, true, depth+1)
				if err != nil {
					return nil, err
				}

				node.children = append(node.children, child)
			}
		} else {
			node.open = "["

			for decoder.More() {
				child, err := readJSONNode(decoder, "", false, depth+1)
				if err != nil {
					return nil, err
				}

				node.children = append(node.children, child)
			}

			node.long = len(node.children) > jsonFoldAbove
		}

		if _, err := decoder.Token(); err != nil { // the closing } or ]
			return nil, err
		}
	case json.Number:
		node.scalar = value.String()
	case string:
		node.scalar = encodeJSONScalar(value)
	case bool:
		node.scalar = encodeJSONScalar(value)
	case nil:
		node.scalar = "null"
	default:
		return nil, errNotJSON
	}

	return node, nil
}
