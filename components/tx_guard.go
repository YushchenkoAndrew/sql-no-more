package components

import (
	"fmt"
	"sync"
	"time"

	"github.com/jorgerojas26/lazysql/internal/txn"
)

// What stops an open transaction from being lost by accident: closing its tab, and
// leaving the program. Both ask first; both roll the transaction back when the
// person says yes (a transaction that is dropped is rolled back by the database
// anyway, but then the person does not know it, and the connection is held until
// the server notices).

// tabsWithTransactions are the tables of the tabs that have a transaction open.
func (home *Home) tabsWithTransactions() []*ResultsTable {
	var out []*ResultsTable

	for tab := home.TabbedPane.state.FirstTab; tab != nil; tab = tab.NextTab {
		if table, ok := tab.Content.(*ResultsTable); ok && table.openTransaction() {
			out = append(out, table)
		}
	}

	return out
}

// askAboutTransactions shows the question and, if it is answered with yes, runs
// then. Either answer closes the question and gives the keyboard back to where it
// was. It is on the goroutine of the screen.
func (home *Home) askAboutTransactions(question string, then func()) {
	if mainPages == nil || quitConfirmationVisible() {
		return
	}

	before := App.GetFocus()

	modal := NewConfirmationModal(question)
	quitConfirmationModal = modal

	modal.SetDoneFunc(func(_ int, label string) {
		closeQuitConfirmation()

		if label == confirmationYes {
			then()

			return
		}

		if before != nil {
			App.SetFocus(before)
		}
	})

	mainPages.AddPage(pageNameConfirmation, modal, true, true)
}

// confirmTabClose asks before the tab is closed, when it has a transaction open.
// It reports that the question was asked, so the caller leaves the closing to the
// answer, which runs closeIt.
func (home *Home) confirmTabClose(table *ResultsTable, closeIt func()) bool {
	question := table.transactionNeedsConfirm()
	if question == "" {
		return false
	}

	home.askAboutTransactions(question, closeIt)

	return true
}

// confirmQuit asks before the program is left while a transaction is open, and
// reports that it did. then leaves the program, after the transactions were rolled
// back.
func (home *Home) confirmQuit(then func()) bool {
	open := home.tabsWithTransactions()
	if len(open) == 0 {
		return false
	}

	statements := 0
	for _, table := range open {
		if s, _ := table.transactionSummary(); s.State != txn.None {
			statements += s.Statements
		}
	}

	question := fmt.Sprintf("%s have a transaction open (%s). Quitting rolls them back and loses what they did. Quit anyway?",
		plural(len(open), "tab", "tabs"), plural(statements, "statement", "statements"))
	if len(open) == 1 {
		question = fmt.Sprintf("A tab has a transaction open (%s). Quitting rolls it back and loses what it did. Quit anyway?",
			plural(statements, "statement", "statements"))
	}

	home.askAboutTransactions(question, func() {
		go func() {
			rollbackAll(open, 3*time.Second)
			then()
		}()
	})

	return true
}

// rollbackAll rolls the transactions back, together, and waits for them, but not
// for longer than the time: a database that does not answer must not keep the
// person from leaving.
func rollbackAll(tables []*ResultsTable, wait time.Duration) {
	var group sync.WaitGroup

	for _, table := range tables {
		w := table.txw.Load()
		if w == nil {
			continue
		}

		group.Add(1)

		go func() {
			defer group.Done()

			_, _ = w.Rollback()
		}()
	}

	done := make(chan struct{})

	go func() {
		group.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(wait):
	}
}
