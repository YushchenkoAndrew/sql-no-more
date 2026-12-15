package components

import (
	"strings"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/params"
	"github.com/jorgerojas26/lazysql/internal/saved"
)

// parametersEnabled says whether queries are asked for values: the connection
// has to be able to run them, and the setting has to be on.
func (table *ResultsTable) parametersEnabled() bool {
	if table.DBDriver == nil || !drivers.SupportsParameters(table.DBDriver) {
		return false
	}

	config := App.Config()

	return config == nil || config.QueryParameters
}

// queryHasParameters says whether a query is one that asks for values.
func (table *ResultsTable) queryHasParameters(query string) bool {
	return table.parametersEnabled() && !params.Find(table.dialect(), query).Empty()
}

// askForParameters is for a query that is about to run. If it has parameters it
// shows the prompt for their values, which runs the query when they are given,
// and says so (true); otherwise it does nothing (false) and the query is run
// as it is. It is called on the goroutine that reads the editor, not on the
// screen's.
func (table *ResultsTable) askForParameters(query string) bool {
	if !table.parametersEnabled() {
		return false
	}

	found := params.Find(table.dialect(), query)
	if found.Empty() {
		return false
	}

	App.QueueUpdateDraw(func() {
		table.showParamsPrompt(query, found)
	})

	return true
}

// showParamsPrompt is on the goroutine of the screen.
func (table *ResultsTable) showParamsPrompt(query string, found params.Found) {
	if table.jsonViewer == nil {
		return
	}

	name, store := table.savedQueryParams(query)

	remembered := map[string]params.Value(nil)
	if store != nil {
		remembered = store.Get(name)
	}
	if remembered == nil && table.Home != nil {
		remembered = table.Home.typedValues.get(query)
	}

	form := params.NewForm(found, remembered)
	view := NewParamsView(table.jsonViewer.Pages, query, form, func(values map[string]params.Value) {
		table.runWithValues(query, found, values, name, store)
	})

	var restore tview.Primitive
	if table.Editor != nil {
		restore = table.Editor
	}

	view.Show(restore)
}

// runWithValues binds the values and runs the query. It is on the goroutine of
// the screen, which must not wait for the query: it is started apart.
func (table *ResultsTable) runWithValues(query string, found params.Found, values map[string]params.Value, savedName string, store *params.Store) {
	bound, err := params.Bind(query, found, values, table.DBDriver.FormatPlaceholder)
	if err != nil {
		// The prompt checked every value, so this is not expected.
		table.SetQueryStatus("Query not run: " + err.Error())

		return
	}

	table.rememberParameters(query, values, savedName, store)

	go table.dispatchEditorQuery(query, &bound)
}

// rememberParameters keeps what was typed: for the run, and, for a saved query,
// in its file.
func (table *ResultsTable) rememberParameters(query string, values map[string]params.Value, savedName string, store *params.Store) {
	if table.Home != nil {
		table.Home.typedValues.put(query, values)
	}

	if store == nil || savedName == "" {
		return
	}

	if err := store.Put(savedName, values); err != nil {
		logger.Error("Failed to keep the values of a saved query", map[string]any{"error": err.Error(), "query": savedName})
	}
}

// savedQueryParams finds the saved query that the text is (or is a statement of)
// and the store of its values. It gives "" and nil when the query is not a saved
// one or the saved queries cannot be read.
func (table *ResultsTable) savedQueryParams(query string) (string, *params.Store) {
	queries, err := saved.ReadSavedQueries(table.connectionIdentifier)
	if err != nil || len(queries) == 0 {
		return "", nil
	}

	name := savedNameOf(table.dialect(), query, queries)
	if name == "" {
		return "", nil
	}

	path, err := saved.GetSavedQueriesFilePath(table.connectionIdentifier)
	if err != nil {
		return "", nil
	}

	return name, params.OpenStore(strings.TrimSuffix(path, ".toml") + ".params.json")
}
