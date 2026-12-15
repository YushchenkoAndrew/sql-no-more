package inspector

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func pieces(text string, lines []Line) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		out[i] = text[line.Start:line.End]
	}

	return out
}

func TestLayoutWithoutWrap(t *testing.T) {
	for _, test := range []struct {
		text string
		want []string
	}{
		{"", []string{""}},
		{"a", []string{"a"}},
		{"a\nb", []string{"a", "b"}},
		{"a\n", []string{"a", ""}},
		{"\n\n", []string{"", "", ""}},
		{"a\r\nb\r\n", []string{"a", "b", ""}},
		{"a\rb", []string{"a\rb"}},
	} {
		lines := Layout(test.text, 0, false, nil)
		if got := pieces(test.text, lines); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%q: %q, want %q", test.text, got, test.want)
		}

		for i, line := range lines {
			if line.No != i+1 || line.Cont {
				t.Errorf("%q: line %d is %+v", test.text, i, line)
			}
		}
	}
}

func TestLayoutWrapKeepsEveryCharacter(t *testing.T) {
	text := "the quick brown fox\njumps over the lazy dog and keeps running far away\n\nend"

	for _, width := range []int{1, 2, 5, 8, 13, 40, 200} {
		lines := Layout(text, width, true, nil)

		var joined strings.Builder

		prev := -1
		for _, line := range lines {
			if utf8.RuneCountInString(text[line.Start:line.End]) > max(width, 1) {
				t.Errorf("width %d: %q is wider", width, text[line.Start:line.End])
			}

			if line.No != prev {
				if line.Cont {
					t.Errorf("width %d: the first piece of line %d is a continuation", width, line.No)
				}

				if prev != -1 {
					joined.WriteByte('\n')
				}
			} else if !line.Cont {
				t.Errorf("width %d: a piece after the first is not a continuation", width)
			}

			prev = line.No
			joined.WriteString(text[line.Start:line.End])
		}

		if joined.String() != text {
			t.Errorf("width %d lost or changed text:\n%q\n%q", width, joined.String(), text)
		}

		if lines[len(lines)-1].No != 4 {
			t.Errorf("width %d: the last line is number %d", width, lines[len(lines)-1].No)
		}
	}
}

func TestLayoutWrapPrefersASpace(t *testing.T) {
	text := "aaaa bbbb cccc"

	got := pieces(text, Layout(text, 10, true, nil))
	if !reflect.DeepEqual(got, []string{"aaaa bbbb ", "cccc"}) {
		t.Errorf("%q", got)
	}

	// no space to break at: it breaks where the width ends
	text = strings.Repeat("x", 25)
	if got := pieces(text, Layout(text, 10, true, nil)); !reflect.DeepEqual(got, []string{strings.Repeat("x", 10), strings.Repeat("x", 10), "xxxxx"}) {
		t.Errorf("%q", got)
	}
}

func TestLayoutWideCharacters(t *testing.T) {
	text := "日本語日本語"
	wide := func(rune) int { return 2 }

	lines := Layout(text, 6, true, wide)
	if got := pieces(text, lines); !reflect.DeepEqual(got, []string{"日本語", "日本語"}) {
		t.Errorf("%q", got)
	}

	// a character wider than the width is alone on its line, not lost
	lines = Layout("日日", 1, true, wide)
	if got := pieces("日日", lines); !reflect.DeepEqual(got, []string{"日", "日"}) {
		t.Errorf("%q", got)
	}
}

func TestLayoutNeverCutsACharacter(t *testing.T) {
	text := strings.Repeat("é日😀", 50)

	for width := 1; width < 30; width++ {
		for _, line := range Layout(text, width, true, nil) {
			if !utf8.ValidString(text[line.Start:line.End]) {
				t.Fatalf("width %d cut a character: %q", width, text[line.Start:line.End])
			}
		}
	}
}

func TestLayoutOfAHugeValueUsesOffsetsOnly(t *testing.T) {
	text := strings.Repeat("0123456789abcdef\n", 200000)

	lines := Layout(text, 0, false, nil)
	if len(lines) != 200001 {
		t.Fatalf("%d lines", len(lines))
	}

	if lines[199999].No != 200000 || text[lines[199999].Start:lines[199999].End] != "0123456789abcdef" {
		t.Errorf("last line wrong: %+v", lines[199999])
	}
}

func TestLineAt(t *testing.T) {
	text := "ab\ncd\n\nef"
	lines := Layout(text, 0, false, nil)
	// ab 0..2, cd 3..5, "" 6..6, ef 7..9

	for offset, want := range map[int]int{0: 0, 1: 0, 2: 0, 3: 1, 5: 1, 6: 2, 7: 3, 9: 3, 99: 3, -1: 0} {
		if got := LineAt(lines, offset); got != want {
			t.Errorf("LineAt(%d) = %d, want %d", offset, got, want)
		}
	}

	if got := LineAt(nil, 5); got != 0 {
		t.Errorf("no lines: %d", got)
	}

	wrapped := Layout("aaaabbbb", 4, true, nil)
	if LineAt(wrapped, 3) != 0 || LineAt(wrapped, 4) != 1 || LineAt(wrapped, 7) != 1 {
		t.Errorf("wrapped: %d %d %d", LineAt(wrapped, 3), LineAt(wrapped, 4), LineAt(wrapped, 7))
	}
}

func TestFind(t *testing.T) {
	text := "Abc abc ABC aBc"

	got, more := Find(text, "abc", false)
	if more || !reflect.DeepEqual(got, []Match{{4, 3}}) {
		t.Errorf("case sensitive: %v", got)
	}

	got, _ = Find(text, "abc", true)
	if !reflect.DeepEqual(got, []Match{{0, 3}, {4, 3}, {8, 3}, {12, 3}}) {
		t.Errorf("folded: %v", got)
	}

	// no overlap
	got, _ = Find("aaaa", "aa", false)
	if !reflect.DeepEqual(got, []Match{{0, 2}, {2, 2}}) {
		t.Errorf("overlap: %v", got)
	}

	got, _ = Find("aaaa", "AA", true)
	if !reflect.DeepEqual(got, []Match{{0, 2}, {2, 2}}) {
		t.Errorf("folded overlap: %v", got)
	}

	if got, _ := Find("abc", "", true); got != nil {
		t.Errorf("an empty query finds nothing: %v", got)
	}

	if got, _ := Find("", "a", true); got != nil {
		t.Errorf("nothing in nothing: %v", got)
	}

	if got, _ := Find("ab", "abc", false); got != nil {
		t.Errorf("a query longer than the text: %v", got)
	}

	// offsets are bytes of the original, so they can be sliced back
	text = "ÉCOLE école"
	got, _ = Find(text, "école", true)
	if len(got) != 2 || text[got[0].Offset:got[0].Offset+got[0].Len] != "ÉCOLE" || text[got[1].Offset:got[1].Offset+got[1].Len] != "école" {
		t.Errorf("unicode: %v", got)
	}
}

func TestFindIsBounded(t *testing.T) {
	text := strings.Repeat("e", MaxMatches*3)

	for _, fold := range []bool{false, true} {
		got, more := Find(text, "e", fold)
		if len(got) != MaxMatches || !more {
			t.Errorf("fold=%v: %d matches, more=%v", fold, len(got), more)
		}
	}

	got, more := Find(strings.Repeat("e", MaxMatches), "e", false)
	if len(got) != MaxMatches || more {
		t.Errorf("exactly the limit is not more: %d %v", len(got), more)
	}
}
