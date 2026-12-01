package components

import (
	"slices"
	"strings"

	"github.com/jorgerojas26/lazysql/models"
)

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

		info = append(info, models.PrimaryKeyInfo{Name: name, Value: row[index]})
	}

	if len(info) > 0 {
		return info
	}

	for index, name := range headers {
		if index >= len(row) {
			break
		}

		info = append(info, models.PrimaryKeyInfo{Name: name, Value: row[index]})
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
