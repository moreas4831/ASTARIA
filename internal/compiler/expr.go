package compiler

import (
	"math"
	"slices"
	"strconv"
	"strings"

	bc "astaria/internal/bytecode"
)

type expr struct {
	target   *expr
	keys     []string
	spread   []bool
	quoted   bool
	pos, end bc.Pos // end is exclusive, and unset for parts that are not written out
	line     *line  // where it is written, from one column to another
	from, to int
	op, name string
	val      any
	args     []*expr
}

// text is what was written for the expression.
func (x *expr) text() string {
	if x.line == nil {
		return ""
	}
	return x.line.between(x.from, x.to)
}

func literal(p bc.Pos, v any) *expr               { return &expr{pos: p, op: "const", val: v} }
func node(p bc.Pos, op string, xs ...*expr) *expr { return &expr{pos: p, op: op, args: xs} }
func stringBody(s string, preserve bool) string {
	s = s[1 : len(s)-1]
	if !strings.Contains(s, "\n") {
		return s
	}
	rows := strings.Split(s, "\n")
	if strings.TrimSpace(rows[0]) == "" {
		rows = rows[1:]
	}
	if strings.TrimSpace(rows[len(rows)-1]) == "" {
		rows = rows[:len(rows)-1]
	}
	if !preserve {
		indent := len(s)
		for _, row := range rows {
			if strings.TrimSpace(row) != "" {
				indent = min(indent, len(row)-len(strings.TrimLeft(row, " ")))
			}
		}
		for i, row := range rows {
			rows[i] = row[min(indent, len(row)):]
		}
	}
	return strings.Join(rows, "\n")
}

func (c *cursor) stringExpr(p bc.Pos, s string, preserve, escapes bool) *expr {
	s = stringBody(s, preserve)
	fragment := func(v string) *expr {
		v = strings.ReplaceAll(v, `""`, `"`)
		if escapes {
			v = unescape(p, v)
		}
		return literal(p, v)
	}
	var parts []*expr
	start := 0
	for i := 0; i < len(s); i++ {
		if !strings.HasPrefix(s[i:], "${") {
			continue
		}
		end := braceEnd(s, i+2)
		if end < 0 {
			fail(p, "unterminated interpolation")
		}
		if i > start && s[i-1] == '\'' && end+1 < len(s) && s[end+1] == '\'' {
			x := fragment(s[start : i-1])
			x.val = x.val.(string) + s[i:end+1]
			parts = append(parts, x)
			i = end + 1
		} else {
			if i > start {
				parts = append(parts, fragment(s[start:i]))
			}
			sub := read(line{Pos: p, text: "$" + s[i+2:end] + "$"})
			sub.depth, sub.joined = c.depth, c.joined
			parts = append(parts, node(p, "format", sub.value()))
			c.joined = sub.joined
			c.join()
			sub.done()
			i = end
		}
		start = i + 1
	}
	x := fragment(s[start:])
	for _, part := range slices.Backward(parts) {
		x = node(p, "+", part, x)
	}
	return x
}

func unescape(p bc.Pos, s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i == len(s) {
			fail(p, "incomplete escape")
		}
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '\\':
			b.WriteByte('\\')
		default:
			fail(p, "unknown escape \\%c", s[i])
		}
	}
	return b.String()
}

// These keep a formula from using up the stack.
const (
	deepest    = 5000
	mostJoined = 50000
)

func (c *cursor) join() {
	if c.joined++; c.joined > mostJoined {
		fail(c.pos(), "too many values in one formula")
	}
}

// spanned notes which text an expression came from.
func (c *cursor) spanned(read func() *expr) *expr {
	if c.depth++; c.depth > deepest {
		fail(c.pos(), "too many values inside each other")
	}
	defer func() { c.depth-- }()
	from := c.column()
	x := read()
	if x.end.Line == 0 {
		x.end = c.l.source(c.last)
		x.line, x.from, x.to = &c.l, from, c.last
	}
	return x
}

func (c *cursor) value() *expr { return c.spanned(c.readValue) }
func (c *cursor) readValue() *expr {
	p := c.pos()
	if !c.formula && c.take("the", "task") {
		return &expr{pos: p, op: "task", name: c.name(true)}
	}
	if c.take("$") {
		if c.formula {
			fail(p, "nested formula")
		}
		c.formula = true
		v := c.expression(1)
		switch c.head().word {
		case "=", "equals", "exceeds", "must":
			fail(c.pos(), "%s", formulaComparison)
		}
		c.need("$")
		c.formula = false
		return v
	}
	if !c.formula && c.take("the", "current", "time") {
		return node(p, "clock")
	}
	if !c.formula && c.take("the", "type", "of") {
		return node(p, "type", c.value())
	}
	if !c.formula && c.take("the", "length", "of") {
		return &expr{pos: p, op: "length", args: []*expr{c.value()}}
	}
	if !c.formula && (c.head().word == "-" || c.head().word == "+") {
		sign := c.pop().word
		if c.head().kind != "number" {
			fail(p, "expected a number after sign")
		}
		return numeric(p, sign+c.pop().word)
	}
	return c.atom()
}

const formulaComparison = "inside $…$, compare values with ==, !=, <, >, <= or >="

func numeric(p bc.Pos, s string) *expr {
	if strings.ContainsAny(s, ".eE") {
		v, err := strconv.ParseFloat(s, 64)
		if err == nil {
			return literal(p, v)
		}
	} else if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return literal(p, v)
	}
	// The token already matched NUMBER. Range errors occur only when
	// the literal is evaluated, including inside a short-circuited branch.
	return node(p, "overflow", literal(p, s))
}
func (c *cursor) element() *expr {
	if c.formula {
		return c.expression(1)
	}
	return c.value()
}
func (c *cursor) atom() *expr {
	p := c.pos()
	preserve := c.take("preserving", "indentation")
	escapes := c.take("with", "escapes")
	t := c.head()
	if (preserve || escapes) && t.kind != "string" {
		fail(p, "expected a string")
	}
	var x *expr
	switch {
	case t.kind == "number":
		x = numeric(p, c.pop().word)
	case t.kind == "string":
		x = c.stringExpr(p, c.pop().word, preserve, escapes)
	case c.take("true"):
		x = literal(p, true)
	case c.take("false"):
		x = literal(p, false)
	case c.take("null"):
		x = literal(p, nil)
	case c.take("["):
		x = node(p, "list")
		c.items("]", func() { x.args = append(x.args, c.element()) })
	case c.take("{"):
		x = node(p, "dict")
		c.items("}", func() {
			key := c.element()
			c.need(":")
			x.args = append(x.args, key, c.element())
		})
	case c.take("("):
		x = c.tuple(p)
	case t.kind == "id" || c.formula && t.kind == "word":
		if t.kind == "word" && reserved(t.word) {
			fail(p, "reserved word %q requires backticks", t.word)
		}
		x = &expr{pos: p, op: "name", name: c.name(c.formula), quoted: t.kind == "id"}
	default:
		fail(p, "expected a value, got %q", t.word)
	}
	if c.formula {
		return c.suffixes(p, x)
	}
	return x
}

// items reads what stands between commas, up to the closing bracket.
func (c *cursor) items(end string, item func()) {
	if c.take(end) {
		return
	}
	for {
		item()
		if c.take(end) {
			return
		}
		c.need(",")
	}
}

// tuple reads (a, b). In a formula, (a) is just a.
func (c *cursor) tuple(p bc.Pos) *expr {
	x := node(p, "tuple")
	if c.take(")") {
		return x
	}
	first := c.element()
	if c.formula && c.take(")") {
		return first
	}
	c.need(",")
	x.args = append(x.args, first)
	c.items(")", func() { x.args = append(x.args, c.element()) })
	return x
}

// suffixes reads what can follow a value in a formula: [i], [a:b], .field and (inputs).
func (c *cursor) suffixes(p bc.Pos, x *expr) *expr {
	for ; ; c.join() {
		switch {
		case c.take("["):
			x = c.index(p, x)
		case c.take("."):
			x = &expr{pos: p, op: "field", name: c.member(true), args: []*expr{x}}
		case c.take("("):
			x = c.inputs(p, x)
		default:
			return x
		}
	}
}

func (c *cursor) index(p bc.Pos, x *expr) *expr {
	from, to := literal(p, bc.Omitted{}), literal(p, bc.Omitted{})
	if c.head().word != ":" {
		from = c.expression(1)
	}
	if !c.take(":") {
		x = node(p, "index", x, from)
	} else {
		if c.head().word != "]" {
			to = c.expression(1)
		}
		x = node(p, "slice", x, from, to)
	}
	c.need("]")
	return x
}

func (c *cursor) inputs(p bc.Pos, target *expr) *expr {
	x := &expr{pos: p, op: "call", target: target}
	if target.op == "name" {
		x.name = target.name
	} else if target.op == "field" && target.args[0].op == "name" {
		x.name = target.args[0].name + "." + target.name
	}
	c.items(")", func() {
		named := len(c.t) > 1 && c.t[1].word == "="
		if len(x.args) > 0 && named != (len(x.keys) > 0) {
			fail(p, "cannot mix positional and named arguments")
		}
		if named {
			x.keys = append(x.keys, c.name(true))
			c.need("=")
		}
		x.spread = append(x.spread, !named && c.take(".", ".", "."))
		x.args = append(x.args, c.expression(1))
	})
	return x
}

var precedence = map[string]int{"or": 1, "xor": 2, "and": 3, "==": 5, "!=": 5, "<": 5, ">": 5, "<=": 5, ">=": 5, "+": 6, "-": 6, "*": 7, "/": 7, "//": 7, "%": 7, "^": 9}

func (c *cursor) expression(min int) *expr {
	return c.spanned(func() *expr { return c.readExpression(min) })
}
func (c *cursor) readExpression(min int) *expr {
	p := c.pos()
	x, tested := c.operand(p, min) // A condition cannot be compared again.
	for {
		op := c.head().word
		if !c.formula {
			op = strings.ToLower(op)
		}
		prec := precedence[op]
		if !c.formula && op == "=" {
			fail(c.pos(), "\"=\" does not compare values. Write \"is equal to\"")
		}
		if !c.formula && prec == 5 {
			fail(c.pos(), "%q only works inside $…$. In English, write \"is equal to\", \"is greater than\" and so on", op)
		}
		if min <= 5 && prec == 0 && !tested {
			if v := c.predicate(x); v != nil {
				x, tested = v, true
				continue
			}
		}
		if prec < min || !c.formula && prec > 3 || tested && prec >= 5 {
			return x
		}
		c.pop()
		c.join()
		tested = prec <= 5
		next := prec + 1
		if op == "^" {
			next = prec
		}
		right := c.expression(next)
		if prec == 5 && precedence[c.head().word] == 5 {
			x = c.compared(p, op, x, right)
		} else {
			x = node(p, op, x, right)
		}
	}
}

// operand reads one side of an operator, and says whether it is a condition.
func (c *cursor) operand(p bc.Pos, min int) (x *expr, tested bool) {
	switch {
	case !c.formula && min <= 4 && c.take("both"):
		left := c.expression(4)
		c.need("and")
		return node(p, "and", left, c.expression(4)), true
	case !c.formula && min <= 4 && c.take("neither"):
		left := c.expression(4)
		c.need("nor")
		right := c.expression(4)
		return node(p, "and", node(p, "not", left), node(p, "not", right)), true
	case min <= 4 && c.take("not"):
		if !c.formula && asciiEqual(c.head().word, "not") {
			fail(c.pos(), "unexpected double negation")
		}
		return node(p, "not", c.expression(4)), true
	case c.formula && c.take("-"):
		if strings.TrimLeft(c.head().word, "0") == "9223372036854775808" && (len(c.t) == 1 || c.t[1].word != "^") {
			c.pop()
			return literal(p, int64(math.MinInt64)), false
		}
		return node(p, "neg", c.expression(8)), false
	case c.formula && c.take("+"):
		return node(p, "pos", c.expression(8)), false
	case !c.formula && c.head().word == "(" && !c.tupleAhead():
		c.pop()
		x = c.expression(1)
		c.need(")")
		return x, true
	}
	return c.value(), false
}

// compared reads the rest of a < b < c.
func (c *cursor) compared(p bc.Pos, op string, x, right *expr) *expr {
	chain := node(p, "chain", x, right)
	ops := []string{op}
	for precedence[c.head().word] == 5 {
		ops = append(ops, c.pop().word)
		chain.args = append(chain.args, c.expression(6))
	}
	chain.val = ops
	return chain
}

// tupleAhead looks for the first comma at the current parenthesis depth. It
// distinguishes a tuple value from a parenthesized English condition.
func (c *cursor) tupleAhead() bool {
	depth := 0
	for j, t := range c.t {
		switch t.word {
		case "(", "[", "{":
			depth++
		case ")", "]", "}":
			depth--
			if depth == 0 {
				return j == 1
			}
		case ",":
			if depth == 1 {
				return true
			}
		}
	}
	return false
}

// takes is take for a phrase of words with a space between them.
func (c *cursor) takes(phrase string) bool {
	n := 0
	for more := true; more; n++ {
		var w string
		w, phrase, more = strings.Cut(phrase, " ")
		if n >= len(c.t) || c.t[n].word != w && (c.formula || !asciiEqual(c.t[n].word, w)) {
			return false
		}
	}
	c.drop(n)
	return true
}

// predicate reads what is said about a value, or gives nil if nothing is.
func (c *cursor) predicate(x *expr) *expr {
	p, plain := x.pos, !c.formula
	for _, v := range verbs {
		if (plain || v.formula) && c.takes(v.word) {
			return c.relate(p, v.op, x)
		}
	}
	switch {
	case c.take("in"):
		return c.relate(p, "in", x)
	case c.take("not", "in"):
		return node(p, "not", c.relate(p, "in", x))
	case plain && c.take("must", "never", "be", "negative"):
		return node(p, ">=", x, literal(p, int64(0)))
	case plain && c.take("must"):
		neg := c.take("not")
		if v := c.verb(x); v != nil {
			return negated(p, neg, v)
		}
		c.need("be")
		return c.being(x, "must be", neg)
	case c.peek([]string{"does", "not"}):
		if plain {
			c.drop(2)
		}
		v := c.verb(x)
		if v == nil && plain {
			fail(c.pos(), "expected equal, exceed, contain, start with or end with")
		} else if v == nil {
			return nil
		}
		return node(p, "not", v)
	case c.take("is"):
		return c.being(x, "is", c.take("not"))
	}
	return nil
}

func negated(p bc.Pos, neg bool, x *expr) *expr {
	if neg {
		return node(p, "not", x)
	}
	return x
}

func (c *cursor) relate(p bc.Pos, op string, x *expr) *expr { return node(p, op, x, c.side()) }

// side reads what a value is compared with.
func (c *cursor) side() *expr {
	if c.formula {
		return c.expression(6)
	}
	return c.value()
}

// verb reads a comparison in its plain form: equal, start with.
func (c *cursor) verb(x *expr) *expr {
	for _, v := range verbs {
		if c.formula {
			if v.formula && c.takes("does not "+v.plain) {
				return c.relate(x.pos, v.op, x)
			}
			continue
		}
		first, rest, _ := strings.Cut(v.plain, " ")
		if !c.take(first) {
			continue
		}
		if rest != "" {
			c.need(rest)
		}
		return c.relate(x.pos, v.op, x)
	}
	return nil
}

// being reads what follows "is" or "must be".
func (c *cursor) being(x *expr, be string, neg bool) *expr {
	if v := c.state(x, neg); v != nil {
		return negated(x.pos, neg, v)
	}
	if c.formula {
		fail(c.pos(), "%s", formulaComparison)
	}
	t := c.head()
	if t.kind != "word" && t.word != "" || strings.Contains("$-+[{(", t.word) || c.take("the", "same", "as") {
		if neg {
			be = strings.Replace(be+" not", "be not", "not be", 1)
		}
		fail(c.pos(), "%q cannot compare two values by itself. Write %q", be, be+" equal to")
	}
	fail(c.pos(), "unknown condition %q", t.word)
	return nil
}

// state reads a condition that a value can be in, or gives nil.
func (c *cursor) state(x *expr, neg bool) *expr {
	p := x.pos
	if c.take("a") || c.take("an") || !c.formula && c.take("of", "type") {
		return node(p, "isType", x, literal(p, englishType(c.typeName())))
	}
	for _, s := range states {
		if c.formula && !s.formula || neg && s.never || !c.take(s.each...) {
			continue
		}
		switch s.op {
		case "non-empty":
			return node(p, "not", node(p, "empty", x))
		case "empty", "blank", "bool", "not":
			return node(p, s.op, x)
		case "%":
			return node(p, "==", node(p, "%", x, c.side()), literal(p, int64(0)))
		case "between":
			a := c.side()
			c.need("and")
			v := node(p, "between", x, a, c.side())
			v.val = s.val
			return v
		}
		if s.values == 0 {
			return node(p, s.op, x, literal(p, s.val))
		}
		return node(p, s.op, x, c.side())
	}
	if !c.formula && c.take("strictly") {
		c.need("between")
	}
	return nil
}
