package params

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// The values of a query can be written next to it, in a comment:
//
//	SELECT * FROM users WHERE uuid IN ($1, $2, $3)
//	-- [PARAMS] ["uuid-1", "uuid-2", "uuid-3"]
//
// This is how a query is logged by many programs, and it can be pasted into the
// editor and run as it is. The comment holds a JSON array: the first value is for
// the first parameter of the statement ($1), the second for the second, and so on.
//
// The comment is only found where the scanner of internal/sqlstmt says there is a
// line comment, so the same text in a string, in a block comment, in a quoted
// name or in a dollar-quoted body is just text. The comment is taken out of the
// statement and the values go to the driver as arguments through Bind, like the
// values typed in the box of parameters: no value is ever written into the SQL.

// InlineMarker is what a comment starts with (after the dashes and any blanks) to
// hold the values of a statement.
const InlineMarker = "[PARAMS]"

// A Script is a text read for its [PARAMS] comments.
type Script struct {
	// Declared is true when at least one statement has a [PARAMS] comment. When it
	// is false the text is to be run exactly as it was, by the ordinary path.
	Declared bool
	// Statements are the statements that hold something to run, in order.
	Statements []InlineStatement
}

// An InlineStatement is one statement of a script.
type InlineStatement struct {
	// Number counts the statements of the script from 1.
	Number int
	// SQL is the statement as it is to be run: its own comments are kept, and its
	// [PARAMS] comment is not there.
	SQL string
	// Declared is true when the statement has a [PARAMS] comment.
	Declared bool
	// Values are the values of the comment, in order.
	Values []Value
	// Line is the line of the comment, counted from 1.
	Line int
}

// An InlineError says what is wrong with a [PARAMS] comment, or with the match of
// a comment and its statement, and where. It never holds a value.
type InlineError struct {
	// Statement is the number of the statement, 0 when the error is about the whole
	// text. Of is how many statements there are.
	Statement, Of int
	// Line is the line of the comment (0 when there is none to point at).
	Line   int
	Reason string
}

func (e *InlineError) Error() string {
	var where []string
	if e.Line > 0 {
		where = append(where, "line "+strconv.Itoa(e.Line))
	}
	if e.Statement > 0 && e.Of > 1 {
		where = append(where, fmt.Sprintf("statement %d of %d", e.Statement, e.Of))
	}

	if len(where) == 0 {
		return InlineMarker + ": " + e.Reason
	}

	return InlineMarker + " (" + strings.Join(where, ", ") + "): " + e.Reason
}

// maxContinuationLines bounds the lines of one comment, so that a very long run of
// comment lines cannot be taken for one list.
const maxContinuationLines = 1 << 20

// A group is a [PARAMS] comment: the comment that starts it and the comments of
// the lines that continue its list.
type group struct {
	start, end int    // the bytes of the comments, from the first dash to the end of the last
	list       string // the text of the list, as it is to be parsed
	line       int
}

// A piece is the text between two semicolons.
type piece struct {
	start, end         int // the text, with the blanks and comments in front and the semicolon
	realStart, realEnd int // from the first token to the end of the last, the semicolon too
	has                bool
}

// ReadInline reads the [PARAMS] comments of a text. A text with none is a Script with
// Declared false. A comment that is not right is an error, never ignored: running
// the statement without its values would not be what was written.
func ReadInline(d sqlstmt.Dialect, text string) (Script, error) {
	if !strings.Contains(text, InlineMarker) {
		return Script{}, nil
	}

	tokens := sqlstmt.Scan(d, text)

	pieces := splitPieces(tokens)
	groups, err := findGroups(text, tokens)
	if err != nil {
		return Script{}, err
	}

	if len(groups) == 0 {
		return Script{}, nil
	}

	var real []int // the pieces that hold a statement

	for i, p := range pieces {
		if p.has {
			real = append(real, i)
		}
	}

	if len(real) == 0 {
		return Script{}, &InlineError{Line: groups[0].line, Reason: "there is no statement for it"}
	}

	script := Script{Declared: true, Statements: make([]InlineStatement, len(real))}
	owners := make([]int, len(groups)) // the statement of each comment, 0 based

	for g, grp := range groups {
		owner := ownerOf(pieces, real, grp.start)

		owners[g] = owner
		if st := &script.Statements[owner]; st.Declared {
			return Script{}, &InlineError{Statement: owner + 1, Of: len(real), Line: grp.line, Reason: "the statement has more than one comment; the list of values has to be in one"}
		}

		script.Statements[owner].Declared = true
		script.Statements[owner].Line = grp.line
	}

	for n, i := range real {
		script.Statements[n].Number = n + 1
		script.Statements[n].SQL = withoutGroups(text, pieces[i], groups)
		if i > 0 {
			// What is left of the line break and the blanks after the semicolon of the
			// statement before (and of its values, which were taken out).
			script.Statements[n].SQL = strings.TrimLeft(script.Statements[n].SQL, " \t\r\n")
		}
	}

	for g, grp := range groups {
		values, err := parseList(grp.list)
		if err != nil {
			return Script{}, &InlineError{Statement: owners[g] + 1, Of: len(real), Line: lineWithin(grp, err.offset), Reason: err.reason}
		}

		script.Statements[owners[g]].Values = values
	}

	return script, nil
}

// splitPieces cuts the tokens at the semicolons.
func splitPieces(tokens []sqlstmt.Token) []piece {
	var (
		pieces []piece
		cur    piece
	)

	for _, tok := range tokens {
		switch {
		case tok.Kind == sqlstmt.Semicolon:
			cur.end = tok.End
			if cur.has {
				cur.realEnd = tok.End
			}

			pieces = append(pieces, cur)
			cur = piece{start: tok.End}
		case tok.Trivia():
		default:
			if !cur.has {
				cur.has, cur.realStart = true, tok.Start
			}

			cur.realEnd = tok.End
		}
	}

	last := len(tokens)
	if last > 0 {
		cur.end = tokens[last-1].End
	}

	return append(pieces, cur)
}

// ownerOf says which statement a comment at a place belongs to (an index into
// real). A comment inside a statement, or after it, belongs to that statement, and
// so does one after its semicolon, on the line or on the lines that follow: the
// values are written at the end of the statement. Only a comment in front of the
// first statement belongs to the statement after it.
func ownerOf(pieces []piece, real []int, at int) int {
	owner := -1

	for n, i := range real {
		if pieces[i].realStart <= at {
			owner = n
		}
	}

	if owner < 0 {
		return 0
	}

	return owner
}

// findGroups finds the [PARAMS] comments among the tokens.
func findGroups(text string, tokens []sqlstmt.Token) ([]group, error) {
	var groups []group

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.Kind != sqlstmt.LineComment {
			continue
		}

		rest, ok := afterMarker(tok.Text(text))
		if !ok {
			continue
		}

		grp := group{start: tok.Start, end: tok.End, line: 1 + strings.Count(text[:tok.Start], "\n")}

		var (
			list  strings.Builder
			state listState
		)

		list.WriteString(rest)
		state.feed(rest)

		// A list that is not closed goes on in the comments of the lines below it.
		for lines := 0; !state.closed() && !state.broken() && lines < maxContinuationLines; lines++ {
			next := continuation(text, tokens, i)
			if next < 0 {
				break
			}

			i = next
			more := strings.TrimPrefix(tokens[i].Text(text), "--")

			list.WriteByte('\n')
			list.WriteString(more)
			state.feed("\n" + more)

			grp.end = tokens[i].End
		}

		grp.list = list.String()
		groups = append(groups, grp)
	}

	return groups, nil
}

// afterMarker gives what follows the marker in the text of a comment, and says
// whether the comment starts with it: two dashes, any blanks, [PARAMS].
func afterMarker(comment string) (string, bool) {
	if !strings.HasPrefix(comment, "--") {
		return "", false
	}

	body := strings.TrimLeft(comment[2:], " \t")
	if !strings.HasPrefix(body, InlineMarker) {
		return "", false
	}

	return strings.TrimRight(body[len(InlineMarker):], " \t\r"), true
}

// continuation gives the index of the comment on the line below the token i, when
// there is one and nothing but the line break lies between them.
func continuation(text string, tokens []sqlstmt.Token, i int) int {
	if i+2 >= len(tokens) {
		return -1
	}

	gap, next := tokens[i+1], tokens[i+2]
	if gap.Kind != sqlstmt.Space || next.Kind != sqlstmt.LineComment {
		return -1
	}

	if strings.Count(gap.Text(text), "\n") != 1 || !strings.HasPrefix(next.Text(text), "--") {
		return -1
	}

	return i + 2
}

// withoutGroups is the text of a piece without the comments of the values.
func withoutGroups(text string, p piece, groups []group) string {
	var out strings.Builder

	last := p.start

	for _, g := range groups {
		if g.start < p.start || g.end > p.end {
			continue
		}

		out.WriteString(text[last:g.start])
		last = g.end
	}

	if last == p.start {
		return text[p.start:p.end]
	}

	out.WriteString(text[last:p.end])

	return out.String()
}

// lineWithin is the line of the comment that a place in its list is on.
func lineWithin(g group, offset int) int {
	if offset <= 0 || offset > len(g.list) {
		return g.line
	}

	return g.line + strings.Count(g.list[:offset], "\n")
}

// A listState follows the brackets and strings of a JSON list as its text comes in,
// to know when the list is closed without parsing it again at every line.
type listState struct {
	started  bool
	depth    int
	inString bool
	escaped  bool
	done     bool
	notList  bool
}

func (s *listState) closed() bool { return s.done }

// broken is true when the text does not start as a list; no more lines are read for it.
func (s *listState) broken() bool { return s.notList }

func (s *listState) feed(text string) {
	for i := 0; i < len(text) && !s.done && !s.notList; i++ {
		c := text[i]

		if s.inString {
			switch {
			case s.escaped:
				s.escaped = false
			case c == '\\':
				s.escaped = true
			case c == '"':
				s.inString = false
			}

			continue
		}

		switch c {
		case ' ', '\t', '\r', '\n':
		case '"':
			if !s.started {
				s.notList = true
			}

			s.inString = true
		case '[', '{':
			if !s.started && c != '[' {
				s.notList = true
			}

			s.started = true
			s.depth++
		case ']', '}':
			s.depth--
			if s.started && s.depth <= 0 {
				s.done = true
			}
		default:
			if !s.started {
				s.notList = true
			}
		}
	}
}

// A listError is what is wrong with a list, and where in it (a byte offset, 0 when it
// cannot be said). The reason holds no value of the list.
type listError struct {
	reason string
	offset int
}

func (e *listError) Error() string { return e.reason }

// parseList reads the JSON array of a comment into values, keeping what each one is:
// a string stays text, a number a number, true and false a boolean, null NULL, and
// an array or an object JSON.
func parseList(text string) ([]Value, *listError) {
	body := strings.TrimSpace(text)
	lead := len(text) - len(strings.TrimLeft(text, " \t\r\n")) // where the body starts in the text

	list, err := parseBody(body)
	if err != nil && err.offset > 0 {
		err.offset += lead
	}

	return list, err
}

func parseBody(body string) ([]Value, *listError) {
	if body == "" {
		return nil, &listError{reason: "there is no list of values after it; write a JSON array, [PARAMS] [1, \"a\"]"}
	}

	if body[0] != '[' {
		return nil, &listError{reason: "the values have to be a JSON array, such as [1, \"a\", null]"}
	}

	dec := json.NewDecoder(strings.NewReader(body))

	var raw []json.RawMessage

	if err := dec.Decode(&raw); err != nil {
		return nil, describeJSONError(body, err)
	}

	if rest := bytes.TrimSpace([]byte(body[dec.InputOffset():])); len(rest) > 0 {
		return nil, &listError{reason: "there is text after the closing ]", offset: int(dec.InputOffset())}
	}

	values := make([]Value, len(raw))

	for i, item := range raw {
		value, err := valueOfJSON(item)
		if err != nil {
			return nil, &listError{reason: fmt.Sprintf("value %d: %s", i+1, err.Error())}
		}

		values[i] = value
	}

	return values, nil
}

func describeJSONError(body string, err error) *listError {
	var syntax *json.SyntaxError

	switch {
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return &listError{reason: "the list is not closed: a ] (or a closing quote, } or ]) is missing", offset: len(body)}
	case errors.As(err, &syntax):
		return &listError{reason: "the list is not valid JSON: " + syntax.Error(), offset: int(syntax.Offset)}
	default:
		return &listError{reason: "the list is not valid JSON"}
	}
}

// valueOfJSON makes the value of one element of the list.
func valueOfJSON(item json.RawMessage) (Value, error) {
	raw := bytes.TrimSpace(item)
	if len(raw) == 0 {
		return Value{}, errors.New("is empty")
	}

	switch raw[0] {
	case '"':
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return Value{}, errors.New("is not a valid string")
		}

		return Value{Kind: Text, Text: s}, nil
	case 't', 'f':
		return Value{Kind: Boolean, Text: string(raw)}, nil
	case 'n':
		return Value{Kind: Null}, nil
	case '[', '{':
		var compact bytes.Buffer
		if err := json.Compact(&compact, raw); err != nil {
			return Value{}, errors.New("is not valid JSON")
		}

		return Value{Kind: JSON, Text: compact.String()}, nil
	}

	return numberValue(string(raw))
}

// numberValue keeps a number what it is: an integer that fits 64 bits is an integer,
// a number with a fraction or an exponent a float, and a number that a float or an
// int64 cannot hold exactly is kept as the digits that were written.
func numberValue(text string) (Value, error) {
	if !strings.ContainsAny(text, ".eE") {
		if _, err := strconv.ParseInt(text, 10, 64); err == nil {
			return Value{Kind: Integer, Text: text}, nil
		}

		return Value{Kind: Decimal, Text: text}, nil
	}

	if significantDigits(text) > 15 {
		return Value{Kind: Decimal, Text: text}, nil
	}

	if _, err := strconv.ParseFloat(text, 64); err != nil {
		return Value{}, errors.New("is not a number that fits")
	}

	return Value{Kind: Float, Text: text}, nil
}

// significantDigits counts the digits of the mantissa of a number, not its leading
// zeros.
func significantDigits(text string) int {
	mantissa := text
	if i := strings.IndexAny(mantissa, "eE"); i >= 0 {
		mantissa = mantissa[:i]
	}

	digits := strings.TrimLeft(strings.NewReplacer("-", "", "+", "", ".", "").Replace(mantissa), "0")

	return len(digits)
}

// Bind makes what the driver runs of each statement of the script: its SQL with the
// placeholders of the driver, and the arguments, in the order the driver reads them.
//
// A statement with a [PARAMS] comment must have as many values as it has parameters:
// a PostgreSQL $n takes the nth value, a ? the one in its place, and a named
// parameter (:name, @name) the one in the order the names first appear. A statement
// with no comment must have no parameters. Either way it is the Bind of this package
// that builds the statement, from the text around the parameters and the placeholders
// only.
func (s Script) Bind(d sqlstmt.Dialect, format func(index int) string) ([]Bound, error) {
	bound := make([]Bound, 0, len(s.Statements))

	for _, st := range s.Statements {
		found := Find(d, st.SQL)

		fail := func(reason string) error {
			return &InlineError{Statement: st.Number, Of: len(s.Statements), Line: st.Line, Reason: reason}
		}

		if !st.Declared {
			if !found.Empty() {
				return nil, fail(fmt.Sprintf("the statement uses %s but has no [PARAMS] comment with its values", describeParams(found)))
			}

			bound = append(bound, Bound{SQL: st.SQL})

			continue
		}

		values, err := matchValues(found, st.Values)
		if err != nil {
			return nil, fail(err.Error())
		}

		one, err := Bind(st.SQL, found, values, format)
		if err != nil {
			return nil, fail(err.Error())
		}

		bound = append(bound, one)
	}

	return bound, nil
}

// matchValues says which value goes to which parameter of a statement.
func matchValues(found Found, values []Value) (map[string]Value, error) {
	byKey := make(map[string]Value, len(found.Params))

	numbered, named := 0, 0

	for _, p := range found.Params {
		if _, ok := numberOfKey(p.Key); ok {
			numbered++
		} else {
			named++
		}
	}

	switch {
	case numbered > 0 && named > 0:
		return nil, errors.New("the statement mixes numbered and named parameters, so the values cannot be matched to them")
	case named > 0:
		return matchNamed(found, values, byKey)
	}

	highest := 0

	used := make(map[int]bool, len(found.Params))

	for _, p := range found.Params {
		n, _ := numberOfKey(p.Key)
		used[n] = true

		highest = max(highest, n)
	}

	switch {
	case highest > len(values):
		return nil, fmt.Errorf("the statement uses parameters up to %s but the list has only %d value%s", keyOfNumber(found, highest), len(values), plural(len(values)))
	case len(values) > highest:
		return nil, fmt.Errorf("the list has %d values but the statement uses %s", len(values), describeParams(found))
	}

	for n := 1; n <= len(values); n++ {
		if !used[n] {
			return nil, fmt.Errorf("the list has a value %d but the statement does not use parameter %d", n, n)
		}
	}

	for _, p := range found.Params {
		n, _ := numberOfKey(p.Key)
		byKey[p.Key] = values[n-1]
	}

	return byKey, nil
}

func matchNamed(found Found, values []Value, byKey map[string]Value) (map[string]Value, error) {
	if len(values) != len(found.Params) {
		return nil, fmt.Errorf("the statement uses %s but the list has %d value%s (named parameters take the values in the order the names first appear)",
			describeParams(found), len(values), plural(len(values)))
	}

	for i, p := range found.Params {
		byKey[p.Key] = values[i]
	}

	return byKey, nil
}

// numberOfKey is the number of a numbered parameter ("$3", "?2").
func numberOfKey(key string) (int, bool) {
	if len(key) < 2 || (key[0] != '$' && key[0] != '?') {
		return 0, false
	}

	n, err := strconv.Atoi(key[1:])
	if err != nil || n < 1 {
		return 0, false
	}

	return n, true
}

// keyOfNumber is how the statement writes the parameter with the number.
func keyOfNumber(found Found, n int) string {
	for _, p := range found.Params {
		if got, ok := numberOfKey(p.Key); ok && got == n {
			return p.Label
		}
	}

	return "$" + strconv.Itoa(n)
}

// describeParams lists the parameters of a statement for a message: "$1, $2 and $3".
func describeParams(found Found) string {
	labels := make([]string, len(found.Params))
	for i, p := range found.Params {
		labels[i] = p.Label
	}

	switch len(labels) {
	case 0:
		return "no parameters"
	case 1:
		return labels[0]
	}

	const shown = 6
	if len(labels) > shown {
		return fmt.Sprintf("%d parameters (%s ... %s)", len(labels), labels[0], labels[len(labels)-1])
	}

	return strings.Join(labels[:len(labels)-1], ", ") + " and " + labels[len(labels)-1]
}

func plural(n int) string {
	if n == 1 {
		return ""
	}

	return "s"
}
