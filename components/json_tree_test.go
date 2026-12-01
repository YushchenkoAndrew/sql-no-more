package components

import (
	"encoding/json"
	"strings"
	"testing"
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

func TestJSONTreeFoldsLongArrays(t *testing.T) {
	tree := newJSONTree(decodeJSON(t, `{"name":"x","tags":[1,2,3,4,5,6,7,8,9,10,11],"few":[1,2],"empty":[],"nested":{"k":null}}`))

	want := strings.Join([]string{
		`{`,
		`  "empty": [],`,
		`  "few": [`,
		`    1,`,
		`    2`,
		`  ],`,
		`  "name": "x",`,
		`  "nested": {`,
		`    "k": null`,
		`  },`,
		`  "tags": [ … 11 items ]`,
		`}`,
	}, "\n")

	if got := tree.plain(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestJSONTreeTopArrayIsOpen(t *testing.T) {
	tree := newJSONTree(decodeJSON(t, `[1,2,3,4,5,6,7,8,9,10,11,12]`))

	if got := len(tree.lines); got != 14 {
		t.Errorf("%d lines, want the 12 items between the brackets", got)
	}
}

func TestJSONTreeToggle(t *testing.T) {
	tree := newJSONTree(decodeJSON(t, `{"a":[1,2,3,4,5,6,7,8,9,10,11],"b":1}`))

	// The cursor is on the folded array: it opens.
	tree.move(1)

	if !tree.toggle() || !strings.Contains(tree.plain(), "    11\n  ],") {
		t.Fatalf("not opened:\n%s", tree.plain())
	}

	if tree.cursor != 1 {
		t.Errorf("cursor %d, want the line of the array", tree.cursor)
	}

	// On an item of the array a toggle folds the array, and the cursor goes to it.
	tree.move(4)

	if !tree.toggle() || !strings.Contains(tree.plain(), `"a": [ … 11 items ],`) {
		t.Fatalf("not folded:\n%s", tree.plain())
	}

	if tree.cursor != 1 {
		t.Errorf("cursor %d, want the line of the array", tree.cursor)
	}

	// A value of the top object folds the top object.
	tree.move(1)

	if !tree.toggle() {
		t.Fatal("the top object did not fold")
	}

	if got := tree.plain(); got != "{ … 2 keys }" {
		t.Errorf("got %q", got)
	}
}

func TestJSONTreeToggleOnScalarRoot(t *testing.T) {
	tree := newJSONTree("text")
	if tree.toggle() {
		t.Error("a string cannot fold")
	}

	if tree.plain() != `"text"` {
		t.Errorf("got %q", tree.plain())
	}
}

func TestJSONTreeFoldAndOpenAll(t *testing.T) {
	tree := newJSONTree(decodeJSON(t, `{"a":{"b":[1,2]},"c":[3]}`))

	tree.setAllFolded(true)

	if got := tree.plain(); got != "{\n  \"a\": { … 1 key },\n  \"c\": [ … 1 item ]\n}" {
		t.Errorf("got\n%s", got)
	}

	tree.setAllFolded(false)

	if len(tree.lines) != 11 {
		t.Errorf("%d lines after opening all:\n%s", len(tree.lines), tree.plain())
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

func TestJSONTreeCursorStaysInRange(t *testing.T) {
	tree := newJSONTree(decodeJSON(t, `{"a":1}`))
	tree.move(100)

	if tree.cursor != len(tree.lines)-1 {
		t.Errorf("cursor %d", tree.cursor)
	}

	tree.move(-100)

	if tree.cursor != 0 {
		t.Errorf("cursor %d", tree.cursor)
	}
}
