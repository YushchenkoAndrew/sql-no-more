package sqlstmt

import "strings"

type tokenKind int

const (
	tokenWord tokenKind = iota
	tokenQuoted
	tokenPunct
)

type token struct {
	kind  tokenKind
	text  string // an unquoted identifier, or the word as it was written
	depth int    // how many parentheses are open around it
	fn    string // the word before the innermost open parenthesis, lower case
}

func isWord(t token, word string) bool {
	return t.kind == tokenWord && strings.EqualFold(t.text, word)
}

// tokenize splits a statement into words, quoted identifiers and punctuation.
// Strings and comments are left out; they never name a table.
func tokenize(d Dialect, text string) []token {
	var tokens []token
	depth := 0

	// fns holds, for every open parenthesis, the word in front of it.
	var fns []string
	fn := func() string {
		if len(fns) == 0 {
			return ""
		}
		return fns[len(fns)-1]
	}

	for _, t := range Scan(d, text) {
		switch t.Kind {
		case Space, LineComment, BlockComment, String, DollarString:
		case QuotedIdent:
			inner := text[t.Start+1 : t.End]
			if t.Flags&Unterminated == 0 {
				inner = inner[:len(inner)-1]
			}
			tokens = append(tokens, token{kind: tokenQuoted, text: inner, depth: depth, fn: fn()})
		case Word, Number, Param:
			tokens = append(tokens, token{kind: tokenWord, text: text[t.Start:t.End], depth: depth, fn: fn()})
		default:
			word := text[t.Start:t.End]
			if word == "(" {
				before := ""
				if n := len(tokens); n > 0 && tokens[n-1].kind == tokenWord {
					before = strings.ToLower(tokens[n-1].text)
				}
				fns = append(fns, before)
				depth++
			}
			tokens = append(tokens, token{kind: tokenPunct, text: word, depth: depth, fn: fn()})
			if word == ")" {
				depth = max(depth-1, 0)
				if len(fns) > 0 {
					fns = fns[:len(fns)-1]
				}
			}
		}
	}

	return tokens
}

// Ref is a table named in a query.
type Ref struct {
	Schema string // empty when the query gives none
	Name   string
}

// Tables returns the tables that a SELECT names after FROM and JOIN, in the
// order they are written and without repeats. It also finds the tables of
// sub-queries. Names that are no table (a CTE, a function) are in the list too;
// the caller finds that out by asking the database.
func Tables(d Dialect, query string) []Ref {
	stmt, _ := Text(d, query, 0)
	tokens := tokenize(d, stmt)

	if len(tokens) == 0 || !(isWord(tokens[0], "select") || isWord(tokens[0], "with")) {
		return nil
	}

	var refs []Ref
	add := func(ref Ref) {
		for _, known := range refs {
			if known == ref {
				return
			}
		}
		refs = append(refs, ref)
	}

	for i, t := range tokens {
		if t.kind != tokenWord {
			continue
		}

		keyword := strings.ToLower(t.text)
		if keyword != "from" && keyword != "join" {
			continue
		}

		// extract(year FROM created) and friends read a value, not a table.
		switch t.fn {
		case "extract", "substring", "trim", "overlay", "position":
			continue
		}

		next := i + 1
		for {
			ref, end, ok := readRef(tokens, next)
			if !ok {
				break
			}
			add(ref)

			if keyword != "from" {
				break
			}

			// FROM a, b: skip an alias, go on after a comma.
			next = end
			if next < len(tokens) && isWord(tokens[next], "as") {
				next++
			}
			if next < len(tokens) && tokens[next].kind != tokenPunct && !isClauseWord(tokens[next]) {
				next++
			}
			if next < len(tokens) && tokens[next].kind == tokenPunct && tokens[next].text == "," {
				next++
				continue
			}
			break
		}
	}

	return refs
}

// readRef reads "name" or "schema.name" at tokens[at]. It returns the position
// after it.
func readRef(tokens []token, at int) (ref Ref, end int, ok bool) {
	for at < len(tokens) && (isWord(tokens[at], "only") || isWord(tokens[at], "lateral")) {
		at++
	}

	var names []string
	for at < len(tokens) {
		t := tokens[at]
		if t.kind == tokenPunct || (t.kind == tokenWord && isClauseWord(t)) {
			break
		}
		names = append(names, t.text)
		at++

		if at+1 < len(tokens) && tokens[at].kind == tokenPunct && tokens[at].text == "." {
			at++
			continue
		}
		break
	}

	switch len(names) {
	case 0:
		return Ref{}, at, false
	case 1:
		return Ref{Name: names[0]}, at, true
	}

	// database.schema.table: the last two parts are what matters.
	return Ref{Schema: names[len(names)-2], Name: names[len(names)-1]}, at, true
}

// isClauseWord reports whether t starts a clause, so it is no name or alias.
func isClauseWord(t token) bool {
	if t.kind != tokenWord {
		return false
	}

	switch strings.ToLower(t.text) {
	case "select", "where", "group", "order", "limit", "offset", "fetch", "having", "union", "intersect", "except",
		"on", "using", "join", "inner", "left", "right", "full", "cross", "natural", "outer", "window", "for", "returning":
		return true
	}

	return false
}
