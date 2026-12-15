// Package colprofile describes one column of a result: how many values are
// NULL or empty, how many are different, the smallest and the largest, the
// values that are most common, and how the values are spread. It reads the
// values that are given, in one pass, and it knows nothing of the screen or of
// the database: how a number or an instant is read is given by the caller, so
// the column is read as the sort of the table reads it.
package colprofile

import (
	"sort"
	"strconv"
	"time"
	"unicode/utf8"
)

// Cell is a value of the column: NULL, or a text.
type Cell struct {
	Text string
	Null bool
}

// Kind is what the values of the column are read as.
type Kind uint8

const (
	// Text is anything, compared byte by byte.
	Text Kind = iota
	// Number is a column in which every value is a number.
	Number
	// Instant is a column in which every value is a date, a time or both.
	Instant
)

func (k Kind) String() string {
	switch k {
	case Number:
		return "numbers"
	case Instant:
		return "dates"
	default:
		return "text"
	}
}

// Options say how to read the values and how much to keep. The zero value
// reads everything as text.
type Options struct {
	// Number reads a number; nil if a column is never read as numbers.
	Number func(text string) (float64, bool)
	// Instant reads a date or a time; nil if a column is never read as dates.
	Instant func(text string) (time.Time, bool)
	// MaxDistinct is how many different values are counted: more than that and
	// the count is a lower bound (Capped). 0 is 100,000.
	MaxDistinct int
	// Top is how many of the most common values are kept. 0 is 5.
	Top int
	// Buckets is how many ranges the spread of numbers or dates has. 0 is 10.
	Buckets int
}

// ValueCount is a value and how many times it is in the column.
type ValueCount struct {
	Text  string
	Count int
}

// Bucket is a range of the values and how many are in it.
type Bucket struct {
	Label string
	Count int
}

// Profile is what the values say.
type Profile struct {
	Kind Kind

	// Rows is every value that was read, NULL and empty included.
	Rows   int
	Nulls  int
	Empty  int
	Values int // not NULL and not empty

	// Distinct is the number of different values; Capped says it is more than
	// that. A column with no values has none.
	Distinct int
	Capped   bool
	// Unique says that every value is different from the others.
	Unique bool

	// Min and Max are the texts of the smallest and the largest value, as they
	// were in the column, for the order of the kind. Empty when there is no value.
	Min string
	Max string

	// MinLen and MaxLen are the shortest and the longest value, in characters.
	MinLen int
	MaxLen int

	// Mean is the mean of the numbers; HasMean says there is one.
	Mean    float64
	HasMean bool

	// Top are the most common values, the most common first, those with the same
	// count by text. Empty when every value is different (Unique).
	Top []ValueCount

	// Spread is how the numbers or the dates are spread between the smallest and
	// the largest. Empty for text.
	Spread []Bucket
}

// NullPercent is the share of the values that are NULL, from 0 to 100.
func (p Profile) NullPercent() float64 { return percent(p.Nulls, p.Rows) }

// DistinctPercent is the share of the values that are different.
func (p Profile) DistinctPercent() float64 { return percent(p.Distinct, p.Values) }

func percent(part, whole int) float64 {
	if whole == 0 {
		return 0
	}

	return float64(part) * 100 / float64(whole)
}

// Compute reads the cells once and describes them.
func Compute(cells []Cell, options Options) Profile {
	if options.MaxDistinct <= 0 {
		options.MaxDistinct = 100_000
	}

	if options.Top <= 0 {
		options.Top = 5
	}

	if options.Buckets <= 0 {
		options.Buckets = 10
	}

	profile := Profile{Rows: len(cells)}
	counts := map[string]int{}

	for _, cell := range cells {
		switch {
		case cell.Null:
			profile.Nulls++

			continue
		case cell.Text == "":
			profile.Empty++

			continue
		}

		profile.Values++

		if _, seen := counts[cell.Text]; seen || len(counts) < options.MaxDistinct {
			counts[cell.Text]++
		} else {
			profile.Capped = true
		}

		length := utf8.RuneCountInString(cell.Text)
		if profile.Values == 1 || length < profile.MinLen {
			profile.MinLen = length
		}

		profile.MaxLen = max(profile.MaxLen, length)
	}

	profile.Distinct = len(counts)
	profile.Unique = profile.Values > 0 && !profile.Capped && profile.Distinct == profile.Values

	if profile.Values == 0 {
		return profile
	}

	profile.Kind = kindOf(cells, options)

	switch profile.Kind {
	case Number:
		profile.numbers(cells, options)
	case Instant:
		profile.instants(cells, options)
	default:
		profile.texts(counts)
	}

	if !profile.Unique {
		profile.Top = top(counts, options.Top)
	}

	return profile
}

// kindOf is how the column is read: as numbers when every value that is not
// NULL or empty is one, else as dates when every one is, else as text.
func kindOf(cells []Cell, options Options) Kind {
	if options.Number != nil && allRead(cells, func(text string) bool { _, ok := options.Number(text); return ok }) {
		return Number
	}

	if options.Instant != nil && allRead(cells, func(text string) bool { _, ok := options.Instant(text); return ok }) {
		return Instant
	}

	return Text
}

func allRead(cells []Cell, read func(string) bool) bool {
	for _, cell := range cells {
		if cell.Null || cell.Text == "" {
			continue
		}

		if !read(cell.Text) {
			return false
		}
	}

	return true
}

func (p *Profile) texts(counts map[string]int) {
	first := true

	for text := range counts {
		if first || text < p.Min {
			p.Min = text
		}

		if first || text > p.Max {
			p.Max = text
		}

		first = false
	}
}

func (p *Profile) numbers(cells []Cell, options Options) {
	var (
		sum      float64
		low, top float64
		first    = true
	)

	values := make([]float64, 0, p.Values)

	for _, cell := range cells {
		if cell.Null || cell.Text == "" {
			continue
		}

		value, _ := options.Number(cell.Text)
		values = append(values, value)
		sum += value

		if first || value < low {
			low, p.Min = value, cell.Text
		}

		if first || value > top {
			top, p.Max = value, cell.Text
		}

		first = false
	}

	p.Mean, p.HasMean = sum/float64(len(values)), true
	p.Spread = spread(values, low, top, options.Buckets, func(v float64) string {
		return strconv.FormatFloat(v, 'g', 4, 64)
	})
}

func (p *Profile) instants(cells []Cell, options Options) {
	var (
		low, top time.Time
		first    = true
	)

	values := make([]float64, 0, p.Values)

	for _, cell := range cells {
		if cell.Null || cell.Text == "" {
			continue
		}

		instant, _ := options.Instant(cell.Text)
		values = append(values, float64(instant.UnixNano()))

		if first || instant.Before(low) {
			low, p.Min = instant, cell.Text
		}

		if first || instant.After(top) {
			top, p.Max = instant, cell.Text
		}

		first = false
	}

	layout := "2006-01-02"
	if top.Sub(low) < 48*time.Hour {
		layout = "15:04:05"
	}

	p.Spread = spread(values, float64(low.UnixNano()), float64(top.UnixNano()), options.Buckets, func(v float64) string {
		return time.Unix(0, int64(v)).UTC().Format(layout)
	})
}

// spread cuts the range from low to high into equal parts and counts the
// values in each. The largest value is in the last part. A range of one value
// is one part.
func spread(values []float64, low, high float64, parts int, label func(float64) string) []Bucket {
	if len(values) == 0 {
		return nil
	}

	if high == low {
		return []Bucket{{Label: label(low), Count: len(values)}}
	}

	width := (high - low) / float64(parts)
	buckets := make([]Bucket, parts)

	for i := range buckets {
		buckets[i].Label = label(low+width*float64(i)) + " – " + label(low+width*float64(i+1))
	}

	for _, value := range values {
		index := int((value - low) / width)
		if index >= parts {
			index = parts - 1
		}

		buckets[index].Count++
	}

	return buckets
}

func top(counts map[string]int, n int) []ValueCount {
	all := make([]ValueCount, 0, len(counts))

	for text, count := range counts {
		all = append(all, ValueCount{text, count})
	}

	sort.Slice(all, func(i, j int) bool {
		if all[i].Count != all[j].Count {
			return all[i].Count > all[j].Count
		}

		return all[i].Text < all[j].Text
	})

	return all[:min(n, len(all))]
}
