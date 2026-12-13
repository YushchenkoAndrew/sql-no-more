package components

import "testing"

func TestDuplicateTabName(t *testing.T) {
	taken := func(names ...string) func(string) bool {
		return func(name string) bool {
			for _, n := range names {
				if n == name {
					return true
				}
			}

			return false
		}
	}

	tests := []struct {
		name  string
		taken []string
		want  string
	}{
		{"Editor", nil, "Editor copy"},
		{"Editor", []string{"Editor copy"}, "Editor copy 2"},
		{"Editor", []string{"Editor copy", "Editor copy 2"}, "Editor copy 3"},
		// A copy of a copy is a copy of the original.
		{"Editor copy", []string{"Editor", "Editor copy"}, "Editor copy 2"},
		{"Editor copy 2", []string{"Editor", "Editor copy", "Editor copy 2"}, "Editor copy 3"},
		// A name that only looks like a copy is kept whole.
		{"photocopy report", nil, "photocopy report copy"},
		{"users DDL", nil, "users DDL copy"},
	}

	for _, tt := range tests {
		if got := duplicateTabName(tt.name, taken(tt.taken...)); got != tt.want {
			t.Errorf("duplicateTabName(%q, taken %v) = %q, want %q", tt.name, tt.taken, got, tt.want)
		}
	}
}
