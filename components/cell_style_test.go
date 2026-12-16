package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

// withTheme makes the preset the active theme for the test and gives the old
// one back after it.
func withTheme(t *testing.T, preset string, transparent bool) {
	t.Helper()

	oldStyles, oldTview, oldTransparent := app.Styles, tview.Styles, app.TransparentTheme

	t.Cleanup(func() { app.Styles, tview.Styles, app.TransparentTheme = oldStyles, oldTview, oldTransparent })

	if err := app.ApplyTheme(app.ThemeConfig{Preset: preset, Transparent: transparent}); err != nil {
		t.Fatalf("theme %s: %v", preset, err)
	}
}

func TestFaceOfTellsEmptyFromNullFromBlank(t *testing.T) {
	cases := []struct {
		name      string
		cell      string
		wantDrawn string
		wantValue string
		wantRef   string
	}{
		{"empty string of the editor", "", "''", "", cellmark.Empty},
		{"empty string of a page", "EMPTY&", "''", "", cellmark.Empty},
		{"NULL", "NULL&", "NULL", "", cellmark.Null},
		{"DEFAULT", "DEFAULT&", "DEFAULT", "", cellmark.Default},
		{"the text NULL is a value", "NULL", "NULL", "NULL", ""},
		{"the text ''", "''", "''", "''", ""},
		{"one space", " ", " ", " ", ""},
		{"spaces and a tab", "  \t ", "  \t ", "  \t ", ""},
		{"ordinary text", "Alice", "Alice", "Alice", ""},
	}

	for _, tc := range cases {
		face := faceOf(tc.cell, false)

		if face.text != tc.wantDrawn || face.value != tc.wantValue || face.reference != tc.wantRef {
			t.Errorf("%s: face = %+v, want drawn %q value %q reference %q", tc.name, face, tc.wantDrawn, tc.wantValue, tc.wantRef)
		}
	}

	if face := faceOf("", true); face.reference != "" || face.text != "" {
		t.Errorf("a header that is empty is text, not a mark: %+v", face)
	}
}

func TestAnEmptyStringIsNeverNull(t *testing.T) {
	empty, null := faceOf("", false), faceOf("NULL&", false)

	if empty.kind == cellmark.IsNull || empty.reference == cellmark.Null || empty.text == null.text {
		t.Fatalf("the empty string looks like NULL: %+v / %+v", empty, null)
	}

	if semanticStyle(cellmark.IsEmpty) == semanticStyle(cellmark.IsNull) {
		t.Fatal("NULL and the empty string have the same style")
	}
}

func resultsWith(rows [][]string) *ResultsTable {
	table := newInfoTable()
	table.addRowsFrom(rows, 0)

	return table
}

func TestTheValueOfTheCellIsNotTheMarkOfTheEmptyString(t *testing.T) {
	table := resultsWith([][]string{
		{"id", "name"},
		{"1", ""},
		{"2", "EMPTY&"},
		{"3", "NULL&"},
		{"4", "   "},
		{"5", "[red]x"},
	})

	if got := table.GetCell(1, 1).Text; got != "''" {
		t.Errorf("the empty string is drawn as %q", got)
	}

	if got := table.GetCell(3, 1).Text; got != "NULL" {
		t.Errorf("NULL is drawn as %q", got)
	}

	if got := table.GetCell(4, 1).Text; got != "   " {
		t.Errorf("blank text is drawn as %q, it is blank", got)
	}

	for row, want := range map[int]string{1: "", 2: "", 3: "NULL", 4: "   ", 5: "[red]x"} {
		if got := cellText(table.GetCell(row, 1)); got != want {
			t.Errorf("row %d: value = %q, want %q", row, got, want)
		}

		if got := table.getRawCellValue(row, 1); got != want {
			t.Errorf("row %d: raw value = %q, want %q", row, got, want)
		}
	}

	if kind := kindOfReference(table.GetCell(3, 1).GetReference()); kind != cellmark.IsNull {
		t.Errorf("NULL is %v", kind)
	}

	if kind := kindOfReference(table.GetCell(1, 1).GetReference()); kind != cellmark.IsEmpty {
		t.Errorf("empty is %v", kind)
	}

	if table.GetCell(4, 1).GetReference() != nil {
		t.Error("blank text is marked as something else than text")
	}
}

func TestCopyAndExportReadTheValueNotTheMark(t *testing.T) {
	table := resultsWith([][]string{
		{"id", "name", "note"},
		{"1", "", "a"},
		{"2", "NULL&", "  "},
	})
	table.state.tableName = "people"
	table.Menu = NewResultsTableMenu()

	text, err := table.formatCopyRows(1, "Text")
	if err != nil || text != "1\t\ta" {
		t.Errorf("row as text = %q, %v: the empty string must be copied as nothing", text, err)
	}

	csv, err := table.formatCopyRows(1, "CSV")
	if err != nil || csv != "id,name,note\n1,,a\n" {
		t.Errorf("CSV = %q, %v", csv, err)
	}

	if strings.Contains(csv, "''") {
		t.Errorf("the mark of the empty string reached the CSV: %q", csv)
	}

	table.toggleRowMark(2)

	text, err = table.formatCopyRows(2, "Text")
	if err != nil || text != "2\tNULL\t  " {
		t.Errorf("NULL and blank row as text = %q, %v", text, err)
	}
}

func TestCellsOfNullAndEmptyHaveTheirOwnStyleAlsoWhenSelected(t *testing.T) {
	table := resultsWith([][]string{{"a", "b", "c"}, {"x", "", "NULL&"}})

	plain, empty, null := table.GetCell(1, 0), table.GetCell(1, 1), table.GetCell(1, 2)

	if _, _, attrs := plain.Style.Decompose(); attrs&tcell.AttrItalic != 0 || plain.SelectedStyle != tcell.StyleDefault {
		t.Error("an ordinary value got the style of a mark")
	}

	for name, cell := range map[string]*tview.TableCell{"empty": empty, "NULL": null} {
		_, _, attrs := cell.Style.Decompose()
		if attrs&tcell.AttrItalic == 0 {
			t.Errorf("%s is not italic", name)
		}

		fg, bg, selAttrs := cell.SelectedStyle.Decompose()
		if selAttrs&tcell.AttrItalic == 0 {
			t.Errorf("%s is not italic under the cursor", name)
		}

		_, selectionBg := selectionColors(false)
		if bg != selectionBg {
			t.Errorf("%s under the cursor has the background %v, want the one of the cursor %v", name, bg, selectionBg)
		}

		if fg == bg {
			t.Errorf("%s is not readable under the cursor", name)
		}
	}
}

func TestSemanticColorsAreReadableOnEveryRowOfEveryTheme(t *testing.T) {
	for _, name := range app.ThemePresetNames() {
		for _, transparent := range []bool{false, true} {
			withTheme(t, name, transparent)

			for _, kind := range []cellmark.Kind{cellmark.IsNull, cellmark.IsEmpty, cellmark.IsDefault} {
				color := semanticColor(kind)

				// With a transparent theme the rows are tinted from a color that
				// stands for the terminal, and the tint of the row of the cursor
				// can sit in the middle of the scale, where no one color has
				// the full contrast on it and on the plain rows too. The best one
				// is given then. On the rows the marks are meant to be quiet, so they
				// are asked for the contrast of muted text.
				need := app.MutedTextContrast - 0.01
				if transparent {
					need = 3.0
				}

				for _, background := range rowBackgrounds() {
					if ratio := app.ContrastRatio(color, background); ratio < need {
						t.Errorf("theme %s (transparent %v), kind %v: contrast %.2f on %v", name, transparent, kind, ratio, background)
					}
				}

				for _, quiet := range []bool{false, true} {
					fg, bg, attrs := selectedSemanticStyle(kind, quiet).Decompose()

					if ratio := app.ContrastRatio(fg, bg); ratio < app.MinTextContrast-0.01 {
						t.Errorf("theme %s (transparent %v), kind %v, quiet %v: contrast %.2f under the cursor", name, transparent, kind, quiet, ratio)
					}

					if attrs&tcell.AttrItalic == 0 {
						t.Errorf("theme %s, kind %v: not italic under the cursor", name, kind)
					}
				}
			}
		}
	}
}

func TestNullAndEmptyAreToldApartOnEveryTheme(t *testing.T) {
	for _, name := range app.ThemePresetNames() {
		withTheme(t, name, false)

		// They are two words that look different; the colors are not asked to
		// differ, but a theme where they are equal must still tell them by the
		// word.
		if faceOf("", false).text == faceOf("NULL&", false).text {
			t.Fatalf("theme %s: the same text", name)
		}
	}
}

func TestTheCursorCellFollowsTheFocusOfTheTable(t *testing.T) {
	withTheme(t, app.DefaultThemePreset, false)

	table := resultsWith([][]string{{"a", "b"}, {"", "NULL&"}})

	table.state.selectionQuiet = false
	table.UpdateRowsColor(app.Styles.ActiveBorderColor, tview.Styles.PrimaryTextColor)

	_, focusedBg, _ := table.GetCell(1, 1).SelectedStyle.Decompose()

	table.state.selectionQuiet = true
	table.UpdateRowsColor(app.Styles.ActiveBorderColor, tview.Styles.PrimaryTextColor)

	_, quietBg, _ := table.GetCell(1, 1).SelectedStyle.Decompose()
	_, wantQuiet := selectionColors(true)
	_, wantFocused := selectionColors(false)

	if focusedBg != wantFocused || quietBg != wantQuiet || focusedBg == quietBg {
		t.Errorf("cursor background: focused %v (want %v), quiet %v (want %v)", focusedBg, wantFocused, quietBg, wantQuiet)
	}

	if table.GetCell(1, 0).GetReference() != cellmark.Empty || table.GetCell(1, 1).GetReference() != cellmark.Null {
		t.Error("the colors changed what the cells are")
	}
}

func TestTheMarkOfAnEmptyStringIsNotSearched(t *testing.T) {
	table := resultsWith([][]string{{"a"}, {""}, {"x"}})

	if cellText(table.GetCell(1, 0)) != "" {
		t.Fatal("the text of an empty cell is not empty")
	}

	// What the highlight reads is the value of the cell: nothing, so the quote
	// marks of the mark can not be lit by a search for a quote.
	if strings.Contains(cellText(table.GetCell(1, 0)), "'") {
		t.Fatal("the mark is searchable")
	}
}

func TestNullIsQuieterThanItWasAndNotLouderThanTheTextOnEveryTheme(t *testing.T) {
	// worst is the contrast on the row where the color reads least: a color has
	// to read there, so that is the strength it has to have.
	worst := func(color tcell.Color) float64 {
		least := 1000.0

		for _, background := range rowBackgrounds() {
			if background.Hex() >= 0 {
				least = min(least, app.ContrastRatio(color, background))
			}
		}

		return least
	}

	for _, name := range app.ThemePresetNames() {
		withTheme(t, name, false)

		if tableBaseColor().Hex() < 0 {
			continue
		}

		null := semanticColor(cellmark.IsNull)
		loud := app.ReadableOn(app.Styles.JSONNullColor, tview.Styles.PrimaryTextColor, app.MinTextContrast, rowBackgrounds()...)

		if got, was := worst(null), worst(loud); got > was+0.01 {
			t.Errorf("theme %s: NULL reads %.2f at its least, and did %.2f", name, got, was)
		}

		if tview.Styles.PrimaryTextColor.Hex() >= 0 {
			if got, text := worst(null), worst(tview.Styles.PrimaryTextColor); got > max(text, app.MutedTextContrast)+0.05 {
				t.Errorf("theme %s: NULL (%.2f) is louder than the text (%.2f)", name, got, text)
			}
		}
	}
}
