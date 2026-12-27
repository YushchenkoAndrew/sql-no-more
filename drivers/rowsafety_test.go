package drivers

import (
	"context"
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"

	"github.com/jorgerojas26/lazysql/models"
)

func TestNilKeyValuesAreAskedForWithIsNull(t *testing.T) {
	key := []models.PrimaryKeyInfo{{Name: "a", Value: nil}, {Name: "b", Value: "x"}, {Name: "c", Value: nil}}
	db := &Postgres{}

	got := buildDeleteQuery("t", key, db)
	if want := `DELETE FROM t WHERE "a" IS NULL AND "b" = $1 AND "c" IS NULL`; got.Query != want || len(got.Args) != 1 {
		t.Errorf("delete = %q %v, want %q", got.Query, got.Args, want)
	}

	got = buildUpdateQuery("t", []models.CellValue{{Column: "b", Value: "y", Type: models.String}}, key, db)
	if want := `UPDATE t SET "b" = $1 WHERE "a" IS NULL AND "b" = $2 AND "c" IS NULL`; got.Query != want || len(got.Args) != 2 {
		t.Errorf("update = %q %v, want %q", got.Query, got.Args, want)
	}

	text := buildDeleteQueryString("t", key, db)
	if want := `DELETE FROM t WHERE "a" IS NULL AND "b" = 'x' AND "c" IS NULL`; text != want {
		t.Errorf("text = %q, want %q", text, want)
	}
}

func TestAStatementForOneRowIsRolledBackOtherwise(t *testing.T) {
	check := &models.RowCheck{MinAffected: 1, MaxAffected: 1}

	for _, affected := range []int64{0, 1, 2} {
		connection, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		mock.ExpectBegin()
		mock.ExpectExec("DELETE").WillReturnResult(sqlmock.NewResult(0, affected))
		if affected == 1 {
			mock.ExpectCommit()
		} else {
			mock.ExpectRollback()
		}

		err = queriesInTransaction(context.Background(), connection, []models.Query{{Query: "DELETE", Row: check}})
		var count *RowCountError
		if (affected == 1) != (err == nil) || (affected != 1 && !errors.As(err, &count)) {
			t.Errorf("%d rows: %v", affected, err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("%d rows: %v", affected, err)
		}
		connection.Close()
	}
}

// A count of rows that the server does not give is not taken for 1.
func TestAnUnknownRowCountRollsBack(t *testing.T) {
	connection, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	mock.ExpectBegin()
	mock.ExpectExec("DELETE").WillReturnResult(sqlmock.NewErrorResult(errors.New("no count")))
	mock.ExpectRollback()

	err = queriesInTransaction(context.Background(), connection, []models.Query{{Query: "DELETE", Row: &models.RowCheck{MinAffected: 1, MaxAffected: 1}}})
	if err == nil {
		t.Fatal("committed without a row count")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// The counting check refuses before the statement runs.
func TestRowsCountedFirstAreNotTouched(t *testing.T) {
	connection, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"c"}).AddRow(2))
	mock.ExpectRollback()

	err = queriesInTransaction(context.Background(), connection, []models.Query{{Query: "DELETE", Row: &models.RowCheck{CountQuery: "SELECT COUNT(*)", MinAffected: 1}}})
	var count *RowCountError
	if !errors.As(err, &count) || count.Rows != 2 {
		t.Fatalf("error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
