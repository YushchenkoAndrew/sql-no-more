package cellmark

import "testing"

func TestTextEscapesWhatLooksLikeAMarker(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"abc", "abc"},
		{"NULL", "NULL"}, // the word is text; only the marker form is escaped
		{"EMPTY", "EMPTY"},
		{"NULL&", "NULL&&"},
		{"EMPTY&", "EMPTY&&"},
		{"DEFAULT&", "DEFAULT&&"},
		{"NULL&&", "NULL&&&"},
		{"null&", "null&"},
		{"NULL &", "NULL &"},
		{"a&", "a&"},
		{"&", "&"},
		{"NULL&x", "NULL&x"},
	}
	for _, tt := range tests {
		if got := Text(tt.in); got != tt.want {
			t.Errorf("Text(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestDecode(t *testing.T) {
	tests := []struct {
		in   string
		text string
		kind Kind
	}{
		{Null, "", IsNull},
		{Empty, "", IsEmpty},
		{Default, "", IsDefault},
		{"NULL", "NULL", Value},
		{"NULL&&", "NULL&", Value},
		{"EMPTY&&&", "EMPTY&&", Value},
		{"", "", Value},
		{"abc", "abc", Value},
		{"NULL&x", "NULL&x", Value},
	}
	for _, tt := range tests {
		text, kind := Decode(tt.in)
		if text != tt.text || kind != tt.kind {
			t.Errorf("Decode(%q) = (%q, %d), want (%q, %d)", tt.in, text, kind, tt.text, tt.kind)
		}
	}
}

// Whatever text a database returns, it comes back unchanged and is never taken
// for a marker.
func TestTextRoundTripsAndNeverBecomesAMarker(t *testing.T) {
	values := []string{"", "NULL", "NULL&", "NULL&&", "EMPTY&", "DEFAULT&", "DEFAULT&&&&", "x&", "NULL&a", "&", "nULL&"}
	for _, value := range values {
		cell := Text(value)
		if Is(cell) {
			t.Errorf("Text(%q) = %q is a marker", value, cell)
		}
		text, kind := Decode(cell)
		if kind != Value || text != value {
			t.Errorf("Decode(Text(%q)) = (%q, %d)", value, text, kind)
		}
	}
}

func TestPlain(t *testing.T) {
	if Plain(Null) != "" || Plain(Empty) != "" || Plain(Default) != "" {
		t.Error("a marker should be nothing in a file")
	}
	if Plain("NULL&&") != "NULL&" || Plain("NULL") != "NULL" || Plain("a") != "a" {
		t.Error("text should come back as it was")
	}
}

func BenchmarkText(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = Text("an ordinary value of some length")
	}
}
