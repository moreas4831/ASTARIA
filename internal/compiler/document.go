package compiler

import (
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	bc "astaria/internal/bytecode"
)

type section struct {
	size    int // of its code
	context bool
	stmts   []*statement
}
type task struct {
	size                int // of its code
	line                line
	fn                  *bc.Func
	body                []*statement
	pre, post, defaults []*expr
	kept                []*expr // names that cannot change while it runs
	examples            [][]*expr
}
type ref struct {
	line       line
	pos        bc.Pos
	name, path string
	module     *unit
}
type unit struct {
	book     *book
	places   map[string]line // where each error was declared
	p        *bc.Program
	prefix   string
	types    map[string]*decl
	errors   map[string]bc.ErrorDef
	messages map[string]*expr
	mod      *bc.Module
	tasks    map[string]*task
	refs     []*ref
	imports  map[string]*ref
	sections []*section
	globals  map[string]bc.Binding
	reads    map[string]bool // globals that tasks and types use
	guards   bc.Guard        // what nothing in the file may do
	loading  bc.Guard        // what loading it may not do, for the files that use it
}

var link = regexp.MustCompile(`^\[([^\]]+)\]\(([^)]+)\)$`)

// page is a file while its parts are read from top to bottom.
type page struct {
	*parser
	u        *unit
	path     string
	area     string
	titled   bool     // the area has its heading
	current  *section // where statements go
	started  bool     // the title can only be the first line
	given    bool     // the whole file is one task
	declared bool     // something came before that such a file cannot have
}

// parse reads every line. Whatever cannot be read is left in the book as a hole.
func parse(path string, ls []line, b *book) *unit {
	u := &unit{
		reads: map[string]bool{},
		book:  b, mod: &bc.Module{Path: path},
		places: map[string]line{}, tasks: map[string]*task{}, imports: map[string]*ref{}, globals: map[string]bc.Binding{},
		types: map[string]*decl{}, errors: map[string]bc.ErrorDef{}, messages: map[string]*expr{},
	}
	p := page{parser: &parser{book: b, lines: ls}, u: u, path: path, area: "# Instructions"}
	for p.more() {
		mark := len(b.holes)
		p.attempt(p.part)
		if p.given && !b.clean(mark) {
			break // The rest of the file belongs to the task that could not be read.
		}
	}
	return u
}

func (p *page) part() {
	l := p.head()
	if l.broken {
		read(l)
	}
	if l.indent != 0 {
		fail(l.Pos, tooDeep)
	}
	if p.given {
		fail(l.Pos, "unexpected content after document task")
	}
	if !l.raw && strings.HasPrefix(l.text, "# ") {
		p.heading(l)
		p.started = true
		return
	}
	p.started = true
	if p.lists() {
		p.reference(l)
		return
	}
	if p.area == "# Guardrails" {
		p.pop()
		fail(l.Pos, "use # Instructions after guardrails")
	}
	if p.current == nil {
		p.current = &section{context: p.area == "# Context"}
		p.u.sections = append(p.u.sections, p.current)
	}
	if l.raw {
		fail(l.Pos, "expected a context name before raw text")
	}
	if p.current.context && strings.HasPrefix(l.text, "## ") {
		p.quoted(l)
		return
	}
	c := read(l)
	if !l.list && p.declaration(p.u, c) {
		p.declared = p.declared || !p.current.context
		return
	}
	p.given = !l.list && c.find(givens, false) != nil
	if p.given || !l.list && c.find(tasks, false) != nil {
		p.newTask(l, c)
		return
	}
	p.current.stmts = append(p.current.stmts, p.statement(true))
}

// lists reports whether the area is a list of modules.
func (p *page) lists() bool { return p.area == "# Skills" || p.area == "# References" }

func (p *page) heading(l line) {
	switch l.text {
	case "# Instructions", "# Context", "# Skills", "# References", "# Guardrails":
		p.declared = p.declared || p.titled && p.area == "# Instructions"
		p.area, p.titled, p.current = l.text, true, nil
		p.pop()
		if p.lists() && (!p.more() || !p.head().raw && strings.HasPrefix(p.head().text, "#")) {
			need(Body, l.Pos, "expected module list")
		}
		if p.area == "# Guardrails" && p.rows(0, p.guard) == 0 {
			need(Body, l.Pos, "empty Guardrails")
		}
	default:
		if p.started {
			fail(l.Pos, "unexpected heading %s", l.text)
		}
		p.pop()
	}
}

func (p *page) guard(r *cursor) {
	g, kept := r.guard()
	if kept != nil {
		fail(kept.pos, onlyInTask)
	}
	p.u.guards |= g
}

func (p *page) reference(l line) {
	p.pop()
	if !strings.HasPrefix(l.text, "- ") {
		fail(l.Pos, "use # Instructions after references")
	}
	path := strings.TrimSpace(l.text[2:])
	alias := strings.TrimSuffix(filepath.Base(path), ".astr")
	if m := link.FindStringSubmatch(path); m != nil {
		alias, path = m[1], m[2]
		if len(alias) >= 2 && alias[0] == '`' && alias[len(alias)-1] == '`' {
			alias = alias[1 : len(alias)-1]
		} else if reserved(alias) {
			fail(l.Pos, "reserved alias requires backticks")
		}
	}
	if strings.Contains(path, " ") && !strings.HasSuffix(path, ".astr") {
		fail(l.Pos, "expected a module or a file")
	}
	if !identifier(alias) || !bc.RelativePath(path) {
		need(File, l.Pos, "invalid module reference %q", l.text)
	}
	if old := p.u.imports[alias]; old != nil {
		panic(conflict(l.Pos, old.pos, "duplicate module alias %q", alias))
	}
	r := &ref{line: l, pos: l.Pos, name: alias, path: path}
	p.u.imports[alias] = r
	p.u.refs = append(p.u.refs, r)
}

// quoted reads a name in the context and the text under it.
func (p *page) quoted(l line) {
	c := read(p.pop())
	c.need("#")
	c.need("#")
	name := c.name(false)
	c.done()
	if !p.head().raw || p.head().separator {
		need(Body, l.Pos, "expected a quote or fenced block")
	}
	data := p.pop()
	p.current.stmts = append(p.current.stmts, &statement{kind: "let", pos: l.Pos, line: &l, name: name, args: []*expr{literal(data.Pos, data.text)}})
}

func (p *page) newTask(l line, c *cursor) {
	u := p.u
	if p.given {
		if p.declared || p.current.context || len(u.tasks) > 0 {
			fail(l.Pos, "Given requires a single document task")
		}
		if slices.ContainsFunc(u.sections, func(s *section) bool { return !s.context && len(s.stmts) > 0 }) {
			fail(l.Pos, "cannot mix Given and top-level instructions")
		}
	}
	t := p.task(p.path, c, p.given)
	if old := u.tasks[t.fn.Name]; old != nil {
		panic(conflict(l.Pos, old.fn.Pos, "duplicate task %s", t.fn.Name))
	}
	u.tasks[t.fn.Name] = t
	u.mod.Tasks = append(u.mod.Tasks, t.fn)
}

// taskParser reads one task: its inputs, its parts and its steps.
type taskParser struct {
	*parser
	*task
	doc    bool // the task is the whole file
	inline bool // its only step is on the first line
	depth  int  // of its parts
	body   int  // of its steps
	seen   map[string]bool
	order  int // of the last part
	steps  int // holes included
}

var partOrder = map[string]int{"Constraints": 1, "Guardrails": 2, "Instructions": 3, "Output Format": 4, "Examples": 5}

func (p *parser) task(path string, c *cursor, doc bool) *task {
	l := p.pop()
	t := &taskParser{parser: p, task: &task{fn: &bc.Func{Pos: l.Pos}, line: l}, doc: doc, seen: map[string]bool{}}
	if doc {
		t.document(path, c, l)
	} else {
		t.header(c, l)
	}
	t.body = t.depth
	for p.more() && p.head().indent >= t.depth {
		a := p.head()
		if label := t.label(a); partOrder[label] != 0 {
			t.part(a, label)
			continue
		}
		if a.indent != t.body || doc && (len(t.seen) > 0 || t.inline) || !doc && t.order > partOrder["Instructions"] {
			fail(a.Pos, "unexpected statement in task")
		}
		t.order = partOrder["Instructions"]
		p.attempt(func() { t.task.body = append(t.task.body, p.statement(true)) })
		t.steps++
	}
	if t.steps == 0 && !t.inline {
		need(Body, l.Pos, "empty task")
	}
	return t.task
}

func (t *taskParser) document(path string, c *cursor, l line) {
	t.fn.Name = strings.TrimSuffix(filepath.Base(path), ".astr")
	if !identifier(t.fn.Name) {
		fail(l.Pos, "use a valid identifier as the filename for Given")
	}
	c.input = t.input
	if m := c.say(givens[0], false); m.inner != nil {
		t.inline = true
		t.task.body = []*statement{m.inner}
		return
	}
	c.done()
	l.header()
}

func (t *taskParser) header(c *cursor, l line) {
	t.fn.Name = c.say(tasks[0], false).name(0)
	c.done()
	t.depth = t.child(l)
	if h := t.head(); len(h.tokens) >= 2 && h.tokens[0].word == "Inputs" && h.tokens[1].word == ":" && !h.list {
		r := read(t.pop())
		r.input = t.input
		r.say(inputRows[0], true)
		r.done()
	}
}

func (t *taskParser) input(r *cursor) {
	fn := t.fn
	if fn.Variadic {
		fail(r.l.Pos, "variadic input must be last")
	}
	fn.Variadic = !t.doc && r.take("any", "number", "of")
	name := r.name(false)
	t.book.declared = append(t.book.declared, name)
	if slices.Contains(fn.Params, name) {
		fail(r.l.Pos, "duplicate input %s", name)
	}
	fn.Params = append(fn.Params, name)
	var def *expr
	if !t.doc && !fn.Variadic && r.take("defaulting", "to") {
		def = r.asks("VALUE", "What should the default for "+name+" be?").valueUntil(",")
	} else if !fn.Variadic {
		if fn.Required < len(t.defaults) {
			fail(r.l.Pos, "required input after default")
		}
		fn.Required++
	}
	t.defaults = append(t.defaults, def)
}

func (t *taskParser) label(l line) string {
	switch {
	case l.indent != t.depth:
		return ""
	case !t.doc:
		return l.label()
	case strings.HasPrefix(l.text, "## "):
		return l.text[len("## "):]
	}
	return ""
}

func (t *taskParser) part(l line, label string) {
	order := partOrder[label]
	l.header()
	if t.seen[label] || t.doc && label == "Instructions" || !t.doc && order <= t.order {
		fail(l.Pos, "unexpected or repeated %s", label)
	}
	if (t.doc || order > partOrder["Instructions"]) && t.steps == 0 && !t.inline {
		need(Body, t.line.Pos, "missing task body")
	}
	t.seen[label], t.order = true, order
	t.pop()
	if label == "Instructions" {
		t.body = t.child(l)
		return
	}
	depth := t.depth
	if !t.doc {
		depth = t.child(l)
	}
	if t.head().indent != depth || t.doc && strings.HasPrefix(t.head().text, "## ") {
		need(Body, l.Pos, "empty %s", label)
	}
	switch label {
	case "Constraints":
		t.pre = t.conditions(depth, "Before you start")
		t.post = t.conditions(depth, "Before returning the result")
		if len(t.pre)+len(t.post) == 0 {
			need(Body, l.Pos, "missing conditions")
		}
	case "Guardrails":
		if t.rows(depth, t.guard) == 0 {
			need(Body, l.Pos, "empty Guardrails")
		}
	case "Output Format":
		t.output(l, t.fn, t.doc, depth)
	case "Examples":
		t.parser.examples(l, t.task, t.doc, depth)
	}
}

func (t *taskParser) conditions(depth int, label string) []*expr {
	if t.head().indent != depth || t.head().label() != label {
		return nil
	}
	t.head().header()
	return t.checks(t.pop(), t.doc)
}

func (t *taskParser) guard(r *cursor) {
	g, kept := r.guard()
	t.fn.Guards |= g
	if kept != nil {
		t.kept = append(t.kept, kept)
	}
}

// guard reads a guardrail: what it forbids, or the name that it protects.
func (r *cursor) guard() (g bc.Guard, kept *expr) {
	s := r.find(guards, true)
	if s == nil {
		fail(r.l.Pos, "unknown guardrail %q", r.l.text)
	}
	last := r.t[len(r.t)-1]
	m := r.say(s, true)
	r.done()
	if name := m.name(0); name != "" {
		kept = &expr{op: "name", name: name, pos: r.l.atColumn(last.column)}
	}
	return bc.Guards[strings.Join(m.words, " ")], kept
}

// shift says how far a word in a table cell lies from where its row says it is.
type shift struct{ from, by int }

// cells splits a table row. The shifts map each cell back to its own columns.
func cells(l line) ([]string, [][]shift) {
	s := l.text
	if len(s) < 2 || s[0] != '|' || s[len(s)-1] != '|' {
		fail(l.Pos, "expected a table row")
	}
	var fields []string
	var shifts [][]shift
	var part strings.Builder
	column := 1
	moved := []shift{{0, column}}
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && s[i+1] == '|' {
			part.WriteByte('|')
			i++
			column += 2
			moved = append(moved, shift{utf8.RuneCountInString(part.String()), column - utf8.RuneCountInString(part.String())})
			continue
		}
		if s[i] == '|' {
			text := part.String()
			v := strings.TrimSpace(text)
			if v == "" {
				fail(l.Pos, "empty table cell")
			}
			lead := utf8.RuneCountInString(text[:strings.Index(text, v)])
			for i := range moved {
				moved[i].from = max(0, moved[i].from-lead)
				moved[i].by += lead
			}
			fields = append(fields, v)
			shifts = append(shifts, moved)
			part.Reset()
			column++
			moved = []shift{{0, column}}
		} else {
			part.WriteByte(s[i])
			if utf8.RuneStart(s[i]) {
				column++
			}
		}
	}
	if part.Len() != 0 || strings.HasSuffix(s, "\\|") {
		fail(l.Pos, "unterminated table row")
	}
	return fields, shifts
}

func first(cells []string, _ [][]shift) []string { return cells }

var align = regexp.MustCompile(`^:?-{3,}:?$`)

func (p *parser) table(over line, header []string, consume func(line, []string, [][]shift)) {
	h := p.pop()
	if h.separator || h.indent != 0 || !slices.Equal(first(cells(h)), header) {
		fail(h.Pos, "expected columns %s", strings.Join(header, ", "))
	}
	if !p.more() {
		need(Body, over.Pos, noRows)
	}
	d := p.pop()
	div, _ := cells(d)
	if d.separator || len(div) != len(header) || d.indent != 0 {
		fail(d.Pos, "wrong table width or indentation")
	}
	for _, v := range div {
		if !align.MatchString(v) {
			fail(d.Pos, "invalid table separator")
		}
	}
	count := 0
	for p.more() && p.head().indent == 0 && strings.HasPrefix(p.head().text, "|") {
		row := p.head()
		count++
		p.attempt(func() {
			p.pop()
			if row.separator {
				fail(row.Pos, "unexpected separator in table")
			}
			vs, shifts := cells(row)
			if len(vs) != len(header) {
				fail(row.Pos, "wrong number of cells: got %s, takes %s", strconv.Itoa(len(vs)), strconv.Itoa(len(header)))
			}
			consume(row, vs, shifts)
		})
	}
	if count == 0 {
		if p.more() && p.head().indent == 0 && !strings.HasPrefix(p.head().text, "#") {
			fail(p.head().Pos, "expected a table row")
		}
		need(Body, over.Pos, noRows)
	}
}
func (p *parser) output(l line, f *bc.Func, doc bool, d int) {
	start := p.head()
	if !start.list && !strings.HasPrefix(start.text, "|") {
		c := read(p.pop())
		m := c.say(results[0], false)
		c.done()
		if f.Output = m.types[0]; !m.said("fields") {
			return
		}
		start.header()
		if !doc {
			d = p.child(start)
		}
	}
	add := func(l line) {
		c := read(l)
		m := c.say(outputs[0], true)
		k, typ := m.name(0), m.types[0]
		c.done()
		for _, field := range f.Fields {
			if field.Name == k {
				fail(l.Pos, "duplicate output field")
			}
		}
		f.Fields = append(f.Fields, bc.Field{Name: k, Type: typ})
	}
	rows := 1
	if doc {
		if !p.more() {
			fail(start.Pos, "missing output table")
		}
		p.table(l, []string{"Field", "Type"}, func(l line, vs []string, shifts [][]shift) {
			l.text = vs[0] + ": " + vs[1]
			l.shifts = shifts[0]
			after := utf8.RuneCountInString(vs[0]) + len(": ")
			for _, s := range shifts[1] {
				l.shifts = append(l.shifts, shift{s.from + after, s.by - after})
			}
			add(l)
		})
	} else {
		rows = p.rows(d, func(r *cursor) { add(r.l) })
	}
	if rows == 0 {
		need(Body, start.Pos, "missing output fields")
	}
}
func (p *parser) examples(l line, t *task, doc bool, d int) {
	f := t.fn
	if doc {
		var header []string
		for _, name := range f.Params {
			header = append(header, "`"+name+"`")
		}
		p.table(l, append(header, "Output"), func(l line, vs []string, shifts [][]shift) {
			var values []*expr
			for i, v := range vs {
				l.text, l.shifts = v, shifts[i]
				c := read(l)
				values = append(values, c.asks("VALUE", "What goes in the empty cell?").valueUntil())
				c.done()
			}
			t.examples = append(t.examples, values)
			f.Examples = append(f.Examples, bc.Example{Pos: l.Pos})
		})
		return
	}
	start := p.head()
	rows := p.rows(d, func(c *cursor) {
		l := c.l
		c.need("Input")
		c.need(":")
		e := bc.Example{Pos: l.Pos}
		var vs []*expr
		if len(c.t) > 0 {
			for {
				vs = append(vs, c.asks("VALUE", "What is the example's input?").valueUntil(","))
				if !c.take(",") {
					break
				}
			}
		}
		c.done()
		if most := len(f.Params); len(vs) < f.Required || !f.Variadic && len(vs) > most {
			if f.Variadic {
				most = math.MaxInt
			}
			fail(l.Pos, "wrong number of example arguments: got %d, takes %s", len(vs), takes(f.Required, most))
		}
		if p.head().list || p.head().separator || p.head().indent != l.indent+len(l.marker) {
			fail(l.Pos, apart)
		}
		r := read(p.pop())
		r.need("Output")
		r.need(":")
		t.examples = append(t.examples, append(vs, r.asks("VALUE", "What should the example's output be?").valueUntil()))
		r.done()
		f.Examples = append(f.Examples, e)
	})
	if rows == 0 {
		if strings.HasPrefix(start.text, "|") {
			fail(start.Pos, "examples in a task cannot be a table")
		}
		fail(start.Pos, "empty Examples")
	}
}
