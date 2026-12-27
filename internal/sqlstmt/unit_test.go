package sqlstmt

import (
	"errors"
	"strings"
	"testing"
)

// | marks the cursor.
func TestAtPicksTheStatementOfTheCursor(t *testing.T) {
	cases := []struct {
		d          Dialect
		text, want string
		number, of int
	}{
		{Postgres, "select |1", "select 1", 1, 1},
		{Postgres, "select 1;\nsel|ect 2;\nselect 3;", "select 2;", 2, 3},
		{Postgres, "select 1;|\nselect 2;", "select 1;", 1, 2},
		{Postgres, "select 1;  |\nselect 2;", "select 1;", 1, 2},
		{Postgres, "select 1;\n|\nselect 2;", "select 2;", 2, 2},
		{Postgres, "select 1;\n-- the |second\nselect 2;", "select 2;", 2, 2},
		{Postgres, "select 1;\nselect 2;\n\n|", "select 2;", 2, 2},
		{Postgres, "select 1; select |2", "select 2", 2, 2},
		{Postgres, "select ';' |as a; delete from t", "select ';' as a;", 1, 2},
		{Postgres, `select 1 as "a;|b"; delete from t`, `select 1 as "a;b";`, 1, 2},
		{Postgres, "select 1 /* ; | */; delete from t", "select 1 /* ;  */;", 1, 2},
		{Postgres, "select 1 -- ; |\n+ 2; delete from t", "select 1 -- ; \n+ 2;", 1, 2},
		{Postgres, "create function f() returns int as $$ begin delete from t; |return 1; end $$ language plpgsql;\nselect 2", "create function f() returns int as $$ begin delete from t; return 1; end $$ language plpgsql;", 1, 2},
		{Postgres, "do $x$ begin perform 1; perform |2; end $x$; select 2", "do $x$ begin perform 1; perform 2; end $x$;", 1, 2},
		{Postgres, "begin;\ndelete |from t;\ncommit;", "delete from t;", 2, 3},
		{Postgres, "select $1;\n-- [PARAMS] [1]\nsel|ect 2", "select 2", 2, 2},
		{Postgres, "sel|ect $1;\n-- [PARAMS] [1]\nselect 2", "select $1;\n-- [PARAMS] [1]", 1, 2},
		{MySQL, "select 'a\\'; |b'; delete from t", "select 'a\\'; b';", 1, 2},
		{MySQL, "select 1 # ; |\n; delete from t", "select 1 # ; \n;", 1, 2},
		{SQLite, "create trigger x after insert on t begin\n delete |from y;\n update z set a = case when 1 then 2 end;\nend;\nselect 1", "create trigger x after insert on t begin\n delete from y;\n update z set a = case when 1 then 2 end;\nend;", 1, 2},
		{MySQL, "create procedure p() begin if 1 then delete from t; end if; delete |from u; end; select 1", "create procedure p() begin if 1 then delete from t; end if; delete from u; end;", 1, 2},
		{MySQL, "create trigger x before insert on t for each row if 1 then delete from a; delete |from b; end if; select 1", "create trigger x before insert on t for each row if 1 then delete from a; delete from b; end if;", 1, 2},
		{SQLServer, "select 1;\nselect |2;", "select 2;", 2, 2},
		{SQLServer, "drop table if exists a; select |2;", "select 2;", 2, 2},
		{SQLServer, "create procedure p as select 1; delete |from t", "create procedure p as select 1; delete from t", 1, 1},
	}

	for _, c := range cases {
		cursor := strings.Index(c.text, "|")
		text := c.text[:cursor] + c.text[cursor+1:]

		got, found, err := At(c.d, text, cursor)
		if err != nil || !found || got.Text != c.want || got.Number != c.number || got.Of != c.of {
			t.Errorf("%s %q:\n got %q (%d of %d) %v\nwant %q (%d of %d)", c.d, c.text, got.Text, got.Number, got.Of, err, c.want, c.number, c.of)
		}
	}
}

func TestAtRefusesWhereAPartMayRunMoreOrWithoutItsCondition(t *testing.T) {
	for d, text := range map[Dialect]string{
		SQLServer: "if 1 = 0 begin select 1; delete from t; end",
		MySQL:     "delimiter //\nselect 1//",
	} {
		if _, _, err := At(d, text, len(text)/2); !errors.Is(err, ErrUnclear) {
			t.Errorf("%q: %v", text, err)
		}
	}

	if _, _, err := At(SQLServer, "select 1\ndelete from t", 0); !errors.Is(err, ErrUnclear) {
		t.Errorf("two statements of T-SQL without ;: %v", err)
	}

	for _, empty := range []string{"", "  \n", "-- only a note", ";;"} {
		if _, found, err := At(Postgres, empty, 0); found || err != nil {
			t.Errorf("%q: found=%v err=%v", empty, found, err)
		}
	}
}

func TestUnits(t *testing.T) {
	for _, c := range []struct {
		d    Dialect
		text string
		want []string
	}{
		{Postgres, "select 1; select 2;", []string{"select 1;", "select 2;"}},
		{Postgres, "-- a\nselect 1;\n-- b\nselect ';'; -- end", []string{"-- a\nselect 1;", "-- b\nselect ';';"}},
		{Postgres, ";;select 1;;", []string{";;select 1;"}},
		{Postgres, "create function f() returns int as $$ select 1; $$ language sql; select f()", []string{"create function f() returns int as $$ select 1; $$ language sql;", "select f()"}},
		{SQLite, "create trigger t after insert on a begin delete from b; end; select 1", []string{"create trigger t after insert on a begin delete from b; end;", "select 1"}},
	} {
		got := Units(c.d, c.text)
		if len(got) != len(c.want) {
			t.Errorf("%q: %q", c.text, got)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%q: statement %d is %q, want %q", c.text, i+1, got[i], c.want[i])
			}
		}
	}
}
