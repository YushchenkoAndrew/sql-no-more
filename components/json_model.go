package components

import (
	"strings"

	"github.com/jorgerojas26/lazysql/internal/coltype"
)

// The data of the JSON viewer, with nothing of the screen in it.

// jsonField is a cell as the viewer gets it: the name of its column, its text,
// and whether it is SQL NULL (then the text is of no use).
type jsonField struct {
	name string
	text string
	null bool
	// kind is what the driver said the column is; KindUnknown when it did not,
	// and then every value that is not a JSON object or array is a string.
	kind coltype.Kind
}

// jsonRecord is the cells of a row, in the order of the columns. It is a list
// and not a map so that the order stays and a column name that is there twice
// (SELECT 1 AS a, 2 AS a) stays twice.
type jsonRecord []jsonField

// formatJSONRows makes the text of the viewer, with nothing folded.
func formatJSONRows(rows []jsonRecord) string {
	return newJSONTreeOf(jsonRoot(rows)).fullText()
}

// jsonRoot is what the viewer shows: one row as an object, several as a list.
//
// The text of a cell that is a JSON object or array becomes part of the
// document, in the order it was written. NULL is null. Any other text is a
// string, whatever it looks like, unless the driver said what the column is: the
// numbers of a column of numbers and the flags of a column of booleans are
// written as such, and a column of JSON is read as JSON. The viewer does not
// guess what a column holds.
func jsonRoot(rows []jsonRecord) *jsonNode {
	switch len(rows) {
	case 0:
		return &jsonNode{open: "{"}
	case 1:
		object := jsonObject(rows[0])

		// For a single cell that is JSON, show it directly without wrapping it
		// under the column name, which would add an extra level of nesting.
		if len(object.children) == 1 && object.children[0].isContainer() {
			root := object.children[0]
			root.key, root.hasKey = "", false

			return root
		}

		return object
	}

	// Several rows make a list. A row of one cell is just the value.
	list := &jsonNode{open: "[", children: make([]*jsonNode, 0, len(rows))}

	for _, row := range rows {
		object := jsonObject(row)

		if len(object.children) == 1 {
			value := object.children[0]
			value.key, value.hasKey = "", false

			list.children = append(list.children, value)

			continue
		}

		list.children = append(list.children, object)
	}

	return list
}

// jsonObject is the row as an object, a member for each cell.
func jsonObject(row jsonRecord) *jsonNode {
	object := &jsonNode{open: "{", children: make([]*jsonNode, 0, len(row))}

	for _, field := range row {
		object.children = append(object.children, jsonMember(field))
	}

	return object
}

func jsonMember(field jsonField) *jsonNode {
	if field.null {
		return &jsonNode{key: field.name, hasKey: true, scalar: "null"}
	}

	// A column that is declared JSON may hold a scalar too ("abc", 12, true).
	parse := parseJSONDocument
	if field.kind == coltype.KindJSON {
		parse = parseJSONValue
	}

	if node, err := parse(field.text); err == nil {
		node.key, node.hasKey = field.name, true

		return node
	}

	return &jsonNode{key: field.name, hasKey: true, scalar: typedJSONScalar(field)}
}

// typedJSONScalar is the value of a cell that is not JSON, as JSON: a number in
// a column of numbers when the text is one exactly as JSON writes it (so a
// value that JSON cannot hold, NaN or 007, stays a string and is not changed), a
// boolean in a column of booleans, and a string otherwise.
func typedJSONScalar(field jsonField) string {
	text := strings.TrimSpace(field.text)

	switch {
	case field.kind.Numeric():
		if isJSONNumber(text) {
			return text
		}
	case field.kind == coltype.KindBool:
		switch strings.ToLower(text) {
		case "true", "t", "1":
			return "true"
		case "false", "f", "0":
			return "false"
		}
	}

	return encodeJSONScalar(field.text)
}

// isJSONNumber is coltype.IsJSONNumber: the grammar of a number is in one place.
func isJSONNumber(text string) bool { return coltype.IsJSONNumber(text) }
