package components

import (
	"fmt"
	"sync"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/params"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/models"
)

func TestQueryIdentityIgnoresBlanksAndTheLastSemicolon(t *testing.T) {
	same := []string{
		"select * from t where id = $1",
		"  select   *\n from t\twhere id = $1;  ",
		"select * from t where id = $1;;",
	}
	for _, q := range same {
		if queryIdentity(q) != queryIdentity(same[0]) {
			t.Errorf("%q is not the first query", q)
		}
	}
	if queryIdentity("select 1") == queryIdentity("select 2") {
		t.Error("different queries")
	}
	if queryIdentity("   ;") != "" {
		t.Error("nothing is nothing")
	}
}

func TestParamMemoryKeepsValuesPerQueryAndGivesCopies(t *testing.T) {
	var m paramMemory

	if m.get("select $1") != nil {
		t.Fatal("nothing yet")
	}

	m.put("select $1", map[string]params.Value{"$1": {Kind: params.Integer, Text: "4"}})
	got := m.get("select   $1 ;")
	if got["$1"].Text != "4" {
		t.Fatalf("got %v", got)
	}

	got["$1"] = params.Value{Kind: params.Text, Text: "changed"}
	if m.get("select $1")["$1"].Text != "4" {
		t.Fatal("get must give a copy")
	}

	in := map[string]params.Value{"$1": {Kind: params.Text, Text: "a"}}
	m.put("select $2", in)
	in["$1"] = params.Value{Kind: params.Text, Text: "b"}
	if m.get("select $2")["$1"].Text != "a" {
		t.Fatal("put must keep a copy")
	}
}

func TestParamMemoryForgetsTheOldestQueries(t *testing.T) {
	var m paramMemory

	for i := 0; i < paramMemoryLimit+20; i++ {
		m.put(fmt.Sprintf("select %d, $1", i), map[string]params.Value{"$1": {Kind: params.Text, Text: "v"}})
	}

	if m.get("select 0, $1") != nil || m.get("select 19, $1") != nil {
		t.Fatal("the oldest are forgotten")
	}
	if m.get("select 20, $1") == nil || m.get(fmt.Sprintf("select %d, $1", paramMemoryLimit+19)) == nil {
		t.Fatal("the newest are kept")
	}
	if len(m.entries) != paramMemoryLimit || len(m.order) != paramMemoryLimit {
		t.Fatalf("holds %d / %d", len(m.entries), len(m.order))
	}

	// Putting a known query again does not make room for it twice.
	m.put("select 20, $1", map[string]params.Value{"$1": {Kind: params.Text, Text: "w"}})
	if len(m.order) != paramMemoryLimit {
		t.Fatalf("order = %d", len(m.order))
	}
}

func TestParamMemoryIsSafeForConcurrentUse(t *testing.T) {
	var (
		m  paramMemory
		wg sync.WaitGroup
	)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			q := fmt.Sprintf("select $1 -- %d", i%3)
			m.put(q, map[string]params.Value{"$1": {Kind: params.Auto, Text: "x"}})
			_ = m.get(q)
		}(i)
	}
	wg.Wait()
}

func TestSavedNameOfFindsTheSavedQueryThatHasTheStatement(t *testing.T) {
	queries := []models.SavedQuery{
		{Name: "orders of a user", Query: "SELECT * FROM orders\nWHERE user_id = $1;"},
		{Name: "two", Query: "select 1; select * from users where id = $1 and active = $2;\nselect 3"},
		{Name: "first wins", Query: "select 9 where $1"},
		{Name: "duplicate", Query: "select 9 where $1"},
	}

	tests := []struct {
		query, want string
	}{
		{"select * from orders where user_id = $1", ""}, // case is part of a query: a string in it may differ
		{"  SELECT * FROM orders WHERE user_id = $1  ;", "orders of a user"},
		{"select * from users where id = $1 and active = $2", "two"},
		{"select 9 where $1", "first wins"},
		{"select * from users", ""},
		{"", ""},
		{"   ;", ""},
	}
	for _, tt := range tests {
		if got := savedNameOf(sqlstmt.Postgres, tt.query, queries); got != tt.want {
			t.Errorf("savedNameOf(%q) = %q, want %q", tt.query, got, tt.want)
		}
	}

	if got := savedNameOf(sqlstmt.Postgres, "select 1", nil); got != "" {
		t.Errorf("no saved queries gave %q", got)
	}
}

func TestSavedNameOfReadsStatementsWithTheDialect(t *testing.T) {
	// A semicolon in a string does not end the statement.
	queries := []models.SavedQuery{{Name: "q", Query: "select ';' as s, ? as x; select 2"}}

	if got := savedNameOf(sqlstmt.MySQL, "select ';' as s, ? as x", queries); got != "q" {
		t.Errorf("got %q", got)
	}
}
