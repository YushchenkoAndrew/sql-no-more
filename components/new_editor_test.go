package components

import (
	"slices"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/models"
)

// editorHome is a home page with a tree (shop > users, a table) and no tabs.
func editorHome(t *testing.T) *Home {
	t.Helper()

	// The home page puts some of its pages on the main one.
	previous := mainPages
	mainPages = tview.NewPages()

	t.Cleanup(func() { mainPages = previous })

	driver := &sessionDriver{refreshCallDriver: newRefreshCallDriver()}
	home := NewHomePage(models.Connection{Name: "editor-keys", URL: "postgres://u@h/shop"}, driver)

	root := home.Tree.GetRoot()
	root.ClearChildren()

	db := tview.NewTreeNode("shop").SetReference("shop")
	table := tview.NewTreeNode("users").SetReference("shop.public.tables.users")
	db.AddChild(table)
	root.AddChild(db)
	db.SetExpanded(true)

	home.Tree.SetCurrentNode(table)

	// The tree reads the databases from the driver the first time it has the focus.
	home.Tree.SetFocusFunc(nil)

	return home
}

func ctrl(key tcell.Key) *tcell.EventKey { return tcell.NewEventKey(key, 0, tcell.ModCtrl) }

// press sends a key to the home page, as the application does, on its event loop.
func press(t *testing.T, home *Home, event *tcell.EventKey) *tcell.EventKey {
	t.Helper()

	var result *tcell.EventKey

	onLoop(t, home, func() { result = home.homeInputCapture(event) })

	return result
}

// inTree puts the keyboard in the tree, as Ctrl-H does.
func inTree(t *testing.T, home *Home) {
	t.Helper()

	onLoop(t, home, home.focusLeftWrapper)
}

// onResults puts the keyboard on the results of the tab in front, not in its editor.
func onResults(t *testing.T, home *Home) {
	t.Helper()

	onLoop(t, home, func() {
		home.FocusedWrapper = focusedWrapperRight
		app.App.SetFocus(home.TabbedPane.GetCurrentTab().Content.(*ResultsTable).Table)
	})
}

func editorTexts(home *Home) []string {
	var texts []string

	for tab := home.TabbedPane.state.FirstTab; tab != nil; tab = tab.NextTab {
		if table, ok := tab.Content.(*ResultsTable); ok && table.Editor != nil {
			texts = append(texts, table.Editor.GetText())
		}
	}

	return texts
}

func currentEditor(home *Home) *SQLEditor {
	if tab := home.TabbedPane.GetCurrentTab(); tab != nil {
		if table, ok := tab.Content.(*ResultsTable); ok {
			return table.Editor
		}
	}

	return nil
}

func TestCtrlLInTheTreeOpensAnotherEditorEveryTime(t *testing.T) {
	home := editorHome(t)
	inTree(t, home)

	// The cursor is on a table: the editor starts with a SELECT of it.
	press(t, home, ctrl(tcell.KeyCtrlL))

	if home.TabbedPane.GetLength() != 1 {
		t.Fatalf("%d tabs after the first Ctrl-L", home.TabbedPane.GetLength())
	}

	first := currentEditor(home)
	first.SetText("select 'my own work'", true)

	// Back in the tree (Ctrl-H): the next press makes another editor and leaves this one.
	for range 2 {
		inTree(t, home)
		press(t, home, ctrl(tcell.KeyCtrlL))
	}

	if home.TabbedPane.GetLength() != 3 {
		t.Fatalf("%d tabs after three presses, want 3", home.TabbedPane.GetLength())
	}

	if first.GetText() != "select 'my own work'" {
		t.Errorf("the first editor was changed: %q", first.GetText())
	}

	texts := editorTexts(home)
	if texts[0] != "select 'my own work'" || texts[1] != `SELECT * FROM "public"."users";` || texts[2] != `SELECT * FROM "public"."users";` {
		t.Errorf("texts: %q", texts)
	}

	// Every editor is its own: no two share a buffer, a table or a name.
	seen := map[*SQLEditor]bool{}
	names := []string{}

	for tab := home.TabbedPane.state.FirstTab; tab != nil; tab = tab.NextTab {
		editor := tab.Content.(*ResultsTable).Editor
		if seen[editor] {
			t.Error("two tabs share an editor")
		}

		seen[editor] = true

		names = append(names, tab.Name)
	}

	slices.Sort(names)

	if len(slices.Compact(names)) != 3 {
		t.Errorf("tab names are not distinct: %v", names)
	}

	// The new editor is in front and has the focus; the others are not.
	if home.TabbedPane.GetCurrentTab().Content.(*ResultsTable).Editor == first {
		t.Error("the editor in front is the first one")
	}

	if home.FocusedWrapper != focusedWrapperRight {
		t.Error("the focus did not go to the tabs")
	}
}

func TestCtrlLInTheTreeOnANodeThatIsNotATableOpensAnEmptyEditor(t *testing.T) {
	home := editorHome(t)

	home.Tree.SetCurrentNode(home.Tree.GetRoot().GetChildren()[0])

	for range 2 {
		inTree(t, home)
		press(t, home, ctrl(tcell.KeyCtrlL))
	}

	if texts := editorTexts(home); len(texts) != 2 || texts[0] != "" || texts[1] != "" {
		t.Errorf("texts on a database node: %q", texts)
	}
}

func TestCtrlLInTheTreeDoesNotJustFocusAnEditorThatIsOpen(t *testing.T) {
	home := editorHome(t)

	press(t, home, ctrl(tcell.KeyCtrlE))

	existing := currentEditor(home)
	existing.SetText("keep me", true)

	inTree(t, home)

	press(t, home, ctrl(tcell.KeyCtrlL))

	if home.TabbedPane.GetLength() != 2 {
		t.Fatalf("%d tabs, want 2: Ctrl-L only focused the editor that was open", home.TabbedPane.GetLength())
	}

	if existing.GetText() != "keep me" || currentEditor(home) == existing {
		t.Error("the editor that was open was reused")
	}
}

func TestCtrlLOutsideTheTreeAndCtrlKGoBackToTheEditorInUse(t *testing.T) {
	home := editorHome(t)

	press(t, home, ctrl(tcell.KeyCtrlE))

	existing := currentEditor(home)
	tabs := home.TabbedPane.GetLength()

	// Ctrl-L with the results in focus: back to the editor, nothing new.
	onResults(t, home)
	press(t, home, ctrl(tcell.KeyCtrlL))

	// Ctrl-K from the tree: the same.
	inTree(t, home)
	press(t, home, ctrl(tcell.KeyCtrlK))

	if home.TabbedPane.GetLength() != tabs || currentEditor(home) != existing {
		t.Errorf("%d tabs, want %d: a new editor was made", home.TabbedPane.GetLength(), tabs)
	}

	if home.FocusedWrapper != focusedWrapperRight {
		t.Error("the focus did not go to the editor")
	}
}

func TestCtrlTOpensANewEditorTabFromTheTabsAndFromTheTree(t *testing.T) {
	for name, side := range map[string]string{"tabs": focusedWrapperRight, "tree": focusedWrapperLeft} {
		t.Run(name, func(t *testing.T) {
			home := editorHome(t)

			press(t, home, ctrl(tcell.KeyCtrlE))

			existing := currentEditor(home)
			existing.SetText("select 1", true)

			if side == focusedWrapperLeft {
				inTree(t, home)
			} else {
				onResults(t, home)
			}

			if got := press(t, home, ctrl(tcell.KeyCtrlT)); got != nil {
				t.Error("Ctrl-T was not taken")
			}

			if home.TabbedPane.GetLength() != 2 {
				t.Fatalf("%d tabs, want 2", home.TabbedPane.GetLength())
			}

			// The new tab is the one in front and its editor is a different one.
			fresh := currentEditor(home)
			if fresh == nil || fresh == existing {
				t.Fatal("the new tab does not have an editor of its own")
			}

			if existing.GetText() != "select 1" {
				t.Errorf("the editor that was open was changed: %q", existing.GetText())
			}

			// The tab that is in front and the page that is shown are the same.
			pageName, _ := home.TabbedPane.Pages.GetFrontPage()
			if current := home.TabbedPane.GetCurrentTab(); current == nil || pageName != current.Reference {
				t.Errorf("the page %q is in front but the current tab is %v", pageName, current)
			}

			if home.FocusedWrapper != focusedWrapperRight {
				t.Error("the focus did not go to the new editor")
			}
		})
	}
}

func TestCtrlTMakesAnEditorWhenNoTabIsOpen(t *testing.T) {
	home := editorHome(t)

	press(t, home, ctrl(tcell.KeyCtrlT))
	press(t, home, ctrl(tcell.KeyCtrlT))
	press(t, home, ctrl(tcell.KeyCtrlT))

	if texts := editorTexts(home); len(texts) != 3 {
		t.Errorf("%d editors after three presses", len(texts))
	}
}

func TestCtrlTIsATextKeyOfNoWidgetAndIsAllowedWhileTyping(t *testing.T) {
	// The editor takes its keys before the home page does; Ctrl-T is not one of
	// them, so it must go through while typing, as Ctrl-E does.
	if !homeAllowsWhileTyping(focusEditor, commands.NewEditor, ctrl(tcell.KeyCtrlT)) {
		t.Error("Ctrl-T does not work while typing in the editor")
	}
}

func TestTheKeysAreInTheKeymapAndHelp(t *testing.T) {
	if got := app.Keymaps.Group(app.HomeGroup).Resolve(ctrl(tcell.KeyCtrlT)); got != commands.NewEditor {
		t.Errorf("Ctrl-T is %v in the home group", got)
	}

	if got := app.Keymaps.Group(app.TreeGroup).Resolve(ctrl(tcell.KeyCtrlL)); got != commands.NewEditor {
		t.Errorf("Ctrl-L is %v in the tree group", got)
	}

	if got := app.Keymaps.Resolve(tcell.NewEventKey(tcell.KeyF9, 0, tcell.ModNone)); got.String() != "ThemePicker" {
		t.Errorf("F9 is %v, want the theme picker", got)
	}
}
