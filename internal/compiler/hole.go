package compiler

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	bc "astaria/internal/bytecode"
)

// Want says what a hole needs. It describes the place in the grammar, not the
// mistake: there are endless ways to be wrong and only a few things to need.
type Want int

const (
	Instruction Want = iota // a whole line
	Value
	Name
	Condition
	Type
	Body    // the indented lines under a header
	File    // a source file that can be loaded
	Meaning // a definition for a name that is already in use
	Choice  // which of two conflicting lines should change
)

func (w Want) String() string {
	return [...]string{"instruction", "value", "name", "condition", "type", "body", "file", "meaning", "choice"}[w]
}

// loads reports whether all that is missing is a module that can be added.
func (h *Hole) loads() bool {
	return h.Err.rule == noModule && len(h.Err.args) > 0 && standard(fmt.Sprint(h.Err.args[0]))
}

// below reports whether the row itself is fine, and what it needs comes after it.
func (h *Hole) below() bool {
	return h.Want == Body || h.Err.rule == noHandler || h.Err.rule == apart
}

// Hole is a part of the source that the compiler could not read.
type Hole struct {
	Want       Want
	Start, End bc.Pos  // End is exclusive. An empty range is a place to insert.
	Have       string  // what is written there now
	Other      *bc.Pos // the line a Choice conflicts with
	Err        *Error  // what to report when nobody can be asked
	Ask        string  // the grammar's question for this place, if it has one
	Kind       string  // what the grammar calls this place, such as NUMBER

	suits  string   // the type of value that makes sense there, or "" for any
	before string   // what the statement says up to the hole
	after  []string // words that can follow it
	naming bool     // the shape was fine and a name was not
	value  bool     // a Meaning that a declaration can give
	fatal  bool     // no answer can help
}

// Error stops reading at the nearest place that can hold a hole.
type Error struct {
	Pos     bc.Pos
	Message string
	rule    string // the message before anything was put into it, which tells errors apart
	args    []any
	said    string // the same in plain words, after "Line 3"

	want     Want
	recorded bool // a hole for this problem already exists
	other    *bc.Pos
}

func (e *Error) Error() string { return e.Pos.String() + ": " + e.Message }

// Rules that the conversation treats in a way of its own.
const (
	noHandler  = "Try requires a handler or cleanup"
	noField    = "missing field %s"
	noTime     = "expected a reference to the time module"
	tooDeep    = "unexpected indentation"
	noRows     = "empty table"
	apart      = "align Output with Input"
	noModule   = "unknown module alias %q"
	onlyInTask = "Do not change outside a task"
	noTask     = "Return outside a task"
	noKept     = "cannot keep %s from changing"
	noValue    = "%s is %s, not a value"
)

func problem(p bc.Pos, rule string, args ...any) *Error {
	return &Error{Pos: p, Message: fmt.Sprintf(rule, args...), rule: rule, args: args}
}
func (e *Error) wants(want Want) *Error {
	e.want = want
	return e
}
func fail(p bc.Pos, format string, args ...any) { need(Instruction, p, format, args...) }
func need(want Want, p bc.Pos, format string, args ...any) {
	panic(problem(p, format, args...).wants(want))
}
func conflict(p, other bc.Pos, format string, args ...any) *Error {
	e := problem(p, format, args...).wants(Choice)
	e.other = &other
	return e
}

// caught unwraps a recovered problem. Anything else is a bug in the compiler.
func caught(cause any) *Error {
	if cause == nil {
		return nil
	}
	e, ok := cause.(*Error)
	if !ok {
		panic(cause)
	}
	return e
}

// book collects the holes of every file in the order they were found.
type book struct {
	holes    []*Hole
	mentions []mention
	declared []string // names that statements introduce
	naming   bool
	structs  []string // when checked, no other struct can be meant
	checked  bool
}

// mention remembers where a type, error or task name was written.
type mention struct {
	name       string
	start, end bc.Pos
}

// try runs one step that fills or leaves a single hole.
func (b *book) try(want Want, at bc.Pos, have string, step func()) {
	defer func() {
		if e := caught(recover()); e != nil && !e.recorded {
			end := at
			end.Column += utf8.RuneCountInString(have)
			b.add(want, at, end, have, e)
		}
	}()
	step()
}

// clash records a line that disagrees with another one.
func (b *book) clash(l line, e *Error) { b.line(l, len(b.holes), e) }

// expression records an expression whose names do not work out.
func (b *book) expression(want Want, x *expr, e *Error) {
	if !e.recorded {
		end := x.end
		if end.Line == 0 {
			end = x.pos
		}
		b.add(want, x.pos, end, x.text(), e)
	}
}

// clean reports whether nothing has gone wrong since the mark.
func (b *book) clean(mark int) bool { return len(b.holes) == mark }

func (b *book) add(want Want, start, end bc.Pos, have string, e *Error) *Hole {
	h := &Hole{Want: want, Start: start, End: end, Have: have, Other: e.other, Err: e, naming: b.naming}
	b.holes = append(b.holes, h)
	return h
}

// line records a problem that takes up a whole line. Smaller holes already
// found on the line are part of it, so the first of them keeps its place. Rows
// that are missing under a line are a problem of their own.
func (b *book) line(l line, mark int, e *Error) {
	if e.recorded {
		return
	}
	at := len(b.holes)
	for i := len(b.holes) - 1; i >= mark && e.want != Body; i-- {
		if h := b.holes[i]; h.Start.File == l.File && l.covers(h.Start) {
			at = i
			e = h.Err
			b.holes = slices.Delete(b.holes, i, i+1)
		}
	}
	start, end := l.source(l.start()), l.end()
	if e.want == Body {
		start = end
	}
	h := &Hole{Want: e.want, Start: start, End: end, Have: l.text, Other: e.other, Err: e, naming: b.naming}
	if at := e.Pos; e.want == Instruction && at.File == l.File && at.Line > l.Line && !l.covers(at) { // It is a row of the block.
		h.Have = marker().ReplaceAllString(strings.TrimSpace(at.Source), "")
		h.Start, h.End = at, at
		h.End.Column = utf8.RuneCountInString(strings.TrimRight(at.Source, " \t\r")) + 1
		h.Start.Column = h.End.Column - utf8.RuneCountInString(h.Have)
	} else if e.want == Body {
		h.Have = ""
	} else if l.raw {
		h.Have = strings.TrimSpace(l.Source)
	}
	b.holes = slices.Insert(b.holes, at, h)
}

// unknown records a name that nothing defines.
func (b *book) unknown(kind, name string, p bc.Pos, format string) {
	e := problem(p, format, name)
	name = strings.TrimSuffix(name, "?")
	start, end := p, p
	for _, m := range b.mentions {
		if m.name == name && m.start.File == p.File && !before(m.start, p) {
			start, end = m.start, m.end
			break
		}
	}
	b.add(Meaning, start, end, name, e).Kind = kind
}

// missing is unknown for places that cannot go on without the definition.
func (b *book) missing(kind string, p bc.Pos, format, name string) {
	at := p
	if r := []rune(p.Source); p.Column <= len(r) && r[p.Column-1] != '"' && r[p.Column-1] != '$' {
		// The name can follow other words, as in "the task Name" or "Color.Name".
		if lead, _, ok := strings.Cut(string(r[p.Column-1:]), name); ok {
			at.Column += utf8.RuneCountInString(strings.TrimSuffix(lead, "`"))
		}
	}
	b.add(Meaning, at, wordEnd(at, name), name, problem(p, format, name)).Kind = kind
	panic(&Error{Pos: p, recorded: true})
}

// wordEnd is where a name that starts at p ends, with its backticks if it has
// them. Names inside a string only know where the string starts.
func wordEnd(p bc.Pos, name string) bc.Pos {
	r := []rune(p.Source)
	rest := string(r[min(len(r), p.Column-1):])
	for _, written := range []string{name, "`" + name + "`"} {
		if strings.HasPrefix(rest, written) {
			p.Column += utf8.RuneCountInString(written)
			break
		}
	}
	return p
}

func before(a, b bc.Pos) bool {
	return a.Line < b.Line || a.Line == b.Line && a.Column < b.Column
}

// source is where a column of the line is in the file.
func (l line) source(col int) bc.Pos {
	by := 0
	for _, s := range l.shifts {
		if col-l.start() >= s.from {
			by = s.by
		}
	}
	for i := len(l.breaks) - 1; i >= 0; i-- {
		if b := l.breaks[i]; col >= b.column {
			p := b.pos
			p.File = l.File
			p.Column += col - b.column
			return p
		}
	}
	return l.atColumn(col + by)
}

// start is the column its words are counted from.
func (l line) start() int {
	if l.base > 0 {
		return l.base
	}
	return l.Column
}
func (l line) end() bc.Pos {
	if l.raw { // Raw text can span lines. The first one stands for all of it.
		p := l.Pos
		p.Column = utf8.RuneCountInString(strings.TrimRight(p.Source, " \t")) + 1
		return p
	}
	return l.source(l.start() + utf8.RuneCountInString(l.text))
}
func (l line) covers(p bc.Pos) bool {
	return !before(p, l.source(l.start())) && !before(l.end(), p)
}

// between returns the text from one column of the line up to another.
func (l line) between(from, to int) string {
	r := []rune(l.text)
	from, to = max(0, from-l.start()), min(len(r), to-l.start())
	if from >= to {
		return ""
	}
	return string(r[from:to])
}

// slot reads one part of a statement. If the part cannot be read, it becomes a
// hole that reaches to the next word the statement continues with.
func (c *cursor) slot(want Want, read func(), hole func(bc.Pos), follow []string) {
	b := c.l.book
	kind, question := c.kind, c.question
	c.kind, c.question = "", ""
	if b == nil || c.formula {
		read()
		return
	}
	start := c.t
	defer func() {
		e := caught(recover())
		if e == nil {
			return
		}
		c.formula = false
		c.t = start
		from := c.column()
		c.skip(follow)
		to := from
		if n := len(start) - len(c.t); n > 0 {
			last := start[n-1]
			to = last.column + utf8.RuneCountInString(last.word)
		}
		p := c.l.source(from)
		if !e.recorded {
			h := b.add(want, p, c.l.source(to), c.l.between(from, to), e)
			h.Kind, h.Ask, h.before, h.after = kind, question, c.l.between(c.l.start(), from), follow
		}
		hole(p)
	}()
	read()
}

// skip passes over everything up to one of the words, outside brackets and formulas.
func (c *cursor) skip(follow []string) {
	depth, formula := 0, false
	for ; len(c.t) > 0; c.t = c.t[1:] {
		w := c.head().word
		if depth == 0 && !formula && c.head().kind != "id" && slices.ContainsFunc(follow, func(f string) bool { return asciiEqual(f, w) }) {
			return
		}
		switch w {
		case "$":
			formula = !formula
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			depth = max(0, depth-1)
		}
	}
}

// asks says what the next slot is and which question belongs to it.
func (c *cursor) asks(kind, question string) *cursor {
	c.kind, c.question = kind, question
	return c
}

func (c *cursor) fill(want Want, read func() *expr, follow []string) (x *expr) {
	c.slot(want, func() { x = read() }, func(p bc.Pos) { x = &expr{pos: p, end: p, op: "hole"} }, follow)
	return x
}

// The following read a part of a statement and leave a hole when they cannot.
// The arguments are the words that can come after it.
func (c *cursor) valueUntil(follow ...string) *expr {
	return c.fill(Value, func() *expr {
		x := c.value()
		if !c.formula && strings.Contains("+-*×/%^", c.head().word) && c.head().word != "" {
			c.done() // The rest of a calculation belongs to it.
		}
		return x
	}, follow)
}
func (c *cursor) formulaUntil(follow ...string) *expr {
	return c.fill(Value, c.formulaValue, follow)
}
func (c *cursor) callUntil(follow ...string) *expr   { return c.fill(Value, c.callValue, follow) }
func (c *cursor) targetUntil(follow ...string) *expr { return c.fill(Name, c.target, follow) }
func (c *cursor) condition(follow ...string) *expr {
	return c.fill(Condition, func() *expr { return c.expression(1) }, follow)
}
func (c *cursor) nameUntil(follow ...string) (s string) {
	c.slot(Name, func() { s = c.name(false) }, func(bc.Pos) {}, follow)
	if s != "" && c.l.book != nil {
		c.l.book.declared = append(c.l.book.declared, s)
	}
	return s
}
func (c *cursor) typeUntil(follow ...string) (s string) {
	c.slot(Type, func() { s = c.typeName() }, func(bc.Pos) {}, follow)
	return s
}

// rows reads a list with one item on each line and counts them, holes included.
func (p *parser) rows(depth int, row func(*cursor)) (n int) {
	for ; p.head().indent == depth && p.head().list; n++ {
		p.attempt(func() {
			l := p.pop()
			l.item()
			row(read(l))
		})
	}
	return n
}

// attempt reads one statement or row. When it cannot be read, the line at
// fault becomes a hole and the lines that depend on it are passed over:
// asking about them would only repeat the same mistake.
func (p *parser) attempt(read func()) {
	b := p.book
	if b == nil {
		read()
		return
	}
	start, mark := p.lines, len(b.holes)
	defer func() {
		e := caught(recover())
		if e == nil {
			return
		}
		at := start[0]
		for _, l := range start[1:] {
			if before(e.Pos, l.Pos) {
				break
			}
			at = l
		}
		b.line(at, mark, e)
		p.lines = start[1:]
		for p.more() && (p.head().indent > start[0].indent || p.head().indent == start[0].indent && p.head().continues()) {
			p.lines = p.lines[1:]
		}
	}()
	read()
}

// continues reports whether the line only makes sense after an earlier block.
func (l line) continues() bool {
	if l.list || l.raw || len(l.tokens) == 0 {
		return false
	}
	c := &cursor{l: l, t: l.tokens}
	return c.take("otherwise") || c.take("catch") || c.take("else", ":") || c.take("finally", ":") ||
		c.take("in", "any", "case", ":") || c.take("regardless", "of", "the", "outcome", ":") ||
		c.take("on", "success", ":") || c.take("if", "successful", ":") || c.take("if", "no", "errors", "occur", ":") ||
		(c.take("if", "an") || c.take("if", "a")) && slices.ContainsFunc(c.t, func(t token) bool { return asciiEqual(t.word, "occurs") })
}
