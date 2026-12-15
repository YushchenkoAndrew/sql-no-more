package params

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Kind says what a typed value is. The choice decides what is sent to the
// database as the argument, and what is refused before anything is sent.
type Kind uint8

const (
	// Auto is an integer when the text is a plain integer ("42", "-7", not "007"
	// and not "+5", which may be a code and not a number), and text otherwise.
	Auto Kind = iota
	// Text is sent as a string, whatever it looks like.
	Text
	// Integer is sent as a 64-bit integer.
	Integer
	// Float is sent as a 64-bit float. NaN and the infinities are refused.
	Float
	// Decimal is a number kept exact: it is checked and sent as the text that was
	// typed, so no digit is lost to a float.
	Decimal
	// Boolean is true or false (also t, f, yes, no, on, off, 1, 0).
	Boolean
	// Timestamp is a date, a time or both ("2026-01-31", "2026-01-31 10:00:05",
	// with an offset if wanted). It is checked and sent as typed, so no time
	// zone is applied behind the person's back.
	Timestamp
	// JSON is a JSON document, checked and sent as text.
	JSON
	// Null is NULL; the text is ignored.
	Null
)

var kindNames = [...]string{"auto", "text", "integer", "float", "decimal", "boolean", "timestamp", "json", "null"}

// Kinds lists the kinds in the order they are offered.
func Kinds() []Kind {
	kinds := make([]Kind, len(kindNames))
	for i := range kinds {
		kinds[i] = Kind(i)
	}

	return kinds
}

// String is the name of the kind ("integer"), which is also what is stored.
func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}

	return "text"
}

// ParseKind reads a name that String gave. It is false for any other text.
func ParseKind(name string) (Kind, bool) {
	for i, n := range kindNames {
		if strings.EqualFold(strings.TrimSpace(name), n) {
			return Kind(i), true
		}
	}

	return Text, false
}

// MaxValueBytes bounds a value that is typed or read back.
const MaxValueBytes = 1 << 20

// A Value is what the person typed for a parameter and the kind it is.
type Value struct {
	Kind Kind
	Text string
}

var (
	plainInteger = regexp.MustCompile(`^(0|-?[1-9][0-9]{0,17})$`)
	decimalText  = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

	timestampLayouts = buildTimestampLayouts()
)

func buildTimestampLayouts() []string {
	bases := []string{"2006-01-02", "2006-01-02 15:04", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02T15:04:05", "15:04", "15:04:05"}
	zones := []string{"", "Z07:00", "-0700", "-07"}

	var layouts []string
	for _, base := range bases {
		for _, zone := range zones {
			layouts = append(layouts, base+zone)
		}
	}

	return layouts
}

// Convert makes the argument of a query from the value. The argument is a nil, an
// int64, a float64, a bool or a string: values that every database/sql driver
// takes. An error says in words what is wrong with the text.
func (v Value) Convert() (any, error) {
	if len(v.Text) > MaxValueBytes {
		return nil, fmt.Errorf("the value is longer than %d bytes", MaxValueBytes)
	}

	text := strings.TrimSpace(v.Text)

	switch v.Kind {
	case Null:
		return nil, nil
	case Text:
		return v.Text, nil
	case Auto:
		if plainInteger.MatchString(text) {
			if n, err := strconv.ParseInt(text, 10, 64); err == nil {
				return n, nil
			}
		}

		return v.Text, nil
	case Integer:
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, errors.New("not an integer (or too large for 64 bits)")
		}

		return n, nil
	case Float:
		f, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New("not a finite number")
		}

		return f, nil
	case Decimal:
		if !decimalText.MatchString(text) {
			return nil, errors.New("not a number")
		}

		return text, nil
	case Boolean:
		switch strings.ToLower(text) {
		case "true", "t", "yes", "y", "on", "1":
			return true, nil
		case "false", "f", "no", "n", "off", "0":
			return false, nil
		}

		return nil, errors.New("not true or false")
	case Timestamp:
		for _, layout := range timestampLayouts {
			if _, err := time.Parse(layout, text); err == nil {
				return text, nil
			}
		}

		return nil, errors.New("not a date or time (2026-01-31, 2026-01-31 10:00:05, 10:00)")
	case JSON:
		if !json.Valid([]byte(v.Text)) {
			return nil, errors.New("not valid JSON")
		}

		return v.Text, nil
	}

	return nil, errors.New("unknown kind of value")
}

// Valid reports whether the value converts, and why not if it does not.
func (v Value) Valid() error {
	_, err := v.Convert()

	return err
}
