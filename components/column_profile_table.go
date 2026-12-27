package components

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/internal/colprofile"
	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/writeguard"
)

// profileCells are the values of a column of the records, without the header.
func profileCells(records [][]string, column int) []colprofile.Cell {
	if len(records) < 2 {
		return nil
	}

	cells := make([]colprofile.Cell, 0, len(records)-1)

	for _, row := range records[1:] {
		text, kind := cellmark.Decode(cellOf(row, column))
		cells = append(cells, colprofile.Cell{Text: text, Null: kind == cellmark.IsNull})
	}

	return cells
}

// profileOptions is how the values of a column are read: as the sort of the
// table reads them, so that "smallest" is the one that comes first when the
// column is sorted. A column that the driver says is text is never read as numbers.
func profileOptions(declared coltype.Kind) colprofile.Options {
	var options colprofile.Options

	if !declared.Textual() && !declared.Temporal() {
		options.Number = parseFloatValue
	}

	if !declared.Textual() && !declared.Numeric() {
		options.Instant = func(text string) (time.Time, bool) {
			instant, _, ok := parseInstant(text)

			return instant, ok
		}
	}

	return options
}

// unsafeInName is what a name that goes into a query may not hold. The
// quoting of the drivers does not double a quote that is in a name, so such a
// name is not put into a query at all.
const unsafeInName = "\"`[]'\\;\n\r\x00"

// wholeProfileQueries are the three questions that are asked of the database
// for the whole column: the counts, the number of different values, the
// smallest and the largest. They are three so that a type that cannot be
// compared (a JSON column has no DISTINCT in PostgreSQL) loses one figure, not all.
// ok is false when the names cannot be put in a query.
func wholeProfileQueries(quote func(string) string, tableName, column, where string) (queries [3]string, ok bool) {
	parts := strings.Split(tableName, ".")
	if len(parts) == 0 || len(parts) > 2 || column == "" {
		return queries, false
	}

	names := append([]string{column}, parts...)
	for _, name := range names {
		if name == "" || strings.ContainsAny(name, unsafeInName) {
			return queries, false
		}
	}

	quoted := make([]string, len(parts))
	for i, part := range parts {
		quoted[i] = quote(part)
	}

	from := " FROM " + strings.Join(quoted, ".")
	if where = strings.TrimSpace(where); where != "" {
		from += " " + where
	}

	c := quote(column)

	return [3]string{
		"SELECT COUNT(*), COUNT(" + c + ")" + from,
		"SELECT COUNT(DISTINCT " + c + ")" + from,
		"SELECT MIN(" + c + "), MAX(" + c + ")" + from,
	}, true
}

// statOf is the figure at the place of an answer, or why there is none.
func statOf(rows [][]string, err error, index int) wholeStat {
	if err != nil {
		return wholeStat{Err: err.Error()}
	}

	if len(rows) < 2 || index >= len(rows[1]) {
		return wholeStat{Err: "no answer"}
	}

	text, kind := cellmark.Decode(rows[1][index])
	if kind == cellmark.IsNull {
		return wholeStat{Value: "NULL"}
	}

	return wholeStat{Value: text}
}

// askWholeProfile asks the database the three questions, one after the other,
// and stops when its context does.
func askWholeProfile(ctx context.Context, driver drivers.Driver, database string, queries [3]string, filtered bool) (wholeProfile, error) {
	data := wholeProfile{Filtered: filtered}

	counts, _, countErr := driver.ExecuteQuery(ctx, database, queries[0])
	if ctx.Err() != nil {
		return data, ctx.Err()
	}

	distinct, _, distinctErr := driver.ExecuteQuery(ctx, database, queries[1])
	if ctx.Err() != nil {
		return data, ctx.Err()
	}

	extremes, _, extremeErr := driver.ExecuteQuery(ctx, database, queries[2])
	if ctx.Err() != nil {
		return data, ctx.Err()
	}

	data.Rows, data.NonNull = statOf(counts, countErr, 0), statOf(counts, countErr, 1)
	data.Distinct = statOf(distinct, distinctErr, 0)
	data.Min, data.Max = statOf(extremes, extremeErr, 0), statOf(extremes, extremeErr, 1)

	if countErr != nil && distinctErr != nil && extremeErr != nil {
		return data, errors.New(countErr.Error())
	}

	return data, nil
}

// openColumnProfile shows what the column of the cursor holds, for the rows that
// are loaded: the figures are made in the goroutine of the screen, from the rows
// that are there (a column of 100,000 values takes about ten milliseconds).
func (table *ResultsTable) openColumnProfile(selectedColumn int) {
	records := table.GetRecords()
	if len(records) < 2 || selectedColumn < 0 || selectedColumn >= len(records[0]) || table.Page == nil {
		table.SetError("Nothing to profile: the result has no rows.", nil)

		return
	}

	column := records[0][selectedColumn]
	profile := colprofile.Compute(profileCells(records, selectedColumn), profileOptions(table.columnKind(selectedColumn)))

	src := profileSource{
		column:  column,
		profile: profile,
		scope:   fmt.Sprintf("the %s rows that are loaded", thousands(len(records)-1)),
	}

	ctx, cancel := context.WithCancel(app.App.Context())
	src.closed = cancel
	src.askTable = table.wholeProfileAsker(ctx, selectedColumn)

	view := NewColumnProfileView(table.Page, src)
	view.Show(table)

	if table.Home != nil && table.Home.profileOpened != nil {
		table.Home.profileOpened(view)
	}
}

// wholeProfileAsker is the function that asks the database, or nil when it
// cannot be asked: only the Records of a table can (a result of a query is not a
// table), and only for a name that can be put into a query.
func (table *ResultsTable) wholeProfileAsker(ctx context.Context, column int) func(view *ColumnProfileView) {
	if table.DBDriver == nil || (table.Menu != nil && table.Menu.GetSelectedOption() != 1) {
		return nil
	}

	where := ""
	if table.Filter != nil {
		where = table.Filter.GetCurrentFilter()
	}
	if writeguard.CheckFilter(table.dialect(), where) != nil {
		return nil
	}

	queries, ok := wholeProfileQueries(table.DBDriver.FormatReference, table.GetTableName(), table.GetColumnNameByIndex(column), where)
	if !ok {
		return nil
	}

	driver, database, filtered := table.DBDriver, table.GetDatabaseName(), strings.TrimSpace(where) != ""

	return func(view *ColumnProfileView) {
		go func() {
			data, err := askWholeProfile(ctx, driver, database, queries, filtered)

			App.QueueUpdateDraw(func() {
				if view.Closed() || ctx.Err() != nil {
					return
				}

				if err != nil {
					view.SetWholeFailed(err.Error())

					return
				}

				view.SetWhole(data)
			})
		}()
	}
}
