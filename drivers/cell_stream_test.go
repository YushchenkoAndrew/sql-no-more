package drivers

import (
	"database/sql"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

func TestStreamCellMarksNullAndEscapesMarkerLookalikes(t *testing.T) {
	tests := []struct {
		name  string
		value sql.RawBytes
		want  string
	}{
		{"null", nil, cellmark.Null},
		{"text", sql.RawBytes("hello"), "hello"},
		{"empty string is not null", sql.RawBytes{}, ""},
		{"the word NULL is text", sql.RawBytes("NULL"), "NULL"},
		{"text that looks like the NULL marker", sql.RawBytes("NULL&"), "NULL&&"},
		{"text that looks like the empty marker", sql.RawBytes("EMPTY&"), "EMPTY&&"},
		{"text that looks like the default marker", sql.RawBytes("DEFAULT&"), "DEFAULT&&"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := streamCell(tt.value)
			if got != tt.want {
				t.Fatalf("streamCell(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

// A value the database returns never turns into a marker, and NULL is the only
// way to get one.
func TestStreamCellNeverMakesAMarkerFromText(t *testing.T) {
	for _, value := range []string{"NULL&", "EMPTY&", "DEFAULT&", "NULL&&", "", "x"} {
		if cell := streamCell(sql.RawBytes(value)); cellmark.Is(cell) {
			t.Errorf("text %q became the marker %q", value, cell)
		}
	}
	if !cellmark.Is(streamCell(nil)) {
		t.Error("NULL did not become a marker")
	}
}
