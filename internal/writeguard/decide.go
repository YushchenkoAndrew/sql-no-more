package writeguard

import (
	"fmt"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// Action is what is done before a script is run.
type Action uint8

const (
	// Allow runs it.
	Allow Action = iota
	// Confirm asks yes or no.
	Confirm
	// ConfirmTyped asks for the name of the connection to be typed: for what is
	// dangerous on production.
	ConfirmTyped
)

// Context is what is known besides the statements.
type Context struct {
	Env   Env
	Level Level
	// Connection is the name of the connection: what is typed to confirm on
	// production.
	Connection string
	// InTransaction: the statements run in an open transaction, and can be rolled back.
	InTransaction bool
	// CommitsDDL: a statement that changes the schema commits by itself (MySQL), so
	// a transaction does not protect from it.
	CommitsDDL bool
}

// Reason is one statement that the question is about.
type Reason struct {
	// Statement is its place in the script, from 1, and Of how many there are.
	Statement, Of int
	// Text says what is wrong with it, in a line.
	Text string
	// Excerpt is the statement on one line.
	Excerpt string
	// Destructive: what it does cannot be undone by running something else.
	Destructive bool
}

// Verdict is the answer of Decide.
type Verdict struct {
	Action Action
	// Title is the question, in a line.
	Title string
	// Reasons are what the question is about, the most dangerous first; at most
	// MaxReasons of them.
	Reasons []Reason
	// More is how many reasons were left out of Reasons.
	More int
	// Phrase is what is to be typed, for ConfirmTyped.
	Phrase string
	// Writes is how many statements of the script may change data or the schema.
	Writes int
	// Rollback says that the statements are in a transaction that can undo them, so
	// the question says it.
	Rollback bool
}

// MaxReasons is how many statements a question lists.
const MaxReasons = 6

// ExcerptWidth is how many characters of a statement a question shows.
const ExcerptWidth = 110

// Decide says what is to be done with the script before it is run.
func Decide(d sqlstmt.Dialect, text string, ctx Context) Verdict {
	return decide(sqlstmt.Review(d, text), text, ctx)
}

type finding struct {
	reason Reason
	// rank orders the reasons: the destructive first.
	rank int
	// need is the least that is done about it.
	need Action
}

func decide(reviewed []sqlstmt.Reviewed, text string, ctx Context) Verdict {
	v := Verdict{}

	for _, r := range reviewed {
		if r.Info.Writes {
			v.Writes++
		}
	}

	if ctx.Level == Off || v.Writes == 0 {
		return v
	}

	prod := ctx.Env.Production()
	strict := ctx.Level == Strict

	var found []finding

	for _, r := range reviewed {
		if !r.Info.Writes {
			continue
		}

		// What a transaction takes back, it protects from, except what the database
		// commits by itself.
		covered := ctx.InTransaction && !(isSchema(r) && ctx.CommitsDDL)

		base := Reason{Statement: r.Index + 1, Of: len(reviewed), Excerpt: r.Excerpt(text, ExcerptWidth)}

		if len(r.Dangers) == 0 {
			// A plain change.
			if (prod || strict) && !covered {
				plain := base
				plain.Text = "changes data"

				if isSchema(r) {
					plain.Text = "changes the schema"
				}

				found = append(found, finding{reason: plain, rank: 0, need: Confirm})
			}

			continue
		}

		for _, danger := range r.Dangers {
			reason := base
			reason.Text = describe(danger)
			reason.Destructive = danger.Kind.Destructive()

			switch {
			case danger.Kind.Destructive():
				need := Confirm
				if prod && !covered {
					need = ConfirmTyped
				}

				found = append(found, finding{reason: reason, rank: 2, need: need})
			case prod || strict:
				if !covered {
					found = append(found, finding{reason: reason, rank: 1, need: Confirm})
				}
			}
		}
	}

	if len(found) == 0 {
		return v
	}

	// The worst first, and the script's order among the equal.
	for i := 1; i < len(found); i++ {
		for j := i; j > 0 && found[j].rank > found[j-1].rank; j-- {
			found[j], found[j-1] = found[j-1], found[j]
		}
	}

	for _, f := range found {
		if f.need > v.Action {
			v.Action = f.need
		}
	}

	for i, f := range found {
		if i < MaxReasons {
			v.Reasons = append(v.Reasons, f.reason)
		}
	}

	v.More = len(found) - len(v.Reasons)
	v.Rollback = ctx.InTransaction
	v.Title = title(v, ctx)

	if v.Action == ConfirmTyped {
		v.Phrase = strings.TrimSpace(ctx.Connection)
		if v.Phrase == "" {
			v.Phrase = "production"
		}
	}

	return v
}

func isSchema(r sqlstmt.Reviewed) bool { return r.Info.Class == sqlstmt.ClassSchema }

func title(v Verdict, ctx Context) string {
	where := ""

	switch {
	case ctx.Env.Production():
		where = " on PRODUCTION"
	case ctx.Env.Tagged():
		where = " on " + ctx.Env.Name()
	}

	destructive := false

	for _, r := range v.Reasons {
		destructive = destructive || r.Destructive
	}

	what := "Run this statement"
	if v.Writes > 1 {
		what = fmt.Sprintf("Run these %d statements", v.Writes)
	}

	if destructive {
		return what + where + "? It can destroy data"
	}

	return what + where + "?"
}

// describe says in a line what a danger is, with the table it is done to.
func describe(d sqlstmt.Danger) string {
	object := d.Object
	if object != "" {
		object = " " + object
	}

	switch d.Kind {
	case sqlstmt.NoWhere:
		return d.Verb + " without WHERE: every row of" + object + " is changed"
	case sqlstmt.AlwaysTrue:
		return d.Verb + " with a WHERE that is always true: every row of" + object + " is changed"
	case sqlstmt.Truncate:
		return "TRUNCATE empties" + object
	case sqlstmt.Drop:
		return d.Verb + object + " removes it for good"
	case sqlstmt.DropPart:
		return "ALTER TABLE" + object + " DROP removes a column or a constraint, and what it held"
	case sqlstmt.ChangeType:
		return "ALTER TABLE" + object + " changes the type of a column: values may be lost or refused"
	case sqlstmt.Rename:
		return d.Verb + object + " breaks what uses the old name"
	case sqlstmt.Replace:
		return d.Verb + object + " replaces what is there"
	}

	return d.Verb + object
}
