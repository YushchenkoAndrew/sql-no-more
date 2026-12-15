package components

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/inspector"
)

func decodeJSON(t *testing.T, text string) any {
	t.Helper()

	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()

	var data any
	if err := decoder.Decode(&data); err != nil {
		t.Fatal(err)
	}

	return data
}

func numbers(count int) string {
	items := make([]string, count)
	for i := range items {
		items[i] = "1"
	}

	return "[" + strings.Join(items, ",") + "]"
}

func TestJSONTreeFoldsOnlyLongArrays(t *testing.T) {
	tree := newJSONTree(decodeJSON(t, `{"name":"x","tags":`+numbers(21)+`,"edge":`+numbers(20)+`,"few":[1,2],"empty":[],"nested":{"k":null}}`))

	got := tree.plain()

	for _, want := range []string{
		`  "tags": [...] // 21 items`,
		`  "few": [`,
		`  "empty": [],`,
		`  "nested": {`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}

	// An array of exactly the limit is not long: all of its items are shown.
	if strings.Count(got, "    1,\n") < 19 {
		t.Errorf("the array of %d items was folded:\n%s", jsonFoldAbove, got)
	}

	if tree.longArrays != 1 {
		t.Errorf("%d long arrays, want 1", tree.longArrays)
	}
}

func TestJSONTreeToggle(t *testing.T) {
	tree := newJSONTree(decodeJSON(t, `{"a":`+numbers(30)+`,"b":1}`))

	folded := tree.plain()
	if folded != "{\n  \"a\": [...], // 30 items\n  \"b\": 1\n}" {
		t.Fatalf("got\n%s", folded)
	}

	if !tree.toggle() || len(tree.lines) != 30+5 {
		t.Fatalf("not opened (%d lines):\n%s", len(tree.lines), tree.plain())
	}

	if !tree.toggle() || tree.plain() != folded {
		t.Fatalf("not folded again:\n%s", tree.plain())
	}
}

func TestJSONTreeNothingToFold(t *testing.T) {
	tree := newJSONTree(decodeJSON(t, `{"a":[1,2,3]}`))

	if tree.toggle() {
		t.Error("there is no long array, so there is nothing to toggle")
	}
}

func TestJSONTreeTopListStaysOpen(t *testing.T) {
	tree := newJSONTree(decodeJSON(t, numbers(40)))

	if len(tree.lines) != 42 || tree.longArrays != 0 {
		t.Errorf("%d lines, %d long arrays; the list of rows must stay open", len(tree.lines), tree.longArrays)
	}
}

func TestJSONTreeKeepsNumbersAndText(t *testing.T) {
	tree := newJSONTree(decodeJSON(t, `{"big":12345678901234567890,"price":1.50,"s":"<a> & \"q\""}`))

	for _, want := range []string{`"big": 12345678901234567890,`, `"price": 1.50,`, `"s": "<a> & \"q\""`} {
		if !strings.Contains(tree.plain(), want) {
			t.Errorf("missing %q in\n%s", want, tree.plain())
		}
	}
}

func TestJSONLinePathsLeadBackToTheDocument(t *testing.T) {
	node, err := parseJSONDocument(`{"a":[1,{"b c":null,"d":[true]}],"e":"x"}`)
	if err != nil {
		t.Fatal(err)
	}

	tree := newJSONTreeOf(node)

	got := map[string]string{}

	for _, line := range tree.lines {
		if line.node != nil && !line.node.isContainer() {
			got[line.text()] = inspector.JSONPath(line.node.path())
		}
	}

	want := map[string]string{
		"    1,":               "$.a[0]",
		"      \"b c\": null,": "$.a[1][\"b c\"]",
		"        true":         "$.a[1].d[0]",
		"  \"e\": \"x\"":       "$.e",
	}

	for text, path := range want {
		if got[text] != path {
			t.Errorf("line %q has the path %q, want %q (all: %v)", text, got[text], path, got)
		}
	}

	if root := tree.lines[0].node.path(); len(root) != 0 || inspector.JSONPath(root) != "$" {
		t.Errorf("the document is $: %v", root)
	}

	// the line that closes a container has the path of the container
	last := tree.lines[len(tree.lines)-1]
	if last.node != tree.root {
		t.Errorf("the last line closes the document")
	}
}

func TestJSONPathOfARowListGoesThroughTheRowIndex(t *testing.T) {
	rows := []jsonRecord{rec("id", "1"), rec("id", "2")}
	tree := newJSONTreeOf(jsonRoot(rows))

	var paths []string

	for _, line := range tree.lines {
		if line.node != nil && !line.node.isContainer() {
			paths = append(paths, inspector.JSONPath(line.node.path()))
		}
	}

	if len(paths) != 2 || paths[0] != "$[0]" || paths[1] != "$[1]" {
		t.Errorf("a row of one cell is just the value: %v", paths)
	}
}
