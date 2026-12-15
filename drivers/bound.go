package drivers

import "context"

// BoundQueryStreamer is a QueryStreamer that takes arguments for the
// placeholders of the query. The query holds the placeholders of the driver
// ($1, ?, @p1) and no value; the values are the arguments, which database/sql
// sends apart from the text. It is an optional capability: a driver without it
// is not offered parameters (see internal/params).
type BoundQueryStreamer interface {
	StreamBoundQuery(ctx context.Context, database, query string, args []any, maxRows int, onBatch func(QueryBatch) error) (QueryStreamResult, error)
}

// BoundStatementExecutor runs a statement that changes data, with arguments for
// its placeholders. See BoundQueryStreamer.
type BoundStatementExecutor interface {
	ExecuteBoundDMLStatement(ctx context.Context, database, query string, args []any) (string, error)
}

var (
	_ BoundQueryStreamer     = (*MySQL)(nil)
	_ BoundQueryStreamer     = (*Postgres)(nil)
	_ BoundQueryStreamer     = (*MSSQL)(nil)
	_ BoundQueryStreamer     = (*SQLite)(nil)
	_ BoundQueryStreamer     = (*ClickHouse)(nil)
	_ BoundStatementExecutor = (*MySQL)(nil)
	_ BoundStatementExecutor = (*Postgres)(nil)
	_ BoundStatementExecutor = (*MSSQL)(nil)
	_ BoundStatementExecutor = (*SQLite)(nil)
	_ BoundStatementExecutor = (*ClickHouse)(nil)
)

// SupportsParameters tells whether the driver can run a query with arguments,
// both for the rows it returns and for the statements that change data.
func SupportsParameters(driver Driver) bool {
	_, streams := driver.(BoundQueryStreamer)
	_, executes := driver.(BoundStatementExecutor)

	return streams && executes
}
