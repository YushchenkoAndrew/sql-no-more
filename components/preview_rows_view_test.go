package components

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestWrapText(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		width int
		want  []string
	}{
		{"fits", "short", 10, []string{"short"}},
		{"empty", "", 10, []string{""}},
		{"at a space", "alpha beta gamma", 11, []string{"alpha beta", "gamma"}},
		{"in a word", "abcdefghij", 4, []string{"abcd", "efgh", "ij"}},
		{"wide characters", "ддддд", 2, []string{"дд", "дд", "д"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := wrapText(tt.text, tt.width)
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("wrapText(%q, %d) = %q, want %q", tt.text, tt.width, got, tt.want)
			}
		})
	}
}

func TestLayoutPairsFitsTheWidth(t *testing.T) {
	pairs := []rowPair{
		{"id", "8"},
		{"password_digest", "$2a$12$/RIJXdxJFpwbQrxixEi6Hu/z/IG38PMiuGyR5zJt6OenkrAB65qv2"},
		{"a_very_long_name_of_a_column_that_goes_on_and_on", "x"},
	}

	for _, width := range []int{20, 40, 74, 120} {
		lines, nameWidth := layoutPairs(pairs, width)

		for _, line := range lines {
			if got := nameWidth + 2 + utf8.RuneCountInString(line.value); got > max(width, nameWidth+2+previewValueMin) {
				t.Errorf("width %d: a line is %d wide: %q", width, got, line.value)
			}

			if utf8.RuneCountInString(line.name) > nameWidth {
				t.Errorf("width %d: the name %q is wider than %d", width, line.name, nameWidth)
			}
		}

		if lines[0].name != "id" {
			t.Errorf("width %d: first line is %+v", width, lines[0])
		}
	}

	lines, _ := layoutPairs(pairs[1:2], 30)
	if len(lines) < 2 || lines[1].name != "" {
		t.Errorf("a long value should go on in lines without a name: %+v", lines)
	}
}

func TestSplitRowValues(t *testing.T) {
	listed, blocks := splitRowValues(
		[]string{"id", "note", "settings", "long"},
		[]string{"1", "a\nb", `{"a": 1}`, strings.Repeat("x", previewInlineMax+1)},
	)

	if len(listed) != 1 || listed[0].name != "id" {
		t.Errorf("listed = %+v", listed)
	}

	if len(blocks) != 3 {
		t.Errorf("blocks = %+v", blocks)
	}
}
