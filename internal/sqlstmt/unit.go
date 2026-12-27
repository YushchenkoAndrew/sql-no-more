package sqlstmt

import (
	"errors"
	"strings"
)

// A Picked statement is the one statement of a script that is to be run alone.
type Picked struct {
	// Text is the statement with what is written behind it, up to the next
	// statement: a comment after its ; belongs to it.
	Text string
	// Number counts from 1, and Of is how many statements the script has.
	Number, Of int
}

// ErrUnclear is a script whose statements cannot be told apart well enough to
// run one of them alone.
var ErrUnclear = errors.New("cannot tell where the statement ends: select the text to run")

// unit is a statement as it can be run alone: from its first token to the end of
// its last token or its ;.
type unit struct {
	start, end int
	tokens     []Token
}

// At picks the statement of the cursor. A cursor between two statements belongs
// to the one below it, unless it is on the line where the one above ends. A
// cursor behind the last statement belongs to the last one. The second result is
// false when the text holds no statement.
//
// Unlike Bounds, which serves completion, At does not cut a CREATE of a trigger
// or of a routine at the ; inside its BEGIN ... END, and it refuses (ErrUnclear)
// where running a part could run what was meant to run only under a condition.
func At(d Dialect, text string, cursor int) (Picked, bool, error) {
	units, err := unitsOf(d, text)
	if len(units) == 0 {
		return Picked{}, false, err
	}
	if err != nil {
		return Picked{}, true, err
	}

	cursor = min(max(cursor, 0), len(text))
	at := len(units) - 1

	for i, u := range units {
		if cursor < u.start {
			at = i
			if i > 0 && !strings.Contains(text[units[i-1].end:cursor], "\n") {
				at = i - 1
			}
			break
		}
		if cursor <= u.end {
			at = i
			break
		}
	}

	// What is in front of the first statement is its own: a comment with the
	// values of its parameters may be there.
	start, end := 0, len(text)
	if at > 0 {
		start = units[at].start
	}
	if at+1 < len(units) {
		end = units[at+1].start
	}

	// SQL Server needs no ; between statements, so what looks like one
	// statement may be two. A word that changes data anywhere but at the front
	// is taken as the sign of that.
	if d == SQLServer && !createsRoutine(text, units[at].tokens) {
		for i, t := range units[at].tokens {
			if i > 0 && t.Kind == Word && changesData[wordOf(text, t)] {
				return Picked{}, true, ErrUnclear
			}
		}
	}

	return Picked{Text: strings.TrimSpace(text[start:end]), Number: at + 1, Of: len(units)}, true, nil
}

var changesData = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "DROP": true, "TRUNCATE": true,
	"ALTER": true, "CREATE": true, "MERGE": true, "EXEC": true, "EXECUTE": true,
}

func wordOf(text string, t Token) string {
	if t.Kind != Word {
		return ""
	}

	return strings.ToUpper(t.Text(text))
}

func unitsOf(d Dialect, text string) ([]unit, error) {
	statements := Split(d, text)
	units := make([]unit, 0, len(statements))

	var unclear error

	for i := 0; i < len(statements); i++ {
		s := statements[i]
		last := i

		switch {
		case createsRoutine(text, s.Tokens):
			last = routineEnd(d, text, statements, i)
		case startsCompound(text, s.Tokens):
			last = blockEnd(text, statements, i)
		}

		u := unit{start: s.Tokens[0].Start, tokens: s.Tokens}
		for _, inner := range statements[i+1 : last+1] {
			u.tokens = append(u.tokens[:len(u.tokens):len(u.tokens)], inner.Tokens...)
		}
		u.end = endOf(statements[last])
		units = append(units, u)

		if d == SQLServer && hasControlFlow(text, u.tokens) && !createsRoutine(text, s.Tokens) {
			unclear = ErrUnclear
		}
		// DELIMITER is a command of the MySQL client that moves where
		// statements end.
		if wordOf(text, s.Tokens[0]) == "DELIMITER" {
			unclear = ErrUnclear
		}

		i = last
	}

	return units, unclear
}

// endOf is the end of a statement: its ; or else its last token. The End of a
// Statement includes the ; already; without one it runs to the end of the text.
func endOf(s Statement) int {
	last := s.Tokens[len(s.Tokens)-1].End
	if s.End > last {
		return s.End
	}

	return last
}

// createsRoutine says that a statement creates something with a body of
// statements.
func createsRoutine(text string, tokens []Token) bool {
	if first := wordOf(text, tokens[0]); first != "CREATE" && first != "ALTER" {
		return false
	}

	for _, t := range tokens[1:] {
		switch wordOf(text, t) {
		case "TRIGGER", "PROCEDURE", "PROC", "FUNCTION", "EVENT":
			return true
		case "TABLE", "VIEW", "INDEX", "BEGIN":
			return false
		}
	}

	return false
}

// startsCompound is the BEGIN NOT ATOMIC of MariaDB.
func startsCompound(text string, tokens []Token) bool {
	return len(tokens) > 1 && wordOf(text, tokens[0]) == "BEGIN" && wordOf(text, tokens[1]) == "NOT"
}

func routineEnd(d Dialect, text string, statements []Statement, from int) int {
	// The body of a routine of SQL Server is the rest of the batch.
	if d == SQLServer {
		return len(statements) - 1
	}

	for _, t := range statements[from].Tokens {
		if wordOf(text, t) == "BEGIN" {
			return blockEnd(text, statements, from)
		}
	}

	// A body without BEGIN can still be IF ... END IF.
	last := from
	for i := from + 1; i < len(statements); i++ {
		if wordOf(text, statements[i].Tokens[0]) == "END" {
			last = i
		}
	}

	return last
}

// blockEnd is the statement that closes the BEGIN of statement from.
func blockEnd(text string, statements []Statement, from int) int {
	depth := 0

	for i := from; i < len(statements); i++ {
		tokens := statements[i].Tokens

		for j := 0; j < len(tokens); j++ {
			switch wordOf(text, tokens[j]) {
			case "BEGIN", "CASE":
				depth++
			case "END":
				next := ""
				if j+1 < len(tokens) {
					next = wordOf(text, tokens[j+1])
				}
				switch next {
				case "IF", "LOOP", "WHILE", "REPEAT", "FOR":
					j++ // closes what was not counted
				case "CASE":
					depth--
					j++
				default:
					depth--
				}
			}
		}

		if depth <= 0 {
			return i
		}
	}

	return len(statements) - 1
}

// hasControlFlow says that statements of T-SQL depend on a condition or a block.
func hasControlFlow(text string, tokens []Token) bool {
	for i, t := range tokens {
		switch wordOf(text, t) {
		case "WHILE", "GOTO":
			return true
		case "IF":
			// DROP TABLE IF EXISTS is not a condition.
			if i == 0 || (i+1 < len(tokens) && wordOf(text, tokens[i+1]) != "EXISTS" && wordOf(text, tokens[i+1]) != "NOT") {
				return true
			}
		case "BEGIN":
			if i+1 >= len(tokens) || (wordOf(text, tokens[i+1]) != "TRAN" && wordOf(text, tokens[i+1]) != "TRANSACTION") {
				return true
			}
		}
	}

	return false
}

// Units are the statements of a script as they are run one by one, each with the
// comments in front of it. A CREATE of a trigger or a routine stays whole.
func Units(d Dialect, text string) []string {
	units, _ := unitsOf(d, text)
	statements := make([]string, 0, len(units))

	from := 0
	for _, u := range units {
		statements = append(statements, strings.TrimSpace(text[from:u.end]))
		from = u.end
	}

	return statements
}
