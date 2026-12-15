package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestWhichKeyHints(t *testing.T) {
	tests := []struct {
		pending string
		title   string
		first   string
	}{
		{"", "", ""},
		{"2", "", ""},
		{"d", "d  Delete…", "d"},
		{"3y", "y  Yank (copy)…", "y"},
		{"c2", "c  Change…", "c"},
		{">", ">  Indent…", ">"},
		{"gu", "gu  Lowercase…", "u"},
		{"g", "g  go to…", "g"},
		{"f", "f  to a character…", "<char>"},
		{"r", "r  replace…", "<char>"},
		{"di", "di  Delete inside…", "w W"},
		{"ca", "ca  Change around…", "w W"},
		{"dg", "dg  Delete…", "g"},
		{"gUi", "gUi  Uppercase inside…", "w W"},
		{"q", "q  record a macro…", "a-z 0-9"},
		{"@", "@  play a macro…", "a-z 0-9"},
		{"3@", "@  play a macro…", "a-z 0-9"},
		{"zz", "", ""},
	}

	for _, tt := range tests {
		title, items := whichKeyHints(tt.pending)
		if title != tt.title {
			t.Errorf("whichKeyHints(%q) title = %q, want %q", tt.pending, title, tt.title)
		}

		if tt.first == "" {
			if len(items) != 0 {
				t.Errorf("whichKeyHints(%q) = %v, want nothing", tt.pending, items)
			}
			continue
		}

		if len(items) == 0 || items[0].keys != tt.first {
			t.Errorf("whichKeyHints(%q) first = %v, want %q", tt.pending, items, tt.first)
		}
	}
}

func TestEditorDrawsTheKeysThatCanFollow(t *testing.T) {
	previous := whichKeyDelay
	whichKeyDelay = 0
	t.Cleanup(func() { whichKeyDelay = previous })

	editor, screen := newDrawnEditor(60, 16)
	typeEditor(editor, "SELECT 1")
	pressEditor(editor, editorKey(tcell.KeyEscape), editorRune('y'))
	editor.Draw(screen)

	var all strings.Builder
	for y := 0; y < 16; y++ {
		all.WriteString(screen.row(y, 60))
		all.WriteString("\n")
	}

	for _, want := range []string{"y  Yank (copy)", "the whole line", "next word"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("the box lacks %q:\n%s", want, all.String())
		}
	}

	// A finished command takes the box away.
	pressEditor(editor, editorRune('y'))
	screen = newRecordingScreen()
	editor.Draw(screen)

	if strings.Contains(screen.row(15, 60), "Yank") || strings.Contains(screen.row(10, 60), "next word") {
		t.Errorf("the box stayed after the command was done")
	}
}

func TestEditorDoesNotFlashTheBoxForAQuickCommand(t *testing.T) {
	editor, screen := newDrawnEditor(60, 16)
	typeEditor(editor, "SELECT 1")
	pressEditor(editor, editorKey(tcell.KeyEscape), editorRune('d'))
	editor.Draw(screen)

	for y := 0; y < 16; y++ {
		if strings.Contains(screen.row(y, 60), "Delete") {
			t.Fatalf("the box showed at once:\n%s", screen.row(y, 60))
		}
	}

}
