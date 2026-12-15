package inspector

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

// Step is one step of the way from the top of a JSON document to a value: a key
// of an object or the index of an element of an array.
type Step struct {
	Key     string
	Index   int
	IsIndex bool
}

// Key is the step into the member of an object.
func Key(name string) Step { return Step{Key: name} }

// Index is the step into the element of an array.
func Index(i int) Step { return Step{Index: i, IsIndex: true} }

func plainName(name string) bool {
	if name == "" {
		return false
	}

	for i := 0; i < len(name); i++ {
		c := name[i]
		letter := c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')

		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}

	return true
}

func quoteJSON(text string) string {
	var out bytes.Buffer

	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(text); err != nil {
		return strconv.Quote(text)
	}

	return strings.TrimRight(out.String(), "\n")
}

// JSONPath is the path as it is usually written: $.a.b[0]["a name with spaces"].
// A key that is not a plain name is written in brackets, as a JSON string, so
// the path is never ambiguous.
func JSONPath(steps []Step) string {
	var out strings.Builder

	out.WriteByte('$')

	for _, step := range steps {
		switch {
		case step.IsIndex:
			out.WriteByte('[')
			out.WriteString(strconv.Itoa(step.Index))
			out.WriteByte(']')
		case plainName(step.Key):
			out.WriteByte('.')
			out.WriteString(step.Key)
		default:
			out.WriteByte('[')
			out.WriteString(quoteJSON(step.Key))
			out.WriteByte(']')
		}
	}

	return out.String()
}

// PostgresPath is the path as the text array that PostgreSQL's #> and #>>
// operators take: '{a,0,"a name"}'. The quotes of SQL are doubled.
func PostgresPath(steps []Step) string {
	parts := make([]string, 0, len(steps))

	for _, step := range steps {
		if step.IsIndex {
			parts = append(parts, strconv.Itoa(step.Index))

			continue
		}

		parts = append(parts, arrayElement(step.Key))
	}

	return "'{" + strings.ReplaceAll(strings.Join(parts, ","), "'", "''") + "}'"
}

// arrayElement writes a key as an element of a PostgreSQL array literal, in
// double quotes when it needs them.
func arrayElement(key string) string {
	if key != "" && !strings.ContainsAny(key, " \t\r\n\",{}\\") && !strings.EqualFold(key, "null") {
		return key
	}

	escaped := strings.ReplaceAll(strings.ReplaceAll(key, `\`, `\\`), `"`, `\"`)

	return `"` + escaped + `"`
}
