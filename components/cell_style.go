package components

import (
	"sync"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

// How the cells of the results look, in one place.
//
// What a cell holds and how it is drawn are kept apart. The value is in the
// records of the table (and, for a cell that is NULL or empty, in the reference
// of the tview cell: cellmark.Null, cellmark.Empty); what is drawn is only the
// face of it. Copying, exporting, sorting and editing read the value, never the
// face (see cellText).
//
//	NULL          NULL   in italic, in the color of a null of the JSON viewer
//	empty string  ''     in italic, in a quieter color of the text
//	DEFAULT       DEFAULT (a cell that is being inserted) in italic
//	anything else its text. A text of spaces is drawn as the spaces it is, so
//	              it is blank, which is what tells it from the empty string.
//
// No color is made up here. NULL takes the color of the null of the JSON
// viewer, the empty string the color of the text, quieter; both are moved,
// when they have to be, by as little as it takes to have contrast against every
// background a row can have (plain, striped, the row of the cursor with and
// without the focus) and against the cell of the cursor.

// emptyLabel is how an empty string is drawn.
const emptyLabel = "''"

// cellFace is how a cell of the results is drawn.
type cellFace struct {
	// text is what is drawn.
	text string
	// value is the text that the cell holds, as it is (not escaped for tview).
	// It is empty for a cell that is NULL, empty or DEFAULT.
	value string
	// reference is what the tview cell carries for it: the marker, or "" for a
	// cell that has none.
	reference string
	// kind is what the cell holds.
	kind cellmark.Kind
}

// faceOf says how a cell of the records is drawn. The header holds the names
// of the columns, which are text whatever they look like. An empty string is a
// cell with an empty text (the editor) or the marker of an empty value (a page of
// a table); both are drawn the same way.
func faceOf(cell string, header bool) cellFace {
	if header {
		return cellFace{text: cell, value: cell}
	}

	text, kind := cellmark.Decode(cell)

	switch {
	case kind == cellmark.IsNull:
		return cellFace{text: markerLabel(cellmark.Null), reference: cellmark.Null, kind: kind}
	case kind == cellmark.IsDefault:
		return cellFace{text: markerLabel(cellmark.Default), reference: cellmark.Default, kind: kind}
	case kind == cellmark.IsEmpty || text == "":
		return cellFace{text: emptyLabel, reference: cellmark.Empty, kind: cellmark.IsEmpty}
	}

	return cellFace{text: escapeText(text), value: text, kind: cellmark.Value}
}

// kindOfReference is what the reference of a cell says it holds.
func kindOfReference(reference any) cellmark.Kind {
	marker, ok := reference.(string)
	if !ok {
		return cellmark.Value
	}

	switch marker {
	case cellmark.Null:
		return cellmark.IsNull
	case cellmark.Empty:
		return cellmark.IsEmpty
	case cellmark.Default:
		return cellmark.IsDefault
	}

	return cellmark.Value
}

// cellText is the value that a cell holds, as text: the empty string for a cell
// that is empty (its face is only a mark), and the text itself for any other.
// A cell that is NULL has no text; its face, NULL, is what is returned.
// Cell text is stored tview-escaped, so that a value like "[red]" or `["x"]` is
// not read as a style or a region; this undoes the escape.
func cellText(cell *tview.TableCell) string {
	if cell.GetReference() == cellmark.Empty {
		return ""
	}

	return unescapeText(cell.Text)
}

// cellFaceText is the text that is drawn in a cell: for an empty string, the
// mark.
func cellFaceText(cell *tview.TableCell) string {
	return unescapeText(cell.Text)
}

// rowBackgrounds are the backgrounds that the text of a row can be drawn on.
func rowBackgrounds() []tcell.Color {
	backgrounds := []tcell.Color{
		tableBaseColor(),
		currentRowColor(true),
		currentRowColor(false),
	}

	if stripesShown() {
		backgrounds = append(backgrounds, stripeColor())
	}

	return backgrounds
}

// tableBaseColor is the background of the results, or the color that stands for
// it when the theme is transparent.
func tableBaseColor() tcell.Color {
	base := app.Styles.PrimitiveBackgroundColor
	if base.Hex() < 0 {
		base = app.Styles.ContrastBackgroundColor
	}

	if base.Hex() < 0 {
		base = tcell.NewRGBColor(0x1e, 0x1e, 0x2e)
	}

	return base
}

// semanticColor is the color of the text of a cell that is NULL or empty, on
// the rows. Anything else has the color of the text.
func semanticColor(kind cellmark.Kind) tcell.Color {
	key := semanticKey{kind: kind, primary: tview.Styles.PrimaryTextColor, null: app.Styles.JSONNullColor, inverse: app.Styles.InverseTextColor}
	key.count = copy(key.backgrounds[:], rowBackgrounds())

	semanticMemo.Lock()
	color, found := semanticMemo.colors[key]
	semanticMemo.Unlock()

	if found {
		return color
	}

	color = computeSemanticColor(kind)

	semanticMemo.Lock()
	if len(semanticMemo.colors) >= 64 { // a theme is changed a few times in a session
		clear(semanticMemo.colors)
	}

	semanticMemo.colors[key] = color
	semanticMemo.Unlock()

	return color
}

// semanticKey is everything that the color of NULL and of the empty string is
// made from: the same inputs give the same color, so it is worked out once. It is
// not cheap (it measures contrast against every background, a power for every
// channel), and a result of NULLs asked it for every one of its cells: 40 µs each,
// 11 s for 10,000 rows of 30.
type semanticKey struct {
	kind                   cellmark.Kind
	primary, null, inverse tcell.Color
	backgrounds            [4]tcell.Color
	count                  int
}

// selectedKey is the same for the cell of the cursor: its color is moved until it
// reads on the background of the cursor.
type selectedKey struct{ semantic, foreground, background tcell.Color }

var semanticMemo = struct {
	sync.Mutex
	colors   map[semanticKey]tcell.Color
	selected map[selectedKey]tcell.Color
}{colors: map[semanticKey]tcell.Color{}, selected: map[selectedKey]tcell.Color{}}

func computeSemanticColor(kind cellmark.Kind) tcell.Color {
	primary := tview.Styles.PrimaryTextColor

	var color tcell.Color

	switch kind {
	case cellmark.IsNull:
		// The color of the null of the JSON viewer, with part of its strength taken
		// off toward the table: the same word, the same hue, and it does not stand
		// out from the values around it.
		color = app.Styles.JSONNullColor
		if color.Hex() < 0 {
			color = app.Styles.InverseTextColor
		}

		color = app.BlendColors(color, tableBaseColor(), nullMuting)

		// and never louder than the text of the table itself.
		ceiling := app.ContrastRatio(primary, tableBaseColor())
		color = app.LimitContrast(color, tableBaseColor(), max(ceiling, app.MutedTextContrast), tableBaseColor())
	case cellmark.IsEmpty:
		// The text, quieter: it is a mark, not a value.
		color = app.BlendColors(primary, tableBaseColor(), 0.4)
	default:
		color = app.Styles.InverseTextColor
	}

	return app.ReadableOn(color, primary, app.MutedTextContrast, rowBackgrounds()...)
}

// nullMuting is the share of the table's own color that is mixed into the color
// of NULL (0 is the color of the JSON viewer, 1 is the table). 0.45 is the
// quietest that keeps it readable on the themes that were looked at.
const nullMuting = 0.45

// semanticStyle is the style of the face of a cell that is NULL, empty or
// DEFAULT, on a row that is not the cell of the cursor.
func semanticStyle(kind cellmark.Kind) tcell.Style {
	return tcell.StyleDefault.Foreground(semanticColor(kind)).Italic(true)
}

// selectionColors are the colors of the cell of the cursor: the table is
// either in use or quiet (it does not have the focus).
func selectionColors(quiet bool) (foreground, background tcell.Color) {
	if quiet {
		return tview.Styles.PrimaryTextColor, app.Styles.GraphicsColor
	}

	return tview.Styles.ContrastSecondaryTextColor, app.Styles.SecondaryTextColor
}

// tableSelectedStyle is the style of the cell of the cursor.
func tableSelectedStyle(quiet bool) tcell.Style {
	foreground, background := selectionColors(quiet)

	return tcell.StyleDefault.Background(background).Foreground(foreground)
}

// selectedSemanticStyle is the style of the cell of the cursor when it is NULL
// or empty. tview paints the cell of the cursor with the style of the table and
// nothing of the cell, so without this a NULL under the cursor would lose its
// italic and its color and look like the text NULL. The background is the one
// of the cursor, the color keeps its own meaning and is moved until it can be
// read on it.
func selectedSemanticStyle(kind cellmark.Kind, quiet bool) tcell.Style {
	foreground, background := selectionColors(quiet)

	key := selectedKey{semantic: semanticColor(kind), foreground: foreground, background: background}

	semanticMemo.Lock()
	color, found := semanticMemo.selected[key]
	semanticMemo.Unlock()

	if !found {
		color = app.ReadableOn(key.semantic, foreground, app.MinTextContrast, background)

		semanticMemo.Lock()
		if len(semanticMemo.selected) >= 64 {
			clear(semanticMemo.selected)
		}

		semanticMemo.selected[key] = color
		semanticMemo.Unlock()
	}

	return tcell.StyleDefault.Background(background).Foreground(color).Italic(true)
}

// styleCell gives a cell the style of the face it has: the style of its kind,
// and for the cell of the cursor the style that goes with it. A cell with
// another kind is left as it is.
func styleCell(cell *tview.TableCell, kind cellmark.Kind, quiet bool) {
	switch kind {
	case cellmark.IsNull, cellmark.IsEmpty, cellmark.IsDefault:
		cell.SetStyle(semanticStyle(kind))
		cell.SetSelectedStyle(selectedSemanticStyle(kind, quiet))
	}
}
