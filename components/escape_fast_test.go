package components

import (
	"testing"

	"github.com/rivo/tview"
)

// The fast paths must give what tview gives, for every kind of text.
func TestEscapeTextMatchesTview(t *testing.T) {
	texts := []string{
		"", "plain", "with space", "a]b", "a[b", "[red]", "[red]text[-]",
		"[]", "[[]", "x[]y", "json: [1, 2, 3]", "[red[]", "[a:b:c]", "tag [blue] end",
		"[[red]]", "arr[0]", "[1]", "ünï[cod]e", "[\"quoted\"]", "[red]]", "[]]",
	}

	for _, text := range texts {
		if got, want := escapeText(text), tview.Escape(text); got != want {
			t.Errorf("escapeText(%q) = %q, tview gives %q", text, got, want)
		}

		if got, want := unescapeText(text), tview.Unescape(text); got != want {
			t.Errorf("unescapeText(%q) = %q, tview gives %q", text, got, want)
		}

		if got := unescapeText(escapeText(text)); got != text {
			t.Errorf("unescapeText(escapeText(%q)) = %q", text, got)
		}
	}
}
