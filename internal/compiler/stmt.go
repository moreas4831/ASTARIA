package compiler

import (
	bc "astaria/internal/bytecode"
)

type statement struct {
	targets           []*expr
	success, cleanup  []*statement
	kinds             []string
	pos               bc.Pos
	line              *line
	kind, name, other string
	args              []*expr
	body, alt         []*statement
	spec              bc.PrintSpec
	reads             map[string]bool // the globals that the value of a constant uses
}
type parser struct {
	book  *book
	lines []line
}

func (p *parser) more() bool { return len(p.lines) > 0 }
func (p *parser) head() line {
	if !p.more() {
		return line{indent: -1}
	}
	return p.lines[0]
}
func (p *parser) pop() line          { l := p.head(); p.lines = p.lines[1:]; return l }
func (p *parser) nested(l line) bool { return !l.terminated && p.head().indent > l.indent }
func (p *parser) child(l line) int {
	if !p.nested(l) {
		need(Body, l.Pos, "expected an indented block")
	}
	return p.head().indent
}
func (p *parser) block(l line) (result []*statement) {
	if p.book != nil && !p.nested(l) {
		p.book.line(l, len(p.book.holes), problem(l.Pos, "expected an indented block").wants(Body))
		return []*statement{{kind: "hole", pos: l.end(), line: &l}}
	}
	d := p.child(l)
	for p.head().indent == d {
		p.attempt(func() { result = append(result, p.statement(false)) })
	}
	return result
}
func (p *parser) statement(top bool) *statement {
	l := p.pop()
	if l.raw {
		fail(l.Pos, "unexpected raw data")
	}
	if l.injection != "" {
		if !top {
			fail(l.Pos, "expected a section-level injection")
		}
		return &statement{kind: "injection", pos: l.Pos, line: &l, name: l.injection}
	}
	c := read(l)
	before := len(c.t)
	c.request()
	if len(c.t) != before && asciiEqual(c.head().word, "try") {
		fail(l.Pos, "unexpected request before Try")
	}
	form := c.find(statements, false)
	if form == nil {
		fail(c.pos(), "unknown or unsupported instruction %q", c.head().word)
	}
	s := form.statement(c, false)
	switch s.kind {
	case "if":
		p.branches(s, l)
	case "for", "repeat", "while", "with":
		s.body = p.block(l)
	case "match":
		p.cases(s, l)
	case "try":
		p.attempts(s, l)
	case "let", "set":
		switch x := s.args[0]; x.op {
		case "group":
			d := p.child(l)
			for p.head().indent == d {
				p.attempt(func() {
					j := p.pop()
					j.item()
					r := read(j)
					x.args = append(x.args, r.say(jobs[0], true).values...)
					r.done()
				})
			}
		case "construct":
			rows := p.rows(p.child(l), func(r *cursor) {
				m := r.say(assignments[0], true)
				x.keys = append(x.keys, m.names...)
				x.args = append(x.args, m.values...)
				r.done()
			})
			if rows == 0 {
				need(Body, l.Pos, "missing fields")
			}
		}
	}
	return s
}

// statement reads one line. The lines under it are up to the caller.
func (form *sentence) statement(c *cursor, inline bool) *statement {
	s := &statement{pos: c.l.Pos, line: &c.l}
	m := c.say(form, inline)
	form.build(s, m)
	c.done()
	return s
}

func simple(c *cursor) *statement {
	form := c.find(statements, true)
	if form == nil {
		fail(c.pos(), "unknown or unsupported instruction %q", c.head().word)
	}
	return form.statement(c, true)
}

func (p *parser) branches(s *statement, l line) {
	if s.body != nil {
		return // it was a short one
	}
	s.body = p.block(l)
	for p.head().indent == l.indent && !p.head().raw && len(p.head().tokens) > 0 {
		c := read(p.head())
		if c.find(otherwise, false) == nil {
			return
		}
		l = p.pop()
		m := c.say(otherwise[0], false)
		c.done()
		if len(m.values) == 0 {
			s.alt = p.block(l)
			return
		}
		next := &statement{pos: l.Pos, line: &c.l, kind: "if", args: m.values}
		s.alt = []*statement{next}
		s = next
		s.body = p.block(l)
	}
}

func (p *parser) cases(s *statement, l line) {
	d := p.child(l)
	for last := false; !last && p.head().indent == d; {
		p.attempt(func() {
			h := p.pop()
			r := read(h)
			form := r.find(cases[:1], false)
			if form == nil {
				form = cases[1]
			} else if len(s.alt) == 0 {
				fail(h.Pos, "expected a case")
			}
			m := r.say(form, false)
			a := &statement{pos: h.Pos, line: &r.l, args: m.values}
			if m.inner != nil {
				a.body = []*statement{m.inner}
			} else {
				a.body = p.block(h)
			}
			s.alt = append(s.alt, a)
			last = len(a.args) == 0
		})
	}
}

func (p *parser) attempts(s *statement, l line) {
	s.body = p.block(l)
	successFirst := false
	for p.head().indent == l.indent {
		h := p.head()
		r := read(h)
		if form := r.find(cleanups, false); form != nil {
			r.say(form, false)
			r.done()
			p.pop()
			s.cleanup = p.block(h)
			break
		}
		if form := r.find(successes, false); form != nil {
			if s.success != nil {
				fail(h.Pos, "duplicate success block")
			}
			r.say(form, false)
			r.done()
			p.pop()
			successFirst = len(s.alt) == 0
			s.success = p.block(h)
			continue
		}
		form := r.find(handlers, false)
		if form == nil {
			break
		}
		if s.success != nil && len(s.alt) > 0 && !successFirst {
			fail(h.Pos, "handlers must be consecutive")
		}
		p.pop()
		m := r.say(form, false)
		r.done()
		arm := &statement{pos: h.Pos, line: &r.l, kinds: m.types, other: m.name(0)}
		if len(arm.kinds) == 0 {
			arm.kinds = []string{"Error"}
		}
		arm.body = p.block(h)
		s.alt = append(s.alt, arm)
	}
	if len(s.alt) == 0 && (s.cleanup == nil || s.success != nil) {
		fail(l.Pos, noHandler)
	}
}
func (c *cursor) formulaValue() *expr {
	if c.head().word != "$" {
		fail(c.pos(), "expected a formula")
	}
	return c.value()
}
func (c *cursor) callValue() *expr {
	x := c.formulaValue()
	if x.op != "call" {
		fail(x.pos, "expected a call")
	}
	return x
}
func (c *cursor) qualified() string {
	from := c.column()
	n := c.name(true)
	for c.take(".") {
		n += "." + c.member(true)
	}
	if b := c.l.book; b != nil {
		b.mentions = append(b.mentions, mention{n, c.l.source(from), c.l.source(c.last)})
	}
	return n
}

func (c *cursor) target() *expr {
	if c.head().kind != "id" && c.head().word != "$" {
		fail(c.pos(), "expected a storage location")
	}
	return c.value()
}
func (c *cursor) typeName() string {
	t := c.qualified()
	if c.take("?") {
		t += "?"
	}
	return t
}
