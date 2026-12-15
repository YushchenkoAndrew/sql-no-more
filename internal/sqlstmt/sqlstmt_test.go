package sqlstmt

import "testing"

func TestText(t *testing.T) {
	tests := []struct {
		name   string
		text   string
		cursor int
		want   string
		pos    int
	}{
		{"single statement", "SELECT 1", 4, "SELECT 1", 4},
		{"second statement", "SELECT 1; SELECT 2", 15, " SELECT 2", 6},
		{"first statement", "SELECT 1; SELECT 2", 3, "SELECT 1;", 3},
		{"cursor right after the semicolon stays", "SELECT 1; SELECT 2", 9, "SELECT 1;", 9},
		{"semicolon in a string", "SELECT 'a;b' FROM t; SELECT 2", 14, "SELECT 'a;b' FROM t;", 14},
		{"escaped quote", "SELECT 'it''s;' ; SELECT 2", 12, "SELECT 'it''s;' ;", 12},
		{"semicolon in a line comment", "-- a;b\nSELECT 1", 12, "-- a;b\nSELECT 1", 12},
		{"semicolon in a block comment", "/* a; */ SELECT 1", 14, "/* a; */ SELECT 1", 14},
		{"quoted identifier", "SELECT \"a;b\" FROM t", 15, "SELECT \"a;b\" FROM t", 15},
		{"empty", "", 0, "", 0},
		{"cursor past the end", "SELECT 1", 99, "SELECT 1", 8},
		{"negative cursor", "SELECT 1", -3, "SELECT 1", 0},
		{"unterminated string swallows the rest", "SELECT 'a; SELECT 2", 17, "SELECT 'a; SELECT 2", 17},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, pos := Text(Generic, tt.text, tt.cursor)
			if got != tt.want || pos != tt.pos {
				t.Errorf("Text(%q, %d) = (%q, %d), want (%q, %d)", tt.text, tt.cursor, got, pos, tt.want, tt.pos)
			}
		})
	}
}

func TestBoundsCoverTheWholeText(t *testing.T) {
	text := "a; b;; 'c;d'; e"
	prev := 0
	for cursor := 0; cursor <= len(text); cursor++ {
		start, end := Bounds(Generic, text, cursor)
		if start < 0 || end > len(text) || start > end {
			t.Fatalf("cursor %d: bad bounds %d..%d", cursor, start, end)
		}
		if cursor < start || cursor > end {
			t.Fatalf("cursor %d outside its statement %d..%d", cursor, start, end)
		}
		if start < prev {
			t.Fatalf("statements go backwards at cursor %d", cursor)
		}
		prev = start
	}
}
