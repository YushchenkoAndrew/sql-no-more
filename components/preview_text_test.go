package components

import (
	"strings"
	"testing"
)

const postgresPlan = `Hash Join  (cost=10.00..50.00 rows=100 width=8) (actual time=0.100..2.000 rows=5000 loops=1)
  Hash Cond: (a.id = b.a_id)
  ->  Seq Scan on a  (cost=0.00..20.00 rows=1000 width=4) (actual time=0.010..0.500 rows=1000 loops=1)
        Filter: (x > 1)
        Rows Removed by Filter: 3
  ->  Hash  (cost=5.00..5.00 rows=10 width=4) (actual time=1.000..1.000 rows=10 loops=1)
        ->  Index Scan using b_pk on b  (cost=0.00..5.00 rows=10 width=4) (actual time=0.010..0.020 rows=10 loops=1)
Planning Time: 0.1 ms
Execution Time: 2.5 ms`

func TestPlanPreviewPostgres(t *testing.T) {
	lines := append([][]string{{"QUERY PLAN"}}, rowsOf(strings.Split(postgresPlan, "\n"))...)

	got, ok := planPreview(lines, plainPlanStyle)
	if !ok {
		t.Fatal("not a plan")
	}

	want := []string{
		"Hash Join  · 2.000 ms · 5000 rows · estimated 100",
		"│  Hash Cond: (a.id = b.a_id)",
		"├─ Seq Scan on a  · 0.500 ms · 1000 rows",
		"│     Filter: (x > 1)",
		"│     Rows Removed by Filter: 3",
		"└─ Hash  · 1.000 ms · 10 rows",
		"   └─ Index Scan using b_pk on b  · 0.020 ms · 10 rows",
		"Planning Time: 0.1 ms",
		"Execution Time: 2.5 ms",
	}

	for _, line := range want {
		if !strings.Contains(got, line) {
			t.Errorf("missing %q in\n%s", line, got)
		}
	}

	// Hash Join: 2.0 - (0.5 + 1.0) = 0.5, Seq Scan: 0.5, Hash: 1.0 - 0.02 = 0.98.
	if !strings.Contains(got, "Hash  · 1.000 ms · 10 rows  ◀ takes the most time") {
		t.Errorf("the slowest step is not marked:\n%s", got)
	}

	if strings.Count(got, "◀") != 1 {
		t.Errorf("want one mark:\n%s", got)
	}
}

func TestPlanPreviewMySQL(t *testing.T) {
	plan := `-> Nested loop inner join  (cost=2.5 rows=2) (actual time=0.05..0.07 rows=2 loops=1)
    -> Table scan on a  (cost=0.35 rows=2) (actual time=0.02..0.03 rows=2 loops=1)
    -> Single-row index lookup on b using PRIMARY (id=a.b_id)  (cost=0.3 rows=1) (actual time=0.01..0.01 rows=1 loops=2)`

	records := append([][]string{{"EXPLAIN"}}, rowsOf(strings.Split(plan, "\n"))...)

	got, ok := planPreview(records, plainPlanStyle)
	if !ok {
		t.Fatal("not a plan")
	}

	for _, line := range []string{
		"Nested loop inner join  · 0.070 ms · 2 rows",
		"├─ Table scan on a  · 0.030 ms · 2 rows",
		"└─ Single-row index lookup on b using PRIMARY (id=a.b_id)  · 0.010 ms × 2 · 1 rows",
	} {
		if !strings.Contains(got, line) {
			t.Errorf("missing %q in\n%s", line, got)
		}
	}
}

func TestPlanPreviewPlainExplain(t *testing.T) {
	records := [][]string{{"QUERY PLAN"}, {"Seq Scan on users  (cost=0.00..1.50 rows=50 width=4)"}}

	got, ok := planPreview(records, plainPlanStyle)
	if !ok || !strings.Contains(got, "Seq Scan on users  · cost 1.50 · ~50 rows") {
		t.Errorf("got %q, %v", got, ok)
	}
}

func TestPlanPreviewSqlite(t *testing.T) {
	records := [][]string{
		{"id", "parent", "notused", "detail"},
		{"3", "0", "0", "SEARCH a USING INDEX i (x=?)"},
		{"8", "3", "0", "SCAN b"},
		{"12", "0", "0", "USE TEMP B-TREE FOR ORDER BY"},
	}

	got, ok := planPreview(records, plainPlanStyle)
	if !ok {
		t.Fatal("not a plan")
	}

	want := "QUERY PLAN\n├─ SEARCH a USING INDEX i (x=?)\n│  └─ SCAN b\n└─ USE TEMP B-TREE FOR ORDER BY\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestPlanPreviewRejectsOtherResults(t *testing.T) {
	for name, records := range map[string][][]string{
		"no rows":      {{"QUERY PLAN"}},
		"many columns": {{"id", "select_type"}, {"1", "SIMPLE"}},
	} {
		if _, ok := planPreview(records, plainPlanStyle); ok {
			t.Errorf("%s: drawn as a plan", name)
		}
	}
}

func TestPlanFooterKeepsLinesAfterJIT(t *testing.T) {
	records := append([][]string{{"QUERY PLAN"}}, rowsOf([]string{
		"Result  (cost=0.00..0.01 rows=1 width=4)",
		"JIT:",
		"  Functions: 1",
		"Execution Time: 1 ms",
	})...)

	got, _ := planPreview(records, plainPlanStyle)
	if !strings.Contains(got, "\nJIT:\nFunctions: 1\nExecution Time: 1 ms\n") {
		t.Errorf("got\n%s", got)
	}
}

func rowsOf(lines []string) [][]string {
	rows := make([][]string, len(lines))
	for i, line := range lines {
		rows[i] = []string{line}
	}

	return rows
}

func TestRowsMarkdownSingleRow(t *testing.T) {
	got := rowsMarkdown("users", []string{"id", "name", "bio", "meta"}, [][]string{{
		"3", "Bob|Alice", "line one\nline two", `{"a":[1,2]}`,
	}}, []int{3})

	want := "# users · row 3\n\n" +
		"| Column | Value      |\n" +
		"| ------ | ---------- |\n" +
		"| id     | 3          |\n" +
		"| name   | Bob\\|Alice |\n" +
		"\n## bio\n\n```text\nline one\nline two\n```\n" +
		"\n## meta\n\n```json\n{\n  \"a\": [\n    1,\n    2\n  ]\n}\n```\n"

	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestRowsMarkdownLongValueAndFence(t *testing.T) {
	long := strings.Repeat("x", previewInlineMax+1) + "\n```\ncode\n```"

	got := rowsMarkdown("", []string{"body"}, [][]string{{long}}, []int{1})
	if !strings.HasPrefix(got, "# row 1\n\n## body\n\n````text\n") || !strings.HasSuffix(got, "\n````\n") {
		t.Errorf("got\n%s", got)
	}
}

func TestRowsMarkdownManyRows(t *testing.T) {
	got := rowsMarkdown("t", []string{"id"}, [][]string{{"1"}, {"2"}}, []int{4, 9})

	for _, line := range []string{"# t · 2 rows\n", "\n## Row 4\n", "\n## Row 9\n", "| id     | 2     |"} {
		if !strings.Contains(got, line) {
			t.Errorf("missing %q in\n%s", line, got)
		}
	}
}

func TestRowsMarkdownNoRows(t *testing.T) {
	if got := rowsMarkdown("t", nil, nil, nil); got != "# t\n\nNo rows.\n" {
		t.Errorf("got %q", got)
	}
}
