package components

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/internal/resultdiff"
)

type diffHarness struct {
	t        *testing.T
	view     *DiffView
	screen   tcell.SimulationScreen
	pages    *tview.Pages
	copied   []string
	dropped  []int
	restored []resultdiff.Snapshot
	width    int
	height   int
}

func records(rows ...[]string) [][]string { return rows }

func row(cells ...string) []string { return cells }

func snapshotOf(t *testing.T, label string, key []string, taken time.Time, recs ...[]string) resultdiff.Snapshot {
	t.Helper()

	snap, err := resultdiff.NewSnapshot(label, recs, key, taken)
	if err != nil {
		t.Fatal(err)
	}

	return snap
}

func newDiffHarness(t *testing.T, src DiffSource, width, height int) *diffHarness {
	t.Helper()

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}

	screen.SetSize(width, height)
	t.Cleanup(screen.Fini)

	h := &diffHarness{t: t, screen: screen, pages: tview.NewPages(), width: width, height: height}

	src.Inline = true

	if src.Drop == nil {
		list := append([]resultdiff.Snapshot(nil), src.Snapshots...)
		src.Drop = func(id int) []resultdiff.Snapshot {
			h.dropped = append(h.dropped, id)

			var left []resultdiff.Snapshot

			for _, s := range list {
				if s.ID != id {
					left = append(left, s)
				}
			}

			list = left

			return left
		}
	}

	h.view = NewDiffView(h.pages, src)
	h.view.now = func() time.Time { return time.Date(2026, 12, 15, 14, 10, 0, 0, time.Local) }
	h.view.write = func(text string) error {
		h.copied = append(h.copied, text)

		return nil
	}
	h.view.Show(tview.NewBox())

	return h
}

func (h *diffHarness) draw() string {
	h.t.Helper()

	h.screen.Clear()
	h.view.SetRect(0, 0, h.width, h.height)
	h.view.Draw(h.screen)
	h.screen.Show()

	cells, width, height := h.screen.GetContents()

	var out strings.Builder

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if runes := cells[y*width+x].Runes; len(runes) > 0 {
				out.WriteRune(runes[0])
			} else {
				out.WriteByte(' ')
			}
		}

		out.WriteByte('\n')
	}

	return out.String()
}

func (h *diffHarness) press(keys ...any) {
	h.t.Helper()

	for _, key := range keys {
		switch k := key.(type) {
		case rune:
			h.view.InputHandler()(tcell.NewEventKey(tcell.KeyRune, k, tcell.ModNone), func(tview.Primitive) {})
		case tcell.Key:
			h.view.InputHandler()(tcell.NewEventKey(k, 0, tcell.ModNone), func(tview.Primitive) {})
		case string:
			for _, r := range k {
				h.press(r)
			}
		}
	}
}

func (h *diffHarness) mustShow(wants ...string) string {
	h.t.Helper()

	screen := h.draw()

	for _, want := range wants {
		if !strings.Contains(screen, want) {
			h.t.Errorf("the screen lacks %q:\n%s", want, screen)
		}
	}

	return screen
}

func (h *diffHarness) mustNotShow(unwanted ...string) {
	h.t.Helper()

	screen := h.draw()

	for _, no := range unwanted {
		if strings.Contains(screen, no) {
			h.t.Errorf("the screen has %q:\n%s", no, screen)
		}
	}
}

var diffTaken = time.Date(2026, 12, 15, 14, 2, 11, 0, time.Local)

func ordersSnapshot(t *testing.T) resultdiff.Snapshot {
	snap := snapshotOf(t, "select * from orders", []string{"id"}, diffTaken,
		row("id", "status", "note"),
		row("1", "new", cellmark.Null),
		row("2", "paid", "ok"),
		row("3", "paid", "ok"))
	snap.ID = 1

	return snap
}

func ordersNow() [][]string {
	return records(
		row("id", "status", "note"),
		row("1", "new", cellmark.Empty), // NULL became an empty text
		row("2", "shipped", "ok"),       // changed
		row("4", "new", "fresh"))        // added; 3 is gone
}

func TestDiffViewShowsWhatWasAddedRemovedAndChanged(t *testing.T) {
	h := newDiffHarness(t, DiffSource{
		Records:   ordersNow(),
		Prefer:    []string{"id"},
		Snapshots: []resultdiff.Snapshot{ordersSnapshot(t)},
	}, 110, 24)

	screen := h.mustShow(
		"vs snapshot 1 of 1", "14:02:11", "7 min ago", "select * from orders",
		"+1 added", "-1 removed", "~2 modified", "matched by id (primary key)",
		"shipped", "fresh",
	)

	for _, line := range strings.Split(screen, "\n") {
		if strings.Contains(line, "fresh") && !strings.Contains(line, "+") {
			t.Errorf("an added row is marked +: %q", line)
		}
	}

	// The cursor starts on the first modified row: its details say what it was.
	h.mustShow("note: NULL → ''")

	h.press('j')
	h.mustShow("status: paid → shipped")

	h.press('j')
	h.mustShow("only in this result")

	h.press('j')
	h.mustShow("only in the snapshot", "id = 3")

	h.press('k', 'k', 'k', 'k')
	h.mustShow("note: NULL → ''")

	h.press('G')
	h.mustShow("only in the snapshot")
	h.press('g')
	h.mustShow("note: NULL → ''")
}

func TestDiffViewSaysSoWhenNothingDiffers(t *testing.T) {
	snap := ordersSnapshot(t)

	h := newDiffHarness(t, DiffSource{
		Records:   append(records(row("id", "status", "note")), snap.Rows...),
		Prefer:    []string{"id"},
		Snapshots: []resultdiff.Snapshot{snap},
	}, 100, 20)

	h.mustShow("No row differs", "+0 added")
}

func TestDiffViewTabReadsTheRowsOfTheSnapshot(t *testing.T) {
	h := newDiffHarness(t, DiffSource{
		Records:   ordersNow(),
		Prefer:    []string{"id"},
		Snapshots: []resultdiff.Snapshot{ordersSnapshot(t)},
	}, 100, 24)

	h.press(tcell.KeyTab)
	h.mustShow("Row 1 of 3 of the snapshot", "paid")
	h.mustNotShow("fresh") // that row is not in the snapshot

	h.press('G')
	h.mustShow("Row 3 of 3")

	h.press(tcell.KeyTab)
	h.mustShow("fresh")
}

func TestDiffViewMovesSidewaysOverColumns(t *testing.T) {
	wide := []string{"id"}
	rowA, rowB := []string{"1"}, []string{"1"}

	for _, name := range []string{"alpha_column_one", "bravo_column_two", "charlie_column_three", "delta_column_four"} {
		wide = append(wide, name)
		rowA = append(rowA, "a")
		rowB = append(rowB, "b")
	}

	snap := snapshotOf(t, "", nil, diffTaken, wide, rowA)
	snap.ID = 1

	h := newDiffHarness(t, DiffSource{Records: records(wide, rowB), Snapshots: []resultdiff.Snapshot{snap}}, 60, 20)

	h.mustShow("alpha_column_one")
	h.mustNotShow("delta_column_four")

	h.press('l', 'l', 'l', 'l')
	h.mustShow("delta_column_four", "‹")
	h.mustNotShow("alpha_column_one")

	h.press('h', 'h', 'h', 'h', 'h')
	h.mustShow("alpha_column_one")
}

func TestDiffViewChoosesTheKeyColumns(t *testing.T) {
	snap := snapshotOf(t, "", nil, diffTaken,
		row("a", "b", "v"), row("1", "x", "p"), row("1", "y", "q"))
	snap.ID = 1

	h := newDiffHarness(t, DiffSource{
		Records:   records(row("a", "b", "v"), row("1", "x", "p"), row("1", "y", "Q")),
		Snapshots: []resultdiff.Snapshot{snap},
	}, 100, 24)

	h.mustShow("no key: rows are matched as a whole", "+1 added", "-1 removed")

	h.press('K')
	h.mustShow("[ ] a", "[ ] b", "[ ] v", "Space choose")

	// a, then b: two columns make the key.
	h.press(' ', 'j', ' ')
	h.mustShow("[x] a", "[x] b", "[ ] v")

	h.press(tcell.KeyEnter)
	h.mustShow("matched by a, b (chosen key)", "~1 modified", "v: q → Q")
	h.mustNotShow("+1 added")

	// The chosen key is what the chooser starts from, and none chosen is automatic.
	h.press('K')
	h.mustShow("[x] a", "[x] b")
	h.press(' ', 'j', ' ', tcell.KeyEnter)
	h.mustShow("no key: rows are matched as a whole")
}

func TestDiffViewEscapeLeavesTheChooserBeforeTheView(t *testing.T) {
	h := newDiffHarness(t, DiffSource{
		Records:   ordersNow(),
		Snapshots: []resultdiff.Snapshot{ordersSnapshot(t)},
	}, 100, 24)

	h.press('K', tcell.KeyEscape)

	if h.pages.GetPageCount() != 1 {
		t.Fatal("Esc in the chooser closed the view")
	}

	h.mustNotShow("Space choose")

	h.press(tcell.KeyEscape)

	if h.pages.GetPageCount() != 0 {
		t.Fatal("Esc did not close the view")
	}
}

func TestDiffViewMKeyClosesItToo(t *testing.T) {
	h := newDiffHarness(t, DiffSource{
		Records:   ordersNow(),
		Snapshots: []resultdiff.Snapshot{ordersSnapshot(t)},
	}, 100, 24)

	h.press('M')

	if h.pages.GetPageCount() != 0 {
		t.Fatal("M did not close the view")
	}
}

func TestDiffViewWalksThroughOlderSnapshots(t *testing.T) {
	older := snapshotOf(t, "older", []string{"id"}, diffTaken.Add(-time.Hour),
		row("id", "status", "note"), row("1", "new", cellmark.Null))
	older.ID = 1

	newer := ordersSnapshot(t)
	newer.ID = 2

	h := newDiffHarness(t, DiffSource{
		Records:   ordersNow(),
		Prefer:    []string{"id"},
		Snapshots: []resultdiff.Snapshot{newer, older}, // newest first
	}, 110, 24)

	h.mustShow("vs snapshot 1 of 2", "select * from orders")

	h.press(']')
	h.mustShow("there is no snapshot that way")

	h.press('[')
	h.mustShow("vs snapshot 2 of 2", "older", "13:02:11", "+2 added", "~1 modified")

	h.press('[')
	h.mustShow("there is no snapshot that way")
	h.mustShow("vs snapshot 2 of 2")

	h.press(']')
	h.mustShow("vs snapshot 1 of 2")
}

func TestDiffViewDropsASnapshotAndClosesWhenNoneIsLeft(t *testing.T) {
	older := snapshotOf(t, "older", nil, diffTaken.Add(-time.Hour), row("id"), row("9"))
	older.ID = 1

	newer := ordersSnapshot(t)
	newer.ID = 2

	h := newDiffHarness(t, DiffSource{
		Records:   ordersNow(),
		Snapshots: []resultdiff.Snapshot{newer, older},
	}, 110, 24)

	h.press('x')
	h.mustShow("snapshot dropped", "vs snapshot 1 of 1", "older")

	if len(h.dropped) != 1 || h.dropped[0] != 2 {
		t.Fatalf("dropped = %v", h.dropped)
	}

	h.press('x')

	if len(h.dropped) != 2 || h.dropped[1] != 1 || h.pages.GetPageCount() != 0 {
		t.Fatalf("dropped = %v, pages = %d", h.dropped, h.pages.GetPageCount())
	}
}

func TestDiffViewRestoresOnlyWhereItIsPossible(t *testing.T) {
	var restored []resultdiff.Snapshot

	h := newDiffHarness(t, DiffSource{
		Records:    ordersNow(),
		Snapshots:  []resultdiff.Snapshot{ordersSnapshot(t)},
		RestoreWhy: "restoring is for the results of the editor",
	}, 110, 24)

	h.press('r')
	h.mustShow("restoring is for the results of the editor")

	if h.pages.GetPageCount() != 1 {
		t.Fatal("the view closed although nothing was restored")
	}

	h = newDiffHarness(t, DiffSource{
		Records:   ordersNow(),
		Snapshots: []resultdiff.Snapshot{ordersSnapshot(t)},
		Restore: func(s resultdiff.Snapshot) string {
			restored = append(restored, s)

			return "a query is running"
		},
	}, 110, 24)

	h.press('r')
	h.mustShow("a query is running")

	h.view.src.Restore = func(s resultdiff.Snapshot) string {
		restored = append(restored, s)

		return ""
	}
	h.press('r')

	if len(restored) != 2 || restored[1].ID != 1 || h.pages.GetPageCount() != 0 {
		t.Fatalf("restored %d, pages %d", len(restored), h.pages.GetPageCount())
	}
}

func TestDiffViewCopiesTheChangesAsText(t *testing.T) {
	h := newDiffHarness(t, DiffSource{
		Records:   ordersNow(),
		Prefer:    []string{"id"},
		Snapshots: []resultdiff.Snapshot{ordersSnapshot(t)},
	}, 110, 24)

	h.press('y')
	h.mustShow("changes copied")

	if len(h.copied) != 1 {
		t.Fatalf("copied %d times", len(h.copied))
	}

	for _, want := range []string{"+1 added", "~ 1\tnew\t'' (was NULL)", "~ 2\tshipped (was paid)\tok", "+ 4\tnew\tfresh", "- 3\tpaid\tok"} {
		if !strings.Contains(h.copied[0], want) {
			t.Errorf("the text lacks %q:\n%s", want, h.copied[0])
		}
	}

	if strings.Contains(h.copied[0], "&") {
		t.Errorf("a marker went to the clipboard:\n%s", h.copied[0])
	}

	h.view.write = func(string) error { return errors.New("no clipboard") }
	h.press('y')
	h.mustShow("copy failed: no clipboard")
}

func TestDiffViewWarnsOfWhatMakesTheNumbersLessSure(t *testing.T) {
	snap := snapshotOf(t, "", []string{"id"}, diffTaken,
		row("id", "v"), row("1", "a"), row("1", "b"), row(cellmark.Null, "n"))
	snap.ID = 1
	snap.Partial = true

	h := newDiffHarness(t, DiffSource{
		Records:   records(row("id", "v", "extra"), row("1", "a", "x"), row("1", "c", "x"), row(cellmark.Null, "n", "x")),
		Prefer:    []string{"id"},
		Partial:   true,
		Snapshots: []resultdiff.Snapshot{snap},
	}, 160, 24)

	h.mustShow(
		"the snapshot is partial", "this result is partial", "rows that were not read show as added or removed",
		"key is not unique", "have a NULL key", "columns only in this result: extra",
	)
}

func TestDiffViewSaysWhyTheResultsCouldNotBeCompared(t *testing.T) {
	snap := snapshotOf(t, "", nil, diffTaken, row("a"), row("1"))
	snap.ID = 1

	h := newDiffHarness(t, DiffSource{
		Records:   records(row("b"), row("1")),
		Snapshots: []resultdiff.Snapshot{snap},
	}, 110, 20)

	h.mustShow("The results were not compared", "no column in common", "choose another snapshot")

	// Nothing breaks when keys are pressed with nothing to move in.
	h.press('j', 'k', 'G', 'g', tcell.KeyPgDn, tcell.KeyTab, tcell.KeyTab, 'y', 'K', tcell.KeyEscape)

	big := make([][]string, 0, 12)
	big = append(big, row("id"))

	for i := 0; i < 11; i++ {
		big = append(big, row("1"))
	}

	h = newDiffHarness(t, DiffSource{
		Records:   records(row("id"), row("1")),
		Snapshots: []resultdiff.Snapshot{snapshotOf(t, "", nil, diffTaken, big...)},
		MaxRows:   5,
	}, 110, 20)

	h.mustShow("too many rows to compare", "Narrow the query")
}

func TestDiffViewSurvivesTinyWindowsAndLongTexts(t *testing.T) {
	long := strings.Repeat("wide ", 400) + "\n" + strings.Repeat("é", 300)
	snap := snapshotOf(t, long, nil, diffTaken, row("id", "text"), row("1", long))
	snap.ID = 1

	for _, size := range [][2]int{{10, 3}, {30, 9}, {60, 12}, {200, 50}} {
		h := newDiffHarness(t, DiffSource{
			Records:   records(row("id", "text"), row("1", long+"!"), row("2", long)),
			Snapshots: []resultdiff.Snapshot{snap},
		}, size[0], size[1])

		h.draw()
		h.press('K', 'j', ' ', tcell.KeyEnter, tcell.KeyTab, 'l', 'j', tcell.KeyPgDn)
		h.draw()
	}
}

func TestDiffCellTextTellsNullEmptyAndTheTextsThatSayTheSame(t *testing.T) {
	cases := []struct {
		in   string
		text string
		dim  bool
	}{
		{cellmark.Null, "NULL", true},
		{cellmark.Empty, "''", true},
		{cellmark.Default, "DEFAULT", true},
		{"", "''", true},
		{"NULL", "NULL", false}, // the text "NULL" is not a NULL
		{"NULL&&", "NULL&", false},
		{"a\nb\tc", "a⏎b c", false},
	}

	for _, c := range cases {
		if text, dim := diffCellText(c.in); text != c.text || dim != c.dim {
			t.Errorf("%q → %q, %v; want %q, %v", c.in, text, dim, c.text, c.dim)
		}
	}
}

func TestClipTo(t *testing.T) {
	cases := []struct {
		in    string
		width int
		want  string
	}{
		{"abc", 5, "abc"},
		{"abcde", 5, "abcde"},
		{"abcdef", 5, "abcd…"},
		{"abc", 0, ""},
		{"abc", 1, "…"},
		{"日本語です", 6, "日本…"},
	}

	for _, c := range cases {
		got := clipTo(c.in, c.width)
		if got != c.want {
			t.Errorf("clipTo(%q, %d) = %q, want %q", c.in, c.width, got, c.want)
		}

		if textWidth(got) > c.width {
			t.Errorf("clipTo(%q, %d) = %q is too wide", c.in, c.width, got)
		}
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	for d, want := range map[time.Duration]string{
		10 * time.Second: "just now",
		5 * time.Minute:  "5 min ago",
		3 * time.Hour:    "3 h ago",
		72 * time.Hour:   "3 days ago",
	} {
		if got := ago(now, now.Add(-d)); got != want {
			t.Errorf("%v → %q, want %q", d, got, want)
		}
	}
}

func TestSnapshotStoreKeepsAHistoryForEachTabAndForgetsClosedOnes(t *testing.T) {
	var store snapshotStore

	a, b := &ResultsTable{}, &ResultsTable{}
	limits := resultdiff.Limits{PerTab: 2, Bytes: 1 << 20}

	ha := store.history(a, limits)
	if store.history(a, limits) != ha || store.history(b, limits) == ha {
		t.Fatal("one history for each tab")
	}

	if store.peek(&ResultsTable{}) != nil || store.peek(a) != ha || store.tabs() != 2 {
		t.Fatal("peek does not make one")
	}

	store.history(a, resultdiff.Limits{PerTab: 7, Bytes: 1 << 20})

	snap, _ := resultdiff.NewSnapshot("", records(row("a")), nil, time.Time{})
	for i := 0; i < 9; i++ {
		_, _, _ = ha.Add(snap)
	}

	if ha.Len() != 7 {
		t.Fatalf("the limits that are set now are used: %d", ha.Len())
	}

	store.forget(a)

	if store.peek(a) != nil || store.tabs() != 1 {
		t.Fatal("a closed tab's snapshots are forgotten")
	}
}

func TestWrapNotes(t *testing.T) {
	if got := wrapNotes(nil, 80, 3); got != nil {
		t.Fatalf("no notes: %v", got)
	}

	got := wrapNotes([]string{"aaaa", "bbbb", "cccc"}, 80, 3)
	if len(got) != 1 || got[0] != "aaaa · bbbb · cccc" {
		t.Fatalf("one line: %q", got)
	}

	got = wrapNotes([]string{"aaaaaa", "bbbbbb", "cccccc"}, 14, 3)
	if len(got) != 3 || got[0] != "aaaaaa" || got[2] != "cccccc" {
		t.Fatalf("a line each: %q", got)
	}

	got = wrapNotes([]string{"aaaaaa", "bbbbbb", "cccccc", "dddddd"}, 8, 2)
	if len(got) != 2 || !strings.HasSuffix(got[1], "…") {
		t.Fatalf("what does not fit is said: %q", got)
	}

	for _, line := range wrapNotes([]string{strings.Repeat("w", 200)}, 20, 3) {
		if textWidth(line) > 20 {
			t.Fatalf("too wide: %q", line)
		}
	}
}
