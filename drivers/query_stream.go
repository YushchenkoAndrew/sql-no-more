package drivers

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/internal/coltype"
)

const (
	queryStreamBatchSize  = 100
	queryStreamFlushEvery = 50 * time.Millisecond
)

// QueryBatch is a database-neutral batch of rows returned by a streamed query.
// Drivers emit column names with every batch so consumers do not need to know
// anything about the driver's database library.
//
// ColumnInfo says what the columns are (their types and whether they can be
// NULL). It is read before the first row, so the first batch has it and so does
// every later one, and it is nil when the producer does not know (a driver
// without it, a test). When it is set it has one entry for each of Columns, with
// the same names.
type QueryBatch struct {
	Columns    []string
	ColumnInfo []coltype.Column
	Rows       [][]string
}

// QueryStreamResult describes the rows consumed by StreamQuery. Columns is
// populated even when the query returns no rows. Truncated means the stream
// found one lookahead row beyond maxRows; that row is never included in a
// QueryBatch.
type QueryStreamResult struct {
	Columns []string
	// ColumnInfo is what QueryBatch.ColumnInfo is, for a result that has no
	// batch to carry it (a query that returns no rows).
	ColumnInfo []coltype.Column
	Rows       int
	Truncated  bool
	// MoreResults means that the server had more to send after the result that
	// was read (the query held several statements): it is not shown.
	// SkippedResultSets counts those with rows where they can be counted.
	MoreResults       bool
	SkippedResultSets int
}

// QueryStreamer is the driver-facing contract used by interactive SQL editor
// queries. It deliberately contains no terminal UI types: the caller owns
// rendering and applies backpressure by returning from onBatch only after a
// batch has been handled.
type QueryStreamer interface {
	StreamQuery(ctx context.Context, database, query string, maxRows int, onBatch func(QueryBatch) error) (QueryStreamResult, error)
}

var errNilQueryBatchHandler = errors.New("query stream batch handler is nil")

// streamQuery incrementally reads rows from a database/sql result. A finite
// maxRows consumes at most maxRows rows for display plus one lookahead row to
// determine whether the result is truncated. maxRows == 0 means unlimited.
func streamQuery(ctx context.Context, connection editorConnection, query string, maxRows int, onBatch func(QueryBatch) error) (QueryStreamResult, error) {
	return streamQueryWithScanner(ctx, connection, query, maxRows, onBatch, newQueryRowScanner())
}

func streamQueryWithScanner(ctx context.Context, connection editorConnection, query string, maxRows int, onBatch func(QueryBatch) error, scanRow func(*sql.Rows, int) ([]string, error)) (QueryStreamResult, error) {
	return streamBoundQueryWithScanner(ctx, connection, query, nil, maxRows, onBatch, scanRow)
}

// streamBoundQueryWithScanner is streamQueryWithScanner for a query that has
// placeholders: args are what the database/sql driver is given for them, so the
// values are never part of the text of the query.
func streamBoundQueryWithScanner(ctx context.Context, connection editorConnection, query string, args []any, maxRows int, onBatch func(QueryBatch) error, scanRow func(*sql.Rows, int) ([]string, error)) (streamResult QueryStreamResult, returnErr error) {
	if onBatch == nil {
		return QueryStreamResult{}, errNilQueryBatchHandler
	}
	if maxRows < 0 {
		return QueryStreamResult{}, errors.New("query stream max rows cannot be negative")
	}
	// Own the query context so a consumer failure (for example a full export
	// disk) can interrupt a reader blocked in Next before attempting Close.
	ctx, cancel := context.WithCancel(contextOrBackground(ctx))
	defer cancel()
	pool, isPool := connection.(*sql.DB)
	if connection == nil || (isPool && pool == nil) {
		return QueryStreamResult{}, errors.New("database connection is nil")
	}

	rows, err := connection.QueryContext(ctx, query, args...)
	if err != nil {
		return QueryStreamResult{}, err
	}

	defer func() {
		if err := rows.Err(); err != nil && returnErr == nil {
			returnErr = err
		}
	}()

	columns, err := rows.Columns()
	if err != nil {
		_ = rows.Close()
		return QueryStreamResult{}, err
	}

	result := QueryStreamResult{
		Columns:    append([]string(nil), columns...),
		ColumnInfo: resultColumns(rows, columns),
	}
	batch := make([][]string, 0, queryStreamBatchSize)

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}

		current := QueryBatch{
			Columns:    result.Columns,
			ColumnInfo: result.ColumnInfo,
			Rows:       batch,
		}
		if err := onBatch(current); err != nil {
			return err
		}
		batch = make([][]string, 0, queryStreamBatchSize)
		return nil
	}

	// flushBeforeReturn makes rows received before a scan/driver error visible
	// even when the batch did not reach the normal size or time threshold.
	finish := func(streamErr error) (QueryStreamResult, error) {
		if err := flush(); err != nil {
			return result, err
		}
		return result, streamErr
	}

	// database/sql exposes a blocking Next method, so row acquisition runs in a
	// small reader goroutine. The unbuffered row channel preserves backpressure;
	// the caller can still flush a partial batch on the timer while the reader
	// waits for a slow next row.
	rowCh := make(chan []string)
	readerDone := make(chan readResult, 1)
	readerStopped := make(chan struct{})
	stopReader := func() {
		cancel()
		// Only the reader may call Next/Scan/Close. Concurrent Close races
		// with database/sql's RawBytes scan bookkeeping. Cancellation unblocks
		// Next; joining ensures the connection is released before returning.
		<-readerStopped
	}

	go func() {
		defer close(readerStopped)
		defer rows.Close()
		sendResult := func(read readResult) {
			// Signal completion only after the connection has been released.
			_ = rows.Close()
			readerDone <- read
		}
		readRows := 0
		for {
			if err := ctx.Err(); err != nil {
				sendResult(readResult{err: err})
				return
			}
			if !rows.Next() {
				sendResult(readLaterResults(rows, connection))
				return
			}

			// Calling Next once after maxRows is intentional: the current row is
			// the lookahead used to distinguish an exact result from truncation.
			// Do not scan or emit it.
			if maxRows > 0 && readRows >= maxRows {
				sendResult(readResult{truncated: true})
				return
			}

			row, err := scanRow(rows, len(columns))
			if err != nil {
				sendResult(readResult{err: err})
				return
			}
			readRows++

			select {
			case rowCh <- row:
			case <-ctx.Done():
				sendResult(readResult{err: ctx.Err()})
				return
			}
		}
	}()

	timer := time.NewTimer(queryStreamFlushEvery)
	defer timer.Stop()
	resetTimer := func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(queryStreamFlushEvery)
	}

	for {
		if err := ctx.Err(); err != nil {
			stopReader()
			return finish(err)
		}
		select {
		case row := <-rowCh:
			batch = append(batch, row)
			result.Rows++
			if len(batch) >= queryStreamBatchSize {
				if err := flush(); err != nil {
					stopReader()
					return result, err
				}
				resetTimer()
			}

		case read := <-readerDone:
			result.MoreResults, result.SkippedResultSets = read.more, read.skipped
			if read.err != nil {
				return finish(read.err)
			}
			result.Truncated = read.truncated
			return finish(nil)

		case <-timer.C:
			if len(batch) > 0 {
				if err := flush(); err != nil {
					stopReader()
					return result, err
				}
			}
			timer.Reset(queryStreamFlushEvery)

		case <-ctx.Done():
			stopReader()
			return finish(ctx.Err())
		}
	}
}

type readResult struct {
	err       error
	truncated bool
	more      bool
	skipped   int
}

// resultSetDrainer marks a connection whose later result sets must be read one
// by one: closing on the first cancels the statements that follow it.
type resultSetDrainer struct{ editorConnection }

// readLaterResults ends a result that was read to its last row. A query with
// several statements has more to send: it is received, so that every statement
// runs and the error of a later one is not lost.
func readLaterResults(rows *sql.Rows, connection editorConnection) readResult {
	read := readResult{err: rows.Err()}
	if read.err != nil {
		return read
	}

	// database/sql closes the rows by itself when nothing follows.
	if _, err := rows.Columns(); err != nil {
		return read
	}
	read.more = true

	if _, ok := connection.(resultSetDrainer); ok {
		for rows.NextResultSet() {
			if columns, err := rows.Columns(); err == nil && len(columns) > 0 {
				read.skipped++
			}
			for rows.Next() {
			}
		}
		read.err = rows.Err()

		return read
	}

	// lib/pq and go-sql-driver/mysql receive the rest when the rows are closed,
	// and return the error there. NextResultSet is not used for MySQL: after an
	// error it waits for ever for packets that do not come.
	read.err = rows.Close()

	return read
}

// streamCell makes the cell of a value of an interactive result: the marker of
// NULL for NULL, the text otherwise (text that looks like a marker is escaped,
// see internal/cellmark). database/sql sets RawBytes to nil for NULL. It can
// also hand an empty string over as nil when the driver returns it as a Go
// string and nothing was scanned into the buffer before; that case is not
// handled here (R8 reads the driver value itself and tells the two apart).
func streamCell(value sql.RawBytes) string {
	if value == nil {
		return cellmark.Null
	}

	return cellmark.Text(string(value))
}

// newQueryRowScanner makes the function that reads a row of the result. It
// keeps the places the values are scanned into and uses them for every row, so
// a row costs the strings it returns and nothing else. The function is for one
// reader: the stream reads its rows from a single goroutine.
func newQueryRowScanner() func(*sql.Rows, int) ([]string, error) {
	var (
		values    []sql.RawBytes
		arguments []any
	)

	return func(rows *sql.Rows, columnCount int) ([]string, error) {
		if len(values) != columnCount {
			values = make([]sql.RawBytes, columnCount)
			arguments = make([]any, columnCount)

			for i := range values {
				arguments[i] = &values[i]
			}
		}

		if err := rows.Scan(arguments...); err != nil {
			return nil, err
		}

		row := make([]string, columnCount)
		for i, value := range values {
			row[i] = streamCell(value)
		}

		return row, nil
	}
}
