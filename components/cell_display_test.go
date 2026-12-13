package components

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/rivo/tview"
)

func TestCutTextKeepsCharactersWhole(t *testing.T) {
	text := strings.Repeat("é", 100) // two bytes each

	for limit := 0; limit <= 60; limit++ {
		got := cutText(text, limit)
		if !utf8.ValidString(got) {
			t.Fatalf("limit %d cut a character in two: %q", limit, got)
		}

		if len(got) > limit {
			t.Fatalf("limit %d gave %d bytes", limit, len(got))
		}

		if limit >= 2 && len(got) < limit-1 {
			t.Fatalf("limit %d cut more than one character: %d bytes", limit, len(got))
		}
	}

	if got := cutText("short", 10); got != "short" {
		t.Fatalf("a short text changed: %q", got)
	}
}

func TestDisplayCellCutsOnlyLongText(t *testing.T) {
	content := &visibleColumnContent{}

	short := tview.NewTableCell("short").SetMaxWidth(32)
	if content.displayCell(short) != short {
		t.Fatal("a short cell was copied")
	}

	unlimited := tview.NewTableCell(strings.Repeat("x", 5000))
	if content.displayCell(unlimited) != unlimited {
		t.Fatal("a cell without a width was copied")
	}

	long := tview.NewTableCell(strings.Repeat("x", 5000)).SetMaxWidth(32)
	shown := content.displayCell(long)

	if shown == long {
		t.Fatal("a long cell was not copied")
	}

	if len(shown.Text) != displayBytes(32) {
		t.Fatalf("the copy holds %d bytes, expected %d", len(shown.Text), displayBytes(32))
	}

	if len(long.Text) != 5000 {
		t.Fatal("the cell itself was cut")
	}

	if shown.MaxWidth != 32 {
		t.Fatal("the copy lost the width")
	}

	if content.displayCell(long) != shown {
		t.Fatal("the copy is not kept for the frame")
	}

	content.forgetShown()

	if content.displayCell(long) == shown {
		t.Fatal("the copy of the last frame was used again")
	}
}

func TestDisplayCellFollowsTheCellAfterAFrame(t *testing.T) {
	content := &visibleColumnContent{}
	long := tview.NewTableCell(strings.Repeat("x", 5000)).SetMaxWidth(32)

	content.displayCell(long)
	long.SetText(strings.Repeat("y", 5000))
	content.forgetShown()

	if shown := content.displayCell(long); shown.Text[0] != 'y' {
		t.Fatal("the copy shows the text from before the change")
	}
}

func TestCutLeft(t *testing.T) {
	for _, tt := range []struct {
		text string
		cut  int
		want string
	}{
		{"abcdef", 0, "abcdef"},
		{"abcdef", 2, "cdef"},
		{"abcdef", 6, ""},
		{"abcdef", 9, ""},
		{"日本語", 2, "本語"},
		{"日本語", 1, " 本語"},
		{"a[red[]b", 1, "[red[]b"},
		{"a[red[]bcd", 4, "d]bcd"},
	} {
		if got := cutLeft(tt.text, tt.cut); got != tt.want {
			t.Errorf("cutLeft(%q, %d) = %q, want %q", tt.text, tt.cut, got, tt.want)
		}
	}
}
