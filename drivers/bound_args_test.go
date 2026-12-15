package drivers

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"reflect"
	"sync"
	"testing"
)

// recorder is a database/sql driver that remembers what it was asked and gives
// one row back, so a test can see exactly what reached the database.
type recorder struct {
	mu    sync.Mutex
	query string
	args  []driver.NamedValue
}

func (r *recorder) Open(string) (driver.Conn, error) { return &recorderConn{r}, nil }

type recorderConn struct{ r *recorder }

func (c *recorderConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *recorderConn) Close() error                        { return nil }
func (c *recorderConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }

func (c *recorderConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.r.mu.Lock()
	defer c.r.mu.Unlock()

	c.r.query, c.r.args = query, append([]driver.NamedValue(nil), args...)

	return &oneRow{}, nil
}

type oneRow struct{ done bool }

func (r *oneRow) Columns() []string { return []string{"v"} }
func (r *oneRow) Close() error      { return nil }
func (r *oneRow) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	dest[0] = []byte("x")

	return nil
}

func openRecorder(t *testing.T) (*sql.DB, *recorder) {
	t.Helper()

	rec := &recorder{}
	name := "recorder-" + t.Name()
	sql.Register(name, rec)

	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	return db, rec
}

func argValues(args []driver.NamedValue) []any {
	var out []any
	for _, a := range args {
		out = append(out, a.Value)
	}

	return out
}

func TestAStreamedQueryHasNoArgumentsUnlessGivenSome(t *testing.T) {
	db, rec := openRecorder(t)

	var rows int
	count := func(b QueryBatch) error { rows += len(b.Rows); return nil }

	if _, err := streamQuery(context.Background(), db, "select 1", 10, count); err != nil {
		t.Fatal(err)
	}
	if rec.query != "select 1" || len(rec.args) != 0 || rows != 1 {
		t.Fatalf("query %q args %v rows %d", rec.query, rec.args, rows)
	}
}

func TestABoundStreamedQuerySendsTheValuesAsArguments(t *testing.T) {
	db, rec := openRecorder(t)

	args := []any{int64(7), "O'Brien'; drop table users; --", nil, true, 1.5}

	var rows int
	count := func(b QueryBatch) error { rows += len(b.Rows); return nil }

	_, err := streamBoundQueryWithScanner(context.Background(), db, "select * from t where a = $1 and b = $2 and c = $3 and d = $4 and e = $5", args, 10, count, newQueryRowScanner())
	if err != nil {
		t.Fatal(err)
	}

	if rec.query != "select * from t where a = $1 and b = $2 and c = $3 and d = $4 and e = $5" {
		t.Fatalf("the query was changed: %q", rec.query)
	}
	if !reflect.DeepEqual(argValues(rec.args), args) {
		t.Fatalf("args = %#v, want %#v", argValues(rec.args), args)
	}
	if rows != 1 {
		t.Fatalf("rows = %d", rows)
	}
}
