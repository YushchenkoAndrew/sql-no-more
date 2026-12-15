package params

import (
	"testing"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func formOf(sql string) *Form {
	return NewForm(Find(sqlstmt.Postgres, sql), nil)
}

func TestFormStartsEmptyAndAuto(t *testing.T) {
	f := formOf(`select $1, $2`)
	if len(f.Rows) != 2 || f.Active != 0 {
		t.Fatalf("rows = %d, active = %d", len(f.Rows), f.Active)
	}
	for _, r := range f.Rows {
		if r.Value.Kind != Auto || r.Value.Text != "" || r.Problem != "" {
			t.Fatalf("row = %+v", r)
		}
	}
	if f.FirstInvalid() != -1 {
		t.Fatal("an empty auto value is valid")
	}
}

func TestFormMoveGoesRound(t *testing.T) {
	f := formOf(`select $1, $2, $3`)
	f.Move(1)
	f.Move(1)
	f.Move(1)
	if f.Active != 0 {
		t.Fatalf("active = %d", f.Active)
	}
	f.Move(-1)
	if f.Active != 2 {
		t.Fatalf("active = %d", f.Active)
	}
	(&Form{}).Move(1) // no rows: nothing happens
}

func TestFormChecksTheValueAsItIsTypedAndWhenTheKindChanges(t *testing.T) {
	f := formOf(`select $1`)
	f.SetText(0, "abc")
	if f.FirstInvalid() != -1 {
		t.Fatal("auto takes any text")
	}
	f.CycleKind(0) // text
	f.CycleKind(0) // integer
	if f.Rows[0].Value.Kind != Integer || f.Rows[0].Problem == "" || f.FirstInvalid() != 0 {
		t.Fatalf("row = %+v", f.Rows[0])
	}
	f.SetText(0, "12")
	if f.Rows[0].Problem != "" || f.FirstInvalid() != -1 {
		t.Fatalf("row = %+v", f.Rows[0])
	}
}

func TestFormCycleKindGoesThroughAllAndBack(t *testing.T) {
	f := formOf(`select $1`)
	seen := map[Kind]bool{}
	for i := 0; i < len(Kinds()); i++ {
		seen[f.Rows[0].Value.Kind] = true
		f.CycleKind(0)
	}
	if len(seen) != len(Kinds()) || f.Rows[0].Value.Kind != Auto {
		t.Fatalf("seen %d kinds, ended on %v", len(seen), f.Rows[0].Value.Kind)
	}
}

func TestFormNullKeepsTheTextAndGivesBackTheKind(t *testing.T) {
	f := formOf(`select $1`)
	f.CycleKind(0) // text
	f.CycleKind(0) // integer
	f.SetText(0, "oops")
	f.ToggleNull(0)
	if f.Rows[0].Value.Kind != Null || f.Rows[0].Problem != "" || f.FirstInvalid() != -1 {
		t.Fatalf("row = %+v", f.Rows[0])
	}
	if f.Rows[0].Value.Text != "oops" {
		t.Fatal("the text is kept, to come back to")
	}
	f.ToggleNull(0)
	if f.Rows[0].Value.Kind != Integer || f.Rows[0].Problem == "" {
		t.Fatalf("row = %+v", f.Rows[0])
	}
}

func TestFormNullFromRememberedValueComesBackToAuto(t *testing.T) {
	found := Find(sqlstmt.Postgres, `select $1`)
	f := NewForm(found, map[string]Value{"$1": {Null, ""}})
	f.ToggleNull(0)
	if f.Rows[0].Value.Kind != Auto {
		t.Fatalf("kind = %v", f.Rows[0].Value.Kind)
	}
}

func TestFormTakesRememberedValuesOfItsParametersOnly(t *testing.T) {
	found := Find(sqlstmt.Postgres, `select $1, $2`)
	f := NewForm(found, map[string]Value{
		"$1": {Integer, "7"},
		"$2": {Integer, "seven"},
		"$9": {Text, "not here"},
	})
	if f.Rows[0].Value != (Value{Integer, "7"}) || f.Rows[0].Problem != "" {
		t.Fatalf("row 0 = %+v", f.Rows[0])
	}
	if f.Rows[1].Problem == "" || f.FirstInvalid() != 1 {
		t.Fatalf("row 1 = %+v", f.Rows[1])
	}
	if _, ok := f.Values()["$9"]; ok {
		t.Fatal("a parameter the statement does not have")
	}
	if len(f.Values()) != 2 {
		t.Fatalf("values = %v", f.Values())
	}
}

func TestFormIgnoresRowsOutOfRange(t *testing.T) {
	f := formOf(`select $1`)
	f.SetText(-1, "x")
	f.SetText(5, "x")
	f.CycleKind(5)
	f.ToggleNull(-3)
	if f.Rows[0].Value != (Value{Auto, ""}) {
		t.Fatalf("row = %+v", f.Rows[0])
	}
}

func TestFormValuesFeedBind(t *testing.T) {
	sql := `select * from t where a = $1 and b = $2`
	found := Find(sqlstmt.Postgres, sql)
	f := NewForm(found, nil)
	f.SetText(0, "5")
	f.Move(1)
	f.ToggleNull(1)
	got, err := Bind(sql, found, f.Values(), dollar)
	if err != nil {
		t.Fatal(err)
	}
	if got.SQL != sql || len(got.Args) != 2 || got.Args[0] != int64(5) || got.Args[1] != nil {
		t.Fatalf("got %+v", got)
	}
}
