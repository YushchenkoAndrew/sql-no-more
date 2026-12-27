package components

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/history"
	"github.com/jorgerojas26/lazysql/internal/telemetry"
	"github.com/jorgerojas26/lazysql/models"
)

type Home struct {
	*tview.Flex
	Tree                 *Tree
	TabbedPane           *TabbedPane
	LeftWrapper          *tview.Flex
	RightWrapper         *tview.Flex
	MainContent          *tview.Flex
	leftWrapperVisible   bool
	sideways             wheelAccel
	vertical             wheelAccel
	rowGlide, charGlide  glide
	treePinned           bool
	droppingClick        bool // see strayTap
	treeWidth            int
	HelpStatus           HelpStatus
	HelpModal            *HelpModal
	QueryHistoryModal    *QueryHistoryModal
	DBDriver             drivers.Driver
	FocusedWrapper       string
	ListOfDBChanges      []models.DBDMLChange
	ConnectionIdentifier string
	ConnectionURL        string
	ReadOnly             bool
	// connInfo is what the bar at the bottom says of the connection, and
	// connMonitor follows whether the link works. Neither holds a password.
	connInfo        connectionInfo
	connMonitor     *connMonitor
	metadataCache   *metadataCache
	metadataCacheMu sync.Mutex
	schemaLoader    *schemaLoader
	// lastEditor is the editor tab that was in use last, the one Ctrl-K and
	// Ctrl-L go back to from a table.
	lastEditor *Tab
	// zoomed is true while one window fills the screen (Ctrl-Z); zoomedTab is
	// the editor tab that was split in two for it.
	zoomed bool
	// trail is the places the foreign key jumps went through (see jump_trail.go).
	trail   *jumpTrail
	trailMu sync.Mutex
	// plans remembers the plans that were shown, to set the next one of a query
	// against the one before.
	plans planMemory

	// snapshots are the snapshots of results that were kept, for each tab.
	snapshots snapshotStore

	// keeper is what is kept of the session of the connection (restore_session).
	keeper sessionKeeper

	// objectUse is what is kept of the tables and views that were opened, for the
	// object palette (see object_open.go).
	objectUse objectUse

	// guard is how the connection is protected from a statement that changes
	// something, and the tag it is marked with (see write_guard_table.go).
	guard writeGuardSettings
	// guardAsk puts a question to the person; nil is the question on the screen
	// (showGuardView). It is a seam for tests.
	guardAsk func(src guardSource)
	// peekOpened is told of the window of a foreign key peek when it opens. It is
	// a seam for tests.
	peekOpened func(view *ForeignKeyPeekView)

	// profileOpened is told of the window of a column profile when it opens (a test seam).
	profileOpened func(view *ColumnProfileView)

	// keepPreviousResults decides whether a new query keeps the result it replaces
	// (a test seam; without it the option snapshot_previous_results decides).
	keepPreviousResults func() bool

	// typedValues are the values typed for the parameters of the queries run in
	// this session, to start from when one is run again.
	typedValues paramMemory
	// zoomedLeft is true when the zoomed window is the tree.
	zoomedLeft bool
	zoomedTab  *Tab
}

func NewHomePage(connection models.Connection, dbdriver drivers.Driver) *Home {
	metadataCache := newMetadataCache()
	schemaLoader := newSchemaLoader(dbdriver, metadataCache)
	tree := NewTree(connection.DBName, dbdriver, connection.Schemas)
	tree.schemaLoader = schemaLoader
	leftWrapper := tview.NewFlex()
	rightWrapper := tview.NewFlex()

	maincontent := tview.NewFlex()

	connectionIdentifier := connection.Name
	if connectionIdentifier == "" {
		parsedURL, err := url.Parse(connection.URL)
		if err == nil {
			connectionIdentifier = history.SanitizeFilename(parsedURL.Host + strings.ReplaceAll(parsedURL.Path, "/", "_"))
		} else {
			connectionIdentifier = "unnamed_or_invalid_url_connection"
		}
	}

	home := &Home{
		Flex:               tview.NewFlex().SetDirection(tview.FlexRow),
		Tree:               tree,
		LeftWrapper:        leftWrapper,
		RightWrapper:       rightWrapper,
		MainContent:        maincontent,
		leftWrapperVisible: true,
		treePinned:         true,
		treeWidth:          app.App.Config().TreeWidth,
		HelpStatus:         NewHelpStatus(),
		HelpModal:          NewHelpModal(),

		DBDriver:             dbdriver,
		ListOfDBChanges:      []models.DBDMLChange{},
		ConnectionIdentifier: connectionIdentifier,
		ConnectionURL:        connection.URL,
		ReadOnly:             connection.ReadOnly,
		connInfo:             newConnectionInfo(connection, dbdriver.GetProvider()),
		guard:                newWriteGuardSettings(connection, app.App.Config()),
		metadataCache:        metadataCache,
		schemaLoader:         schemaLoader,
	}

	tabbedPane := NewTabbedPane()

	home.TabbedPane = tabbedPane

	// A small request to the database, to find out whether it answers again once
	// a use of it has shown that it does not. A request on the pool of the
	// driver (and not TestConnection, which opens the connection anew and
	// replaces the one that is in use).
	home.connMonitor = newConnMonitor(func(ctx context.Context) error {
		_, err := home.DBDriver.GetDatabases(ctx)
		return err
	}, func() {
		// From another goroutine, and without waiting: the monitor may be told
		// about a result while the interface is the one that is busy.
		go app.App.QueueUpdateDraw(func() {})
	})

	tree.OnShowCreateTable = home.showCreateTable

	qhm := NewQueryHistoryModal(connectionIdentifier, func(selectedQuery string) {
		home.createOrFocusEditorTab()

		currentTab := home.TabbedPane.GetCurrentTab()
		if currentTab != nil {
			table := currentTab.Content.(*ResultsTable)
			table.Editor.SetText(selectedQuery, true)
		}
	})

	home.QueryHistoryModal = qhm

	go home.subscribeToTreeChanges()

	home.startSessionKeeper()

	leftWrapper.SetBorderColor(app.Styles.InverseTextColor)
	leftWrapper.AddItem(tree.Wrapper, 0, 1, true)

	if titles := guardTitles(connection.ReadOnly, home.guard.Env); titles.Left != "" {
		leftWrapper.SetTitle(titles.Left)
		leftWrapper.SetTitleColor(titles.LeftColor)
		leftWrapper.SetBorder(true)

		// Production is also written across the top of the main window, so that it
		// is seen wherever the focus is.
		if titles.Right != "" {
			rightWrapper.SetTitle(titles.Right)
			rightWrapper.SetTitleColor(titles.RightColor)
			rightWrapper.SetTitleAlign(tview.AlignRight)
		}
	}

	if home.guard.Note != "" {
		logger.Info(home.guard.Note, nil)
	}

	rightWrapper.SetBorderColor(app.Styles.InverseTextColor)
	rightWrapper.SetBorder(true)
	rightWrapper.SetDirection(tview.FlexColumnCSS)
	rightWrapper.SetInputCapture(home.rightWrapperInputCapture)
	rightWrapper.AddItem(tabbedPane.HeaderContainer, 1, 0, false)
	rightWrapper.AddItem(tabbedPane.Pages, 0, 1, false)

	maincontent.AddItem(leftWrapper, home.treeWidth, 1, false)
	maincontent.AddItem(rightWrapper, 0, 5, false)

	home.AddItem(maincontent, 0, 1, false)
	home.AddItem(newStatusRow(&home.HelpStatus, home.statusRight), 1, 0, false)
	home.SetMouseCapture(func(action tview.MouseAction, event *tcell.EventMouse) (tview.MouseAction, *tcell.EventMouse) {
		if event != nil && home.strayTap(action, event) {
			return tview.MouseConsumed, nil
		}

		if action == tview.MouseLeftDown && event != nil {
			x, y := event.Position()
			home.focusPaneAt(x, y)
		}

		if event != nil {
			x, y := event.Position()
			if name := scrollActionName(action); name != "" {
				app.LogMouse(name, x, y, int(event.Modifiers()))
			}

			if right, sideways := sidewaysScroll(action, event.Modifiers()); sideways {
				if home.scrollSideways(x, y, right) {
					return tview.MouseConsumed, nil
				}
			} else if action == tview.MouseScrollUp || action == tview.MouseScrollDown {
				if home.scrollRows(x, y, action == tview.MouseScrollDown) {
					// MouseConsumed, not the action: tview draws again only
					// when the event is reported as consumed.
					return tview.MouseConsumed, nil
				}
			}
		}

		return action, event
	})

	home.SetInputCapture(home.homeInputCapture)

	home.SetFocusFunc(func() {
		if home.FocusedWrapper == focusedWrapperLeft || home.FocusedWrapper == "" {
			home.focusLeftWrapper()
		} else {
			home.focusRightWrapper()
		}
	})

	homesByPage.Store(home.Flex, home)

	mainPages.AddPage(connection.URL, home, true, false)
	return home
}

func (home *Home) subscribeToTreeChanges() {
	ch := home.Tree.Subscribe()

	for stateChange := range ch {
		switch stateChange.Key {
		case eventTreeSelectedTable:
			databaseName := home.Tree.GetSelectedDatabase()
			tableName := stateChange.Value.(string)

			home.showTable(databaseName, tableName)
		case eventTreeIsFiltering:
			// Nothing to do: homeInputCapture asks the focused widget whether
			// text is being typed, so it never has to be switched off.
		case eventTreeSelectedFunction:
			home.createOrFocusEditorTab()
			currentTab := home.TabbedPane.GetCurrentTab()
			if currentTab != nil {
				table := currentTab.Content.(*ResultsTable)
				databaseName := home.Tree.GetSelectedDatabase()
				functionName := stateChange.Value.(string)
				functionDefinition, err := home.Tree.DBDriver.GetFunctionDefinition(app.App.Context(), databaseName, functionName)
				if err != nil {
					logger.Error(err.Error(), nil)
					continue
				}
				table.Editor.SetText(functionDefinition, false)
				App.ForceDraw()
			}
		case eventTreeSelectedProcedure:
			home.createOrFocusEditorTab()
			currentTab := home.TabbedPane.GetCurrentTab()
			if currentTab != nil {
				table := currentTab.Content.(*ResultsTable)
				databaseName := home.Tree.GetSelectedDatabase()
				procedureName := stateChange.Value.(string)
				procedureDefinition, err := home.Tree.DBDriver.GetProcedureDefinition(app.App.Context(), databaseName, procedureName)
				if err != nil {
					logger.Error(err.Error(), nil)
					continue
				}
				table.Editor.SetText(procedureDefinition, false)
				App.ForceDraw()
			}
		case eventTreeSelectedView:
			home.createOrFocusEditorTab()
			currentTab := home.TabbedPane.GetCurrentTab()
			if currentTab != nil {
				table := currentTab.Content.(*ResultsTable)
				databaseName := home.Tree.GetSelectedDatabase()
				viewName := stateChange.Value.(string)
				viewDefinition, err := home.Tree.DBDriver.GetViewDefinition(app.App.Context(), databaseName, viewName)
				if err != nil {
					logger.Error(err.Error(), nil)
					continue
				}
				table.Editor.SetText(viewDefinition, false)
				App.ForceDraw()
			}
		}
	}
}

// refreshSchemaAfterDDL invalidates the connection-scoped schema cache and
// starts a tree rebuild without putting catalog work on the SQL completion
// path. The tree's own loader applies tables before programming objects.
func (home *Home) refreshSchemaAfterDDL(database string) {
	if home == nil {
		return
	}

	home.metadataCacheForConnection().invalidateAll()
	if home.Tree != nil {
		home.Tree.RefreshAsync(database)
	}
}

// refreshKnownRecordTables refreshes only Records tabs that are named by a
// committed Records-originated change. Arbitrary editor SQL has no reliable
// table identity and never calls this helper.
func (home *Home) refreshKnownRecordTables(changes []models.DBDMLChange) {
	if home == nil || home.TabbedPane == nil {
		return
	}

	seen := make(map[string]struct{}, len(changes))
	for _, change := range changes {
		if change.Database == "" || change.Table == "" {
			continue
		}
		reference := fmt.Sprintf("%s.%s", change.Database, change.Table)
		if _, ok := seen[reference]; ok {
			continue
		}
		seen[reference] = struct{}{}

		tab := home.TabbedPane.GetTabByReference(reference)
		if tab == nil {
			continue
		}
		if table, ok := tab.Content.(*ResultsTable); ok {
			table.RefreshRecords()
		}
	}
}

func (home *Home) showTable(databaseName, tableName string) {
	if tableName == "" {
		return
	}
	tabReference := fmt.Sprintf("%s.%s", databaseName, tableName)

	// Counted for the object palette, wherever the table was asked for from.
	home.noteObjectOpened(home.objectOf(databaseName, tableName, false))

	tab := home.TabbedPane.GetTabByReference(tabReference)

	var table *ResultsTable

	if tab != nil {
		table = tab.Content.(*ResultsTable)
		home.TabbedPane.SwitchToTabByReference(tab.Reference)
	} else {
		table = NewResultsTable(&home.ListOfDBChanges, home.Tree, home.DBDriver, home, home.ConnectionIdentifier, home.ConnectionURL, home.ReadOnly).WithFilter()
		table.SetDatabaseName(databaseName)
		table.SetTableName(tableName)

		home.TabbedPane.AppendTab(tableName, table, tabReference)
	}

	table.FetchRecords(func() {
		if !quitConfirmationVisible() && !editorHasKeyboard() {
			home.focusLeftWrapper()
		}
		keepQuitConfirmationFocused()
	}, func() {
		if !app.App.Config().DisableSidebar && !table.GetShowSidebar() {
			records := table.GetRecords()
			if len(records) > 1 {
				table.ShowSidebar(true)
			}
		}

		if table.state.error == "" {
			// toggleLeftWrapper moves focus to the table; skip it while the quit
			// dialog is up so a load finishing after 'q' can't steal focus from
			// the dialog and leave it undismissable.
			if !home.treePinned && home.leftWrapperVisible && !quitConfirmationVisible() && !editorHasKeyboard() {
				home.toggleLeftWrapper()
			}
		}

		App.ForceDraw()
		keepQuitConfirmationFocused()
	})

	// showTable runs on the tree-subscription goroutine, so a bare focus call
	// here races with a 'q' pressed while the table is opening. Marshal it onto
	// the UI loop so the "is the quit dialog up?" check is atomic with the
	// dialog being shown; if it is up, leave focus on it so it stays dismissable.
	App.QueueUpdateDraw(func() {
		if !quitConfirmationVisible() {
			home.focusRightWrapper()
		}
		keepQuitConfirmationFocused()
	})
}

// ShowTableWithFilter opens the table filtered by the given WHERE clause. An
// already open tab for the table is reused unless doing so would replace a
// filter the user is looking at: the tab is the current one (self referencing
// foreign keys) or it already carries a different filter. In that case the
// table opens in a tab of its own.
func (home *Home) ShowTableWithFilter(databaseName, tableName, where string) {
	home.ShowTableWithFilterFrom(nil, databaseName, tableName, where)
}

// ShowTableWithFilterFrom is ShowTableWithFilter for a jump made from the table
// origin: the place it was at is kept in the Jump Trail, so Ctrl-O comes back to
// it. A nil origin is a plain open that the trail does not hear of.
func (home *Home) ShowTableWithFilterFrom(origin *ResultsTable, databaseName, tableName, where string) {
	if tableName == "" {
		return
	}

	tabName := tableName
	tabReference := fmt.Sprintf("%s.%s", databaseName, tableName)

	go home.noteObjectOpened(home.objectOf(databaseName, tableName, false))

	tab := home.TabbedPane.GetTabByReference(tabReference)

	if tab != nil && !canReuseTabForFilter(tab, home.TabbedPane.GetCurrentTab(), where) {
		newReference := home.TabbedPane.NextAvailableReference(tabReference)
		tabName += strings.TrimPrefix(newReference, tabReference)
		tabReference = newReference
		tab = nil
	}

	var table *ResultsTable
	if tab != nil {
		table = tab.Content.(*ResultsTable)
		home.TabbedPane.SwitchToTabByReference(tab.Reference)
	} else {
		table = NewResultsTable(&home.ListOfDBChanges, home.Tree, home.DBDriver, home, home.ConnectionIdentifier, home.ConnectionURL, home.ReadOnly).WithFilter()
		table.SetDatabaseName(databaseName)
		table.SetTableName(tableName)
		home.TabbedPane.AppendTab(tabName, table, tabReference)
	}

	if table.Filter != nil {
		table.Filter.SetCurrentFilterUnsafe(where)
	}

	home.recordJump(origin, home.TabbedPane.GetTabByReference(tabReference))

	table.FetchRecords(func() {
		if !quitConfirmationVisible() && !editorHasKeyboard() {
			home.focusLeftWrapper()
		}
		keepQuitConfirmationFocused()
	}, func() {
		if table.state.error != "" {
			App.ForceDraw()
			keepQuitConfirmationFocused()
			return
		}

		if !app.App.Config().DisableSidebar && !table.GetShowSidebar() {
			records := table.GetRecords()
			if len(records) > 1 {
				table.ShowSidebar(true)
			}
		}

		if !home.treePinned && home.leftWrapperVisible && !quitConfirmationVisible() && !editorHasKeyboard() {
			home.toggleLeftWrapper()
		}
		App.ForceDraw()
		keepQuitConfirmationFocused()
	})

	// See showTable: this runs on the tree-subscription goroutine and races
	// with a 'q' pressed while the table is opening.
	if !quitConfirmationVisible() {
		home.focusRightWrapper()
	}
	keepQuitConfirmationFocused()
}

// canReuseTabForFilter reports whether applying where to tab keeps whatever the
// user currently sees intact.
func canReuseTabForFilter(tab, currentTab *Tab, where string) bool {
	if tab == currentTab {
		return false
	}

	table, ok := tab.Content.(*ResultsTable)
	if !ok || table.Filter == nil {
		return true
	}

	currentFilter := strings.TrimSpace(table.Filter.GetCurrentFilter())

	return currentFilter == "" || currentFilter == strings.TrimSpace(where)
}

func (home *Home) focusRightWrapper() {
	// The tabs are not on the screen while the tree is zoomed: whatever sends
	// the keyboard to them ends the zoom first, so it is not typed into a
	// window that cannot be seen.
	if home.zoomed && home.zoomedLeft {
		home.unzoom()
	}

	home.Tree.RemoveHighlight()

	home.RightWrapper.SetBorderColor(app.Styles.ActiveBorderColor)
	home.LeftWrapper.SetBorderColor(app.Styles.InverseTextColor)
	home.TabbedPane.Highlight()
	tab := home.TabbedPane.GetCurrentTab()

	if tab != nil {
		home.focusTab(tab)
	}

	home.FocusedWrapper = focusedWrapperRight
}

func (home *Home) focusTab(tab *Tab) {
	if tab != nil {
		table := tab.Content.(*ResultsTable)
		table.HighlightAll()

		if table.Editor != nil {
			home.lastEditor = tab
		}

		if table.GetIsFiltering() {
			// SetFocus is safe inside key handlers. Moving focus later from a
			// goroutine would let the next key arrive while it still sits on
			// the previous widget.
			if table.Filter != nil {
				app.App.SetFocus(table.Filter.Input)
				table.Filter.HighlightLocal()
			} else if table.Editor != nil {
				app.App.SetFocus(table.Editor)
				table.Editor.Highlight()
			}

			table.RemoveHighlightTable()
		} else {
			table.SetInputCapture(table.tableInputCapture)
			app.App.SetFocus(table)
		}

		if table.GetIsFiltering() && table.Editor != nil {
			home.HelpStatus.SetStatusOnEditorView()
		} else {
			home.HelpStatus.SetStatusOnTableView()
		}
	}
}

func (home *Home) focusLeftWrapper() {
	// Likewise the tree is not on the screen while a tab is zoomed.
	if home.zoomed && !home.zoomedLeft {
		home.unzoom()
	}

	home.Tree.Highlight()

	home.RightWrapper.SetBorderColor(app.Styles.InverseTextColor)
	home.LeftWrapper.SetBorderColor(app.Styles.ActiveBorderColor)
	home.HelpStatus.SetStatusOnTree()

	tab := home.TabbedPane.GetCurrentTab()

	if tab != nil {
		table := tab.Content.(*ResultsTable)

		table.RemoveHighlightAll()

	}

	home.TabbedPane.SetBlur()

	app.App.SetFocus(home.Tree)

	home.FocusedWrapper = focusedWrapperLeft
}

// closeCurrentTab closes the tab in front and gives the keyboard to what is left.
// It reports that no tab is left, which leaves the keyboard with the tree.
func (home *Home) closeCurrentTab(closing *Tab) (none bool) {
	home.forgetTab(closing)
	home.TabbedPane.RemoveCurrentTab()

	if home.TabbedPane.GetLength() == 0 {
		home.focusLeftWrapper()

		return true
	}

	home.focusRightWrapper()

	return false
}

func (home *Home) rightWrapperInputCapture(event *tcell.EventKey) *tcell.EventKey {
	// A prompt that owns the keyboard is not a place for tab commands, not even
	// the ones that are not printable (Ctrl-W is the editing of a word there).
	if home.focusKind() == focusModal {
		return event
	}

	command := app.Keymaps.Group(app.TableGroup).Resolve(event)

	switch command {
	case commands.JumpBack, commands.JumpForward:
		// Tab is the text of a field and the key of the editor, and Ctrl-O is
		// the editor's: the Jump Trail is for the results.
		if home.isTextEntryFocused() {
			return event
		}

		home.stepTrail(command == commands.JumpBack)

		return nil
	case commands.TabPrev, commands.TabNext, commands.TabFirst, commands.TabLast, commands.TabClose,
		commands.PagePrev, commands.PageNext, commands.DuplicateTab:
		// These are printable keys: while text is typed they belong to the
		// text field or the editor. [ and ] are free in the editor's Normal
		// mode, so they still switch tabs there.
		tabStep := command == commands.TabPrev || command == commands.TabNext
		// Ctrl-W is not printable, so it closes the tab while typing too.
		closeKey := command == commands.TabClose && event.Key() == tcell.KeyCtrlW
		// Ctrl-G is not printable either, so it duplicates the tab while typing.
		duplicateKey := command == commands.DuplicateTab && event.Key() == tcell.KeyCtrlG
		if home.isTextEntryFocused() && !closeKey && !duplicateKey && !(tabStep && editorInCommandMode()) {
			return event
		}
	default:
		return event
	}

	switch command {
	case commands.TabPrev:
		if home.TabbedPane.GetCurrentTab() != nil {
			home.TabbedPane.SwitchToPreviousTab()
			home.focusRightWrapper()
			return nil
		}
	case commands.TabNext:
		if home.TabbedPane.GetCurrentTab() != nil {
			home.TabbedPane.SwitchToNextTab()
			home.focusRightWrapper()
			return nil
		}
	case commands.TabFirst:
		home.TabbedPane.SwitchToFirstTab()
		home.focusRightWrapper()
		return nil
	case commands.TabLast:
		home.TabbedPane.SwitchToLastTab()
		home.focusRightWrapper()
		return nil
	case commands.DuplicateTab:
		if home.duplicateCurrentTab() != nil {
			return nil
		}
	case commands.TabClose:
		if closing := home.TabbedPane.GetCurrentTab(); closing != nil {
			// A tab with a transaction open is closed when the person has said yes.
			if table, ok := closing.Content.(*ResultsTable); ok && home.confirmTabClose(table, func() {
				if home.TabbedPane.GetCurrentTab() == closing {
					home.closeCurrentTab(closing)
				}
			}) {
				return nil
			}

			if home.closeCurrentTab(closing) {
				return nil
			}
		}
	case commands.PagePrev:
		tab := home.TabbedPane.GetCurrentTab()

		if tab != nil {
			table := tab.Content.(*ResultsTable)

			if ((table.Menu != nil && table.Menu.GetSelectedOption() == 1) ||
				table.Menu == nil) && !table.Pagination.GetIsFirstPage() && !table.GetIsLoading() {
				table.Pagination.SetOffset(table.Pagination.GetOffset() - table.Pagination.GetLimit())
				App.ForceDraw()
				table.FetchRecords(nil, nil)
			}
		}

	case commands.PageNext:
		tab := home.TabbedPane.GetCurrentTab()

		if tab != nil {
			table := tab.Content.(*ResultsTable)

			if ((table.Menu != nil && table.Menu.GetSelectedOption() == 1) ||
				table.Menu == nil) && !table.Pagination.GetIsLastPage() && !table.GetIsLoading() {
				table.Pagination.SetOffset(table.Pagination.GetOffset() + table.Pagination.GetLimit())
				App.ForceDraw()
				table.FetchRecords(nil, nil)
			}
		}
	}

	return event
}

func (home *Home) homeInputCapture(event *tcell.EventKey) *tcell.EventKey {
	tab := home.TabbedPane.GetCurrentTab()

	var table *ResultsTable

	if tab != nil {
		table = tab.Content.(*ResultsTable)
	}

	// The zoom of an editor tab ends with the tab: another one is in front now.
	if home.zoomed && home.zoomedTab != nil && home.zoomedTab != tab {
		home.unzoom()
	}

	command := app.Keymaps.Group(app.HomeGroup).Resolve(event)
	if command == commands.Noop {
		return event
	}

	// A prompt that owns the keyboard gets every key before any command of the home
	// page can act on the layout or on the program.
	if home.focusKind() == focusModal {
		return event
	}

	// Ctrl-L goes back to the editor in use, except in the tree, where it opens a
	// new one (the tree keymap says so, so it can be changed there).
	if home.FocusedWrapper == focusedWrapperLeft && command == commands.FocusEditor &&
		app.Keymaps.Group(app.TreeGroup).Resolve(event) == commands.NewEditor {
		command = commands.NewEditor
	}

	// A popup (the preview, the JSON viewer) zooms itself with Ctrl-Z.
	if command == commands.ZoomPane {
		if _, popup := app.App.GetFocus().(*tview.TextView); popup {
			return event
		}
	}

	// Moving around, or changing the layout, ends the zoom first.
	if home.zoomed {
		switch command {
		case commands.MoveLeft, commands.MoveRight, commands.FocusEditor, commands.FocusResults,
			commands.SwitchToEditorView, commands.ToggleTree, commands.WidenTree, commands.NarrowTree:
			home.unzoom()
		}
	}

	if kind := home.focusKind(); kind != focusPlain && !homeAllowsWhileTyping(kind, command, event) {
		return event
	}

	switch command {
	case commands.MoveLeft:
		if table != nil && home.FocusedWrapper == focusedWrapperRight {
			if !home.leftWrapperVisible {
				home.toggleLeftWrapper()
			}

			home.focusLeftWrapper()
		}
	case commands.MoveRight:
		if table != nil && home.FocusedWrapper == focusedWrapperLeft {
			if home.leftWrapperVisible && !home.treePinned {
				home.toggleLeftWrapper()
			}

			home.focusRightWrapper()
		}
	case commands.SwitchToEditorView, commands.FocusEditor:
		// From the tree, a table or view becomes a query that selects it, but
		// only when there is no editor yet: with one open, the key goes back to
		// it and does not make another.
		if command == commands.FocusEditor && home.FocusedWrapper == focusedWrapperLeft && home.findEditorTab() == nil {
			if name, query := home.selectedObjectQuery(); query != "" {
				home.openQueryTab(name, query)
				break
			}
		}

		// Ctrl-E starts a new editor, Ctrl-K and Ctrl-L go back to the one in use.
		if command == commands.SwitchToEditorView {
			home.openQueryTab(home.nextEditorName(), "")
			break
		}

		home.createOrFocusEditorTab()
	case commands.NewEditor:
		home.openNewEditor()

		// The key is taken: the editor that is in front now must not see it too.
		return nil
	case commands.FocusResults:
		home.focusResults()
	case commands.SwitchToConnectionsView:
		mainPages.SwitchToPage(pageNameConnections)
	case commands.Quit:
		if !home.confirmQuit(quit) {
			quit()
		}

		return nil
	case commands.Save:
		if home.ReadOnly {
			errorModal := tview.NewModal().
				SetText("Cannot save changes: Connection is in read-only mode").
				AddButtons([]string{"OK"}).
				SetDoneFunc(func(_ int, _ string) {
					mainPages.RemovePage(pageNameReadOnlyError)
				})
			mainPages.AddPage(pageNameReadOnlyError, errorModal, true, true)
			return event
		}
		if len(home.ListOfDBChanges) > 0 && (table == nil || !table.GetIsEditing()) {
			queryPreviewModal := NewQueryPreviewModal(&home.ListOfDBChanges, home.DBDriver, func() {
				changes := append([]models.DBDMLChange(nil), home.ListOfDBChanges...)
				for _, change := range changes {
					queryString, err := home.DBDriver.DMLChangeToQueryString(change)
					if err != nil {
						logger.Error("Failed to convert DML change to query string", map[string]any{"error": err})
						continue
					}
					err = history.AddQueryToHistory(home.ConnectionIdentifier, queryString)
					if err != nil {
						logger.Error("Failed to add query to history", map[string]any{"error": err})
					}
				}
				home.ListOfDBChanges = []models.DBDMLChange{}
				home.refreshKnownRecordTables(changes)
				home.Tree.ForceRemoveHighlight()
			})

			queryPreviewModal.Question = pendingChangesQuestion(home.guard.Env, len(home.ListOfDBChanges))

			mainPages.AddPage(pageNameDMLPreview, queryPreviewModal, true, true)
		}
	case commands.HelpPopup:
		mainPages.AddPage(pageNameHelp, home.HelpModal, true, true)
	case commands.SearchGlobal:
		// Ctrl+P walks the completion popup of the editor while it is typed in
		if editor, ok := app.App.GetFocus().(*SQLEditor); ok && editor.vimMode == VimModeInsert {
			return event
		}

		if !home.leftWrapperVisible {
			home.toggleLeftWrapper()
		}

		if home.FocusedWrapper == focusedWrapperRight && !home.isTextEntryFocused() {
			home.focusLeftWrapper()
		}

		home.Tree.ForceRemoveHighlight()
		home.Tree.ClearSearch()
		app.App.SetFocus(home.Tree.Filter)
		home.Tree.SetIsFiltering(true)
	case commands.ToggleQueryHistory:
		usage.Feature(telemetry.QueryHistory)
		if mainPages.HasPage(pageNameQueryHistory) {
			mainPages.SwitchToPage(pageNameQueryHistory)
		} else {
			mainPages.AddPage(pageNameQueryHistory, home.QueryHistoryModal, true, true)
		}

		home.QueryHistoryModal.queryHistoryComponent.LoadHistory(home.ConnectionIdentifier)
		return nil
	case commands.OpenObjects:
		home.showObjects()

		return nil
	case commands.OpenTransaction:
		// The panel closes itself with the key that opened it.
		if _, open := app.App.GetFocus().(*TxView); open {
			return event
		}

		switch {
		case table == nil:
			return event
		case table.Editor == nil:
			table.SetQueryStatus("Transactions belong to the SQL editor tabs: Ctrl-K goes to one")
		default:
			table.showTransactionPanel()
		}

		return nil
	case commands.ZoomPane:
		home.toggleZoom()
		return nil
	case commands.ToggleTree:
		if table != nil {
			home.toggleLeftWrapper()
			home.treePinned = home.leftWrapperVisible
			return nil
		}

		return event
	case commands.WidenTree, commands.NarrowTree:
		// - and = sort the results, so they resize the tree only while the tree
		// has the keyboard. + resizes it from anywhere.
		fromTree := home.FocusedWrapper == focusedWrapperLeft || event.Key() == tcell.KeyRune && event.Rune() == '+'

		if home.leftWrapperVisible && table != nil && fromTree {
			delta := treeResizeStep
			if command == commands.NarrowTree {
				delta = -treeResizeStep
			}
			home.adjustTreeWidth(delta)
			return nil
		}

		return event
	}

	return event
}

// selectedObjectQuery builds "SELECT * FROM <object>" for the table or view that
// is selected in the tree, with the name for its tab. Both are empty for
// anything else.
func (home *Home) selectedObjectQuery() (name, query string) {
	node := home.Tree.GetCurrentNode()
	if !isDataNode(node) {
		return "", ""
	}

	data := home.Tree.GetTreeNodeData(node)
	if data.Type != NodeTypeTable && data.Type != NodeTypeView {
		return "", ""
	}

	reference := home.DBDriver.FormatReference(data.Name)
	if data.Schema != "" {
		reference = home.DBDriver.FormatReference(data.Schema) + "." + reference
	}

	return "SELECT " + data.Name, "SELECT * FROM " + reference + ";"
}

// openQueryTab opens a new SQL editor tab that holds the query. The tab opens
// in Normal mode, so the query is read before it is run.
func (home *Home) openQueryTab(name, query string) *ResultsTable {
	table := home.newEditorTable()

	home.TabbedPane.AppendTab(name, table, home.TabbedPane.NextAvailableReference(name))
	table.SetIsFiltering(true)
	table.Editor.SetText(query, true)

	home.HelpStatus.SetStatusOnEditorView()
	home.focusRightWrapper()
	table.Editor.EnterNormalMode()

	App.ForceDraw()

	return table
}

// duplicateCurrentTab opens a copy of the editor tab in front of the user: the
// same text, the cursor where it is, the same database, in a tab of its own.
// The copy starts with a buffer of its own, no results and no run in progress,
// and the undo history of the original does not follow it. It returns nil when
// the current tab is not an editor.
func (home *Home) duplicateCurrentTab() *ResultsTable {
	tab := home.TabbedPane.GetCurrentTab()
	if tab == nil {
		return nil
	}

	source, ok := tab.Content.(*ResultsTable)
	if !ok || source.Editor == nil {
		return nil
	}

	text := source.Editor.GetText()
	row, col := source.Editor.Cursor()
	database := source.GetDatabaseName()

	name := duplicateTabName(tab.Name, func(name string) bool { return home.TabbedPane.GetTabByName(name) != nil })

	table := home.openQueryTab(name, text)

	// The copy starts in the database of the original, which may not be the one
	// that is selected in the tree, and completes from it.
	if database != "" && table.GetDatabaseName() != database {
		table.SetDatabaseName(database)

		if table.DBDriver != nil {
			go table.loadEditorSchema()
		}
	}

	table.Editor.SetCursor(row, col)

	return table
}

// scrollActionName names a wheel action for the log; other actions have none.
func scrollActionName(action tview.MouseAction) string {
	switch action {
	case tview.MouseScrollUp:
		return "scroll-up"
	case tview.MouseScrollDown:
		return "scroll-down"
	case tview.MouseScrollLeft:
		return "scroll-left"
	case tview.MouseScrollRight:
		return "scroll-right"
	}

	return ""
}

// sidewaysScroll tells whether a mouse action scrolls to the side, and which
// way. A touchpad sends the left and right wheel; for a mouse with a plain
// wheel, Ctrl or Shift turns the up and down wheel into the same. The terminal library
// decodes neither of them from the terminal, so the terminal layer picks them
// up first (see app.Application.OnSidewaysWheel); this is what is left when
// that layer is off.
func sidewaysScroll(action tview.MouseAction, modifiers tcell.ModMask) (right, sideways bool) {
	switch action {
	case tview.MouseScrollLeft:
		return false, true
	case tview.MouseScrollRight:
		return true, true
	case tview.MouseScrollUp:
		return false, modifiers&(tcell.ModCtrl|tcell.ModShift) != 0
	case tview.MouseScrollDown:
		return true, modifiers&(tcell.ModCtrl|tcell.ModShift) != 0
	}

	return false, false
}

// homesByPage finds the Home of a page: the page may hold the Flex of the Home
// alone, not the Home.
var homesByPage sync.Map // *tview.Flex -> *Home

// frontHome is the Home that is shown, or nil when something else is: the
// connections, a dialog.
func frontHome() *Home {
	if mainPages == nil {
		return nil
	}

	_, front := mainPages.GetFrontPage()

	switch page := front.(type) {
	case *Home:
		return page
	case *tview.Flex:
		if home, ok := homesByPage.Load(page); ok {
			return home.(*Home)
		}
	}

	return nil
}

// scrollSidewaysFront moves the view of the Home that is shown, for a turn of
// the wheel to the side that the terminal reported.
func scrollSidewaysFront(x, y int, right bool) {
	if home := frontHome(); home != nil {
		home.scrollSideways(x, y, right)
	}
}

// scrollSideways moves what is under the pointer to the side: the text of the
// SQL editor or the columns of the results. It reports whether there was
// anything to move.
func (home *Home) scrollSideways(x, y int, right bool) bool {
	tab := home.TabbedPane.GetCurrentTab()
	if tab == nil {
		return false
	}

	table, ok := tab.Content.(*ResultsTable)
	if !ok {
		return false
	}

	step := -1
	if right {
		step = 1
	}

	if home.pointInTree(x, y) {
		home.Tree.scrollSidewaysChars(step * treeScrollStep)

		return true
	}

	if table.Editor != nil && pointInside(table.Editor, x, y) {
		table.Editor.scrollSideways(step * editorSideStep)
		return true
	}

	// Anywhere else on the tab the columns move. The pointer may be over a
	// border or the page bar, which is no reason to do nothing. A column is
	// The view moves by characters: slowly for the first ticks of a swipe, and faster the longer it goes.
	if units := home.sideways.step(step, time.Now(), sidewaysProfile); units > 0 {
		if home.charGlide.limit == 0 {
			home.charGlide.limit, home.charGlide.tau = 300, 60*time.Millisecond
		}

		if home.charGlide.add(step * units) {
			home.charGlide.run(func(n int) {
				if current := home.currentResults(); current != nil {
					current.scrollSidewaysChars(n)
				}
			})
		}
	}

	return true
}

// scrollRows moves the selected row of the results for a turn of the wheel
// over them: one row for a notch, and more rows for a long spin. It reports
// whether it took the wheel; over anything else (the tree, the editor, a popup)
// the wheel is left to that.
func (home *Home) scrollRows(x, y int, down bool) bool {
	if _, popup := app.App.GetFocus().(*tview.TextView); popup {
		return false
	}

	tab := home.TabbedPane.GetCurrentTab()
	if tab == nil {
		return false
	}

	table, ok := tab.Content.(*ResultsTable)
	if !ok || !pointInside(table, x, y) {
		return false
	}

	if home.pointInTree(x, y) {
		return false
	}

	step := -1
	if down {
		step = 1
	}

	if units := home.vertical.step(step, time.Now(), verticalProfile); units > 0 {
		if home.rowGlide.limit == 0 {
			home.rowGlide.limit, home.rowGlide.tau = 120, 60*time.Millisecond
		}

		if home.rowGlide.add(step * units) {
			home.rowGlide.run(func(n int) {
				if current := home.currentResults(); current != nil {
					current.scrollRows(n)
				}
			})
		}
	}

	return true
}

// strayTap reports whether a button event belongs to a click that landed outside
// the SQL editor while it was being typed in (see strayTapWindow). The press
// decides, and the release and click that follow it go the same way.
func (home *Home) strayTap(action tview.MouseAction, event *tcell.EventMouse) bool {
	switch action {
	case tview.MouseLeftDown, tview.MouseMiddleDown, tview.MouseRightDown:
		editor, typing := app.App.GetFocus().(*SQLEditor)
		x, y := event.Position()
		home.droppingClick = typing && editor.typingNow() && !editor.InRect(x, y)

		return home.droppingClick
	case tview.MouseLeftUp, tview.MouseLeftClick, tview.MouseLeftDoubleClick,
		tview.MouseMiddleUp, tview.MouseMiddleClick, tview.MouseMiddleDoubleClick,
		tview.MouseRightUp, tview.MouseRightClick, tview.MouseRightDoubleClick:
		return home.droppingClick
	}

	return false
}

// editorHasKeyboard reports whether the SQL editor has focus. A table that
// finishes loading then leaves the tree and the keyboard as they are.
func editorHasKeyboard() bool {
	_, ok := app.App.GetFocus().(*SQLEditor)
	return ok
}

// pointInTree tells whether a point of the screen is over the tree. The tree
// keeps the place it had while it is out of the layout (the results are
// zoomed), and that is no longer where it is.
func (home *Home) pointInTree(x, y int) bool {
	if !home.leftWrapperVisible || home.zoomed && !home.zoomedLeft {
		return false
	}

	return pointInside(home.LeftWrapper, x, y)
}

// currentResults is the results of the tab that is shown, or nil.
func (home *Home) currentResults() *ResultsTable {
	tab := home.TabbedPane.GetCurrentTab()
	if tab == nil {
		return nil
	}

	table, _ := tab.Content.(*ResultsTable)

	return table
}

// pointInside reports whether the cell (x, y) of the screen is in the primitive.
func pointInside(p tview.Primitive, x, y int) bool {
	rx, ry, rw, rh := p.GetRect()
	return x >= rx && x < rx+rw && y >= ry && y < ry+rh
}

// focusPaneAt gives focus to the pane that was clicked, so the highlight, the
// hints and the keys follow the mouse.
func (home *Home) focusPaneAt(x, y int) {
	inside := func(p tview.Primitive) bool {
		return pointInside(p, x, y)
	}

	focus := app.App.GetFocus()

	if home.leftWrapperVisible && inside(home.LeftWrapper) {
		if focus != home.Tree && focus != home.Tree.Filter {
			home.focusLeftWrapper()
		}
		return
	}

	tab := home.TabbedPane.GetCurrentTab()
	if tab == nil {
		return
	}

	table, ok := tab.Content.(*ResultsTable)
	if !ok {
		return
	}

	switch {
	case table.Editor != nil && inside(table.Editor):
		if focus != table.Editor {
			table.SetIsFiltering(true)
			home.focusRightWrapper()
		}
	case inside(table):
		if focus != table {
			home.focusResults()
		}
	}
}

// focusResults moves focus to the results of the current tab. From the SQL
// editor it keeps the editor's mode and text, so Ctrl-K comes back to them.
func (home *Home) focusResults() {
	tab := home.TabbedPane.GetCurrentTab()
	if tab == nil {
		return
	}

	table, ok := tab.Content.(*ResultsTable)
	if !ok {
		return
	}

	if table.Editor != nil {
		table.Editor.SetBlur()
	}
	table.SetIsFiltering(false)

	if home.leftWrapperVisible && !home.treePinned && home.FocusedWrapper == focusedWrapperLeft {
		home.toggleLeftWrapper()
	}

	home.focusRightWrapper()
}

// findEditorTab is the editor tab to go back to: the current one when it is an
// editor, else the one used last, else the first there is.
func (home *Home) findEditorTab() *Tab {
	isEditor := func(tab *Tab) bool {
		table, ok := tab.Content.(*ResultsTable)
		return ok && table.Editor != nil
	}

	if tab := home.TabbedPane.GetCurrentTab(); tab != nil && isEditor(tab) {
		return tab
	}

	if home.lastEditor != nil && home.TabbedPane.Contains(home.lastEditor) {
		return home.lastEditor
	}

	for tab := home.TabbedPane.state.FirstTab; tab != nil; tab = tab.NextTab {
		if isEditor(tab) {
			return tab
		}
	}

	return nil
}

// nextEditorName is "Editor", or "Editor 2", "Editor 3" ... when that is taken.
func (home *Home) nextEditorName() string {
	name := tabNameEditor
	for number := 2; home.TabbedPane.GetTabByName(name) != nil; number++ {
		name = fmt.Sprintf("%s %d", tabNameEditor, number)
	}

	return name
}

// editorDatabaseName is the database a new editor starts in.
func (home *Home) editorDatabaseName() string {
	dbName := home.Tree.GetSelectedDatabase()

	// Fallback: extract database name from connection URL
	if dbName == "" && home.ConnectionURL != "" {
		dbName = extractDatabaseName(home.ConnectionURL)
	}

	return dbName
}

// newEditorTable makes the results table of a SQL editor tab. It is not in a
// tab yet.
func (home *Home) newEditorTable() *ResultsTable {
	dbName := home.editorDatabaseName()

	tableWithEditor := NewResultsTable(&home.ListOfDBChanges, home.Tree, home.DBDriver, home, home.ConnectionIdentifier, home.ConnectionURL, home.ReadOnly)
	// Set database name before WithEditor so the table is ready for schema loading
	if dbName != "" {
		tableWithEditor.SetDatabaseName(dbName)
	}
	tableWithEditor = tableWithEditor.WithEditor()

	// Kick off schema loading for autocomplete (async, non-blocking)
	if dbName != "" && tableWithEditor.DBDriver != nil {
		go tableWithEditor.loadEditorSchema()
	}

	return tableWithEditor
}

// openNewEditor opens an editor in a tab of its own, in front, with the focus.
// It never reuses an editor: the others keep their text, results and place.
// From the tree, a table or a view that is selected becomes a SELECT in it.
func (home *Home) openNewEditor() *ResultsTable {
	name, query := "", ""
	if home.FocusedWrapper == focusedWrapperLeft {
		name, query = home.selectedObjectQuery()
	}

	// The tab is named after the object when that name is free, so that a second
	// press on the same table does not make two tabs with one name.
	if name == "" || home.TabbedPane.GetTabByName(name) != nil {
		name = home.nextEditorName()
	}

	return home.openQueryTab(name, query)
}

func (home *Home) createOrFocusEditorTab() {
	// The editor opens in Normal mode, unless it is the widget being typed in.
	_, editorFocused := app.App.GetFocus().(*SQLEditor)

	tab := home.findEditorTab()
	dbName := home.editorDatabaseName()

	if tab != nil {
		home.TabbedPane.SetCurrentTab(tab)
		table := tab.Content.(*ResultsTable)
		table.SetIsFiltering(true)
		// Refresh schema from current database context
		if dbName != "" {
			table.SetDatabaseName(dbName)
			go table.loadEditorSchema()
		}
	} else {
		tableWithEditor := home.newEditorTable()

		home.TabbedPane.AppendTab(tabNameEditor, tableWithEditor, home.TabbedPane.NextAvailableReference(tabNameEditor))
		tableWithEditor.SetIsFiltering(true)
	}

	home.HelpStatus.SetStatusOnEditorView()
	home.focusRightWrapper()

	if editorTab := home.TabbedPane.GetCurrentTab(); editorTab != nil && !editorFocused {
		if table, ok := editorTab.Content.(*ResultsTable); ok && table.Editor != nil {
			table.Editor.EnterNormalMode()
		}
	}

	App.ForceDraw()
}

// extractDatabaseName pulls the database name from a connection URL like
// "mysql://user:pass@host:3306/mydb" → "mydb". Returns "" if none is found.
func extractDatabaseName(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	name := strings.TrimPrefix(u.Path, "/")
	// Remove any trailing path segments after the db name
	if idx := strings.IndexAny(name, "/?"); idx >= 0 {
		name = name[:idx]
	}
	return name
}

func (home *Home) toggleLeftWrapper() {
	if home.leftWrapperVisible {
		home.MainContent.Clear()
		home.MainContent.AddItem(home.RightWrapper, 0, 5, false)
		home.leftWrapperVisible = false
		home.focusRightWrapper()
	} else {
		home.MainContent.Clear()
		home.MainContent.AddItem(home.LeftWrapper, home.treeWidth, 1, false)
		home.MainContent.AddItem(home.RightWrapper, 0, 5, false)
		home.leftWrapperVisible = true
		home.focusLeftWrapper()
	}
	app.App.ForceDraw()
}

const (
	minTreeWidth   = 24
	treeResizeStep = 2
)

// clampTreeWidth keeps the tree at least minTreeWidth wide (when it fits) and
// at most half the container.
func clampTreeWidth(width, containerWidth int) int {
	width = max(width, minTreeWidth)
	if containerWidth <= 0 {
		return width
	}
	return min(width, max(containerWidth/2, minTreeWidth), containerWidth)
}

func (home *Home) adjustTreeWidth(delta int) {
	_, _, containerWidth, _ := home.MainContent.GetInnerRect()
	home.treeWidth = clampTreeWidth(home.treeWidth+delta, containerWidth)
	home.MainContent.ResizeItem(home.LeftWrapper, home.treeWidth, 1)
	app.App.ForceDraw()
}
