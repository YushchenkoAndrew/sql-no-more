package components

import (
	"sort"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/keymap"
)

// helpGroupOrder is the order of the groups in the help; groups that are not
// listed follow it alphabetically.
var helpGroupOrder = []string{
	app.HomeGroup, app.TreeGroup, app.TableGroup, app.EditorGroup, app.GlobalGroup,
}

// helpGroupTitles are the names the groups are shown under.
var helpGroupTitles = map[string]string{
	app.GlobalGroup:       "Global",
	app.HomeGroup:         "Moving between panes",
	app.TreeGroup:         "Tree",
	app.TreeFilterGroup:   "Tree search",
	app.TableGroup:        "Results table",
	app.EditorGroup:       "SQL editor",
	app.ConnectionGroup:   "Connections",
	app.SidebarGroup:      "Sidebar",
	app.QueryPreviewGroup: "Query preview",
	app.QueryHistoryGroup: "Query history",
	app.TabbedMenuGroup:   "Tabs",
	app.JSONViewerGroup:   "JSON viewer",
	app.InspectorGroup:    "Inspector",
	app.PlanGroup:         "Plan",
	app.ParamsGroup:       "Query values",
	app.DiffGroup:         "Snapshot comparison",
	app.TxGroup:           "Transaction",
	app.ObjectsGroup:      "Object palette",
	app.GuardGroup:        "Write guard",
	app.PeekGroup:         "Foreign key peek",
	app.ProfileGroup:      "Column profile",
	app.YankGroup:         "After y (copy)",
}

type KeybindGroup struct {
	Group string
	Binds []keymap.Bind
}

type HelpModal struct {
	*tview.Flex
	Filter        *tview.InputField
	Table         *tview.Table
	Wrapper       *tview.Flex
	KeybindGroups []KeybindGroup
	LongestKey    string
}

func NewHelpModal() *HelpModal {
	modal := &HelpModal{
		Flex:    tview.NewFlex().SetDirection(tview.FlexRow),
		Filter:  tview.NewInputField(),
		Table:   tview.NewTable(),
		Wrapper: tview.NewFlex(),
	}

	groups := map[string][]keymap.Bind{app.GlobalGroup: app.Keymaps.Global}
	for group, binds := range app.Keymaps.Groups {
		groups[group] = binds
	}

	names := make([]string, 0, len(groups))
	for group := range groups {
		names = append(names, group)
	}
	sort.Slice(names, func(i, j int) bool {
		return helpGroupRank(names[i]) < helpGroupRank(names[j]) ||
			helpGroupRank(names[i]) == helpGroupRank(names[j]) && names[i] < names[j]
	})

	for _, group := range names {
		modal.KeybindGroups = append(modal.KeybindGroups, KeybindGroup{
			Group: group,
			Binds: groups[group],
		})
	}

	modal.Table.SetBorder(true)
	modal.Table.SetBorderColor(app.Styles.ActiveBorderColor)
	modal.Table.SetBorderPadding(1, 1, 3, 3)
	modal.Table.SetTitle(" Keybindings    / search    Esc close ")
	modal.Table.SetTitleAlign(tview.AlignLeft)
	modal.Table.SetTitleColor(app.Styles.ActiveBorderColor)
	modal.Table.SetSelectable(true, false)
	modal.Table.SetSelectedStyle(tcell.StyleDefault.Background(app.Styles.SecondaryTextColor).Foreground(tview.Styles.ContrastSecondaryTextColor))

	modal.Filter.SetLabel("Search keybinding: ")
	modal.Filter.SetFieldWidth(30)
	modal.Filter.SetFieldBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	modal.Filter.SetChangedFunc(func(text string) {
		modal.fillTable(text)
	})

	modal.Wrapper.SetDirection(tview.FlexRow)

	// The help takes most of the screen: there are a lot of keys to read.
	modal.AddItem(nil, 0, 1, false).
		AddItem(
			tview.NewFlex().SetDirection(tview.FlexColumn).
				AddItem(nil, 0, 1, false).
				AddItem(modal.Wrapper, 0, 12, true).
				AddItem(nil, 0, 1, false),
			0, 14, true).
		AddItem(nil, 0, 1, false)

	modal.Filter.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEscape {
			modal.showSearchBar(false)
		}
		if key == tcell.KeyEnter {
			app.App.SetFocus(modal.Table)
		}
	})

	modal.Table.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyRune && event.Rune() == '/' {
			modal.showSearchBar(true)
			return nil
		}

		command := app.Keymaps.Group(app.HomeGroup).Resolve(event)

		if command == commands.Quit || command == commands.HelpPopup || event.Key() == tcell.KeyEsc {
			modal.showSearchBar(false)
			mainPages.RemovePage(pageNameHelp)
		}
		return event
	})

	modal.showSearchBar(false)

	return modal

}

func (modal *HelpModal) showSearchBar(show bool) {
	modal.Wrapper.Clear()
	if show {
		modal.Wrapper.
			AddItem(modal.Table, 0, 1, false).
			AddItem(modal.Filter, 1, 0, true)
		app.App.SetFocus(modal.Filter)
	} else {
		modal.Filter.SetText("")
		modal.fillTable("")
		modal.Wrapper.
			AddItem(modal.Table, 0, 1, true)
		app.App.SetFocus(modal.Table)
	}
}

// helpGroupRank is the position of a group in the help.
func helpGroupRank(group string) int {
	for i, name := range helpGroupOrder {
		if name == group {
			return i
		}
	}

	return len(helpGroupOrder)
}

// helpRow is one line of the help: a command with all the keys that run it.
type helpRow struct {
	keys        []string
	description string
}

// helpRows merges the binds that do the same thing, such as Ctrl-L and Ctrl-K
// for the editor, into one row.
func helpRows(binds []keymap.Bind) []helpRow {
	var rows []helpRow

	for _, bind := range binds {
		merged := false
		for i := range rows {
			if rows[i].description == bind.Description {
				rows[i].keys = append(rows[i].keys, bind.Key.String())
				merged = true
				break
			}
		}

		if !merged {
			rows = append(rows, helpRow{keys: []string{bind.Key.String()}, description: bind.Description})
		}
	}

	return rows
}

func (modal *HelpModal) fillTable(filter string) {
	modal.Table.Clear()

	normalize := func(text string) string {
		return strings.ReplaceAll(strings.ToLower(text), " ", "")
	}
	wanted := normalize(filter)

	type section struct {
		title string
		rows  []helpRow
	}

	var sections []section
	longestKey := 0

	for _, group := range modal.KeybindGroups {
		var rows []helpRow
		for _, row := range helpRows(group.Binds) {
			keys := strings.Join(row.keys, "  ")
			if wanted != "" && !strings.Contains(normalize(row.description), wanted) && !strings.Contains(normalize(keys), wanted) {
				continue
			}

			longestKey = max(longestKey, len([]rune(strings.Join(row.keys, "  "))))
			rows = append(rows, row)
		}

		if len(rows) == 0 {
			continue
		}

		title := helpGroupTitles[group.Group]
		if title == "" {
			title = strings.ToUpper(group.Group[:1]) + group.Group[1:]
		}
		sections = append(sections, section{title: title, rows: rows})
	}

	keyStyle := tcell.StyleDefault.Foreground(app.Styles.SecondaryTextColor).Bold(true)

	for i, section := range sections {
		rowCount := modal.Table.GetRowCount()
		if i > 0 {
			modal.Table.SetCell(rowCount, 0, tview.NewTableCell("").SetSelectable(false))
			rowCount++
		}

		// A heading with a rule that runs across the whole width.
		modal.Table.SetCell(rowCount, 0, tview.NewTableCell(section.title).
			SetTextColor(app.Styles.ActiveBorderColor).
			SetAttributes(tcell.AttrBold).
			SetSelectable(rowCount == 0))
		modal.Table.SetCell(rowCount, 1, tview.NewTableCell(strings.Repeat("─", 200)).
			SetTextColor(app.Styles.InverseTextColor).
			SetExpansion(1).
			SetSelectable(false))
		modal.Table.SetCell(rowCount+1, 0, tview.NewTableCell("").SetSelectable(false))

		for j, row := range section.rows {
			keyText := strings.Join(row.keys, "  ")
			if pad := longestKey - len([]rune(keyText)); pad > 0 {
				keyText += strings.Repeat(" ", pad)
			}

			modal.Table.SetCell(rowCount+2+j, 0, tview.NewTableCell(keyText+"   ").SetStyle(keyStyle).SetAlign(tview.AlignLeft))
			modal.Table.SetCell(rowCount+2+j, 1, tview.NewTableCell(row.description).SetAlign(tview.AlignLeft).SetExpansion(1))
		}
	}

	modal.Table.ScrollToBeginning()
}
