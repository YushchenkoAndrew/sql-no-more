package vimedit

import "testing"

func TestToggleComment(t *testing.T) {
	t.Run("comments the current line", func(t *testing.T) {
		check(t, "SELECT 1\nFROM t", "<C-/>", "-- SELECT 1\nFROM t")
	})
	t.Run("uncomments it again", func(t *testing.T) {
		check(t, "-- SELECT 1\nFROM t", "<C-/>", "SELECT 1\nFROM t")
	})
	t.Run("twice is the identity", func(t *testing.T) {
		check(t, "  SELECT 1", "<C-/><C-/>", "  SELECT 1")
	})
	t.Run("keeps the indent in front of the marker", func(t *testing.T) {
		check(t, "  SELECT 1", "<C-/>", "  -- SELECT 1")
	})
	t.Run("removes a marker without a space", func(t *testing.T) {
		check(t, "--SELECT 1", "<C-/>", "SELECT 1")
	})
	t.Run("comments a visual line selection", func(t *testing.T) {
		e := check(t, "a\nb\nc", "Vj<C-/>", "-- a\n-- b\nc")
		wantMode(t, e, Normal)
		wantCursor(t, e, 0, 0)
	})
	t.Run("selection with a commented and a plain line comments both", func(t *testing.T) {
		check(t, "-- a\nb", "Vj<C-/>", "-- -- a\n-- b")
	})
	t.Run("selection of commented lines uncomments them", func(t *testing.T) {
		check(t, "-- a\n-- b\nc", "Vj<C-/>", "a\nb\nc")
	})
	t.Run("blank lines are left alone", func(t *testing.T) {
		check(t, "a\n\nb", "VG<C-/>", "-- a\n\n-- b")
	})
	t.Run("uses the smallest indent of the selection", func(t *testing.T) {
		check(t, "    a\n  b", "Vj<C-/>", "  --   a\n  -- b")
	})
	t.Run("one undo step", func(t *testing.T) {
		check(t, "a\nb", "Vj<C-/>u", "a\nb")
	})
	t.Run("works in Insert mode and keeps the cursor on the same text", func(t *testing.T) {
		e := newNormal("abc")
		press(t, e, "A")
		press(t, e, "<C-/>")
		if got := e.Text(); got != "-- abc" {
			t.Fatalf("text = %q", got)
		}
		wantMode(t, e, Insert)
		wantCursor(t, e, 0, 6)
		press(t, e, "d")
		if got := e.Text(); got != "-- abcd" {
			t.Fatalf("text after typing = %q", got)
		}
	})
	t.Run("dot repeats it", func(t *testing.T) {
		check(t, "a\nb", "<C-/>j.", "-- a\n-- b")
	})
}
