package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/vimedit"
)

func TestTabMarkPrecedence(t *testing.T) {
	tests := []struct {
		running, failed, modified bool
		want                      string
	}{
		{false, false, false, ""},
		{false, false, true, markModified},
		{false, true, false, markFailed},
		{false, true, true, markFailed},
		{true, false, false, markRunning},
		{true, true, true, markRunning},
	}

	for _, tt := range tests {
		if got := tabMark(tt.running, tt.failed, tt.modified); got != tt.want {
			t.Errorf("tabMark(%v, %v, %v) = %q, want %q", tt.running, tt.failed, tt.modified, got, tt.want)
		}
	}
}

func TestTabLabelKeepsItsWidthWhateverTheMark(t *testing.T) {
	for _, mark := range []string{"", markModified, markRunning, markFailed} {
		label := tabLabel("Editor", mark, true)
		if plainWidth(label) != plainWidth("Editor")+2 {
			t.Errorf("label %q is %d wide: the mark must not move the tabs next to it", label, plainWidth(label))
		}
	}

	// A tab without a place for a mark is its name and nothing else.
	if got := tabLabel("users", "", false); got != "users" {
		t.Fatalf("label = %q", got)
	}

	if tabHeaderWidth("Editor", true) != tabHeaderWidth("Editor", false)+2 {
		t.Fatal("the place of the mark is two columns")
	}
}

func TestTextTrackerModifiedAndFailed(t *testing.T) {
	e := vimedit.New()
	tracker := newTextTracker()

	// A new editor is empty and clean.
	if tracker.modified(e.Revision(), e.Lines()) {
		t.Fatal("an empty editor is not modified")
	}

	// A text that was loaded is clean...
	e.SetText("SELECT 1", true)
	tracker.markClean(e.Revision())

	if tracker.modified(e.Revision(), e.Lines()) {
		t.Fatal("a loaded text is not a change")
	}

	// ...typing makes it modified...
	e.Handle(vimedit.Key{Rune: '!'})

	if !tracker.modified(e.Revision(), e.Lines()) {
		t.Fatal("typing must make the text modified")
	}

	// ...and running it makes it clean again.
	tracker.runStarted(e.Revision())

	if tracker.modified(e.Revision(), e.Lines()) {
		t.Fatal("a text that was run is not modified")
	}

	// The run failed: the mark stays until the text changes.
	tracker.noteResult(true)

	if !tracker.failed(e.Revision()) {
		t.Fatal("the run failed and the text is the same")
	}

	e.Handle(vimedit.Key{Rune: '2'})

	if tracker.failed(e.Revision()) {
		t.Fatal("the text changed, so the failure is about an older text")
	}

	// A run that works clears it for good.
	tracker.runStarted(e.Revision())
	tracker.noteResult(false)

	if tracker.failed(e.Revision()) {
		t.Fatal("a run that worked left a failure behind")
	}
}

func TestTextTrackerBlankTextIsNeverModified(t *testing.T) {
	e := vimedit.New()
	tracker := newTextTracker()

	e.Handle(vimedit.Key{Rune: ' '})
	e.Handle(vimedit.Key{Code: vimedit.KeyEnter})

	if tracker.modified(e.Revision(), e.Lines()) {
		t.Fatal("blanks are nothing to lose")
	}
}

func TestTextTrackerResultOfARunBeforeTheTextChanged(t *testing.T) {
	// A run starts at revision 5 and fails after the user has typed on: the
	// failure belongs to revision 5, which is no longer the text.
	tracker := newTextTracker()
	tracker.runStarted(5)
	tracker.noteResult(true)

	if tracker.failed(6) {
		t.Fatal("the failure of an older text must not show on a newer one")
	}

	if !tracker.failed(5) {
		t.Fatal("the failure must show while the text is the one that failed")
	}
}

type fakeBadgeContent struct {
	slot bool
	mark string
}

func (f *fakeBadgeContent) tabBadge() (bool, string) { return f.slot, f.mark }
func (f *fakeBadgeContent) GetPrimitive() tview.Primitive {
	return tview.NewBox()
}

func drawnRow(screen tcell.SimulationScreen, width int) string {
	var b strings.Builder

	for x := 0; x < width; x++ {
		r, _, _, _ := screen.GetContent(x, 0)
		b.WriteRune(r)
	}

	return b.String()
}

func TestHeaderFollowsTheMarkWhenDrawn(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()

	screen.SetSize(20, 1)

	content := &fakeBadgeContent{slot: true}
	textView := tview.NewTextView()
	textView.SetTextAlign(tview.AlignCenter)
	textView.SetDynamicColors(true)

	tab := &Tab{Content: content, Name: "Editor [2]"}
	header := &Header{TextView: textView}
	header.tab = tab
	tab.Header = header

	header.SetRect(0, 0, 16, 1)

	header.Draw(screen)

	if got := strings.TrimSpace(drawnRow(screen, 20)); got != "Editor [2]" {
		t.Fatalf("no mark: %q (the brackets of a name are not a color tag)", got)
	}

	content.mark = markFailed
	header.Draw(screen)

	if got := strings.TrimSpace(drawnRow(screen, 20)); got != markFailed+" Editor [2]" {
		t.Fatalf("failed: %q", got)
	}

	content.mark = ""
	header.Draw(screen)

	if got := strings.TrimSpace(drawnRow(screen, 20)); got != "Editor [2]" {
		t.Fatalf("mark gone: %q", got)
	}

	// A table tab has no place for a mark and keeps just its name.
	content.slot = false
	header.shown = "stale"
	header.Draw(screen)

	if got := strings.TrimSpace(drawnRow(screen, 20)); got != "Editor [2]" {
		t.Fatalf("no slot: %q", got)
	}
}

func TestAppendTabReservesAPlaceForTheMarkOfAnEditorTab(t *testing.T) {
	pane := NewTabbedPane()

	pane.AppendTab("users", stubTabContent{}, "users")
	pane.AppendTab("Editor", &fakeBadgeContent{slot: true}, "Editor")

	if got, want := pane.headerWidths, []int{len("users") + 2, len("Editor") + 4}; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("header widths = %v, want %v", got, want)
	}
}
