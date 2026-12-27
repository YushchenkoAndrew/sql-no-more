// Edits and deletes made in the table view are each about one row. The WHERE is
// made of what was read from that row, and the transaction proves that it
// matched one row and no other before it commits.

package drivers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jorgerojas26/lazysql/models"
)

// RowCountError is a statement for one row that would have changed another
// number of rows. Nothing of its transaction is applied.
type RowCountError struct {
	// Statement is the number of the statement in the batch, from 1.
	Statement int
	Rows      int64
}

func (e *RowCountError) Error() string {
	return fmt.Sprintf("nothing was applied: change %d matches %d rows instead of 1. "+
		"The row was changed or deleted since it was read, is the same as another row, "+
		"or holds a value that cannot be compared exactly. Refresh the table, or use a query", e.Statement, e.Rows)
}

// keyCondition is the WHERE of one row, with a placeholder for each value from
// the number first. A nil value is NULL, which = never matches.
func keyCondition(key []models.PrimaryKeyInfo, driver Driver, first int) (string, []any) {
	condition, args := "", []any{}

	for i, column := range key {
		joint := " AND "
		if i == 0 {
			joint = " WHERE "
		}

		if column.Value == nil {
			condition += joint + driver.FormatReference(column.Name) + " IS NULL"
			continue
		}

		condition += joint + driver.FormatReference(column.Name) + " = " + driver.FormatPlaceholder(first+len(args))
		args = append(args, column.Value)
	}

	return condition, args
}

// keyConditionString is keyCondition with the values written into it, for a
// statement that the person reads.
func keyConditionString(key []models.PrimaryKeyInfo, driver Driver) string {
	condition := ""

	for i, column := range key {
		joint := " AND "
		if i == 0 {
			joint = " WHERE "
		}

		if column.Value == nil {
			condition += joint + driver.FormatReference(column.Name) + " IS NULL"
			continue
		}

		condition += fmt.Sprintf("%s%s = %s", joint, driver.FormatReference(column.Name), driver.FormatArgForQueryString(column.Value))
	}

	return condition
}

// execChecked runs one statement of a transaction and, when it is for one row,
// makes sure that it was.
func execChecked(ctx context.Context, trx *sql.Tx, number int, query models.Query) error {
	if query.Query == "" {
		return errors.New("nothing was applied: there are no values to find a row by")
	}

	check := query.Row
	if check != nil && check.CountQuery != "" {
		var rows int64
		if err := trx.QueryRowContext(ctx, check.CountQuery, check.CountArgs...).Scan(&rows); err != nil {
			return err
		}
		if rows != 1 {
			return &RowCountError{Statement: number, Rows: rows}
		}
	}

	result, err := trx.ExecContext(ctx, query.Query, query.Args...)
	if err != nil || check == nil {
		return err
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("nothing was applied: the number of changed rows is not known: %w", err)
	}
	if rows < check.MinAffected || (check.MaxAffected > 0 && rows > check.MaxAffected) {
		return &RowCountError{Statement: number, Rows: rows}
	}

	return nil
}

// countedFirst is the check for a server whose count of affected rows cannot be
// trusted to say how many rows matched: they are counted, and held, first.
// table is as it is written after FROM, with what locks the rows.
func countedFirst(table, suffix string, key []models.PrimaryKeyInfo, driver Driver, minAffected, maxAffected int64) *models.RowCheck {
	where, args := keyCondition(key, driver, 1)

	return &models.RowCheck{
		CountQuery:  "SELECT COUNT(*) FROM " + table + where + suffix,
		CountArgs:   args,
		MinAffected: minAffected,
		MaxAffected: maxAffected,
	}
}
