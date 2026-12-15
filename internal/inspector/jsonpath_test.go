package inspector

import "testing"

func TestJSONPath(t *testing.T) {
	for _, test := range []struct {
		name  string
		steps []Step
		want  string
	}{
		{"the document", nil, "$"},
		{"a key", []Step{Key("a")}, "$.a"},
		{"nested", []Step{Key("a"), Key("b_2")}, "$.a.b_2"},
		{"an index", []Step{Key("items"), Index(0), Key("id")}, "$.items[0].id"},
		{"a top array", []Step{Index(3)}, "$[3]"},
		{"a name with a space", []Step{Key("a b")}, `$["a b"]`},
		{"starts with a digit", []Step{Key("1a")}, `$["1a"]`},
		{"an empty key", []Step{Key("")}, `$[""]`},
		{"a dash", []Step{Key("a-b")}, `$["a-b"]`},
		{"a quote", []Step{Key(`a"b`)}, `$["a\"b"]`},
		{"html is not escaped", []Step{Key("<a&b>")}, `$["<a&b>"]`},
		{"unicode", []Step{Key("é")}, `$["é"]`},
		{"a dot", []Step{Key("a.b")}, `$["a.b"]`},
	} {
		if got := JSONPath(test.steps); got != test.want {
			t.Errorf("%s: %s, want %s", test.name, got, test.want)
		}
	}
}

func TestPostgresPath(t *testing.T) {
	for _, test := range []struct {
		name  string
		steps []Step
		want  string
	}{
		{"the document", nil, "'{}'"},
		{"keys and an index", []Step{Key("items"), Index(0), Key("id")}, "'{items,0,id}'"},
		{"a space", []Step{Key("a b")}, `'{"a b"}'`},
		{"a comma", []Step{Key("a,b")}, `'{"a,b"}'`},
		{"a SQL quote is doubled", []Step{Key("it's")}, "'{it''s}'"},
		{"a double quote", []Step{Key(`a"b`)}, `'{"a\"b"}'`},
		{"a backslash", []Step{Key(`a\b`)}, `'{"a\\b"}'`},
		{"the word null", []Step{Key("null")}, `'{"null"}'`},
		{"an empty key", []Step{Key("")}, `'{""}'`},
	} {
		if got := PostgresPath(test.steps); got != test.want {
			t.Errorf("%s: %s, want %s", test.name, got, test.want)
		}
	}
}
