package components

import (
	"slices"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/models"
)

// keyValue is a cell of the records as the value to look a row up by: nil for
// NULL, which a condition has to ask for with IS NULL, and the text of the cell
// without the marks of internal/cellmark otherwise.
func keyValue(cell string) any {
	text, kind := cellmark.Decode(cell)
	if kind == cellmark.IsNull {
		return nil
	}

	return text
}

// primaryKeyInfo makes the WHERE of a row: its primary key columns, or every
// column when the key is not known or is not part of the result.
func primaryKeyInfo(headers, row, primaryKeys []string) []models.PrimaryKeyInfo {
	info := make([]models.PrimaryKeyInfo, 0, len(primaryKeys))

	for _, name := range primaryKeys {
		index := slices.Index(headers, name)
		if index < 0 || index >= len(row) {
			info = info[:0]
			break
		}

		info = append(info, models.PrimaryKeyInfo{Name: name, Value: keyValue(row[index])})
	}

	if len(info) > 0 {
		return info
	}

	for index, name := range headers {
		if index >= len(row) {
			break
		}

		info = append(info, models.PrimaryKeyInfo{Name: name, Value: keyValue(row[index])})
	}

	return info
}

// formatDeleteQuery puts WHERE of a DELETE statement on its own line and ends
// it with a semicolon.
func formatDeleteQuery(query string) string {
	query = strings.TrimSuffix(strings.TrimSpace(query), ";")

	if whereAt := strings.LastIndex(query, " WHERE "); whereAt >= 0 {
		return query[:whereAt] + "\nWHERE " + query[whereAt+len(" WHERE "):] + ";"
	}

	return query + ";"
}
