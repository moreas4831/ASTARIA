package compiler

import (
	"maps"
	"slices"
	"strings"

	bc "astaria/internal/bytecode"
)

type decl struct {
	line     line
	pos      bc.Pos
	fields   []bc.Field
	defaults []*expr
	checks   []*expr
	items    map[string]any
}

func (p *parser) checks(l line, doc bool) []*expr {
	d := l.indent
	if !doc {
		d = p.child(l)
	}
	var list []*expr
	if p.rows(d, func(r *cursor) {
		list = append(list, r.say(checks[0], true).values...)
		r.done()
	}) == 0 {
		need(Body, l.Pos, "empty checks")
	}
	return list
}

var definition = []string{"define"}

// declaration reads an error, a struct or an enum, if that is what a row starts.
func (p *parser) declaration(u *unit, c *cursor) bool {
	if form := c.find(errorForms, false); form != nil {
		p.errorDeclaration(u, c, form)
		return true
	}
	if form := c.find(enums, false); form != nil {
		p.typeDeclaration(u, c, form, true)
		return true
	}
	if form := c.find(structs, false); form != nil {
		p.typeDeclaration(u, c, form, false)
		return true
	}
	if c.peek(definition) && (len(c.t) == 1 || c.t[1].kind != "id") {
		p.pop()
		c.drop(1)
		c.name(true)
		fail(c.l.Pos, "invalid error declaration")
	}
	return false
}

func (p *parser) errorDeclaration(u *unit, c *cursor, form *sentence) {
	l := p.pop()
	m := c.say(form, false)
	n := m.name(0)
	if old, ok := u.places[n]; ok && u.errors[n].Parent != "" {
		panic(conflict(l.Pos, old.Pos, "duplicate error %s", n))
	}
	if _, ok := bc.Parents[n]; ok {
		fail(l.Pos, "built-in error %s", n)
	}
	c.done()
	d := bc.ErrorDef{Parent: "Error", Message: n}
	if len(m.types) > 0 {
		d.Parent = m.types[0]
	}
	if form == errorBlocks[0] {
		depth := p.child(l)
		if r := read(p.head()); !p.head().list && r.take("parent", ":") {
			p.pop()
			d.Parent = r.qualified()
			r.done()
		}
		if p.head().indent == depth {
			if x := p.message(); x.op != "const" {
				u.messages[n] = x
			} else if text, ok := x.val.(string); ok {
				d.Message = text
			} else {
				fail(l.Pos, "expected a string message")
			}
		}
	}
	u.errors[n] = d
	u.places[n] = l
}

func (p *parser) message() *expr {
	if p.head().list {
		fail(p.head().Pos, "unexpected list item")
	}
	r := read(p.pop())
	r.need("message")
	r.need(":")
	if r.head().kind != "string" && !asciiEqual(r.head().word, "with") && !asciiEqual(r.head().word, "preserving") {
		fail(r.pos(), "expected a string message")
	}
	x := r.value()
	r.done()
	return x
}

func (p *parser) typeDeclaration(u *unit, c *cursor, form *sentence, enum bool) {
	l := p.pop()
	n := c.say(form, false).name(0)
	c.done()
	if old := u.types[n]; old != nil {
		panic(conflict(l.Pos, old.pos, "duplicate type %s", n))
	}
	d := &decl{line: l, pos: l.Pos}
	u.types[n] = d
	row := d.field
	if enum {
		d.items = map[string]any{}
		row = d.item
	}
	depth := p.child(l)
	seen := map[string]bool{}
	if p.rows(depth, func(r *cursor) {
		row(r, func(name string) {
			if seen[name] {
				fail(r.l.Pos, "duplicate field or item %s", name)
			}
			seen[name] = true
		})
		r.done()
	}) == 0 {
		need(Body, l.Pos, "empty type declaration")
	}
	if !enum && p.head().indent == depth && p.head().label() == "Constraints" {
		h := p.pop()
		p.child(h)
		a := p.pop()
		if a.label() != "At all times" {
			fail(a.Pos, "expected At all times:")
		}
		d.checks = p.checks(a, false)
	}
}

func (d *decl) field(r *cursor, unique func(string)) {
	m := r.say(fields[0], true)
	field := bc.Field{Name: m.name(0)}
	unique(field.Name)
	if len(m.types) > 0 {
		field.Type = m.types[0]
	}
	var def *expr
	if len(m.values) > 0 {
		def = m.values[0]
	}
	d.fields = append(d.fields, field)
	d.defaults = append(d.defaults, def)
}

func (d *decl) item(r *cursor, unique func(string)) {
	name := r.name(true)
	unique(name)
	var value any
	if r.take(":") {
		if r.head().kind != "string" && r.head().kind != "number" && r.head().word != "-" {
			fail(r.pos(), "expected an enum literal")
		}
		x := r.value()
		switch x.val.(type) {
		case int64, string:
			value = x.val
		default:
			fail(x.pos, "expected integer or string enum value")
		}
	}
	d.items[name] = value
}

func (u *unit) owner(name string) (*unit, string) {
	if a, k, ok := strings.Cut(name, "."); ok {
		if r := u.imports[a]; r != nil && r.module != nil {
			return r.module, k
		}
	}
	return u, name
}

func englishType(name string) string {
	n := strings.TrimSuffix(name, "?")
	for _, k := range strings.Fields(bc.BuiltinTypes) {
		if n == strings.ToLower(k) {
			return k + name[len(n):]
		}
	}
	return name
}
func (u *unit) typeID(name string, pos bc.Pos) string {
	if name == "" {
		return ""
	}
	n := strings.TrimSuffix(name, "?")
	suffix := name[len(n):]
	for _, k := range strings.Fields(bc.BuiltinTypes) {
		if n == k {
			return k + suffix
		}
	}
	owner, k := u.owner(n)
	if owner.types[k] != nil {
		return owner.prefix + k + suffix
	}
	u.book.unknown("TYPE", name, pos, "unknown type %s")
	return ""
}
func (u *unit) errorID(name string, p bc.Pos) string {
	if _, ok := bc.Parents[name]; ok && name != "PolicyViolationError" {
		return name
	}
	owner, k := u.owner(name)
	if _, ok := owner.errors[k]; ok {
		return owner.prefix + k
	}
	u.book.unknown("ERROR", name, p, "unknown error type %s")
	return ""
}

func (u *unit) register() {
	pos := func(name string) bc.Pos { return u.places[name].Pos }
	names := byPlace(u.errors, pos)
	for _, name := range names {
		d := u.errors[name]
		d.Parent = u.errorID(d.Parent, pos(name))
		u.p.Errors[u.prefix+name] = d
	}
	for _, name := range names {
		seen := map[string]bool{}
		for k := u.prefix + name; k != ""; k = u.p.Errors[k].Parent {
			if seen[k] {
				u.book.clash(u.places[name], problem(pos(name), "cyclic error inheritance").wants(Choice))
				break
			}
			seen[k] = true
		}
	}
	for _, name := range byPlace(u.types, func(name string) bc.Pos { return u.types[name].pos }) {
		d := u.types[name]
		var other bc.Pos
		if t := u.tasks[name]; t != nil {
			other = t.fn.Pos
		} else if r := u.imports[name]; r != nil {
			other = r.pos
		} else if u.errors[name].Parent != "" {
			other = u.places[name].Pos
		}
		if other.Line > 0 {
			u.book.clash(d.line, conflict(d.pos, other, "conflicting type name %s", name))
		}
		def := bc.Definition{Name: name, Enum: d.items != nil}
		for _, field := range d.fields {
			field.Type = u.typeID(field.Type, d.pos)
			def.Fields = append(def.Fields, field)
		}
		if len(d.checks) > 0 {
			def.Invariant = u.prefix + "?" + name
		}
		u.p.Types[u.prefix+name] = def
	}
	for _, f := range u.mod.Tasks {
		f.ID = u.prefix + f.Name
		f.Output = u.typeID(f.Output, f.Pos)
		for i, v := range f.Fields {
			f.Fields[i].Type = u.typeID(v.Type, f.Pos)
		}
	}
}

func (g *generator) defaultArg(i int, x *expr) {
	skip := g.emit(x.pos, bc.IfPresent, 0, i)
	g.check(Value, x)
	g.emit(x.pos, bc.Bind, 0, bc.Binding{Slot: i})
	g.patch(skip)
}

func (u *unit) helper(id string, p bc.Pos, checking bool) *generator {
	fn := &bc.Func{ID: u.prefix + id, Name: id, Pos: p}
	if !checking {
		u.mod.Tasks = append(u.mod.Tasks, fn)
	}
	g := &generator{u: u, f: fn, checking: checking}
	g.enter()
	return g
}
func (u *unit) lowerTypes(checking bool) {
	for _, name := range slices.Sorted(maps.Keys(u.messages)) {
		x := u.messages[name]
		g := u.helper("!"+name, x.pos, checking)
		g.check(Value, x)
		g.emit(x.pos, bc.Return, 0, nil)
	}
	for _, name := range slices.Sorted(maps.Keys(u.types)) {
		d := u.types[name]
		if d.items != nil {
			continue
		}
		g := u.helper("+"+name, d.pos, checking)
		g.f.Slots = len(d.fields)
		for i, f := range d.fields {
			g.f.Params = append(g.f.Params, f.Name)
			if x := d.defaults[i]; x != nil {
				g.defaultArg(i, x)
			}
		}
		g.f.Required = len(d.fields)
		for i := range d.fields {
			g.emit(d.pos, bc.Load, 0, bc.Binding{Slot: i})
		}
		g.emit(d.pos, bc.MakeStruct, len(d.fields), u.prefix+name)
		g.emit(d.pos, bc.Return, 0, nil)
		if len(d.checks) > 0 {
			h := u.helper("?"+name, d.pos, checking)
			for _, f := range d.fields {
				h.local(f.Name, "", false)
				h.f.Params = append(h.f.Params, f.Name)
			}
			h.f.Required = len(d.fields)
			for _, x := range d.checks {
				h.check(Condition, x)
				h.emit(x.pos, bc.CheckInvariant, 0, nil)
			}
			h.emit(d.pos, bc.ReturnVoid, 0, nil)
			h.leave()
		}
	}
}

func (g *generator) construct(x *expr, u *unit, n string, op bc.Op) {
	d := u.types[n]
	if d == nil || d.items != nil || len(x.args) != len(x.keys) {
		fail(x.pos, "expected named fields for %s", x.name)
	}
	slots := map[string]bc.Binding{}
	for i, k := range x.keys {
		if _, ok := slots[k]; ok {
			fail(x.args[i].pos, "duplicate field %s", k)
		}
		b := bc.Binding{Slot: g.slot()}
		g.expression(x.args[i])
		g.emit(x.pos, bc.Bind, 0, b)
		slots[k] = b
	}
	for i, f := range d.fields {
		if b, ok := slots[f.Name]; ok {
			g.emit(x.pos, bc.Load, 0, b)
			delete(slots, f.Name)
		} else if d.defaults[i] != nil {
			g.emit(x.pos, bc.Const, 0, bc.Omitted{})
		} else {
			want := Instruction
			if n := len(x.args); n > 0 && x.args[n-1].pos.Line > x.pos.Line { // The fields have rows of their own.
				want = Body
			}
			need(want, x.pos, noField, f.Name)
		}
	}
	for i, k := range x.keys {
		if _, left := slots[k]; left {
			fail(x.args[i].pos, "unknown field %s", k)
		}
	}
	g.emit(x.pos, op, len(d.fields), bc.CallSite{Name: x.name, Task: u.prefix + "+" + n})
}
