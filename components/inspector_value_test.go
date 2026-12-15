package components

import (
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/inspector"
)

func valueOf(text string) *inspectorValue {
	v := &inspectorValue{}
	v.set(inspector.Field{Name: "doc", Text: text})
	v.ensureLayout(0, nil)

	return v
}

func TestInspectorValueModes(t *testing.T) {
	v := valueOf(`{"a":[1,2],"b":null}`)

	if !strings.Contains(v.text, "\n  \"a\": [") {
		t.Errorf("a JSON value is formatted by default: %q", v.text)
	}

	v.setMode(true, false, false)
	v.ensureLayout(0, nil)

	if v.text != `{"a":[1,2],"b":null}` {
		t.Errorf("raw: %q", v.text)
	}

	v.setMode(false, true, false)
	v.ensureLayout(0, nil)

	if v.jtree == nil || !strings.HasPrefix(v.text, "{\n") {
		t.Errorf("tree: %q", v.text)
	}

	// something that is not JSON has no tree: the mode is kept, the text is the text
	plain := &inspectorValue{tree: true}
	plain.set(inspector.Field{Text: "just text"})

	if plain.jtree != nil || plain.text != "just text" {
		t.Errorf("a value that is not JSON: tree=%v text=%q", plain.jtree, plain.text)
	}

	null := &inspectorValue{}
	null.set(inspector.Field{Null: true})

	if null.text != "NULL" || null.canTree() {
		t.Errorf("NULL: %q", null.text)
	}
}

func TestInspectorValueEmptyStringIsNotNull(t *testing.T) {
	v := &inspectorValue{}
	v.set(inspector.Field{Text: ""})
	v.ensureLayout(10, nil)

	if v.text != "" || len(v.lines) != 1 {
		t.Errorf("an empty string is an empty value: %q, %d lines", v.text, len(v.lines))
	}
}

func TestInspectorValueJSONColumnWithAScalar(t *testing.T) {
	v := &inspectorValue{tree: true}
	v.set(inspector.Field{Text: `"abc"`, Type: coltype.Column{TypeName: "jsonb", Type: coltype.Parse("jsonb")}})

	if v.jtree == nil || v.text != `"abc"` {
		t.Errorf("a JSON column holds a scalar: %q", v.text)
	}

	other := &inspectorValue{tree: true}
	other.set(inspector.Field{Text: `"abc"`})

	if other.jtree != nil {
		t.Errorf("a text column does not")
	}
}

func TestInspectorValueSearchAndSteps(t *testing.T) {
	v := valueOf("alpha\nbeta needle\ngamma\nneedle NEEDLE\nomega")

	if got := v.search("needle"); got != 3 {
		t.Fatalf("%d matches", got)
	}

	// the cursor is at the top: the first match is the first one
	if v.matchIndex != 0 {
		t.Errorf("match %d", v.matchIndex)
	}

	if !v.step(1, 3) || v.cursor != 3 {
		t.Errorf("the second match is on line 3: cursor %d", v.cursor)
	}

	v.step(1, 3)
	v.step(1, 3)

	if v.matchIndex != 0 || v.cursor != 1 {
		t.Errorf("it goes round the end: match %d, cursor %d", v.matchIndex, v.cursor)
	}

	v.step(-1, 3)

	if v.matchIndex != 2 {
		t.Errorf("and round the start: %d", v.matchIndex)
	}

	if got := v.search("zzz"); got != 0 || v.step(1, 3) {
		t.Errorf("nothing found: %d", got)
	}

	// a search starts at the line of the cursor
	v.toLine(3, 3)
	v.search("needle")

	if v.matchIndex != 1 {
		t.Errorf("the first match from line 3 is the second: %d", v.matchIndex)
	}
}

func TestInspectorValueKeepsTheSearchForTheNextField(t *testing.T) {
	v := valueOf("one needle")
	v.search("needle")

	v.set(inspector.Field{Text: "x\nneedle here\nneedle"})
	v.ensureLayout(0, nil)

	if len(v.matches) != 2 || v.query != "needle" {
		t.Errorf("n and N still mean something in the next value: %d matches", len(v.matches))
	}

	v.set(inspector.Field{Text: "nothing"})

	if len(v.matches) != 0 || v.query != "needle" {
		t.Errorf("no matches there: %d", len(v.matches))
	}
}

func TestInspectorValueScrolling(t *testing.T) {
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = "line"
	}

	v := valueOf(strings.Join(lines, "\n"))

	v.move(5, 10)

	if v.cursor != 5 || v.top != 0 {
		t.Errorf("cursor %d top %d", v.cursor, v.top)
	}

	v.move(10, 10)

	if v.cursor != 15 || v.top != 6 {
		t.Errorf("the window follows the cursor: cursor %d top %d", v.cursor, v.top)
	}

	v.toLine(1000, 10)

	if v.cursor != 99 || v.top != 90 {
		t.Errorf("the last line: cursor %d top %d", v.cursor, v.top)
	}

	v.move(-1000, 10)

	if v.cursor != 0 || v.top != 0 {
		t.Errorf("the first line: cursor %d top %d", v.cursor, v.top)
	}
}

func TestInspectorValueWrapChangesTheLinesNotTheText(t *testing.T) {
	v := valueOf(strings.Repeat("word ", 40))
	unwrapped := len(v.lines)

	v.setMode(false, false, true)
	v.ensureLayout(20, nil)

	if len(v.lines) <= unwrapped || unwrapped != 1 {
		t.Errorf("wrapped %d lines, unwrapped %d", len(v.lines), unwrapped)
	}

	var joined strings.Builder
	for _, line := range v.lines {
		joined.WriteString(v.text[line.Start:line.End])
	}

	if joined.String() != v.text {
		t.Errorf("wrapping lost text")
	}
}

func TestInspectorTreePathsAndFold(t *testing.T) {
	items := make([]string, 30)
	for i := range items {
		items[i] = "1"
	}

	v := &inspectorValue{tree: true, wrap: true}
	v.set(inspector.Field{Text: `{"a":{"b c":[` + strings.Join(items, ",") + `]},"z":1}`})
	v.ensureLayout(10, nil)

	// the tree is never wrapped: a line of the tree is a line of the text
	if len(v.lines) != len(v.jtree.lines) {
		t.Fatalf("%d lines of text for %d lines of the tree", len(v.lines), len(v.jtree.lines))
	}

	// the line of the array: {, "a": {, "b c": [ ...
	v.toLine(2, 50)

	steps, ok := v.treePath()
	if !ok || inspector.JSONPath(steps) != `$.a["b c"]` {
		t.Errorf("path of the array: %v %v", steps, ok)
	}

	if !v.jtree.folded {
		t.Fatalf("long arrays start folded")
	}

	before := len(v.jtree.lines)

	if !v.fold() {
		t.Fatalf("there is a long array to open")
	}

	v.ensureLayout(10, nil)

	if len(v.jtree.lines) <= before || len(v.lines) != len(v.jtree.lines) {
		t.Errorf("opened: %d lines, was %d", len(v.jtree.lines), before)
	}

	if steps, _ := v.treePath(); inspector.JSONPath(steps) != `$.a["b c"]` {
		t.Errorf("the cursor stayed on the array: %s", inspector.JSONPath(steps))
	}

	v.toLine(5, 50)

	if steps, _ := v.treePath(); inspector.JSONPath(steps) != `$.a["b c"][2]` {
		t.Errorf("the path of an element: %s", inspector.JSONPath(steps))
	}

	flat := valueOf("text")
	if _, ok := flat.treePath(); ok || flat.fold() {
		t.Errorf("text has no tree")
	}
}
