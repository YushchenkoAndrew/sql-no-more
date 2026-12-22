package components

import (
	"fmt"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/resultbudget"
)

// The four sizes of the report on the memory budget.
var budgetSizes = []struct {
	name          string
	rows, columns int
}{
	{"Small", 1000, 30},
	{"Medium", 10_000, 30},
	{"Wide", 10_000, 100},
	{"Tall", 50_000, 10},
}

// BenchmarkBudgetEstimateAgainstTheHeap sets, for each size, what the budget counts
// for a result (the text of the rows and the table that shows them) against what the
// heap keeps for it, measured after a collection, and against what was counted before
// (the text and 16 bytes a cell). The time is the building of the result; the metrics are
// the sizes.
func BenchmarkBudgetEstimateAgainstTheHeap(b *testing.B) {
	for _, size := range budgetSizes {
		b.Run(fmt.Sprintf("%s_%dx%d", size.name, size.rows, size.columns), func(b *testing.B) {
			var records [][]string

			b.ReportAllocs()
			b.ResetTimer()

			for range b.N {
				records = fakeResult(size.rows, size.columns)
				_ = streamed(records)
			}

			b.StopTimer()

			records = nil // the last result of the loop is not part of the measurement

			heap := retainedBytes(func() any {
				records = fakeResult(size.rows, size.columns)

				return []any{records, streamed(records)}
			})

			model := estimated(records)

			var legacy int64
			for _, row := range records {
				legacy += resultbudget.RowSize(row)
			}

			b.ReportMetric(float64(heap), "heap-B")
			b.ReportMetric(float64(model), "estimate-B")
			b.ReportMetric(100*float64(model-int64(heap))/float64(heap), "estimate-error-%")
			b.ReportMetric(float64(legacy), "old-estimate-B")
			b.ReportMetric(100*float64(legacy-int64(heap))/float64(heap), "old-error-%")
		})
	}
}

// BenchmarkBudgetAccounting is the cost of counting, per row, as the stream does
// it (Admit on a batch of 100): the model that is used now, and the count of the text
// that it replaces. The rows are made before the timer.
func BenchmarkBudgetAccounting(b *testing.B) {
	for _, size := range budgetSizes {
		records := fakeResult(size.rows, size.columns)
		body := records[1:]

		batches := make([][][]string, 0, len(body)/100+1)
		for start := 0; start < len(body); start += 100 {
			batches = append(batches, body[start:min(start+100, len(body))])
		}

		for name, newBudget := range map[string]func() *resultbudget.Budget{
			"model": func() *resultbudget.Budget {
				return resultbudget.NewMeasured(1<<62, resultbudget.NewMeasure(resultLayout()))
			},
			"text-only": func() *resultbudget.Budget { return resultbudget.New(1 << 62) },
		} {
			b.Run(fmt.Sprintf("%s_%dx%d/%s", size.name, size.rows, size.columns, name), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()

				for range b.N {
					budget := newBudget()
					for _, batch := range batches {
						budget.Admit(batch)
					}
				}

				b.StopTimer()

				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/float64(size.rows), "ns/row")
			})
		}
	}
}

// BenchmarkBudgetRowsUnderTheDefault is how many rows of each size a budget of 128 MB
// takes, with the model and with the count of the text, from the same rows, made one
// by one so that nothing but the budget decides. It reports the rows, not a time.
func BenchmarkBudgetRowsUnderTheDefault(b *testing.B) {
	const limit = 128 << 20

	for _, size := range budgetSizes {
		b.Run(fmt.Sprintf("%s_%dx%d", size.name, size.rows, size.columns), func(b *testing.B) {
			header := fakeResult(0, size.columns)[0]
			var model, text int

			for range b.N {
				measured := resultbudget.NewMeasured(limit, resultbudget.NewMeasure(resultLayout()))
				measured.Account(header)

				legacy := resultbudget.New(limit)

				model, text = 0, 0

				for row := 1; row <= 4_000_000/size.columns; row++ {
					line := make([]string, size.columns)
					for column := range line {
						line[column] = fakeCell(row, column)
					}

					if n, _ := measured.Admit([][]string{line}); n == 1 {
						model++
					}

					if n, _ := legacy.Admit([][]string{line}); n == 1 {
						text++
					}
				}
			}

			b.ReportMetric(float64(model), "rows-model")
			b.ReportMetric(float64(text), "rows-text-only")
		})
	}
}
