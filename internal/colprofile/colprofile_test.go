package colprofile

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

func cells(texts ...string) []Cell {
	out := make([]Cell, len(texts))

	for i, text := range texts {
		if text == "<NULL>" {
			out[i].Null = true
		} else {
			out[i].Text = text
		}
	}

	return out
}

func number(text string) (float64, bool) {
	value, err := strconv.ParseFloat(text, 64)

	return value, err == nil
}

func instant(text string) (time.Time, bool) {
	value, err := time.Parse("2006-01-02 15:04:05", text)

	return value, err == nil
}

var all = Options{Number: number, Instant: instant}

func TestCountsNullEmptyAndDistinct(t *testing.T) {
	p := Compute(cells("a", "b", "a", "<NULL>", "", "a", "<NULL>"), all)

	if p.Rows != 7 || p.Nulls != 2 || p.Empty != 1 || p.Values != 4 || p.Distinct != 2 {
		t.Errorf("%+v", p)
	}

	if got := p.NullPercent(); got < 28.5 || got > 28.6 {
		t.Errorf("2 of 7 are NULL: %.2f%%", got)
	}

	if p.DistinctPercent() != 50 {
		t.Errorf("2 of 4 values are different: %.2f%%", p.DistinctPercent())
	}

	if p.Unique {
		t.Error("a is there three times")
	}
}

func TestAColumnWithNoValueDescribesNothing(t *testing.T) {
	for _, in := range [][]Cell{nil, cells("<NULL>", "<NULL>"), cells("", "")} {
		p := Compute(in, all)

		if p.Values != 0 || p.Distinct != 0 || p.Min != "" || p.Max != "" || len(p.Top) != 0 || len(p.Spread) != 0 || p.HasMean {
			t.Errorf("%+v", p)
		}
	}

	if got := Compute(nil, all); got.NullPercent() != 0 || got.DistinctPercent() != 0 {
		t.Error("no division by zero")
	}
}

func TestNumbersAreReadAsNumbersAndNotAsText(t *testing.T) {
	p := Compute(cells("9", "10", "100", "2", "<NULL>", "-5"), all)

	if p.Kind != Number {
		t.Fatalf("kind %v", p.Kind)
	}

	if p.Min != "-5" || p.Max != "100" {
		t.Errorf("min %q max %q: 100 is the largest, though \"9\" is the largest text", p.Min, p.Max)
	}

	if !p.HasMean || p.Mean != 23.2 {
		t.Errorf("mean %v", p.Mean)
	}

	total := 0
	for _, bucket := range p.Spread {
		total += bucket.Count
	}

	if len(p.Spread) != 10 || total != 5 {
		t.Errorf("the spread has every value once: %d buckets, %d values", len(p.Spread), total)
	}

	if p.Spread[9].Count != 1 {
		t.Errorf("the largest value is in the last bucket: %+v", p.Spread)
	}
}

func TestOneNonNumberMakesTheColumnText(t *testing.T) {
	p := Compute(cells("1", "2", "three"), all)

	if p.Kind != Text || p.Min != "1" || p.Max != "three" || p.HasMean || len(p.Spread) != 0 {
		t.Errorf("%+v", p)
	}
}

func TestTextIsOrderedByteByByte(t *testing.T) {
	p := Compute(cells("b", "B", "a", "é"), Options{})

	if p.Min != "B" || p.Max != "é" {
		t.Errorf("min %q max %q", p.Min, p.Max)
	}
}

func TestDatesAreReadAsDatesAndSpreadByDay(t *testing.T) {
	p := Compute(cells("2024-01-01 00:00:00", "2024-01-11 00:00:00", "2024-01-21 00:00:00", "<NULL>"), all)

	if p.Kind != Instant || p.Min != "2024-01-01 00:00:00" || p.Max != "2024-01-21 00:00:00" {
		t.Fatalf("%+v", p)
	}

	if !strings.HasPrefix(p.Spread[0].Label, "2024-01-01 – 2024-01-03") {
		t.Errorf("a wide range is labeled by day: %q", p.Spread[0].Label)
	}

	short := Compute(cells("2024-01-01 10:00:00", "2024-01-01 12:00:00"), all)
	if !strings.HasPrefix(short.Spread[0].Label, "10:00:00 – ") {
		t.Errorf("a short range is labeled by time: %q", short.Spread[0].Label)
	}
}

func TestOneValueIsOneBucket(t *testing.T) {
	p := Compute(cells("7", "7", "7"), all)

	if len(p.Spread) != 1 || p.Spread[0].Count != 3 || p.Spread[0].Label != "7" {
		t.Errorf("%+v", p.Spread)
	}
}

func TestTheMostCommonValuesComeFirstAndTiesGoByText(t *testing.T) {
	in := cells("b", "b", "c", "c", "a", "a", "a", "d", "e", "f", "g", "g")
	p := Compute(in, Options{Top: 3})

	want := []ValueCount{{"a", 3}, {"b", 2}, {"c", 2}}
	if fmt.Sprint(p.Top) != fmt.Sprint(want) {
		t.Errorf("%v, want %v", p.Top, want)
	}
}

func TestAColumnOfDifferentValuesIsUniqueAndHasNoTop(t *testing.T) {
	p := Compute(cells("1", "2", "3", "<NULL>"), all)

	if !p.Unique || len(p.Top) != 0 {
		t.Errorf("%+v", p)
	}
}

func TestMoreDistinctValuesThanTheLimitAreACountOfAtLeast(t *testing.T) {
	var in []Cell

	for i := range 50 {
		in = append(in, Cell{Text: "v" + strconv.Itoa(i%25)}, Cell{Text: "v" + strconv.Itoa(i%25)})
	}

	in = append(in, Cell{Text: "x"}, Cell{Text: "y"})

	p := Compute(in, Options{MaxDistinct: 25})

	if !p.Capped || p.Distinct != 25 || p.Unique {
		t.Errorf("capped %v distinct %d", p.Capped, p.Distinct)
	}

	// The values already counted keep counting.
	if p.Top[0].Count != 4 {
		t.Errorf("%v", p.Top)
	}
}

func TestLengthsAreCountedInCharacters(t *testing.T) {
	p := Compute(cells("é", "日本語", "abcd"), Options{})

	if p.MinLen != 1 || p.MaxLen != 4 {
		t.Errorf("%d %d", p.MinLen, p.MaxLen)
	}
}

func TestComputeDoesNotChangeTheCells(t *testing.T) {
	in := cells("b", "a", "<NULL>")
	before := fmt.Sprint(in)
	Compute(in, all)

	if fmt.Sprint(in) != before {
		t.Error("the cells were changed")
	}
}

func BenchmarkComputeHundredThousandValues(b *testing.B) {
	in := make([]Cell, 100_000)
	for i := range in {
		in[i] = Cell{Text: strconv.Itoa(i % 5000)}
	}

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		Compute(in, all)
	}
}
