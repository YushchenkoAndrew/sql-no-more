package components

import (
	"slices"

	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/inspector"
)

// The fields of a row, as the sidebar, the JSON viewer, the preview and the
// Inspector see them. They are made in one place, so a field has the same name,
// value, type and keys wherever it is shown.

// inspectorColumn is what is known of a column, from the two places that know
// something about it.
type inspectorColumn struct {
	index int
	name  string
	// driver is what the driver said about the column of this result; the zero
	// Column when it did not say.
	driver coltype.Column
	// declared is the type of the column as the table declares it
	// ("character varying(20)"), from the metadata of a table; "" for the
	// result of a query.
	declared   string
	primaryKey bool
	foreignKey *inspector.ForeignKey
	// referencedBy is the columns of other tables that refer to this one.
	referencedBy []string
}

// column is the type of the column. The kind is the one the driver said, and
// when it did not say, the one that the declared type has. The name of the type
// is the declared one when there is one, because it says more than the name the
// driver reports ("character varying(20)", not "VARCHAR").
func (c inspectorColumn) column() coltype.Column {
	column := c.driver
	column.Name = c.name

	if c.declared != "" {
		if column.Type.Kind == coltype.KindUnknown {
			column.Type = coltype.Parse(c.declared)
		}

		column.TypeName = c.declared
	}

	return column
}

// field is the cell of the column with the text, as a field.
func (c inspectorColumn) field(text string, null bool) inspector.Field {
	return inspector.Field{
		Column:     c.index,
		Name:       c.name,
		Text:       text,
		Null:       null,
		Type:       c.column(),
		PrimaryKey: c.primaryKey,
		ForeignKey: c.foreignKey,

		ReferencedBy: c.referencedBy,
	}
}

// referencedByColumn is, for each column of the table, the columns of other
// tables that refer to it, as table.column, in the order of the entries and
// without a column twice (a key of several columns names each of its columns).
func referencedByColumn(entries []referencingTableEntry, useSchemas bool) map[string][]string {
	if len(entries) == 0 {
		return nil
	}

	result := map[string][]string{}

	for _, entry := range entries {
		for _, pair := range entry.pairs() {
			label := entry.QualifiedTable(useSchemas) + "." + pair.Column

			if slices.Contains(result[pair.ReferencedColumn], label) {
				continue
			}

			result[pair.ReferencedColumn] = append(result[pair.ReferencedColumn], label)
		}
	}

	return result
}

// jsonFieldOf is the field as the JSON viewer gets it.
func jsonFieldOf(field inspector.Field) jsonField {
	return jsonField{name: field.Name, text: field.Text, null: field.Null, kind: field.Type.Kind()}
}

// jsonRecordOf is the fields of a row as the JSON viewer gets them.
func jsonRecordOf(fields []inspector.Field) jsonRecord {
	record := make(jsonRecord, len(fields))
	for i, field := range fields {
		record[i] = jsonFieldOf(field)
	}

	return record
}
