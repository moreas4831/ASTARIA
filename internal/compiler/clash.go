package compiler

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	bc "astaria/internal/bytecode"
	"astaria/internal/types"
	"astaria/internal/vm"
)

// A finished program can still have a step that never works, such as adding a
// number to text. The machine says which steps those are. Here they are matched
// with the source again, put into words and, where the text shows what was
// meant, mended.

// clash is a step that cannot work with the values it gets.
type clash struct {
	*types.Failure
	draft *Draft
	parts []*expr // where each of the values is written, or nil
	step  *statement
	task  string // that is called, if it is one
	key   string // tells it from other steps
}

// keeping tells a step that stays the way it is from the others, even when lines
// are added above it.
func keeping(f *types.Failure) string {
	return fmt.Sprintf("%s\n%s\n%d %s", f.At.Pos.File, strings.TrimSpace(f.At.Pos.Source), f.At.Pos.Column, f.Fault.Message)
}

// clash finds the first step that is certain to end in a TypeError, or nil.
func (d *Draft) clash(kept map[string]bool) *clash {
	list := slices.DeleteFunc(types.Check(d.Program), func(f *types.Failure) bool { return kept[keeping(f)] })
	if len(list) == 0 {
		return nil
	}
	c := &clash{Failure: list[0], draft: d, key: keeping(list[0])}
	c.parts = make([]*expr, len(c.Given))
	if site, ok := c.At.Arg.(bc.CallSite); ok {
		c.task = site.Name
	}
	if x := c.preset(); x != nil { // The machine only knows where the struct begins.
		at := *c.At
		at.Pos, c.At, c.parts[0] = x.pos, &at, x
		return c
	}
	copy(c.parts, c.written())
	return c
}

// preset is the default of a struct's field, if that is what does not fit.
func (c *clash) preset() *expr {
	field, ok := strings.CutPrefix(c.Op, "field ")
	for _, u := range c.draft.units {
		for _, d := range u.types {
			if i := slices.IndexFunc(d.fields, func(f bc.Field) bool { return f.Name == field }); ok && d.pos == c.At.Pos && i >= 0 {
				return d.defaults[i]
			}
		}
	}
	return nil
}

func (c *clash) Err() *Error { return &Error{Pos: c.At.Pos, Message: c.Fault.Error()} }

// written finds what the source says for the values.
func (c *clash) written() (values []*expr) {
	left := c.Nth
	c.draft.expressions(func(s *statement, x *expr) {
		if x == nil && s.pos != c.At.Pos || x != nil && x.pos != c.At.Pos || left < 0 {
			return
		}
		if list := c.from(s, x); list != nil {
			if c.checks() {
				left = 1 // Only the whole condition is checked, and it comes last.
			}
			if left--; left < 0 || c.checks() {
				values, c.step = list, s
			}
		}
	})
	return values
}

// checks reports whether the instruction only makes sure that a condition holds.
func (c *clash) checks() bool {
	return c.At.Op == bc.CheckPre || c.At.Op == bc.CheckPost || c.At.Op == bc.CheckInvariant
}

// from is what a node gives to the instruction, if that is where it came from,
// or what the statement gives to it when there is no node.
func (c *clash) from(s *statement, x *expr) []*expr {
	if x == nil {
		switch c.At.Op {
		case bc.Commit:
			if len(s.targets) == 1 && len(c.Given) == 2 {
				return []*expr{s.targets[0], s.args[0]}
			}
			return s.args
		case bc.Bind, bc.Iter, bc.Repeat, bc.Return, bc.Raise, bc.Halt, bc.JumpFalse:
			return s.args
		case bc.Print:
			return s.args[len(s.args)-1:]
		}
		return nil
	}
	var fits bool
	switch c.At.Op {
	case bc.CheckPre, bc.CheckPost, bc.CheckInvariant:
		return []*expr{x}
	case bc.CheckBool, bc.JumpFalse:
		if x.op == "and" || x.op == "or" { // The left side decides whether the right one counts.
			if c.At.Op == bc.CheckBool {
				return x.args[1:]
			}
			return x.args[:1]
		}
	case bc.Binary, bc.Unary:
		fits = x.op == c.At.Arg
	case bc.Index:
		fits = x.op == "index"
	case bc.Slice:
		fits = x.op == "slice"
	case bc.FieldOf:
		fits = x.op == "field" && x.name == c.At.Arg
	case bc.CallValue, bc.CallDiscard:
		fits = x.op == c.task || x.op == "call" && x.name != ""
	case bc.Prepare:
		switch keys := c.At.Arg.(bc.Path).Keys; {
		case c.Op == "append":
			if len(s.targets) == 1 && s.targets[0] == x {
				return []*expr{x}
			}
		case len(keys) == 1 && keys[0] == "":
			fits = x.op == "index"
		case len(keys) == 1:
			fits = x.op == "field" && x.name == keys[0]
		}
	}
	if !fits {
		return nil
	}
	return append([]*expr{}, x.args...)
}

// expressions visits every expression, inner ones first, and then its statement.
func (d *Draft) expressions(visit func(*statement, *expr)) {
	var node func(s *statement, x *expr)
	node = func(s *statement, x *expr) {
		if x == nil {
			return
		}
		node(s, x.target)
		for _, a := range x.args {
			node(s, a)
		}
		visit(s, x)
	}
	var walk func(list []*statement)
	walk = func(list []*statement) {
		for _, s := range list {
			for _, x := range slices.Concat(s.targets, s.args) {
				node(s, x)
			}
			visit(s, nil)
			for _, inner := range [][]*statement{s.body, s.alt, s.success, s.cleanup} {
				walk(inner)
			}
		}
	}
	for _, u := range d.units {
		for _, sec := range u.sections {
			walk(sec.stmts)
		}
		for _, fn := range u.mod.Tasks {
			if t := u.tasks[fn.Name]; t != nil {
				for _, x := range slices.Concat(t.defaults, t.pre, t.post) {
					node(&statement{}, x)
				}
				walk(t.body)
			}
		}
		for _, d := range u.types {
			for _, x := range slices.Concat(d.defaults, d.checks) {
				node(&statement{}, x)
			}
		}
	}
}

// deeds says what an operation does with its values.
var deeds = map[string]string{
	"+": "adds %[2]s to %[1]s", "-": "subtracts %[2]s from %[1]s", "*": "multiplies %[1]s by %[2]s",
	"/": "divides %[1]s by %[2]s", "//": "divides %[1]s by %[2]s", "%": "takes the remainder of %[1]s divided by %[2]s",
	"^": "raises %[1]s to the power %[2]s", "neg": "takes the negative of %[1]s", "pos": "puts a plus in front of %[1]s",
	"<": "compares %[1]s with %[2]s", ">": "compares %[1]s with %[2]s", "<=": "compares %[1]s with %[2]s", ">=": "compares %[1]s with %[2]s",
	"not": "uses %[1]s as a condition", "bool": "uses %[1]s as a condition", "xor": "uses %[1]s and %[2]s as conditions",
	"blank": "checks if %[1]s is blank", "empty": "checks if %[1]s is empty",
	"in": "looks for %[1]s in %[2]s", "oneOf": "looks for %[1]s in %[2]s", "contains": "looks for %[2]s in %[1]s",
	"startsWith": "checks if %[1]s starts with %[2]s", "endsWith": "checks if %[1]s ends with %[2]s",
	"index": "takes an item out of %[1]s", "place": "changes an item of %[1]s", "slice": "takes a part of %[1]s",
	"each": "goes through %[1]s", "pairs": "goes through the keys and values of %[1]s",
	"add": "adds %[2]s to %[1]s", "subtract": "subtracts %[2]s from %[1]s", "append": "appends to %[1]s",
	"sort": "sorts %[1]s", "sortDescending": "sorts %[1]s", "unpack": "splits %[1]s over several variables",
	"length": "takes the length of %[1]s", "call": "calls %[1]s", "job": "waits for %[1]s", "spread": "spreads out %[1]s",
}

// kinds is a value in one or two words.
var kindWords = []struct {
	kind  vm.Kinds
	words string
}{
	{vm.OfInteger | vm.OfFloat, "a number"}, {vm.OfFloat, "a number with decimals"}, {vm.OfInteger, "a number"}, {vm.OfString, "text"},
	{vm.OfBoolean, "true or false"}, {vm.OfList, "a list"}, {vm.OfTuple, "a tuple"}, {vm.OfDictionary, "a dictionary"},
	{vm.OfBytes, "bytes"}, {vm.OfType, "a type"}, {vm.OfTask, "a task"}, {vm.OfStream, "an open file"}, {vm.OfJob, "a task that was started"},
	{vm.OfError, "an error"}, {vm.OfEnum, "an item of an enum"}, {vm.OfStruct, "a struct"}, {vm.OfNull, "null"},
}

func sortOf(v types.Value) string {
	if v.Type != "" && v.Kinds&^vm.OfNull == vm.OfStruct {
		return aType(v.Type)
	}
	k := v.Kinds
	if k != vm.OfNull {
		k &^= vm.OfNull
	}
	var list []string
	for _, w := range kindWords {
		if k&w.kind == w.kind {
			list = append(list, w.words)
			k &^= w.kind
		}
	}
	if len(list) > 3 {
		return "something else"
	}
	return strings.Join(list, " or ")
}

// aType puts "a" or "an" before the name of a type.
func aType(typ string) string {
	if i := strings.IndexByte(typ, '/'); i >= 0 {
		typ = typ[i+1:]
	}
	if strings.ContainsRune("AEIOUaeiou", rune(typ[0])) {
		return "an " + typ
	}
	return "a " + typ
}

// literally is the value of something that is written out, as text and as a value.
func literally(v types.Value) (any, bool) {
	if v.From == nil || v.From.Op != bc.Const {
		return nil, false
	}
	return v.From.Arg, true
}

// typedIn reports whether a value is the answer to a question of the program.
func typedIn(v types.Value) bool {
	if v.From == nil {
		return false
	}
	site, ok := v.From.Arg.(bc.CallSite)
	return ok && site.Name == "readLine"
}

// label is what the source calls a value, or its kind if that is too long to say.
func (c *clash) label(i int) (text string, written bool) {
	if x := c.parts[i]; x != nil {
		if text = excerpt(x); text != "" {
			return text, true
		}
		if n := len(x.args); n == 2 && precedence[x.op] > 0 && x.args[0].line != nil && x.args[1].line == x.args[0].line {
			whole := expr{line: x.args[0].line, from: x.args[0].from, to: x.args[1].to} // the first half of a + b + c
			if text = excerpt(&whole); text != "" {
				return text, true
			}
		}
	}
	return sortOf(c.Given[i]), false
}

// held is a value in full if it is short, or else its kind.
func held(v types.Value) string {
	if typedIn(v) {
		return "text that gets typed in"
	}
	if value, ok := literally(v); ok {
		switch s := value.(type) {
		case string:
			if len(s) <= 32 && !strings.Contains(s, "\n") {
				return "the text " + quote(s)
			}
		case int64, float64:
			return "the number " + vm.Display(s)
		case bool, nil:
			return vm.Display(s)
		}
	}
	return sortOf(v)
}

// state says what a value is.
func (c *clash) state(i int) string {
	v := c.Given[i]
	name, written := c.label(i)
	if !written {
		return ""
	}
	switch {
	case typedIn(v):
		return name + " is what gets typed in, and that is always text"
	case c.parts[i].op == "const":
		return name + " is " + sortOf(v)
	}
	return name + " is " + held(v)
}

// blamed lists the values that would not work whatever the others are. If there
// is none, they only do not go together.
func (c *clash) blamed() (list []int) {
	if len(c.Given) == 1 {
		return []int{0}
	}
	for i, v := range c.Given {
		kinds := make([]vm.Kinds, len(c.Given))
		for j := range kinds {
			kinds[j] = vm.OfAnything
		}
		kinds[i] = v.Kinds
		if _, fault := vm.Outcome(c.Op, kinds...); fault != nil {
			return []int{i}
		}
		list = append(list, i)
	}
	return list
}

// passed is the input that a task cannot use, or -1.
func (c *clash) passed() int {
	if c.Via != nil {
		for _, i := range c.blamed() {
			if c.Given[i].Input {
				return i
			}
		}
	}
	return -1
}

// why says what is wrong. The words follow "Line 3". A task is fine if it only
// gets the wrong input. Then they are about the line that calls it.
func (c *clash) why(t *conversation, path string) string {
	i := c.passed()
	if i < 0 {
		return c.deed()
	}
	name, _ := c.label(i)
	if field, ok := strings.CutPrefix(c.Op, "field "); ok {
		return fmt.Sprintf("gives %[1]s %[2]s, but %[1]s has to be %[3]s", marked(field), held(c.Given[i]), aType(strings.TrimSuffix(c.Want(), "?")))
	}
	deed, _, _ := strings.Cut(c.deed(), ", but ")
	return fmt.Sprintf("gives %s %s, but %s %s", name, held(c.Given[i]), t.line(path, c.At.Pos.Line), deed)
}

// deed says what the failing line does, and why that cannot work.
func (c *clash) deed() string {
	want := ""
	if c.Want() != "" {
		want = aType(strings.TrimSuffix(c.Want(), "?"))
	}
	switch {
	case c.Op == "nothing":
		return fmt.Sprintf("uses what %s gives back, but %[1]s doesn't give anything back", c.task)
	case c.Op == "result":
		return "looks at the result, but the task doesn't give anything back"
	case c.Op == "return":
		text, _ := c.label(0)
		return fmt.Sprintf("returns %s, but the task has to return %s", text, want)
	case want != "":
		text, _ := c.label(0)
		field, _ := strings.CutPrefix(c.Op, "field ")
		if c.Op == "bind" {
			if field = "it"; c.step != nil && c.step.name != "" {
				field = marked(c.step.name)
			} else if c.step != nil && len(c.step.targets) == 1 {
				field = marked(c.step.targets[0].name)
			}
		}
		return fmt.Sprintf("uses %s, but %s has to be %s", text, field, want)
	}
	labels := make([]any, len(c.Given))
	for i := range labels {
		labels[i], _ = c.label(i)
	}
	deed := ""
	switch name, field := strings.CutPrefix(c.Op, "."); {
	case field:
		deed = "looks for " + marked(name) + " in " + labels[0].(string)
	case c.At.Op == bc.Repeat:
		deed = "repeats something " + times(labels[0].(string))
	case c.At.Op == bc.Halt:
		deed = fmt.Sprintf("ends the program with %s", labels[0])
	case c.At.Op == bc.Raise:
		deed = fmt.Sprintf("raises an error with %s as its message", labels[0])
	case c.At.Op == bc.Print:
		deed = fmt.Sprintf("puts %s between the values", labels[0])
	case c.Op == "each" && len(labels) > 1:
		deed = fmt.Sprintf("counts from %s to %s", labels[0], labels[1])
	case deeds[c.Op] != "":
		deed = fmt.Sprintf(deeds[c.Op]+"%[3]s", append(slices.Clone(labels), "", "", "")[:3]...)
		if len(labels) == 3 {
			deed = fmt.Sprintf(deeds[c.Op], labels[0])
		}
	default:
		deed = "gives " + strings.Trim(fmt.Sprint(labels), "[]") + " to " + c.Op
	}
	var facts []string
	blamed := c.blamed()
	clear := func(i int) bool { return c.parts[i] != nil && c.parts[i].op == "const" } // Anybody can see what it is.
	if !slices.ContainsFunc(blamed, func(i int) bool { return !clear(i) }) {
		clear = func(int) bool { return false }
	}
	for _, i := range blamed {
		if s := c.state(i); s != "" && !clear(i) {
			facts = append(facts, s)
		}
	}
	if len(facts) == 0 {
		return deed + ", and that can't work"
	}
	return deed + ", but " + strings.Join(facts, " and ")
}

// resolve asks about a step that cannot work.
func (t *conversation) resolve(c *clash) error {
	at := &Hole{Start: c.At.Pos, Err: c.Err(), naming: true}
	f, err := t.file(at)
	if err != nil {
		return err
	}
	if c.passed() >= 0 {
		at.Start = c.Via.Pos
	}
	inner := f.path
	if f, err = t.file(at); err != nil {
		return err
	}
	h := at.row(f, at.Start.Line)
	h.Err.said = c.why(t, inner)
	t.hole, t.value = h, false
	list := append(t.returning(c, true), t.asOther(f, h, c)...)
	list = append(list, t.returning(c, false)...)
	for _, mend := range []func(*source, *clash, int) []way{t.asNumber, t.asTyped, t.asJoined, t.asText} {
		for i := range c.Given {
			if n := c.passed(); n < 0 || n == i { // Otherwise the task is fine as it is.
				list = append(list, mend(f, c, i)...)
			}
		}
	}
	from, source, result := t.origin(f, h, c)
	question := from + "\nWhat did you mean?"
	if len(list) == 0 {
		question = from + "\nWhat should I do?"
	}
	list = append(list[:min(len(list), offered)], t.checking(f, h, c)...)
	if len(list) == 0 || result {
		list = append(list, source...)
	}
	list = append(list, t.keep(f, h, c))
	lead, subject := t.lead(f, h.Start.Line), t.subject(f, h.Start.Line)
	return t.decide(lead, subject+" "+h.Err.said+"."+question, append(list, t.anyway(f, h)...))
}

// origin is the line that a wrong value comes from. The mistake can just as well
// be there, so it is shown, and it can be written again too. The result says
// whether it is what a task gives back.
func (t *conversation) origin(f *source, h *Hole, c *clash) (from string, again []way, result bool) {
	for _, i := range c.blamed() {
		v := c.Given[i]
		if v.From == nil || v.Input || typedIn(v) || c.passed() >= 0 && c.passed() != i {
			continue
		}
		pos, result := v.From.Pos, false
		if site, ok := v.From.Arg.(bc.CallSite); ok {
			if task := c.draft.called(site.Name); task != nil {
				if _, given := returns(task.body); len(given) == 1 {
					pos, result = given[0].pos, true
				}
			}
		}
		there := &Hole{Start: pos, Err: h.Err}
		g, err := t.file(there)
		if err != nil || pos.Line < 1 || pos.Line > len(g.rows) || g.path == f.path && pos.Line == h.Start.Line {
			continue
		}
		name, written := c.label(i)
		if !written {
			name = "That"
		}
		if row := strings.TrimSpace(g.rows[pos.Line-1]); strings.HasPrefix(row, "```") || strings.HasPrefix(row, "~~~") {
			for pos.Line > 1 && !g.titled(pos.Line) {
				pos.Line-- // The name of a text says more than the row that opens it.
			}
			return fmt.Sprintf("\n%s comes from %s", name, strings.TrimSpace(t.lead(g, pos.Line))), nil, result
		}
		return fmt.Sprintf("\n%s comes from %s", name, strings.TrimSpace(t.lead(g, pos.Line))), []way{{
			label: "write " + t.line(g.path, pos.Line) + " again", do: func(string) error { return t.retype(g, there.row(g, pos.Line), t.lead(g, pos.Line)) },
		}}, result
	}
	return "", nil, false
}

// called finds a task by the name that a call uses.
func (d *Draft) called(name string) *task {
	for _, u := range d.units {
		for _, t := range u.tasks {
			if t.fn.Name == name || u.prefix+t.fn.Name == name {
				return t
			}
		}
	}
	return nil
}

// around finds the task that a line belongs to.
func (d *Draft) around(p bc.Pos) (found *task) {
	for _, u := range d.units {
		for _, t := range u.tasks {
			if at := t.fn.Pos; at.File == p.File && at.Line <= p.Line && (found == nil || at.Line > found.fn.Pos.Line) {
				found = t
			}
		}
	}
	return found
}

// returns lists where a task ends, without a result and with one.
func returns(list []*statement) (empty, given []*statement) {
	for _, s := range list {
		if s.kind == "return" && len(s.args) == 0 {
			empty = append(empty, s)
		} else if s.kind == "return" {
			given = append(given, s)
		}
		for _, inner := range [][]*statement{s.body, s.alt, s.success, s.cleanup} {
			e, g := returns(inner)
			empty, given = append(empty, e...), append(given, g...)
		}
	}
	return empty, given
}

// returning is for a task that gives nothing back, although its result is used.
// A Return with nothing after it says that something is missing there.
func (t *conversation) returning(c *clash, missing bool) []way {
	task := c.draft.called(c.task)
	if c.Op == "result" {
		task = c.draft.around(c.At.Pos)
	}
	if c.Op != "nothing" && c.Op != "result" || task == nil {
		return nil
	}
	empty, _ := returns(task.body)
	if len(empty) > 1 || missing != (len(empty) == 1) {
		return nil
	}
	pos := task.fn.Pos
	if missing {
		pos = empty[0].pos
	}
	f, err := t.file(&Hole{Start: pos})
	if err != nil {
		return nil
	}
	at := &Hole{Want: Value, Kind: "VALUE", Start: pos}
	return []way{{label: "make " + task.fn.Name + " give something back", do: func(string) error {
		question := t.lead(f, pos.Line) + "What should " + task.fn.Name + " give back?"
		return t.until(question, help(at, t.draft.names), func(a string) error {
			said := marker().ReplaceAllString(a, "")
			if hasPrefixWord(said, "return") {
				said = strings.TrimSpace(said[len("return"):])
			}
			code, err := t.answers().piece(said, at)
			if err != nil {
				return err
			}
			e := t.edit(f)
			if row := strings.TrimRight(f.rows[pos.Line-1], " \t\r"); missing {
				e.replace(pos.Line, pos.Line, []string{strings.TrimSuffix(row, ".") + " " + code + "."})
			} else {
				t.at(f, pos.Line).add(e, []string{"Return " + code + "."})
			}
			return t.accept(e, a)
		})
	}}}
}

// keep leaves a step the way it is. The error is the program's own then.
func (t *conversation) keep(f *source, h *Hole, c *clash) way {
	return way{label: "keep it as it is, and stop there with an error", do: func(string) error {
		t.kept[c.key], t.misses = true, 0
		t.history = append(t.history, moment{path: f.path, before: f.old, after: f.old, blocks: t.blocks, undo: func() { delete(t.kept, c.key) }})
		t.who.Say(fmt.Sprintf("I left %s as it is. The prompt stops with an error when it gets there.", t.line(f.path, h.Start.Line)))
		return nil
	}}
}

// checking is for a value that is used as a condition. What to check about it is
// missing, so only the person knows.
func (t *conversation) checking(f *source, h *Hole, c *clash) []way {
	x := c.parts
	if c.Op != "bool" || len(x) != 1 || x[0] == nil || x[0].line == nil || x[0].pos.Line != x[0].end.Line {
		return nil
	}
	place := *h
	place.Want, place.Kind, place.Start, place.End, place.Have = Condition, "CONDITION", x[0].pos, x[0].end, x[0].text()
	row := []rune(f.rows[h.Start.Line-1])
	if from, to := place.Start.Column-2, place.End.Column-1; from >= 0 && to < len(row) && row[from] == '$' && row[to] == '$' {
		place.Start.Column--
		place.End.Column++
	} else if strings.Count(string(row[:from+1]), "$")%2 > 0 {
		return nil // It is a part of a formula.
	}
	name, _ := c.label(0)
	return []way{{label: "say what to check about " + name, do: func(lead string) error {
		return t.about(f, h, lead+"What should it check?", help(&place, t.others(f, h.Start.Line, &place)), func(a string) error {
			return t.complete(f, &place, a, false)
		})
	}}}
}

// suits reports whether an operation can take a kind of value.
func (c *clash) suits(i int, k vm.Kinds) bool {
	if c.Want() != "" {
		return true // The edit is checked against the type itself.
	}
	if strings.HasPrefix(c.Op, ".") {
		return false // It needs a struct.
	}
	kinds := make([]vm.Kinds, len(c.Given))
	for j := range kinds {
		kinds[j] = vm.OfAnything
	}
	kinds[i] = k
	_, fault := vm.Outcome(c.Op, kinds...)
	return fault == nil && len(kinds) > 0
}

// works reports whether an edit mends a step, or at least a part of it, and
// leaves a program that can be read.
func (t *conversation) works(e *edit, c *clash) bool {
	if e == nil {
		return false
	}
	d, err := Read(t.path, &Options{files: map[string]string{e.path: e.text()}})
	if err != nil || d.Program == nil {
		return false
	}
	line := c.At.Pos.Line
	if e.added && e.at <= line && t.place(&Hole{Start: c.At.Pos}) == e.path {
		line += e.size
	}
	return !slices.ContainsFunc(types.Check(d.Program), func(f *types.Failure) bool {
		return f.At.Pos.File == c.At.Pos.File && f.At.Pos.Line == line && f.Op == c.Op && f.Nth == c.Nth && slices.EqualFunc(f.Given, c.Given, func(a, b types.Value) bool {
			return a.Kinds == b.Kinds && (!a.Input || a.From != nil && b.From != nil && a.From.Pos == b.From.Pos) // Another call can be wrong as well.
		})
	})
}

// mends is an edit as a way to go on, if it helps at all.
// fails reports whether a value of another type is just as wrong in that place.
func (t *conversation) fails(e *edit, c *clash, i int, k vm.Kinds) bool {
	if e == nil {
		return true
	}
	d, err := Read(t.path, &Options{files: map[string]string{e.path: e.text()}})
	return err != nil || d.Program == nil || slices.ContainsFunc(types.Check(d.Program), func(f *types.Failure) bool {
		return f.Op == c.Op && f.Nth == c.Nth && f.At.Op == c.At.Op && len(f.Given) > i && f.Given[i].Kinds == k
	})
}

func (t *conversation) mends(c *clash, e *edit, label string) []way {
	if !t.works(e, c) {
		return nil
	}
	return []way{t.edits(label, e)}
}

// rewritten puts other code in place of a constant.
func (t *conversation) rewritten(c *clash, v types.Value, code string) *edit {
	var found *expr
	c.draft.expressions(func(_ *statement, x *expr) {
		if x != nil && x.op == "const" && x.pos == v.From.Pos && x.line != nil && x.end.Line == x.pos.Line {
			found = x
		}
	})
	if found == nil {
		return nil
	}
	f, err := t.file(&Hole{Start: found.pos})
	if err != nil {
		return nil
	}
	e := t.edit(f)
	e.span(found.pos, found.end, code)
	return e
}

// asOther is for a step that another sentence is made for.
func (t *conversation) asOther(f *source, h *Hole, c *clash) []way {
	n := h.Start.Line
	row := strings.TrimSuffix(f.rows[n-1], "\r")
	if c.step == nil || c.passed() >= 0 || sentencesOn(row) != 1 || f.first(n) > 0 {
		return nil
	}
	mark := marker().FindString(strings.TrimSpace(row))
	said := strings.TrimPrefix(strings.TrimSpace(row), mark)
	label := ""
	switch {
	case c.Op == "nothing" && c.step.kind == "print" && len(c.step.args) == 1 && c.step.args[0].op == "call":
		x := c.step.args[0]
		if x.line == nil || x.pos.Line != x.end.Line {
			return nil
		}
		said, label = "Perform $"+strings.Trim(x.text(), "$")+"$.", "run it, and print nothing more"
	case c.Op == "add" && c.Given[0].Kinds == vm.OfList && hasPrefixWord(said, "add"):
		said, label = "Append"+said[len("add"):], "put it at the end of the list"
	default:
		return nil
	}
	e := t.edit(f)
	e.replace(n, n, []string{indentation(row) + mark + said})
	return t.mends(c, e, label)
}

// asNumber is for a number that was written as text.
func (t *conversation) asNumber(f *source, c *clash, i int) []way {
	value, _ := literally(c.Given[i])
	s, ok := value.(string)
	if s = strings.TrimSpace(s); !ok || !numeral().MatchString(s) || !c.suits(i, vm.OfInteger|vm.OfFloat) {
		return nil
	}
	return t.mends(c, t.rewritten(c, c.Given[i], strings.TrimPrefix(s, "+")), fmt.Sprintf("%s is the number %s", c.it(i), s))
}

// asText is for text that was written as a number.
func (t *conversation) asText(f *source, c *clash, i int) []way {
	value, _ := literally(c.Given[i])
	switch value.(type) {
	case int64, float64:
	default:
		return nil
	}
	if c.Op == "+" || !strings.HasPrefix(c.Fault.Message, "Expected String") {
		return nil // It would only trade one mistake for another.
	}
	code := quote(vm.Display(value))
	return t.mends(c, t.rewritten(c, c.Given[i], code), fmt.Sprintf("%s is the text %s", c.it(i), code))
}

// it is a value in a question about it.
func (c *clash) it(i int) string {
	if name, written := c.label(i); written && c.passed() < 0 {
		return name
	}
	return "it"
}

// converted wraps a value in a conversion where it is used.
func (t *conversation) converted(f *source, c *clash, i int, to string) *edit {
	x := c.parts[i]
	if c.passed() >= 0 || x == nil || x.line == nil || x.pos.Line != x.end.Line || x.pos.File != c.At.Pos.File {
		return nil
	}
	code := string([]rune(f.rows[x.pos.Line-1])[x.pos.Column-1 : x.end.Column-1])
	for _, form := range []string{to + "(" + code + ")", "$" + to + "(" + strings.Trim(code, "$`") + ")$"} {
		e := t.edit(f)
		e.span(x.pos, x.end, form)
		if t.works(e, c) {
			return e
		}
	}
	return nil
}

// asJoined is for text and something else that are put together.
func (t *conversation) asJoined(f *source, c *clash, i int) []way {
	if c.Op != "+" || c.Given[1-i].Kinds&^vm.OfNull != vm.OfString || c.Given[i].Kinds&vm.OfString != 0 {
		return nil
	}
	return t.mends(c, t.converted(f, c, i, "String"), "join them as text")
}

// asTyped is for text that is only known when the program runs. If it was typed
// in, it is turned into a number right away, so that every later step can use it.
func (t *conversation) asTyped(f *source, c *clash, i int) (list []way) {
	v := c.Given[i]
	if _, known := literally(v); known || v.Kinds&^vm.OfNull != vm.OfString || !c.suits(i, vm.OfInteger|vm.OfFloat) {
		return nil
	}
	if v.From != nil {
		if site, ok := v.From.Arg.(bc.CallSite); ok {
			if task := c.draft.called(site.Name); task != nil {
				if _, given := returns(task.body); !slices.ContainsFunc(given, func(s *statement) bool { return s.args[0].op != "const" }) {
					return nil // The text is known, and it is no number.
				}
			}
		}
	}
	for _, to := range [][2]string{{"Integer", "a whole number, like 3"}, {"Float", "a number with decimals, like 3.5"}} {
		var e *edit
		if typedIn(v) {
			e = t.converting(c, v, to[0])
		}
		if !t.works(e, c) {
			e = t.converted(f, c, i, to[0])
		}
		if !t.fails(e, c, i, map[string]vm.Kinds{"Integer": vm.OfInteger, "Float": vm.OfFloat}[to[0]]) {
			list = append(list, t.mends(c, e, c.it(i)+" is "+to[1])...)
		}
	}
	return list
}

// converting adds a step after a question that turns the answer into a number.
func (t *conversation) converting(c *clash, v types.Value, to string) *edit {
	var asked *statement
	c.draft.expressions(func(s *statement, x *expr) {
		if x == nil && s.kind == "let" && s.args[0].op == "ask" && s.args[0].pos == v.From.Pos {
			asked = s
		}
	})
	if asked == nil {
		return nil
	}
	f, err := open(filepath.Join(filepath.Dir(t.path), filepath.FromSlash(asked.pos.File)))
	if err != nil || sentencesOn(f.rows[asked.pos.Line-1]) != 1 {
		return nil
	}
	e := t.edit(f)
	row := f.rows[asked.pos.Line-1]
	e.insert(asked.pos.Line+1, []string{indentation(row) + marker().FindString(strings.TrimSpace(row)) + "Set `" + asked.name + "` to $" + to + "(" + asked.name + ")$."})
	return e
}
