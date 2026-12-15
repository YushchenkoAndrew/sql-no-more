package params

import (
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

var (
	dollar   = func(i int) string { return fmt.Sprintf("$%d", i) }
	question = func(int) string { return "?" }
	atP      = func(i int) string { return fmt.Sprintf("@p%d", i) }
)

func vals(kv ...any) map[string]Value {
	m := map[string]Value{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1].(Value)
	}

	return m
}

func TestBindPostgresRenumbersAndReusesEachParameterOnce(t *testing.T) {
	sql := `select * from t where a = $3 and b = $7 or c = $3`
	f := Find(sqlstmt.Postgres, sql)
	got, err := Bind(sql, f, vals("$3", Value{Auto, "5"}, "$7", Value{Text, "x"}), dollar)
	if err != nil {
		t.Fatal(err)
	}
	if got.SQL != `select * from t where a = $1 and b = $2 or c = $1` {
		t.Fatalf("sql = %q", got.SQL)
	}
	if !reflect.DeepEqual(got.Args, []any{int64(5), "x"}) {
		t.Fatalf("args = %#v", got.Args)
	}
}

func TestBindMySQLGivesAnArgumentForEachUse(t *testing.T) {
	sql := `select * from t where a = :id or b = ? or c = :id`
	f := Find(sqlstmt.MySQL, sql)
	got, err := Bind(sql, f, vals(":id", Value{Integer, "9"}, "?1", Value{Text, "x"}), question)
	if err != nil {
		t.Fatal(err)
	}
	if got.SQL != `select * from t where a = ? or b = ? or c = ?` {
		t.Fatalf("sql = %q", got.SQL)
	}
	if !reflect.DeepEqual(got.Args, []any{int64(9), "x", int64(9)}) {
		t.Fatalf("args = %#v", got.Args)
	}
}

func TestBindSQLServer(t *testing.T) {
	sql := `select * from t where a = @id and b = @id and c = @n`
	f := Find(sqlstmt.SQLServer, sql)
	got, err := Bind(sql, f, vals("@id", Value{Integer, "1"}, "@n", Value{Null, ""}), atP)
	if err != nil {
		t.Fatal(err)
	}
	if got.SQL != `select * from t where a = @p1 and b = @p1 and c = @p2` {
		t.Fatalf("sql = %q", got.SQL)
	}
	if !reflect.DeepEqual(got.Args, []any{int64(1), nil}) {
		t.Fatalf("args = %#v", got.Args)
	}
}

func TestBindLeavesTheRestOfTheTextAlone(t *testing.T) {
	sql := "select '$1', \"$2\" /* $3 */ -- $4\n, $5 from t where x = 'é' and y = $5"
	f := Find(sqlstmt.Postgres, sql)
	got, err := Bind(sql, f, vals("$5", Value{Text, "v"}), dollar)
	if err != nil {
		t.Fatal(err)
	}
	want := "select '$1', \"$2\" /* $3 */ -- $4\n, $1 from t where x = 'é' and y = $1"
	if got.SQL != want {
		t.Fatalf("sql = %q\nwant  %q", got.SQL, want)
	}
}

// The values never reach the text of the statement, whatever they hold.
func TestAValueIsNeverPartOfTheSQL(t *testing.T) {
	hostile := []string{
		`'; drop table users; --`,
		`" or 1=1 --`,
		`$1`, `?`, `:name`, `@id`,
		"line\nbreak", "\x00nul", `\'`, `$$ x $$`, `*/ select 1 /*`,
		strings.Repeat("a", 5000),
	}
	cases := []struct {
		d      sqlstmt.Dialect
		sql    string
		format func(int) string
	}{
		{sqlstmt.Postgres, `select * from t where a = $1 and b = $1`, dollar},
		{sqlstmt.MySQL, `select * from t where a = ? and b = :n`, question},
		{sqlstmt.SQLite, `select * from t where a = ?1 and b = :n and c = @m`, question},
		{sqlstmt.SQLServer, `select * from t where a = @a and b = @b`, atP},
	}
	for _, c := range cases {
		f := Find(c.d, c.sql)
		for _, h := range hostile {
			values := map[string]Value{}
			for _, p := range f.Params {
				values[p.Key] = Value{Text, h}
			}
			got, err := Bind(c.sql, f, values, c.format)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(got.SQL, h) && len(h) > 3 {
				t.Fatalf("%v: the value %q reached the SQL %q", c.d, h, got.SQL)
			}
			if strings.Contains(got.SQL, "drop table") || strings.Contains(got.SQL, "1=1") {
				t.Fatalf("%v: %q", c.d, got.SQL)
			}
			for _, a := range got.Args {
				if a != h {
					t.Fatalf("argument %#v is not the value", a)
				}
			}
			if again := Find(c.d, got.SQL); len(again.Uses) != len(f.Uses) && c.d != sqlstmt.Postgres && c.d != sqlstmt.SQLServer {
				// The rewritten statement has the same places, as ?
				t.Fatalf("%v: %d places became %d", c.d, len(f.Uses), len(again.Uses))
			}
		}
	}
}

func TestBindErrorsNameTheParameter(t *testing.T) {
	sql := `select $1, $2`
	f := Find(sqlstmt.Postgres, sql)

	_, err := Bind(sql, f, vals("$1", Value{Text, "x"}), dollar)
	var ve *ValueError
	if !errors.As(err, &ve) || !ve.Missing || ve.Param != "$2" {
		t.Fatalf("missing value: %v", err)
	}
	if ve.Error() != "$2 has no value" {
		t.Fatalf("message = %q", ve.Error())
	}

	_, err = Bind(sql, f, vals("$1", Value{Text, "x"}, "$2", Value{Integer, "z"}), dollar)
	if !errors.As(err, &ve) || ve.Missing || ve.Param != "$2" || ve.Reason == "" {
		t.Fatalf("bad value: %v", err)
	}
}

func TestBindWithoutParametersChangesNothing(t *testing.T) {
	sql := `select 1 -- ?`
	got, err := Bind(sql, Find(sqlstmt.MySQL, sql), nil, question)
	if err != nil || got.SQL != sql || len(got.Args) != 0 {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestBindRefusesWrongPlaces(t *testing.T) {
	sql := `select $1`
	f := Find(sqlstmt.Postgres, sql)
	v := vals("$1", Value{Text, "x"})

	bad := []Found{
		{Params: f.Params, Uses: []Use{{Start: 7, End: 99, Key: "$1"}}},
		{Params: f.Params, Uses: []Use{{Start: 5, End: 3, Key: "$1"}}},
		{Params: f.Params, Uses: []Use{{Start: 7, End: 9, Key: "$9"}}},
		{Params: f.Params, Uses: []Use{{Start: 7, End: 9, Key: "$1"}, {Start: 2, End: 4, Key: "$1"}}},
		{Params: f.Params, Uses: []Use{{Start: 7, End: 9, Key: "$1"}, {Start: 8, End: 9, Key: "$1"}}},
	}
	for i, b := range bad {
		if _, err := Bind(sql, b, v, dollar); err == nil {
			t.Fatalf("case %d: wrong places were accepted", i)
		}
	}
	if _, err := Bind(sql, f, v, nil); err == nil {
		t.Fatal("no format must be refused")
	}
}

// Random statements built from pieces: the pieces that are not parameters come
// out untouched, and the arguments are the values in the order of use.
func TestBindRandomStatements(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	plain := []string{"select ", " from t ", "'a $1 ?'", "-- $2 ?\n", "/* $3 */", "\"q$1\"", "$$ $1 $$", " where x = ", " and ", " é ", "1", ",", " "}

	for run := 0; run < 400; run++ {
		var in, want strings.Builder
		var order []string
		n := 1 + r.Intn(12)
		for i := 0; i < n; i++ {
			if r.Intn(3) == 0 {
				k := 1 + r.Intn(4)
				key := fmt.Sprintf("$%d", k)
				in.WriteString(key + " ")
				order = append(order, key)
				want.WriteString("? ")
				continue
			}
			p := plain[r.Intn(len(plain))]
			in.WriteString(p)
			want.WriteString(p)
		}
		sql := in.String()
		f := Find(sqlstmt.Postgres, sql)
		values := map[string]Value{}
		for _, p := range f.Params {
			values[p.Key] = Value{Text, "v" + p.Key}
		}
		got, err := Bind(sql, f, values, question)
		if err != nil {
			t.Fatalf("%q: %v", sql, err)
		}
		if got.SQL != want.String() {
			t.Fatalf("sql %q\ngot  %q\nwant %q", sql, got.SQL, want.String())
		}
		if len(got.Args) != len(order) {
			t.Fatalf("%q: %d args for %d uses", sql, len(got.Args), len(order))
		}
		for i, key := range order {
			if got.Args[i] != "v"+key {
				t.Fatalf("%q: argument %d is %v, want %v", sql, i, got.Args[i], "v"+key)
			}
		}
	}
}
