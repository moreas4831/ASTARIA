package compiler

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	bc "astaria/internal/bytecode"
)

// A question offers what the program already has for the place: names whose
// values fit, or errors, types and structs. All of it comes from the sentences
// that the parser has read, and none of it is needed when nothing is missing.

// choice is one of the numbered answers under a question.
type choice struct {
	label, note string
	variable    bool
}

func (c choice) shown() string {
	if c.variable {
		return marked(c.label)
	}
	return c.label
}

const offered = 3 // choices under one question

// fact is what can be told about a name without running anything.
type fact struct {
	name, note string
	value      string // what it holds, in the words of the program
	kind       string // its type, or "" when only running can tell
	line       int
	heads      bool // the line is a header, and the name belongs to the lines under it
	input      bool
	constant   bool
}

// census is every name in a file, in the order of the lines.
type census struct {
	facts   []fact
	open    []fact          // the ones that can be used where it is reading now
	changed map[string]bool // names that get another value somewhere
}

func (u *unit) census() *census {
	c := &census{changed: map[string]bool{}}
	for _, s := range u.sections {
		c.watch(s.stmts)
	}
	for _, s := range u.sections {
		c.read(s.stmts)
	}
	shared := len(c.open)
	for _, fn := range u.mod.Tasks {
		t := u.tasks[fn.Name]
		if t == nil {
			continue
		}
		c.open = c.open[:shared]
		c.watch(t.body)
		for _, name := range slices.Backward(fn.Params) { // names() starts from the end
			c.add(fact{name: name, note: "which is an input", line: fn.Pos.Line, heads: !hasPrefixWord(t.line.text, "given"), input: true})
		}
		c.read(t.body)
	}
	slices.SortStableFunc(c.facts, func(a, b fact) int { return a.line - b.line })
	return c
}

func (c *census) add(x fact) {
	c.facts = append(c.facts, x)
	c.open = append(c.open, x)
}

// find looks a name up the way the program would.
func (c *census) find(name string) (x fact) {
	for _, x := range slices.Backward(c.open) {
		if x.name == name {
			return x
		}
	}
	return x
}

// watch notes which names are changed after they were given.
func (c *census) watch(list []*statement) {
	for _, s := range list {
		for _, x := range s.targets {
			for len(x.args) > 0 {
				x = x.args[0] // the list of an item, or the struct of a field
			}
			c.changed[x.name] = true
		}
		for _, inner := range [][]*statement{s.body, s.alt, s.success, s.cleanup} {
			c.watch(inner)
		}
	}
}

func (c *census) read(list []*statement) {
	for _, s := range list {
		outside := len(c.open)
		under := func(name, kind, note string) { // a name for the lines under this one
			if name != "" {
				c.add(fact{name: name, kind: kind, note: note, line: s.pos.Line, heads: true})
			}
		}
		switch s.kind {
		case "let", "constant":
			kind := c.kind(s.args[0])
			if kind == "" {
				kind = s.other // the type that was written down
			}
			x := fact{name: s.name, kind: kind, value: c.describe(s.args[0]), line: s.pos.Line, constant: s.kind == "constant"}
			if x.value != "" && c.changed[s.name] {
				x.note = "which starts as " + x.value
			} else if x.value != "" {
				x.note = "which is " + x.value
			}
			c.add(x)
			outside++
		case "with":
			under(s.name, c.kind(s.args[0]), "")
		case "for":
			if len(s.args) > 1 {
				note := ""
				if text := excerpt(s.args[0]); text != "" {
					note = "which starts at " + text
				}
				under(s.name, "Integer", note)
				break
			}
			note := ""
			if text := excerpt(s.args[0]); text != "" {
				note = "which is an item of " + text
			}
			under(s.other, "", note)
			under(s.name, c.item(s.args[0]), note)
		default:
			if len(s.kinds) > 0 {
				under(s.other, "Error", "which is the error")
			}
		}
		for _, inner := range [][]*statement{s.body, s.alt, s.success, s.cleanup} {
			before := len(c.open)
			c.read(inner)
			c.open = c.open[:before]
		}
		c.open = c.open[:outside]
	}
}

// describe says what an expression is, in the words of the program.
func (c *census) describe(x *expr) string {
	switch x.op {
	case "name":
		// Another name says little, but what that one holds by now is only
		// certain if it never changes.
		if value := c.find(x.name).value; value != "" && !c.changed[x.name] {
			return value
		}
	case "ask":
		if text := excerpt(x.args[0]); text != "" {
			return "the answer to " + text
		}
		return "the answer to a question"
	case "construct":
		return "a new " + x.name
	case "spawn", "group", "hole":
		return ""
	}
	if text := excerpt(x); text != "" {
		return text
	}
	switch c.kind(x) {
	case "List":
		return fmt.Sprintf("a list of %d", len(x.args))
	case "Dictionary":
		return "a dictionary"
	case "String":
		return "a long text"
	}
	return ""
}

// excerpt is the source of an expression if it is short enough to show.
func excerpt(x *expr) string {
	if x.op == "name" {
		return marked(x.name)
	}
	text := x.text()
	if utf8.RuneCountInString(text) > 32 || strings.Contains(text, "\n") {
		return ""
	}
	var plain strings.Builder
	for len(text) > 0 { // The marks inside quotes are text.
		start := strings.IndexByte(text, '"')
		if start < 0 {
			start = len(text)
		}
		end := start
		if start < len(text) {
			end = skipQuoted(text, start)
		}
		plain.WriteString(unmarked(text[:start]) + text[start:end])
		text = text[end:]
	}
	return plain.String()
}

// kind is the type of an expression as far as the source shows it.
func (c *census) kind(x *expr) string {
	switch x.op {
	case "const":
		switch x.val.(type) {
		case int64:
			return "Integer"
		case float64:
			return "Float"
		case string:
			return "String"
		case bool:
			return "Boolean"
		}
	case "list":
		return "List"
	case "dict":
		return "Dictionary"
	case "tuple":
		return "Tuple"
	case "ask":
		return "String"
	case "spawn":
		return "Task"
	case "construct":
		return x.name
	case "length":
		return "Integer"
	case "call":
		return gives[x.name]
	case "==", "!=", "<", ">", "<=", ">=", "and", "or", "not", "chain", "in", "oneOf", "between", "contains", "startsWith", "endsWith", "empty", "blank", "bool", "isType":
		return "Boolean"
	case "name":
		return c.find(x.name).kind
	case "neg", "pos":
		return c.kind(x.args[0])
	case "+", "-", "*", "/", "//", "%", "^":
		a, b := c.kind(x.args[0]), c.kind(x.args[1])
		switch {
		case x.op == "+" && a == "String" && b == "String":
			return "String"
		case !slices.Contains(fits["TALLY"], a) || !slices.Contains(fits["TALLY"], b):
			return ""
		case a == "Float" || b == "Float" || x.op == "/":
			return "Float"
		}
		return "Integer"
	}
	return ""
}

// gives is the type of what a standard task gives back, if it is always the same.
var gives = map[string]string{
	"text.split": "List", "text.lines": "List", "collections.keys": "List", "regex.findAll": "List", "csv.parse": "List",
	"text.join": "String", "text.trim": "String", "text.lower": "String", "text.upper": "String", "text.repeat": "String",
	"files.readText": "String", "readLine": "String", "String": "String", "Integer": "Integer", "Float": "Float", "math.sqrt": "Float",
}

// item is the type of what a loop takes out of an expression.
func (c *census) item(x *expr) string {
	if x.op != "list" && x.op != "tuple" || len(x.args) == 0 {
		return ""
	}
	kind := c.kind(x.args[0])
	for _, a := range x.args {
		if c.kind(a) != kind {
			return ""
		}
	}
	return kind
}

// fits lists the types that belong in a place. Any type does where the list is
// empty. A place where a number can be the answer is not here: "2" has to mean 2
// there, and not the second choice.
var fits = map[string][]string{
	"TARGET": nil, "TARGETS": nil, "TALLY": {"Integer", "Float"}, "LIST": {"List"},
	"ITEMS": {"List", "Dictionary", "Tuple"}, "CONDITION": {"Boolean"},
	"JOB": {"Task"}, "JOBS": {"Task"}, "ALL": {"Task"}, "KEPT": nil,
}

// unit is what was read of the file that a place is in.
func (t *conversation) unit(at *Hole) *unit {
	for _, u := range t.draft.units {
		if u.mod.Path == at.Start.File {
			return u
		}
	}
	return nil
}

// choices finds what could go into a place on row n.
func (t *conversation) choices(f *source, n int, at *Hole) (list []choice) {
	u := t.unit(at)
	if u == nil {
		return nil
	}
	c := u.census()
	add := func(labels ...string) {
		for _, l := range labels {
			if !slices.Contains(list, choice{label: l}) {
				list = append(list, choice{label: l})
			}
		}
	}
	switch at.Kind {
	case "ERROR", "ERRORS":
		every := byPlace(u.errors, func(name string) bc.Pos { return u.places[name].Pos })
		add(closest(at.Have, append(builtinErrors(), every...))...)
		add(every...)
		add("ValueError", "KeyError", "TypeError")
	case "TYPE":
		for _, x := range c.facts {
			if x.line == n && x.kind != "" && x.kind != at.Have {
				return []choice{{label: x.kind}}
			}
		}
		if kind := presetKind(f.rows[n-1]); kind != "" && at.Have == "" {
			return []choice{{label: kind}} // The default says it.
		}
		every := slices.DeleteFunc(byPlace(u.types, func(name string) bc.Pos { return u.types[name].pos }), func(name string) bool {
			return u.types[name].pos.Line == f.over(n) // Nothing is a part of itself.
		})
		add(closest(at.Have, append(strings.Fields(bc.BuiltinTypes), every...))...)
		add(every...)
		add("Integer", "Float", "String")
	case "MEMBER":
		name := lastPart(strings.TrimSuffix(strings.TrimRight(at.before, " `"), "."))
		if d := u.types[name]; d != nil {
			every := slices.Sorted(maps.Keys(d.items))
			add(closest(at.Have, every)...)
			add(every...)
		}
	case "STRUCT":
		for _, name := range byPlace(u.types, func(name string) bc.Pos { return u.types[name].pos }) {
			if u.types[name].items == nil {
				add(name)
			}
		}
	case "TASK":
		var every []string
		for _, fn := range u.mod.Tasks {
			if fn.Name != "" && u.tasks[fn.Name] != nil {
				every = append(every, fn.Name)
			}
		}
		if strings.Contains(at.Have, ".") {
			for name := range bc.Builtins {
				every = append(every, name)
			}
			every = closest(at.Have, every)
		}
		made := byPlace(u.types, func(name string) bc.Pos { return u.types[name].pos })
		add(closest(at.Have, slices.Concat(every, made))...) // A struct is made in the same way.
		add(every...)
	case "CALL":
		for _, fn := range u.mod.Tasks {
			if fn.Required == 0 {
				add(fn.Name + "()")
			}
		}
	default:
		if kind := t.kindAt(f, n, at); u.types[kind] != nil && u.types[kind].items != nil {
			for _, item := range slices.Sorted(maps.Keys(u.types[kind].items)) {
				add(kind + "." + item)
			}
			break
		}
		list = c.names(f, n, at)
	}
	return list[:min(len(list), offered)]
}

// presetKind is the type of the default on a row, if it has one.
func presetKind(row string) string {
	_, code, ok := strings.Cut(row, "defaulting to ")
	code = strings.Trim(strings.TrimSpace(code), "$.")
	switch {
	case !ok || code == "":
		return ""
	case strings.HasPrefix(code, "\""):
		return "String"
	case strings.HasPrefix(code, "["):
		return "List"
	case strings.HasPrefix(code, "{"):
		return "Dictionary"
	case oneOf(code, []string{"true", "false"}):
		return "Boolean"
	case numeral().MatchString(code) && strings.ContainsAny(code, ".eE"):
		return "Float"
	case numeral().MatchString(code):
		return "Integer"
	}
	return ""
}

// names offers the nearest names first, and the ones that may not fit last.
func (c *census) names(f *source, n int, at *Hole) []choice {
	kinds, offers := fits[at.Kind]
	if !offers || at.Want == Condition && at.Have != "" { // One name is no comparison.
		return nil
	}
	changes := at.Want == Name
	var sure, maybe []choice
	seen := strings.FieldsFunc(f.rows[n-1], func(r rune) bool { return !identPart(r) })
	for i := len(c.facts) - 1; i >= 0; i-- {
		x := c.facts[i]
		if slices.Contains(seen, x.name) || !f.reaches(x.line, n, x.heads) {
			continue
		}
		seen = append(seen, x.name)
		if x.constant && changes {
			continue
		}
		switch {
		case len(kinds) == 0 && x.kind != "Error" || slices.Contains(kinds, x.kind):
			sure = append(sure, choice{x.name, x.note, true})
		case x.input && x.kind == "":
			maybe = append(maybe, choice{x.name, x.note, true})
		}
	}
	return append(sure, maybe...)
}

// reaches reports whether row n is in the same block as an earlier row, or
// under it when that row is a header.
func (f *source) reaches(row, n int, header bool) bool {
	if row >= n {
		return false
	}
	least := depth(f.rows[row-1])
	if header {
		least++
	}
	for _, s := range f.rows[row:n] {
		if strings.TrimSpace(s) != "" && depth(s) < least {
			return false
		}
	}
	return true
}

// presetOf finds the type of a field whose default is missing.
var presetOf = pattern(": *`?([A-Za-z_][A-Za-z0-9_]*)`?,? defaulting to *[.]?$")

// setsField finds the field that a step sets, when the new value is missing.
var setsField = pattern("^[ \t]*(?:[-*] |[0-9]+\\. )?Set [`$]?[^ ]*\\.([A-Za-z_][A-Za-z0-9_]*)[`$]? to *[.]?$")

// kindAt is the type of value that makes sense at a hole, or "" for any.
func (t *conversation) kindAt(f *source, n int, at *Hole) string {
	if at.Want != Value {
		return suits[at.Ask]
	}
	if m := presetOf().FindStringSubmatch(f.rows[n-1]); m != nil {
		return m[1]
	}
	if m, u := setsField().FindStringSubmatch(f.rows[n-1]), t.unit(at); m != nil && u != nil {
		kinds := map[string]bool{}
		for _, d := range u.types {
			for _, field := range d.fields {
				if field.Name == m[1] {
					kinds[strings.TrimSuffix(field.Type, "?")] = true
				}
			}
		}
		if len(kinds) == 1 { // Every struct with such a field agrees.
			return slices.Collect(maps.Keys(kinds))[0]
		}
	}
	return suits[at.Ask]
}

func builtinErrors() (list []string) {
	for name := range bc.Parents {
		list = append(list, name)
	}
	return list
}

func closest(s string, list []string) []string {
	if w := similar(s, list); w != "" {
		return []string{w}
	}
	return nil
}

// offer asks for a part of a line and puts the choices under the question.
func (t *conversation) offer(f *source, h, at *Hole, list []choice, question string, use func(a string) error) error {
	at.suits = t.kindAt(f, h.Start.Line, at)
	way := t.runs(help(at, t.others(f, h.Start.Line, at)))
	if len(list) == 0 {
		return t.about(f, h, question, way, use)
	}
	menu := "\n"
	for i, c := range list {
		menu += fmt.Sprintf("%3d  %s", i+1, c.shown())
		if c.note != "" {
			menu += ", " + c.note
		}
		menu += "\n"
	}
	other := "the name of another " + cmp.Or(strings.TrimSuffix(strings.ToLower(at.Kind), "s"), "one") + "."
	if list[0].variable {
		other = "another variable."
	}
	switch at.Kind {
	case "CALL", "FORMULA", "ITEM", "ITEMS":
		other = strings.TrimPrefix(way, "Type ")
	default:
		if at.Want == Condition || at.Want == Value && list[0].variable && strings.Contains(way, "number") {
			other = strings.TrimPrefix(way, "Type ")
		}
	}
	question += strings.TrimSuffix(menu, "\n") // It is still there after an answer that did not fit.
	way = "Type " + numbers(len(list)) + ", or " + other
	return t.about(f, h, question, way, func(a string) error {
		if i, err := strconv.Atoi(strings.TrimRight(a, ".!")); err == nil {
			if i < 1 || i > len(list) {
				return unreadable(fmt.Sprintf("There is no %d in that list.", i))
			}
			a = list[i-1].label
		}
		return use(a)
	})
}

// lastPart is the name that a text ends with.
func lastPart(s string) string {
	return s[strings.LastIndexFunc(s, func(r rune) bool { return !identPart(r) })+1:]
}
