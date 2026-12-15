package sqlstmt

import "strings"

// DangerKind is a way in which a statement can do damage that cannot be seen by
// what class it is of. It is read from the tokens of the statement, so a word in
// a string, a comment or a quoted name is never taken for a keyword, and the
// statements of a script and the steps of a WITH are each looked at.
type DangerKind uint8

const (
	// NoWhere is an UPDATE or a DELETE with no WHERE: it changes every row.
	NoWhere DangerKind = iota + 1
	// AlwaysTrue is an UPDATE or a DELETE whose WHERE is true for every row
	// (WHERE 1 = 1, WHERE TRUE, ... OR 1 = 1): the same as none.
	AlwaysTrue
	// Truncate empties a table.
	Truncate
	// Drop removes an object: a table, a view, an index, a schema, a database...
	Drop
	// DropPart removes a column, a constraint or an index of a table (ALTER TABLE ... DROP).
	DropPart
	// ChangeType may lose data by changing what a column holds (MODIFY, CHANGE,
	// ALTER COLUMN ... TYPE).
	ChangeType
	// Rename breaks what uses the old name.
	Rename
	// Replace replaces an object that exists (CREATE OR REPLACE).
	Replace
)

// Destructive says that the damage cannot be taken back by running something
// else: data or an object is gone. The others (ChangeType, Rename, Replace) only
// may be.
func (k DangerKind) Destructive() bool { return k >= NoWhere && k <= DropPart }

func (k DangerKind) String() string {
	names := [...]string{"", "no where", "always true", "truncate", "drop", "drop part", "change type", "rename", "replace"}
	if int(k) < len(names) {
		return names[k]
	}

	return ""
}

// Danger is one such finding in a statement.
type Danger struct {
	Kind DangerKind
	// Verb is what the statement does, in capitals: "DELETE", "DROP TABLE",
	// "ALTER TABLE ... DROP".
	Verb string
	// Object is the table or object that it is done to, as it is written (with
	// its quotes) and without its parameters; empty when it could not be read.
	Object string
}

// Reviewed is a statement of a script, with what is known of it.
type Reviewed struct {
	// Index is the place of the statement in the script, from 0.
	Index int
	// Start and End are its byte range in the text.
	Start, End int
	Info       Info
	Dangers    []Danger
}

// Review reads every statement of a script: what it is (Classify) and what
// danger it holds. Empty statements are left out.
func Review(d Dialect, text string) []Reviewed {
	statements := Split(d, text)
	out := make([]Reviewed, len(statements))

	for i, s := range statements {
		first, last := s.Tokens[0], s.Tokens[len(s.Tokens)-1]
		out[i] = Reviewed{
			Index: i, Start: first.Start, End: last.End,
			Info:    classifyTokens(d, text, s.Tokens),
			Dangers: dangersOf(d, text, s.Tokens),
		}
	}

	return out
}

// Excerpt is the statement on one line, cut to at most limit runes with an
// ellipsis.
func (r Reviewed) Excerpt(text string, limit int) string {
	line := strings.Join(strings.Fields(text[r.Start:r.End]), " ")

	runes := []rune(line)
	if limit > 1 && len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}

	return line
}

func dangersOf(d Dialect, text string, tokens []Token) []Danger {
	words := wordsOf(text, tokens)
	if len(words) == 0 || words[0].text == "" {
		return nil
	}

	info := classifyTokens(d, text, tokens)

	switch {
	case info.Class.Control():
		return nil
	case info.Class == ClassSchema:
		return schemaDangers(d, text, tokens, words)
	}

	// EXPLAIN without ANALYZE plans the statement and does not run it.
	if words[0].text == "EXPLAIN" && !hasWord(words, 1, "ANALYZE", "ANALYSE") {
		return nil
	}

	return dataDangers(text, tokens, words)
}

// notStarter are the words that an UPDATE or DELETE can follow without starting a
// statement: FOR UPDATE, FOR NO KEY UPDATE, ON CONFLICT DO UPDATE, ON DUPLICATE
// KEY UPDATE, WHEN MATCHED THEN DELETE, ON DELETE CASCADE.
var notStarter = map[string]bool{"FOR": true, "KEY": true, "DO": true, "THEN": true, "ON": true, "NO": true, "OF": true}

// startsStatement says whether the UPDATE or DELETE at i begins a data change:
// the start of the statement, a step of a WITH, what follows EXPLAIN ANALYZE or
// the end of a WITH, or (SQL Server writes no semicolons) a change that follows
// another statement.
func startsStatement(text string, tokens []Token, words []word, i int) bool {
	if i == 0 {
		return true
	}

	prev := tokens[i-1]

	switch {
	case prev.Kind == Punct && text[prev.Start:prev.End] == ".":
		return false
	case prev.Kind == Word && notStarter[words[i-1].text]:
		return false
	}

	return true
}

// stopsClause says that the word is the start of something that is not a part of
// the UPDATE or DELETE it follows, which is possible when the statements are not
// separated.
func stopsClause(text string) bool {
	switch text {
	case "SELECT", "INSERT", "MERGE", "DROP", "TRUNCATE", "CREATE", "ALTER", "GO":
		return true
	}

	return false
}

func dataDangers(text string, tokens []Token, words []word) []Danger {
	var out []Danger

	for i, w := range words {
		if w.text != "UPDATE" && w.text != "DELETE" {
			continue
		}

		if !startsStatement(text, tokens, words, i) {
			continue
		}

		// The words of this change: up to the parenthesis that closes it, or the
		// start of another change or statement at its level.
		end := len(words)

		for j := i + 1; j < len(words); j++ {
			if words[j].depth < w.depth {
				end = j

				break
			}

			if words[j].depth == w.depth && (stopsClause(words[j].text) || (words[j].text == "UPDATE" || words[j].text == "DELETE") && startsStatement(text, tokens, words, j)) {
				end = j

				break
			}
		}

		where := -1

		for j := i + 1; j < end; j++ {
			if words[j].depth == w.depth && words[j].text == "WHERE" {
				where = j

				break
			}
		}

		verb := w.text
		object := tableAfter(text, tokens, words, i)

		switch {
		case where < 0:
			out = append(out, Danger{Kind: NoWhere, Verb: verb, Object: object})
		case conditionAlwaysTrue(text, tokens, words, where+1, end, w.depth):
			out = append(out, Danger{Kind: AlwaysTrue, Verb: verb, Object: object})
		}
	}

	return out
}

// conditionAlwaysTrue reads the condition that is in words[from:end] at depth and
// says that one of the alternatives that OR joins is true by itself.
func conditionAlwaysTrue(text string, tokens []Token, words []word, from, end, depth int) bool {
	// The condition ends where the clauses that come after it begin.
	for j := from; j < end; j++ {
		if words[j].depth == depth {
			switch words[j].text {
			case "RETURNING", "ORDER", "LIMIT", "OUTPUT", "OPTION", "FOR":
				end = j
			}
		}

		if end == j {
			break
		}
	}

	start := from

	for j := from; j <= end; j++ {
		if j == end || (words[j].depth == depth && words[j].text == "OR") {
			if trivialTrue(text, tokens[start:j]) {
				return true
			}

			start = j + 1
		}
	}

	return false
}

// trivialTrue is a condition that is plainly true: TRUE, a number that is not
// zero, or the same number or string on both sides of an =. A pair of
// parentheses around it is allowed.
func trivialTrue(text string, tokens []Token) bool {
	for len(tokens) >= 2 && tokens[0].Kind == Punct && text[tokens[0].Start:tokens[0].End] == "(" &&
		tokens[len(tokens)-1].Kind == Punct && text[tokens[len(tokens)-1].Start:tokens[len(tokens)-1].End] == ")" {
		tokens = tokens[1 : len(tokens)-1]
	}

	switch len(tokens) {
	case 1:
		t := tokens[0]

		switch t.Kind {
		case Word:
			return strings.EqualFold(t.Text(text), "TRUE")
		case Number:
			return strings.Trim(t.Text(text), "0.") != ""
		}
	case 3:
		a, op, b := tokens[0], tokens[1], tokens[2]

		if op.Kind == Operator && text[op.Start:op.End] == "=" && a.Kind == b.Kind && (a.Kind == Number || a.Kind == String) {
			return a.Text(text) == b.Text(text)
		}
	}

	return false
}

// tableAfter reads the name of what UPDATE or DELETE at i is done to.
func tableAfter(text string, tokens []Token, words []word, i int) string {
	j := i + 1

	for j < len(tokens) {
		t := tokens[j]

		switch {
		case t.Kind == Word && (words[j].text == "FROM" || words[j].text == "ONLY" || words[j].text == "LOW_PRIORITY" ||
			words[j].text == "IGNORE" || words[j].text == "QUICK" || words[j].text == "OR"):
			j++

			continue
		case t.Kind == Word && words[j].text == "TOP" && j+1 < len(tokens) && text[tokens[j+1].Start:tokens[j+1].End] == "(":
			// TOP (n) of SQL Server.
			depth := 0

			for j++; j < len(tokens); j++ {
				switch text[tokens[j].Start:tokens[j].End] {
				case "(":
					depth++
				case ")":
					depth--
				}

				if depth == 0 {
					j++

					break
				}
			}

			continue
		}

		break
	}

	return nameAt(text, tokens, j)
}

// nameAt reads a name that may have several parts: schema.table, "a"."b".
func nameAt(text string, tokens []Token, i int) string {
	var b strings.Builder

	for i < len(tokens) {
		t := tokens[i]
		if t.Kind != Word && t.Kind != QuotedIdent {
			break
		}

		b.WriteString(t.Text(text))

		if i+2 < len(tokens) && tokens[i+1].Kind == Punct && text[tokens[i+1].Start:tokens[i+1].End] == "." {
			b.WriteByte('.')

			i += 2

			continue
		}

		break
	}

	return b.String()
}

func schemaDangers(d Dialect, text string, tokens []Token, words []word) []Danger {
	var out []Danger

	switch words[0].text {
	case "DROP":
		i := 1

		for i < len(words) {
			switch words[i].text {
			case "TEMPORARY", "TEMP", "MATERIALIZED", "FOREIGN", "EXTERNAL", "UNIQUE", "OR", "REPLACE":
				i++

				continue
			}

			break
		}

		kind := ""
		if i < len(words) {
			kind = words[i].text
			i++
		}

		for i < len(words) && (words[i].text == "CONCURRENTLY" || words[i].text == "IF" || words[i].text == "EXISTS") {
			i++
		}

		verb := "DROP"
		if kind != "" {
			verb += " " + kind
		}

		out = append(out, Danger{Kind: Drop, Verb: verb, Object: nameAt(text, tokens, i)})
	case "TRUNCATE":
		i := 1

		for i < len(words) && (words[i].text == "TABLE" || words[i].text == "ONLY") {
			i++
		}

		out = append(out, Danger{Kind: Truncate, Verb: "TRUNCATE", Object: nameAt(text, tokens, i)})
	case "RENAME":
		out = append(out, Danger{Kind: Rename, Verb: "RENAME", Object: ""})
	case "CREATE":
		// CREATE OR REPLACE <kind> <name>: the words are among the first few.
		for i := 1; i+1 < len(words) && i < 4; i++ {
			if words[i].text == "REPLACE" && words[i-1].text == "OR" {
				out = append(out, Danger{Kind: Replace, Verb: "CREATE OR REPLACE " + words[i+1].text, Object: nameAt(text, tokens, i+2)})

				break
			}
		}
	case "ALTER":
		out = append(out, alterDangers(d, text, tokens, words)...)
	}

	return out
}

func alterDangers(d Dialect, text string, tokens []Token, words []word) []Danger {
	if len(words) < 3 || words[1].text != "TABLE" {
		return nil
	}

	i := 2

	for i < len(words) && (words[i].text == "IF" || words[i].text == "EXISTS" || words[i].text == "ONLY") {
		i++
	}

	object := nameAt(text, tokens, i)

	var out []Danger

	dropped, retyped, renamed := false, false, false

	for j := i + 1; j < len(words); j++ {
		if words[j].depth != 0 {
			continue
		}

		next := ""
		if j+1 < len(words) {
			next = words[j+1].text
		}

		switch words[j].text {
		case "DROP":
			switch next {
			case "NOT", "DEFAULT", "IDENTITY", "EXPRESSION", "GENERATED":
				// ALTER COLUMN c DROP NOT NULL / DROP DEFAULT: nothing is lost.
			default:
				dropped = true
			}
		case "MODIFY", "CHANGE", "TYPE":
			retyped = true
		case "ALTER":
			if d == SQLServer && next == "COLUMN" {
				retyped = true
			}
		case "RENAME":
			renamed = true
		}
	}

	if dropped {
		out = append(out, Danger{Kind: DropPart, Verb: "ALTER TABLE ... DROP", Object: object})
	}

	if retyped {
		out = append(out, Danger{Kind: ChangeType, Verb: "ALTER TABLE ... column type", Object: object})
	}

	if renamed {
		out = append(out, Danger{Kind: Rename, Verb: "ALTER TABLE ... RENAME", Object: object})
	}

	return out
}
