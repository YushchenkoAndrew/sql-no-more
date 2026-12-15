package vimedit

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const maxPatternLength = 1000

// lineRange is a range of rows of the buffer, both included.
type lineRange struct {
	from, to int
	given    bool
}

// runCommand runs one command line. What it has to say goes to e.out.
func (e *Editor) runCommand(line string) {
	line = strings.TrimLeft(line, " \t:")
	if strings.TrimSpace(line) == "" {
		return
	}

	rg, rest, err := e.parseRange(line)
	if err != nil {
		e.fail(err.Error())

		return
	}

	rest = strings.TrimLeft(rest, " \t")
	if rest == "" {
		// A range alone goes to its last line, as in vim.
		if rg.given {
			e.gotoRow(rg.to)
		}

		return
	}

	if rest[0] == '/' {
		e.findCommand(rest[1:])

		return
	}

	name, bang, args := splitCommand(rest)

	switch name {
	case "s", "substitute":
		e.substituteCommand(rg, args)
	case "sort":
		e.sortCommand(rg, bang, args)
	case "normal", "norm":
		e.normalCommand(rg, args)
	case "run", "exec":
		e.runQueryCommand(rg, args)
	case "q", "quit":
		e.emit(Effect{Kind: EffectLeave})
	case "export":
		e.emit(Effect{Kind: EffectExport, Text: strings.TrimSpace(args)})
	case "rsort":
		e.resultSortCommand(bang, args)
	case "rsearch", "rfind":
		e.emit(Effect{Kind: EffectSearchResults, Text: strings.TrimSpace(args)})
	case "help", "h":
		e.emit(Effect{Kind: EffectHelp})
	default:
		e.fail("Not an editor command: " + name)
	}
}

// splitCommand cuts a command into its name, a bang and the rest. The name is
// the letters; s and the other short names may be followed straight by their
// arguments (s/a/b/).
func splitCommand(s string) (name string, bang bool, args string) {
	end := 0
	for end < len(s) && (s[end] >= 'a' && s[end] <= 'z' || s[end] >= 'A' && s[end] <= 'Z') {
		end++
	}

	if end == 0 {
		return s, false, ""
	}

	name, args = s[:end], s[end:]

	if strings.HasPrefix(args, "!") {
		bang, args = true, args[1:]
	}

	return name, bang, args
}

// ---------------------------------------------------------------------------
// Ranges
// ---------------------------------------------------------------------------

func (e *Editor) parseRange(s string) (lineRange, string, error) {
	if strings.HasPrefix(s, "%") {
		return lineRange{0, e.lastRow(), true}, s[1:], nil
	}

	first, rest, ok, err := e.parseAddress(s)
	if err != nil {
		return lineRange{}, "", err
	}

	if !ok && !strings.HasPrefix(rest, ",") {
		return lineRange{e.cur.Row, e.cur.Row, false}, s, nil
	}

	if !ok {
		first = e.cur.Row
	}

	last := first

	if strings.HasPrefix(rest, ",") {
		second, after, ok2, err := e.parseAddress(rest[1:])
		if err != nil {
			return lineRange{}, "", err
		}

		rest = after

		if ok2 {
			last = second
		} else {
			last = e.cur.Row
		}
	}

	if first > last {
		first, last = last, first
	}

	return lineRange{first, last, true}, rest, nil
}

// parseAddress reads one address: a line number, ., $, '< or '>, and offsets
// like +2. It returns the row, 0-based.
func (e *Editor) parseAddress(s string) (row int, rest string, ok bool, err error) {
	s = strings.TrimLeft(s, " ")
	rest = s

	switch {
	case s == "":
		return 0, s, false, nil
	case s[0] >= '0' && s[0] <= '9':
		end := 0
		for end < len(s) && s[end] >= '0' && s[end] <= '9' {
			end++
		}

		n, convErr := strconv.Atoi(s[:end])
		if convErr != nil {
			return 0, s, false, fmt.Errorf("Invalid range")
		}

		row, rest, ok = n-1, s[end:], true
	case s[0] == '.':
		row, rest, ok = e.cur.Row, s[1:], true
	case s[0] == '$':
		row, rest, ok = e.lastRow(), s[1:], true
	case strings.HasPrefix(s, "'<") || strings.HasPrefix(s, "'>"):
		if !e.marks.set {
			return 0, s, false, fmt.Errorf("Mark not set")
		}

		row = e.marks.from
		if s[1] == '>' {
			row = e.marks.to
		}

		rest, ok = s[2:], true
	case s[0] == '+' || s[0] == '-':
		row, ok = e.cur.Row, true
	default:
		return 0, s, false, nil
	}

	for len(rest) > 0 && (rest[0] == '+' || rest[0] == '-') {
		sign := 1
		if rest[0] == '-' {
			sign = -1
		}

		end := 1
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}

		n := 1
		if end > 1 {
			var convErr error
			if n, convErr = strconv.Atoi(rest[1:end]); convErr != nil {
				return 0, s, false, fmt.Errorf("Invalid range")
			}
		}

		row += sign * n
		rest = rest[end:]
	}

	if row < 0 || row > e.lastRow() {
		return 0, s, false, fmt.Errorf("Invalid range")
	}

	return row, rest, true, nil
}

func (e *Editor) gotoRow(row int) {
	row = min(max(row, 0), e.lastRow())
	e.cur = Pos{row, firstNonBlank(e.lines[row])}
	e.clampNormal()
	e.setWant()
}

// ---------------------------------------------------------------------------
// Searching and substituting
// ---------------------------------------------------------------------------

func compilePattern(pattern string, ignoreCase bool) (*regexp.Regexp, error) {
	if len(pattern) > maxPatternLength {
		return nil, fmt.Errorf("The pattern is too long")
	}

	if ignoreCase {
		pattern = "(?i)" + pattern
	}

	re, err := regexp.Compile(pattern)
	if err != nil {
		message := err.Error()
		message = strings.TrimPrefix(message, "error parsing regexp: ")

		return nil, fmt.Errorf("Invalid pattern: %s", message)
	}

	return re, nil
}

// findCommand moves to the next line that matches, from the line after the
// cursor, round the end of the buffer. :/pattern
func (e *Editor) findCommand(pattern string) {
	if pattern == "" {
		pattern = e.search
	}

	if pattern == "" {
		e.fail("No previous pattern")

		return
	}

	re, err := compilePattern(pattern, false)
	if err != nil {
		e.fail(err.Error())

		return
	}

	e.search = pattern

	start := e.cur.Row

	for step := 1; step <= len(e.lines); step++ {
		row := (start + step) % len(e.lines)

		if loc := re.FindStringIndex(e.lines[row]); loc != nil {
			e.cur = Pos{row, loc[0]}
			e.clampNormal()
			e.setWant()

			if row <= start {
				e.say("Search hit the end, continuing at the top")
			}

			return
		}
	}

	e.fail("Pattern not found: " + pattern)
}

// substituteCommand is :[range]s/pattern/replacement/[gi]
func (e *Editor) substituteCommand(rg lineRange, args string) {
	if args == "" {
		e.fail("Usage: :s/pattern/replacement/[gi]")

		return
	}

	delimiter := rune(args[0])
	if !strings.ContainsRune("/#,!@%;", delimiter) {
		e.fail("Usage: :s/pattern/replacement/[gi]")

		return
	}

	parts := splitDelimited(args[1:], delimiter, 3)
	pattern, replacement, flags := parts[0], parts[1], parts[2]

	global, ignoreCase := false, false

	for _, f := range flags {
		switch f {
		case 'g':
			global = true
		case 'i':
			ignoreCase = true
		case ' ':
		default:
			e.fail("Unknown flag: " + string(f))

			return
		}
	}

	if pattern == "" {
		pattern = e.search
	}

	if pattern == "" {
		e.fail("No previous pattern")

		return
	}

	if len(replacement) > maxPatternLength {
		e.fail("The replacement is too long")

		return
	}

	re, err := compilePattern(pattern, ignoreCase)
	if err != nil {
		e.fail(err.Error())

		return
	}

	e.search = pattern

	var (
		lines   = copyLines(e.lines)
		changed []int
		count   int
		built   []string
	)

	for row := rg.from; row <= rg.to; row++ {
		line := e.lines[row]

		limit := 1
		if global {
			limit = -1
		}

		matches := re.FindAllStringSubmatchIndex(line, limit)
		if len(matches) == 0 {
			continue
		}

		var out strings.Builder

		last := 0

		for _, m := range matches {
			out.WriteString(line[last:m[0]])
			out.WriteString(expandReplacement(replacement, line, m))
			last = m[1]
		}

		out.WriteString(line[last:])

		lines[row] = out.String()
		changed = append(changed, row)
		count += len(matches)
	}

	if count == 0 {
		e.fail("Pattern not found: " + pattern)

		return
	}

	// A \r in the replacement breaks the line.
	lastRow := changed[len(changed)-1]
	built = make([]string, 0, len(lines))
	newLast := 0

	for row, text := range lines {
		if row >= rg.from && row <= rg.to {
			built = append(built, strings.Split(text, "\n")...)
		} else {
			built = append(built, text)
		}

		if row == lastRow {
			newLast = len(built) - 1
		}
	}

	e.pushUndo()
	e.lines = built
	e.touch()
	e.gotoRow(newLast)
	e.say(fmt.Sprintf("%d substitution%s on %d line%s", count, plural(count), len(changed), plural(len(changed))))
}

func plural(n int) string {
	if n == 1 {
		return ""
	}

	return "s"
}

// splitDelimited cuts s at the delimiter into at most n parts (the last one
// takes the rest). \<delimiter> is the delimiter itself, and any other
// backslash pair stays as it is.
func splitDelimited(s string, delimiter rune, n int) []string {
	parts := make([]string, 0, n)

	var current strings.Builder

	runes := []rune(s)

	for i := 0; i < len(runes); i++ {
		r := runes[i]

		switch {
		case r == '\\' && i+1 < len(runes) && runes[i+1] == delimiter:
			current.WriteRune(delimiter)

			i++
		case r == '\\' && i+1 < len(runes):
			current.WriteRune(r)
			current.WriteRune(runes[i+1])

			i++
		case r == delimiter && len(parts) < n-1:
			parts = append(parts, current.String())
			current.Reset()
		default:
			current.WriteRune(r)
		}
	}

	parts = append(parts, current.String())

	for len(parts) < n {
		parts = append(parts, "")
	}

	return parts
}

// expandReplacement is the replacement for one match: & is the match, \1 to \9
// the groups, \r a line break, \t a tab, and \ before any other character is
// that character.
func expandReplacement(replacement, line string, m []int) string {
	var out strings.Builder

	group := func(n int) string {
		if 2*n+1 >= len(m) || m[2*n] < 0 {
			return ""
		}

		return line[m[2*n]:m[2*n+1]]
	}

	runes := []rune(replacement)

	for i := 0; i < len(runes); i++ {
		r := runes[i]

		switch {
		case r == '&':
			out.WriteString(group(0))
		case r == '\\' && i+1 < len(runes):
			i++

			switch next := runes[i]; {
			case next >= '0' && next <= '9':
				out.WriteString(group(int(next - '0')))
			case next == 'r':
				out.WriteByte('\n')
			case next == 't':
				out.WriteByte('\t')
			default:
				out.WriteRune(next)
			}
		default:
			out.WriteRune(r)
		}
	}

	return out.String()
}

// ---------------------------------------------------------------------------
// Sorting the lines
// ---------------------------------------------------------------------------

var firstNumber = regexp.MustCompile(`-?\d+(\.\d+)?`)

// sortCommand is :[range]sort[!] [i] [n] [u]. It sorts the lines of the range
// (all the lines without a range), the sort is stable, and it is one step of undo.
func (e *Editor) sortCommand(rg lineRange, reverse bool, args string) {
	ignoreCase, numeric, unique := false, false, false

	for _, f := range strings.ReplaceAll(args, " ", "") {
		switch f {
		case 'i':
			ignoreCase = true
		case 'n':
			numeric = true
		case 'u':
			unique = true
		default:
			e.fail("Unknown sort option: " + string(f))

			return
		}
	}

	if !rg.given {
		rg = lineRange{0, e.lastRow(), false}
	}

	type entry struct {
		line   string
		key    string
		number float64
		has    bool
	}

	entries := make([]entry, 0, rg.to-rg.from+1)

	for _, line := range e.lines[rg.from : rg.to+1] {
		item := entry{line: line, key: line}
		if ignoreCase {
			item.key = strings.ToLower(line)
		}

		if numeric {
			if text := firstNumber.FindString(line); text != "" {
				item.number, _ = strconv.ParseFloat(text, 64)
				item.has = true
			}
		}

		entries = append(entries, item)
	}

	less := func(a, b entry) bool {
		if numeric {
			// Lines with no number come first; lines with the same number (or
			// none) keep their order.
			if a.has != b.has {
				return !a.has
			}

			return a.number < b.number
		}

		return a.key < b.key
	}

	sort.SliceStable(entries, func(i, j int) bool {
		if reverse {
			return less(entries[j], entries[i])
		}

		return less(entries[i], entries[j])
	})

	sorted := make([]string, 0, len(entries))

	for i, item := range entries {
		if unique && i > 0 && !less(entries[i-1], item) && !less(item, entries[i-1]) {
			continue
		}

		sorted = append(sorted, item.line)
	}

	same := len(sorted) == rg.to-rg.from+1

	for i := 0; same && i < len(sorted); i++ {
		same = sorted[i] == e.lines[rg.from+i]
	}

	if same {
		return
	}

	e.pushUndo()

	rebuilt := append(copyLines(e.lines[:rg.from]), sorted...)
	e.lines = append(rebuilt, e.lines[rg.to+1:]...)
	e.touch()
	e.gotoRow(rg.from)
}

// ---------------------------------------------------------------------------
// :normal
// ---------------------------------------------------------------------------

// normalCommand is :[range]normal keys. The keys are typed in Normal mode at
// the start of each line of the range, from the last line to the first (so that
// a command that adds or takes away lines does not move the lines that are
// still to come). The keys count against the budget of the macros, and the
// whole command is one step of undo.
func (e *Editor) normalCommand(rg lineRange, args string) {
	script := strings.TrimPrefix(args, " ")
	if script == "" {
		e.fail("Usage: :normal keys")

		return
	}

	keys, err := ParseKeys(script)
	if err != nil {
		e.fail(err.Error())

		return
	}

	m := &e.macro
	if m.depth == 0 {
		m.budget, m.aborted = maxMacroKeys, ""
	}

	if m.depth >= maxMacroDepth {
		e.fail("commands are nested too deep")

		return
	}

	before := append([]snapshot(nil), e.undo...)
	start := e.snapshot()
	revBefore := e.rev

	m.depth++
	defer func() { m.depth-- }()

	for row := rg.to; row >= rg.from; row-- {
		if row > e.lastRow() {
			continue
		}

		e.mode = Normal
		e.pend = pending{}
		e.SetCursor(row, 0)

		for _, k := range keys {
			if m.budget <= 0 {
				m.aborted = "the commands ran for too long"
				e.fail(m.aborted)

				row = rg.from - 1

				break
			}

			m.budget--
			e.Handle(k)

			if m.aborted != "" {
				row = rg.from - 1

				break
			}
		}

		// What is left of an unfinished command or of Insert mode is ended.
		e.cl.active = false
		e.macro.wait = 0

		if e.mode != Normal {
			e.Handle(Key{Code: KeyEsc})
		}

		e.pend = pending{}
		e.grouping = false
	}

	if e.rev != revBefore {
		e.undo = append(before, start)
		if len(e.undo) > maxUndo {
			e.undo = append(e.undo[:0], e.undo[len(e.undo)-maxUndo:]...)
		}

		e.redo = e.redo[:0]
	}
}

// ---------------------------------------------------------------------------
// The commands for the program around the editor
// ---------------------------------------------------------------------------

// runQueryCommand is :[range]run. It asks to run the lines of the range, or the
// whole text when there is no range.
func (e *Editor) runQueryCommand(rg lineRange, args string) {
	if strings.TrimSpace(args) != "" {
		e.fail("Usage: :[range]run")

		return
	}

	text := e.Text()
	if rg.given {
		text = strings.Join(e.lines[rg.from:rg.to+1], "\n")
	}

	if strings.TrimSpace(text) == "" {
		e.fail("Nothing to run")

		return
	}

	e.emit(Effect{Kind: EffectRun, Text: text})
}

// resultSortCommand is :rsort column [asc|desc]. The column is the rest of the
// line, so a name with blanks is fine.
func (e *Editor) resultSortCommand(bang bool, args string) {
	column := strings.TrimSpace(args)
	desc := bang

	fields := strings.Fields(column)
	if n := len(fields); n > 1 {
		switch strings.ToLower(fields[n-1]) {
		case "desc":
			desc = true
			column = strings.TrimSpace(strings.TrimSuffix(column, fields[n-1]))
		case "asc":
			column = strings.TrimSpace(strings.TrimSuffix(column, fields[n-1]))
		}
	}

	if column == "" {
		e.fail("Usage: :rsort column [asc|desc]")

		return
	}

	e.emit(Effect{Kind: EffectSortResults, Column: column, Desc: desc})
}
