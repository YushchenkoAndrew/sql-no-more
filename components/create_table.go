package components

import (
	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/ddl"
)

// showCreateTable opens an editor tab with the CREATE TABLE statement of the
// table: its columns, constraints and indexes. The tree asks for it.
func (home *Home) showCreateTable(database, schema, table string) {
	driver := home.DBDriver
	provider := driver.GetProvider()

	go func() {
		statement, err := ddl.CreateTable(provider, database, schema, table, func(query string) ([][]string, error) {
			rows, _, err := driver.ExecuteQuery(app.App.Context(), database, query)

			return rows, err
		})

		App.QueueUpdateDraw(func() {
			if err != nil {
				home.showCreateTableError(err.Error())

				return
			}

			home.openQueryTab("CREATE "+table, statement)
		})
	}()
}

func (home *Home) showCreateTableError(message string) {
	modal := NewErrorModal(message)
	modal.SetDoneFunc(func(_ int, _ string) {
		mainPages.RemovePage(pageNameErrorModal)
	})

	mainPages.AddPage(pageNameErrorModal, modal, true, true)
}
