package components

import (
	"testing"

	"github.com/jorgerojas26/lazysql/internal/coltype"
)

func description(rows ...[]string) [][]string {
	return append([][]string{{"column_name", "data_type"}}, rows...)
}

func liveInfo(pairs ...string) ([]string, []coltype.Column) {
	var header []string
	var info []coltype.Column

	for i := 0; i < len(pairs); i += 2 {
		header = append(header, pairs[i])
		info = append(info, coltype.Column{Name: pairs[i], TypeName: pairs[i+1], Type: coltype.Parse(pairs[i+1])})
	}

	return header, info
}

func TestSchemaWatchSaysWhenTheCachedColumnsAreNotTheTables(t *testing.T) {
	var w schemaWatch

	id := tableIdentity("db", "public.orders")

	header, info := liveInfo("id", "INT4", "total", "NUMERIC", "note", "TEXT")
	w.setLive(id, header, info)

	if w.evaluate(id) {
		t.Fatal("nothing is cached yet: nothing to say")
	}

	w.setCached(id, description([]string{"id", "integer"}, []string{"total", "numeric"}))

	if !w.evaluate(id) || len(w.drift.Added) != 1 || w.drift.Added[0] != "note" {
		t.Fatalf("a column came: %+v", w.drift)
	}

	if w.evaluate(id) {
		t.Fatal("the same drift is not news")
	}

	// The schema is read again: the drift is gone, and that is news too.
	w.setCached(id, description([]string{"id", "integer"}, []string{"total", "numeric"}, []string{"note", "text"}))

	if !w.evaluate(id) || !w.drift.Empty() {
		t.Fatalf("the cache is right again: %+v", w.drift)
	}
}

func TestSchemaWatchNeverComparesTheColumnsOfTwoTables(t *testing.T) {
	var w schemaWatch

	a, b := tableIdentity("db", "a"), tableIdentity("db", "b")

	header, info := liveInfo("x", "INT")
	w.setLive(a, header, info)
	w.setCached(b, description([]string{"y", "int"}))

	if w.evaluate(a) || w.evaluate(b) || !w.drift.Empty() {
		t.Fatalf("columns of different tables: %+v", w.drift)
	}

	// The table that is open changes to b: a's rows are not b's.
	if w.evaluate(b) {
		t.Fatal("still nothing")
	}
}

func TestSchemaWatchTakesNothingFromAnUnreadableOrEmptyDescription(t *testing.T) {
	var w schemaWatch

	id := tableIdentity("db", "v")
	header, info := liveInfo("a", "INT", "b", "TEXT")
	w.setLive(id, header, info)

	// A materialized view that the description does not list.
	w.setCached(id, description())

	if w.evaluate(id) {
		t.Fatal("no columns cached is not 'all columns are new'")
	}

	// A description of another shape.
	w.setCached(id, [][]string{{"what", "ever"}, {"a", "b"}})

	if w.evaluate(id) {
		t.Fatal("a shape that is not known is not a change")
	}
}

func TestSchemaWatchKnowsTheNamesWhenTheDriverGaveNoTypes(t *testing.T) {
	var w schemaWatch

	id := tableIdentity("db", "t")
	w.setLive(id, []string{"id", "extra"}, nil)
	w.setCached(id, description([]string{"id", "integer"}))

	if !w.evaluate(id) || len(w.drift.Added) != 1 || len(w.drift.Changed) != 0 {
		t.Fatalf("names only: %+v", w.drift)
	}

	// Info of another header is not believed.
	w.setLive(id, []string{"id", "extra"}, []coltype.Column{{Name: "zzz", TypeName: "TEXT"}, {Name: "extra"}})

	if w.evaluate(id) {
		t.Fatalf("info for other columns is ignored: %+v", w.drift)
	}
}

func TestSchemaChangedText(t *testing.T) {
	if schemaChangedText("") != "" || schemaChangedText("+1 -2") != "schema changed +1 -2 · R" {
		t.Fatal("the text of the bar")
	}
}
