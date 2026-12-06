package components

import "github.com/rivo/tview"

func tviewEscape(text string) string   { return tview.Escape(text) }
func tviewUnescape(text string) string { return tview.Unescape(text) }
