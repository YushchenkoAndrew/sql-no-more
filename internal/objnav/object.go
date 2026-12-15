// Package objnav is the model of the object palette: which tables and views there
// are, which of them the person opens, pins and comes back to, and in what order
// to offer them for what has been typed. It reads no database and draws nothing:
// the objects are given to it (from the schema that is already loaded) and the
// palette is the component's.
package objnav

import "strings"

// Object is a table or a view of a database, as the tree names it.
type Object struct {
	Database string
	Schema   string
	Name     string
	View     bool
}

// Key identifies the object across runs. It does not include whether it is a
// table or a view: a table that is replaced by a view of the same name is the same
// thing to the person who opens it.
func (o Object) Key() string {
	return o.Database + "\x1f" + o.Schema + "\x1f" + o.Name
}

// Label is what the object is called inside its database: schema.name, or name.
func (o Object) Label() string {
	if o.Schema == "" {
		return o.Name
	}

	return o.Schema + "." + o.Name
}

// Path is the whole name, which is what is searched.
func (o Object) Path() string {
	if o.Database == "" {
		return o.Label()
	}

	return o.Database + "." + o.Label()
}

// labelOffset is where the label starts in the path, in runes.
func (o Object) labelOffset() int {
	if o.Database == "" {
		return 0
	}

	return len([]rune(o.Database)) + 1
}

// Qualified is the name to put in a query: schema.name, or name, without quoting
// (the driver quotes).
func (o Object) Qualified() string { return o.Label() }

func (o Object) valid() bool {
	return strings.TrimSpace(o.Name) != ""
}
