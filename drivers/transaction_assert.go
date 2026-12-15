package drivers

// The drivers that can keep a transaction. SQLite is opened with one connection,
// which a transaction would hold; ClickHouse has no transactions that this
// program can rely on.
var (
	_ TransactionBeginner = (*Postgres)(nil)
	_ TransactionBeginner = (*MySQL)(nil)
	_ TransactionBeginner = (*MSSQL)(nil)
)
