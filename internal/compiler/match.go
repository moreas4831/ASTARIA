package compiler

import (
	"regexp"
	"slices"
	"strings"
)

// part is one element of a sentence.
type part struct {
	kind   byte // 'w' word, 's' slot, '?' optional, '|' choice, '/' end of the lead
	word   string
	lower  string // the word as the parser compares it
	reads  string // for a slot, the kind it is read as
	ask    string
	follow []string // for a slot, the words that can come after it
	alts   [][]part
	opens  []start // how each of them can start
	differ bool    // the choices mean different things
}

// start is how a sequence can start: with a name, any value, or fixed words.
type start struct {
	name, value bool
	article     bool // a struct has to follow, so "a + b" does not start with an article
	words       [][]string
}

func opened(parts []part) (o start) {
	if parts[0].kind == 's' {
		return start{name: parts[0].word == "NAME", value: true}
	}
	o.words, _ = leads(parts)
	o.article = len(parts) > 1 && parts[1].word == "STRUCT"
	return o
}

// alike are places that are read in the same way as another one, but where
// something else fits.
var alike = map[string]string{
	"OUTPUT": "VALUES", // anything at all
	"ITEMS":  "VALUE",  // something to go through one by one
	"LIST":   "TARGET",
	"TALLY":  "TARGET", // a number that changes
	"ITEM":   "TARGET", // one item of a list or dictionary
	"KEPT":   "NAME",   // a name that already exists
}

func place(kind, ask string) part {
	p := part{kind: 's', word: kind, ask: ask, reads: kind}
	if k := alike[kind]; k != "" {
		p.reads = k
	}
	return p
}

var notation = regexp.MustCompile(`\{([A-Z]+) ?([^}]*)\}|\|\||[()\[\]|/:,]|[^\s()\[\]|/:,{}]+`)

// sentences reads the notation once, when the program starts.
func sentences(list ...sentence) []*sentence {
	var all []*sentence
	for _, s := range list {
		s := s
		rest := notation.FindAllStringSubmatch(s.form, -1)
		s.parts = sequence(&rest)
		if len(rest) > 0 {
			panic("unbalanced sentence: " + s.form)
		}
		end := []string{}
		if last := s.parts[len(s.parts)-1]; last.word == ":" {
			end = []string{":"}
		}
		follows(s.parts, nil, end)
		s.leads, _ = leads(s.parts)
		all = append(all, &s)
	}
	return all
}

func sequence(rest *[][]string) (list []part) {
	for len(*rest) > 0 {
		t := (*rest)[0]
		if t[0] == ")" || t[0] == "]" || t[0][0] == '|' {
			return list
		}
		*rest = (*rest)[1:]
		switch t[0] {
		case "(", "[":
			p := part{kind: '|'}
			if t[0] == "[" {
				p.kind = '?'
			}
			for {
				p.alts = append(p.alts, sequence(rest))
				end := (*rest)[0][0]
				*rest = (*rest)[1:]
				p.differ = p.differ || end == "||"
				if end[0] != '|' {
					break
				}
			}
			list = append(list, p)
		case "/":
			list = append(list, part{kind: '/'})
		default:
			if t[1] != "" {
				list = append(list, place(t[1], t[2]))
			} else {
				list = append(list, part{kind: 'w', word: t[0], lower: strings.ToLower(t[0])})
			}
		}
	}
	return list
}

// begins lists the words a sequence can start with.
func begins(parts []part, after []string) (words []string) {
	for _, p := range parts {
		switch p.kind {
		case 'w':
			return append(words, p.word)
		case 's':
			return words
		case '?', '|':
			for _, a := range p.alts {
				words = append(words, begins(a, nil)...)
			}
			if p.kind == '|' {
				return words
			}
		}
	}
	return append(words, after...)
}

// joints are the words between the items of a place that holds several.
var joints = map[string][]string{"VALUES": {",", "and"}, "TARGETS": {"and"}, "ALL": {"and"}, "JOBS": {",", "and", "or"}}

func follows(parts []part, after, end []string) {
	for i := range parts {
		next := begins(parts[i+1:], after)
		for _, a := range parts[i].alts {
			follows(a, next, end)
			parts[i].opens = append(parts[i].opens, opened(a))
		}
		if parts[i].kind == 's' {
			for _, w := range slices.Concat(joints[parts[i].reads], next, end) {
				if w = strings.ToLower(w); !slices.Contains(parts[i].follow, w) {
					parts[i].follow = append(parts[i].follow, w)
				}
			}
		}
	}
}

// leads writes out the fixed words that a sequence starts with, in every way.
// They are complete when a slot or a mark ends them.
func leads(parts []part) (all [][]string, complete bool) {
	all = [][]string{nil}
	for _, p := range parts {
		switch p.kind {
		case 'w':
			for i := range all {
				all[i] = append(slices.Clone(all[i]), p.word)
			}
		case 's', '/':
			return all, true
		case '?', '|':
			var next [][]string
			if p.kind == '?' {
				next = append(next, all...)
			}
			ended := false
			for _, a := range p.alts {
				more, full := leads(a)
				ended = ended || full
				for _, l := range all {
					for _, m := range more {
						next = append(next, append(slices.Clone(l), m...))
					}
				}
			}
			all = next
			if ended {
				return all, true
			}
		}
	}
	return all, false
}

// match is what a sentence said.
type match struct {
	c       *cursor
	inline  bool // no block can follow
	words   []string
	names   []string
	types   []string // of values, structs and errors
	values  []*expr
	targets []*expr
	inner   *statement
	opens   bool // the sentence ends with a colon

	room [8]string // enough words for most sentences
}

func (m *match) name(i int) string {
	if i < len(m.names) {
		return m.names[i]
	}
	return ""
}
func (m *match) said(w string) bool { return slices.Contains(m.words, w) }

// peek reports whether the next words are these.
func (c *cursor) peek(words []string) bool {
	if len(c.t) < len(words) {
		return false
	}
	for i, w := range words {
		if !asciiEqual(c.t[i].word, w) {
			return false
		}
	}
	return true
}

// starts reports whether a sequence can be what comes next.
func (c *cursor) starts(o start) bool {
	if o.value {
		return len(c.t) > 0 && (!o.name || c.head().kind == "id")
	}
	if o.article && (len(c.t) < 2 || c.t[1].kind != "word" && c.t[1].kind != "id") {
		return false
	}
	return slices.ContainsFunc(o.words, c.peek)
}

func header(parts []part) bool { return parts[len(parts)-1].word == ":" }

// find picks the sentence that the line starts like.
func (c *cursor) find(list []*sentence, inline bool) *sentence {
	for _, s := range list {
		if inline && (header(s.parts) || strings.Contains(s.form, "{STATEMENT}")) {
			continue
		}
		if slices.ContainsFunc(s.leads, c.peek) && (s.when == nil || s.when(c)) {
			return s
		}
	}
	return nil
}

// say reads a line as the given sentence.
func (c *cursor) say(s *sentence, inline bool) *match {
	m := &match{c: c, inline: inline}
	m.words = m.room[:0]
	m.read(s.parts)
	return m
}

func (m *match) read(parts []part) {
	c := m.c
	for i := range parts {
		p := &parts[i]
		switch p.kind {
		case 'w':
			c.need(p.lower)
			m.words = append(m.words, p.lower)
			m.opens = p.word == ":"
		case '?':
			if c.starts(p.opens[0]) {
				m.read(p.alts[0])
			}
		case '|':
			for i, a := range p.alts {
				if m.inline && header(a) {
					continue
				}
				if i == len(p.alts)-1 || c.starts(p.opens[i]) {
					if p.differ && !c.starts(p.opens[i]) {
						c.l.open = nil // It matters which word is missing, so it is not filled in.
					}
					m.read(a)
					break
				}
			}
		case 's':
			m.slot(p)
		}
	}
}

func (m *match) value(x *expr) { m.values = append(m.values, x) }
func (m *match) job(p *part, ask string) {
	c := m.c
	m.value(&expr{pos: c.pos(), op: "name", name: c.asks(p.word, ask).nameUntil("and", "or", ",", "to")})
}

func (m *match) slot(p *part) {
	c := m.c
	ask, f := p.ask, p.follow
	if strings.Contains(ask, "~") {
		name := "it"
		if len(m.names) > 0 && m.names[0] != "" {
			name = marked(m.names[0])
		}
		ask = strings.Replace(ask, "~", name, 1)
	}
	switch p.reads {
	case "VALUE", "NUMBER":
		m.value(c.asks(p.word, ask).valueUntil(f...))
	case "FORMULA":
		m.value(c.asks(p.word, ask).formulaUntil(f...))
	case "CALL":
		m.value(c.asks(p.word, ask).callUntil(f...))
	case "CONDITION":
		m.value(c.asks(p.word, ask).condition(f...))
	case "VALUES":
		m.list(p, ask)
	case "NAME":
		m.names = append(m.names, c.asks(p.word, ask).nameUntil(f...))
	case "TITLE":
		m.names = append(m.names, c.name(true))
	case "TARGET", "TARGETS":
		m.targets = append(m.targets, c.asks(p.word, ask).targetUntil(f...))
		for p.reads == "TARGETS" && c.take("and") {
			m.targets = append(m.targets, c.asks(p.word, ask).targetUntil(f...))
		}
	case "TYPE":
		m.types = append(m.types, c.asks(p.word, ask).typeUntil(f...))
	case "STRUCT", "ERROR":
		m.types = append(m.types, m.known(p.reads))
	case "ERRORS":
		for more := true; more; more = c.take("or") {
			if c.head().kind != "word" {
				fail(c.l.Pos, "expected a bare error type")
			}
			m.types = append(m.types, c.qualified())
		}
	case "JOB", "ALL":
		m.job(p, ask)
		for p.reads == "ALL" && c.take("and") {
			m.job(p, ask)
		}
	case "JOBS":
		m.jobs(p, ask)
	case "INPUTS":
		c.input(c)
		for c.take(",") {
			c.input(c)
		}
	case "GIVEN":
		m.given()
	case "STATEMENT":
		c.request()
		m.inner = simple(c)
	case "STEP":
		m.inner = simple(c)
	case "NOTHING":
		fail(c.l.Pos, "expected an indented branch")
	default:
		panic("unknown place " + p.word)
	}
}

// list reads a, b and c.
func (m *match) list(p *part, ask string) {
	c := m.c
	for joined := false; ; {
		m.value(c.asks(p.word, ask).valueUntil(p.follow...))
		if !joined && c.take(",") {
			joined = c.take("and")
		} else if c.take("and") {
			joined = true
		} else {
			return
		}
	}
}

// known reads the name of a type or an error. A type that the file does not
// have becomes a hole, once its types have been collected.
func (m *match) known(kind string) string {
	c := m.c
	from := c.column()
	name := c.qualified()
	if b := c.l.book; kind == "STRUCT" && b != nil && b.checked && !strings.Contains(name, ".") && !slices.Contains(b.structs, name) {
		at := c.l.source(from)
		b.add(Name, at, c.l.source(c.last), name, problem(at, "unknown type %s", name)).Kind = kind
	}
	return name
}

// jobs reads a, b and c, or a, b or c.
func (m *match) jobs(p *part, ask string) {
	c := m.c
	m.job(p, ask)
	for c.take(",") {
		if len(m.values) > 1 && (asciiEqual(c.head().word, "and") || asciiEqual(c.head().word, "or")) {
			break
		}
		m.job(p, ask)
	}
	if c.take("or") {
		m.words = append(m.words, "or")
	} else {
		c.need("and")
	}
	m.job(p, ask)
}

// given reads the inputs of a file that is one task: a, a and b, or a, b, and c.
func (m *match) given() {
	c := m.c
	c.input(c)
	if c.take("and") {
		c.input(c)
		return
	}
	if len(c.t) < 2 || c.t[0].word != "," || c.t[1].kind != "id" {
		return
	}
	for last := false; !last; {
		c.need(",")
		c.input(c)
		last = c.take("and") || c.take(",", "and")
	}
	c.input(c)
}

// block prepares a declaration whose value is written on the rows below it.
func (m *match) block(s *statement) {
	switch {
	case m.said("results"):
		s.args = []*expr{node(s.pos, "group")}
	case m.opens:
		s.args = []*expr{{pos: s.pos, op: "construct", name: m.types[len(m.types)-1]}}
		if s.kind == "let" && len(m.types) < 2 {
			s.other = ""
		}
	}
}
