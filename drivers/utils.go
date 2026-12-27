package drivers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/models"
)

func pageSizeAndFetchLimit(limit int) (pageSize, fetchLimit int) {
	pageSize = limit
	if pageSize <= 0 {
		pageSize = DefaultRowLimit
	}
	return pageSize, pageSize + 1
}

func newPageResult(rows [][]string, query string, pageSize int) PageResult {
	if pageSize <= 0 {
		pageSize = DefaultRowLimit
	}
	if len(rows) <= 1 {
		return PageResult{Rows: rows, Query: query}
	}

	dataRows := rows[1:]
	hasNextPage := len(dataRows) > pageSize
	if !hasNextPage {
		return PageResult{Rows: rows, Query: query}
	}

	visibleRows := make([][]string, 0, pageSize+1)
	visibleRows = append(visibleRows, rows[0])
	visibleRows = append(visibleRows, dataRows[:pageSize]...)

	return PageResult{
		Rows:        visibleRows,
		Query:       query,
		HasNextPage: true,
	}
}

func queriesInTransaction(ctx context.Context, db *sql.DB, queries []models.Query) (err error) {
	ctx = contextOrBackground(ctx)
	trx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		rErr := trx.Rollback()
		// sql.ErrTxDone is returned when trx.Commit was already called
		if !errors.Is(rErr, sql.ErrTxDone) {
			err = errors.Join(err, rErr)
		}
	}()

	for i, query := range queries {
		if err := execChecked(ctx, trx, i+1, query); err != nil {
			return err
		}
	}
	if err := trx.Commit(); err != nil {
		return err
	}
	return nil
}

func buildInsertQueryString(formattedTableName string, columns []string, values []any, driver Driver) string {
	sanitizedValues := make([]string, len(values))

	for i, v := range values {
		sanitizedValues[i] = fmt.Sprintf("%v", driver.FormatArgForQueryString(v))
	}

	queryStr := "INSERT INTO " + formattedTableName
	queryStr += fmt.Sprintf(" (%s) VALUES (%s)", strings.Join(columns, ", "), strings.Join(sanitizedValues, ", "))

	return queryStr
}

func buildInsertQuery(formattedTableName string, values []models.CellValue, driver Driver) models.Query {
	cols := make([]string, 0, len(values))
	args := make([]any, 0, len(values))
	placeholders := make([]string, 0, len(values))

	index := 1

	for _, value := range values {
		if value.Type != models.Default {
			cols = append(cols, driver.FormatReference(value.Column))
		}

		if value.Value != nil && value.Type != models.Default {
			placeholders = append(placeholders, driver.FormatPlaceholder(index))
			args = append(args, driver.FormatArg(value.Value, value.Type))
			index++
		}
	}

	queryStr := "INSERT INTO " + formattedTableName
	queryStr += fmt.Sprintf(" (%s) VALUES (%s)", strings.Join(cols, ", "), strings.Join(placeholders, ", "))

	newQuery := models.Query{
		Query: queryStr,
		Args:  args,
	}

	return newQuery
}

func buildUpdateQueryString(sanitizedTableName string, colNames []string, args []any, primaryKeyInfo []models.PrimaryKeyInfo, driver Driver) string {
	queryStr := "UPDATE " + sanitizedTableName

	for i, colName := range colNames {
		separator := ", "
		if i == 0 {
			separator = " SET "
		}
		queryStr += fmt.Sprintf("%s%s = %s", separator, driver.FormatReference(colName), driver.FormatArgForQueryString(args[i]))
	}

	return queryStr + keyConditionString(primaryKeyInfo, driver)
}

func buildUpdateQuery(sanitizedTableName string, values []models.CellValue, primaryKeyInfo []models.PrimaryKeyInfo, driver Driver) models.Query {
	if len(primaryKeyInfo) == 0 {
		return models.Query{Query: "", Args: nil}
	}

	argsWithoutDefaults := []models.CellValue{}

	for _, arg := range values {
		if arg.Type != models.Default {
			argsWithoutDefaults = append(argsWithoutDefaults, arg)
		}
	}

	placeholders := buildPlaceholders(values, driver)

	sanitizedCols := []string{}
	for _, value := range values {
		sanitizedCols = append(sanitizedCols, driver.FormatReference(value.Column))
	}

	sanitizedArgs := make([]any, len(argsWithoutDefaults))
	for i, arg := range argsWithoutDefaults {
		if arg.Type != models.Default {
			sanitizedArgs[i] = driver.FormatArg(arg.Value, arg.Type)
		}
	}

	queryStr := "UPDATE " + sanitizedTableName

	for i, sanitizedCol := range sanitizedCols {
		placeholder := placeholders[i]
		reference := sanitizedCol
		if i == 0 {
			queryStr += fmt.Sprintf(" SET %s = %s", reference, placeholder)
		} else {
			queryStr += fmt.Sprintf(", %s = %s", reference, placeholder)
		}
	}

	where, whereArgs := keyCondition(primaryKeyInfo, driver, len(argsWithoutDefaults)+1)
	queryStr += where
	sanitizedArgs = append(sanitizedArgs, whereArgs...)

	logger.Info("buildUpdateQueryString", map[string]any{"queryStr": queryStr, "sanitizedArgs": sanitizedArgs})

	newQuery := models.Query{
		Query: queryStr,
		Args:  sanitizedArgs,
	}

	return newQuery
}

func buildDeleteQueryString(sanitizedTableName string, primaryKeyInfo []models.PrimaryKeyInfo, driver Driver) string {
	return "DELETE FROM " + sanitizedTableName + keyConditionString(primaryKeyInfo, driver)
}

func buildDeleteQuery(formattedTableName string, primaryKeyInfo []models.PrimaryKeyInfo, driver Driver) models.Query {
	if len(primaryKeyInfo) == 0 {
		return models.Query{Query: "", Args: nil}
	}

	where, args := keyCondition(primaryKeyInfo, driver, 1)

	return models.Query{
		Query: "DELETE FROM " + formattedTableName + where,
		Args:  args,
	}
}

func getColNamesAndArgsAsString(values []models.CellValue) ([]string, []any) {
	cols := []string{}
	v := []any{}

	for _, cell := range values {

		cols = append(cols, cell.Column)

		switch cell.Type {
		case models.Empty:
			v = append(v, "")
		case models.Null:
			v = append(v, "NULL")
		case models.Default:
			v = append(v, "DEFAULT")
		default:
			v = append(v, cell.Value)
		}
	}

	return cols, v
}

func buildPlaceholders(values []models.CellValue, driver Driver) []string {
	placeholders := []string{}

	index := 1

	for _, cell := range values {
		switch cell.Type {
		// case models.Empty:
		// placeholders = append(placeholders, "")
		// case models.Null:
		// 	placeholders = append(placeholders, "NULL")
		case models.Default:
			placeholders = append(placeholders, "DEFAULT")
			index--
		default:
			placeholders = append(placeholders, driver.FormatPlaceholder(index))
			index++
		}
	}
	return placeholders
}

// ReferencingTablesHeader is the shape every driver returns from
// GetReferencingTables, so the UI does not need per-provider normalization.
var ReferencingTablesHeader = []string{
	"constraint_name",
	"table_schema",
	"table_name",
	"column_name",
	"referenced_column_name",
}

// scanReferencingTables reads rows shaped like ReferencingTablesHeader and
// prepends that header, mirroring the [][]string convention of the other
// table information getters.
func scanReferencingTables(rows *sql.Rows) ([][]string, error) {
	results := [][]string{append([]string(nil), ReferencingTablesHeader...)}

	for rows.Next() {
		var constraintName, tableSchema, tableName, columnName, referencedColumn sql.NullString

		if err := rows.Scan(&constraintName, &tableSchema, &tableName, &columnName, &referencedColumn); err != nil {
			return nil, err
		}

		results = append(results, []string{
			constraintName.String,
			tableSchema.String,
			tableName.String,
			columnName.String,
			referencedColumn.String,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return results, nil
}
