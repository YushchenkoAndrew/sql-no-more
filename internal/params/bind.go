package params

import (
	"fmt"
	"sort"
	"strings"
)

// Bound is a statement ready to run: the SQL with the placeholders of the driver,
// and the arguments in the order the driver reads them.
type Bound struct {
	SQL  string
	Args []any
}

// A ValueError says which parameter has no value or a value that does not fit
// its kind.
type ValueError struct {
	Param   string
	Missing bool
	Reason  string
}

func (e *ValueError) Error() string {
	if e.Missing {
		return fmt.Sprintf("%s has no value", e.Param)
	}

	return fmt.Sprintf("%s: %s", e.Param, e.Reason)
}

// Bind rewrites the statement for the driver and converts the values.
//
// format gives the placeholder of the driver for a place (Driver.FormatPlaceholder):
// "$1", "@p1", "?". A driver whose placeholders have a number (the placeholder of
// 1 is not the one of 2) gets each parameter once, however often the statement
// uses it; a driver whose placeholder is always "?" gets an argument for each
// use. Either way the statement is built from the text around the parameters and
// the placeholders only: no value is written into it.
//
// found must be what Find returned for sql. Every parameter needs a value.
func Bind(sql string, found Found, values map[string]Value, format func(index int) string) (Bound, error) {
	if format == nil {
		return Bound{}, fmt.Errorf("no placeholder format")
	}
	if err := checkUses(sql, found); err != nil {
		return Bound{}, err
	}

	converted := make(map[string]any, len(found.Params))
	for _, p := range found.Params {
		v, ok := values[p.Key]
		if !ok {
			return Bound{}, &ValueError{Param: p.Label, Missing: true}
		}
		arg, err := v.Convert()
		if err != nil {
			return Bound{}, &ValueError{Param: p.Label, Reason: err.Error()}
		}
		converted[p.Key] = arg
	}

	numbered := format(1) != format(2)
	order := make(map[string]int, len(found.Params))
	for i, p := range found.Params {
		order[p.Key] = i + 1
	}

	var (
		out  strings.Builder
		args []any
		last int
	)
	if numbered {
		args = make([]any, len(found.Params))
		for _, p := range found.Params {
			args[order[p.Key]-1] = converted[p.Key]
		}
	}

	out.Grow(len(sql))
	for n, use := range found.Uses {
		out.WriteString(sql[last:use.Start])
		if numbered {
			out.WriteString(format(order[use.Key]))
		} else {
			out.WriteString(format(n + 1))
			args = append(args, converted[use.Key])
		}
		last = use.End
	}
	out.WriteString(sql[last:])

	return Bound{SQL: out.String(), Args: args}, nil
}

// checkUses makes sure the places lie in the text, in order and apart, so that a
// wrong Found cannot cut the statement in the wrong places.
func checkUses(sql string, found Found) error {
	if !sort.SliceIsSorted(found.Uses, func(i, j int) bool { return found.Uses[i].Start < found.Uses[j].Start }) {
		return fmt.Errorf("the parameters are not in the order of the text")
	}

	end := 0
	known := make(map[string]bool, len(found.Params))
	for _, p := range found.Params {
		known[p.Key] = true
	}
	for _, use := range found.Uses {
		if use.Start < end || use.End <= use.Start || use.End > len(sql) {
			return fmt.Errorf("a parameter is outside the statement")
		}
		if !known[use.Key] {
			return fmt.Errorf("a parameter is not listed")
		}
		end = use.End
	}

	return nil
}
