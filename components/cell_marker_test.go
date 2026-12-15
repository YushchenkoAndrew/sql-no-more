package components

import (
	"testing"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

func TestCellParts(t *testing.T) {
	tests := []struct {
		name   string
		cell   string
		header bool
		text   string
		marker bool
	}{
		{"text", "hello", false, "hello", false},
		{"the word NULL is text", "NULL", false, "NULL", false},
		{"null marker", cellmark.Null, false, "", true},
		{"empty marker", cellmark.Empty, false, "", true},
		{"default marker", cellmark.Default, false, "", true},
		{"escaped marker is the text it was", "NULL&&", false, "NULL&", false},
		{"a header is a name, whatever it looks like", "NULL&", true, "NULL&", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, marker := cellParts(tt.cell, tt.header)
			if text != tt.text || marker != tt.marker {
				t.Errorf("cellParts(%q, %v) = (%q, %v), want (%q, %v)", tt.cell, tt.header, text, marker, tt.text, tt.marker)
			}
		})
	}
}

func TestMarkerLabelAndReference(t *testing.T) {
	for marker, label := range map[string]string{cellmark.Null: "NULL", cellmark.Empty: "EMPTY", cellmark.Default: "DEFAULT"} {
		if got := markerLabel(marker); got != label {
			t.Errorf("markerLabel(%q) = %q, want %q", marker, got, label)
		}
		if !isMarkerReference(marker) {
			t.Errorf("%q should be a marker reference", marker)
		}
	}
	for _, reference := range []any{nil, "NULL", "NULL&&", 5, ""} {
		if isMarkerReference(reference) {
			t.Errorf("%v should not be a marker reference", reference)
		}
	}
}

func TestCellValue(t *testing.T) {
	cell := func(text string, reference any) *tview.TableCell {
		return tview.NewTableCell(text).SetReference(reference)
	}

	tests := []struct {
		name string
		cell *tview.TableCell
		text string
		null bool
	}{
		{"text", cell("hello", nil), "hello", false},
		{"the word NULL is text", cell("NULL", nil), "NULL", false},
		{"NULL", cell("NULL", cellmark.Null), "", true},
		{"empty", cell("EMPTY", cellmark.Empty), "", false},
		{"default", cell("DEFAULT", cellmark.Default), "", false},
		{"text with a bracket is unescaped", cell("[red[]", nil), "[red]", false},
		{"no cell", nil, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, null := cellValue(tt.cell)
			if text != tt.text || null != tt.null {
				t.Errorf("cellValue = (%q, %v), want (%q, %v)", text, null, tt.text, tt.null)
			}
		})
	}
}
