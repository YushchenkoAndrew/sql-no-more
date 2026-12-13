package components

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

var testChipColors = chipColors{ok: "[green]", warn: "[yellow]", bad: "[red]", readOnly: "[orange]", dim: "[gray]"}

// plain is the text of a tagged string as the screen shows it: the known color
// tags are removed, and an escaped bracket is the bracket.
func plain(tagged string) string {
	for _, tag := range []string{"[green]", "[yellow]", "[red]", "[orange]", "[gray]", "[-]"} {
		tagged = strings.ReplaceAll(tagged, tag, "")
	}

	return strings.ReplaceAll(tagged, "[]", "]")
}

var postgresInfo = connectionInfo{Provider: "PostgreSQL", Host: "localhost:5432", Database: "focalpoint"}

func TestRenderChipLikeTheExample(t *testing.T) {
	ro := postgresInfo
	ro.ReadOnly = true

	got := plain(renderChip(ro, "", connConnected, 80, testChipColors))
	if got != "● PostgreSQL · localhost:5432 · focalpoint · READ ONLY" {
		t.Fatalf("got %q", got)
	}

	got = plain(renderChip(postgresInfo, "", connConnected, 80, testChipColors))
	if got != "● PostgreSQL · localhost:5432 · focalpoint" {
		t.Fatalf("got %q", got)
	}
}

func TestRenderChipSQLiteHasNoHost(t *testing.T) {
	info := connectionInfo{Provider: "SQLite", Database: "shop.db"}

	if got := plain(renderChip(info, "", connConnected, 80, testChipColors)); got != "● SQLite · shop.db" {
		t.Fatalf("got %q", got)
	}
}

func TestRenderChipLostConnectionIsSaidInWords(t *testing.T) {
	got := plain(renderChip(postgresInfo, "", connDisconnected, 80, testChipColors))
	if !strings.Contains(got, "DISCONNECTED") {
		t.Fatalf("got %q", got)
	}

	raw := renderChip(postgresInfo, "", connDisconnected, 80, testChipColors)
	if !strings.Contains(raw, "[red]") {
		t.Fatalf("a lost connection must be colored: %q", raw)
	}

	got = plain(renderChip(postgresInfo, "", connReconnecting, 80, testChipColors))
	if !strings.Contains(got, "RECONNECTING…") {
		t.Fatalf("got %q", got)
	}
}

func TestRenderChipStaysInItsWidthAndKeepsWhatMatters(t *testing.T) {
	ro := postgresInfo
	ro.ReadOnly = true

	for _, state := range []connState{connConnected, connDisconnected, connReconnecting} {
		for width := 0; width <= 70; width++ {
			chip := renderChip(ro, "", state, width, testChipColors)

			if w := tview.TaggedStringWidth(chip); w > width {
				t.Fatalf("state %v width %d: chip is %d wide: %q", state, width, w, plain(chip))
			}

			// Words that say something is wrong are never the part that is dropped,
			// as long as they fit at all.
			if state == connDisconnected && width >= len("DISCONNECTED") && !strings.Contains(chip, "DISCONNECTED") {
				t.Fatalf("width %d lost the warning: %q", width, plain(chip))
			}

			// READ ONLY stays too. When the link is not fine its words come first,
			// and READ ONLY is shown as soon as both fit.
			roRoom := len("READ ONLY") + 4
			switch state {
			case connDisconnected:
				roRoom = len("DISCONNECTED · READ ONLY")
			case connReconnecting:
				roRoom = len("RECONNECTING… · READ ONLY")
			}

			if width >= roRoom && !strings.Contains(chip, "READ ONLY") {
				t.Fatalf("state %v width %d lost READ ONLY: %q", state, width, plain(chip))
			}
		}
	}
}

func TestRenderChipUsesTheDatabaseOfTheTree(t *testing.T) {
	got := plain(renderChip(postgresInfo, "analytics", connConnected, 80, testChipColors))
	if !strings.Contains(got, "analytics") || strings.Contains(got, "focalpoint") {
		t.Fatalf("got %q", got)
	}
}

func TestRenderChipDoesNotReadABracketAsAColor(t *testing.T) {
	info := connectionInfo{Provider: "PostgreSQL", Database: "[red]weird"}

	got := plain(renderChip(info, "", connConnected, 80, testChipColors))
	if !strings.Contains(got, "[red]weird") {
		t.Fatalf("name was eaten as a tag: %q", got)
	}
}

func TestPositionAndQueryStateTexts(t *testing.T) {
	if got := positionText(12, 300, 2, 8); got != "Row 12/300 · Col 3/8" {
		t.Fatalf("got %q", got)
	}

	// No rows, or the cursor still on the header: nothing to say.
	if positionText(0, 300, 0, 8) != "" || positionText(1, 0, 0, 8) != "" {
		t.Fatal("an empty table has no position")
	}

	if got := queryStateText(true, true, time.Second); got != markRunning+" running" {
		t.Fatalf("running wins: %q", got)
	}

	if got := queryStateText(false, true, time.Second); got != markFailed+" failed" {
		t.Fatalf("got %q", got)
	}

	if got := queryStateText(false, false, 83*time.Millisecond); got != "83 ms" {
		t.Fatalf("got %q", got)
	}

	if queryStateText(false, false, 0) != "" {
		t.Fatal("no run, nothing to say")
	}
}

func TestFitHintsDropsFromTheEndAndKeepsTheHelp(t *testing.T) {
	entries := []hintEntry{
		{text: "Open", width: 10},
		{text: "Filter", width: 10},
		{text: "Zoom", width: 10},
		{text: "Help", width: 10, pinned: true},
		{text: "Quit", width: 10},
	}

	names := func(list []hintEntry) string {
		var parts []string
		for _, e := range list {
			parts = append(parts, e.text)
		}

		return strings.Join(parts, ",")
	}

	// 1 + 5*10 + 4*2 = 59 wide with everything.
	if got := names(fitHints(entries, 80)); got != "Open,Filter,Zoom,Help,Quit" {
		t.Fatalf("wide: %s", got)
	}

	// Quit goes first, then Zoom; Help stays at its place.
	if got := names(fitHints(entries, 45)); got != "Open,Filter,Help" {
		t.Fatalf("45: %s", got)
	}

	// Only the help is left when nothing else fits.
	if got := names(fitHints(entries, 12)); got != "Help" {
		t.Fatalf("12: %s", got)
	}

	// 0 means no limit.
	if got := names(fitHints(entries, 0)); got != "Open,Filter,Zoom,Help,Quit" {
		t.Fatalf("0: %s", got)
	}
}

func TestSplitStatusNeverStarvesEitherSide(t *testing.T) {
	for width := 1; width <= 300; width++ {
		for _, keysNeed := range []int{0, 20, 60, 130, 400} {
			for _, stateNeed := range []int{0, 12, 42, 90} {
				keys, state := splitStatus(width, keysNeed, stateNeed)

				if keys < 0 || state < 0 || keys+state > width {
					t.Fatalf("width %d keys %d state %d: %d + %d does not fit", width, keysNeed, stateNeed, keys, state)
				}

				if state > stateNeed {
					t.Fatalf("width %d: state got %d, wanted only %d", width, state, stateNeed)
				}

				// The state gets what it needs, up to half of the bar.
				if state < min(stateNeed, max((width-2)/2, 0)) {
					t.Fatalf("width %d keys %d state %d: state got %d", width, keysNeed, stateNeed, state)
				}

				// The keys keep their half, or what they need if that is less.
				if stateNeed > 0 && width >= 20 && keys < min(keysNeed, (width-2)/2) {
					t.Fatalf("width %d keys %d state %d: keys got only %d", width, keysNeed, stateNeed, keys)
				}
			}
		}
	}
}

func TestStatusRowDrawsBothSidesAndSurvivesResizing(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()

	hints := NewHelpStatus()
	hints.UpdateText([]hint{
		{label: "Open", key: "<Enter>"},
		{label: "Filter", key: "/"},
		{label: "Zoom", key: "<Ctrl-Z>"},
		{label: "Keybindings", key: "?"},
	})

	row := newStatusRow(&hints, func(width int) string {
		return renderChip(postgresInfo, "", connConnected, width, testChipColors)
	})

	line := func(width int) string {
		var b strings.Builder

		for x := 0; x < width; x++ {
			r, _, _, _ := screen.GetContent(x, 0)
			b.WriteRune(r)
		}

		return b.String()
	}

	for width := 1; width <= 160; width++ {
		screen.SetSize(width, 1)
		screen.Clear()
		row.SetRect(0, 0, width, 1)
		row.Draw(screen)

		got := line(width)
		if width >= 100 {
			if !strings.Contains(got, "Open: <Enter>") || !strings.Contains(got, "PostgreSQL · localhost:5432 · focalpoint") {
				t.Fatalf("width %d lost a side: %q", width, got)
			}

			// The chip ends at the right edge.
			if !strings.HasSuffix(strings.TrimRight(got, " "), "focalpoint") {
				t.Fatalf("width %d: chip is not at the right edge: %q", width, got)
			}
		}

		// In a narrow terminal the dot of the connection stays at the right.
		if width >= 30 && !strings.Contains(got, "●") {
			t.Fatalf("width %d: the connection is not shown: %q", width, got)
		}
	}
}
