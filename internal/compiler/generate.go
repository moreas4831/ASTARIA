package compiler

import (
	"fmt"
	"slices"

	bc "astaria/internal/bytecode"
	"astaria/internal/injection"
)

func lower(order []*unit, checking bool) {
	for _, u := range order {
		// Track declarations already reached by the module initializer even
		// when later declarations shadow the same global.
		visible := map[string]bc.Binding{}
		for _, sec := range u.sections {
			u.lowerSection(sec, visible, checking)
		}
		for _, fn := range u.mod.Tasks {
			u.lowerTask(u.tasks[fn.Name], checking)
		}
		u.lowerTypes(checking)
	}
	if checking {
		return
	}
	forbid(order)
	// Names are only of use where instructions can turn up in text.
	for _, u := range order {
		if !u.p.Names {
			for _, fn := range u.mod.Tasks {
				fn.Names = nil
			}
			for _, sec := range u.mod.Init {
				sec.Body.Names = nil
			}
		}
	}
}

// forbid applies the guardrails of whole files. Tasks hand them on to what they
// call. Loading a file runs it, so there the guardrails of the files that use it
// count as well.
func forbid(order []*unit) {
	for _, u := range slices.Backward(order) {
		u.loading |= u.guards
		for _, sec := range u.mod.Init {
			sec.Body.Guards |= u.loading
		}
		for _, fn := range u.mod.Tasks {
			fn.Guards |= u.guards
		}
		for _, r := range u.refs {
			if r.module != nil {
				r.module.loading |= u.loading
			}
		}
	}
}

func (u *unit) lowerSection(sec *section, visible map[string]bc.Binding, checking bool) {
	fn := &bc.Func{Context: sec.context, Name: "<module>", Pos: bc.Pos{File: u.mod.Path, Line: 1, Column: 1}}
	g := generator{u: u, f: fn, checking: checking, visible: visible}
	reads := u.reads
	u.reads = map[string]bool{} // What the steps use does not matter to a test.
	defer func() { u.reads = reads }()
	g.measured(&sec.size, func() {
		g.sequence(sec.stmts)
		g.emit(fn.Pos, bc.ReturnVoid, 0, nil)
	})
	if !checking {
		u.mod.Init = append(u.mod.Init, bc.Section{Context: sec.context, Body: fn})
	}
}

func (u *unit) lowerTask(t *task, checking bool) {
	fn := t.fn
	// Reserve all parameter slots before lowering defaults, which can
	// themselves require temporary slots (for example a comparison chain).
	fn.Slots = len(fn.Params)
	g := generator{u: u, f: fn, checking: checking}
	g.measured(&t.size, func() { g.task(t) })
	var constants []*statement
	if len(t.examples) > 0 && !checking {
		constants = u.prepared()
	}
	for i, xs := range t.examples {
		e := &fn.Examples[i]
		h := u.helper(fmt.Sprintf("=%s.%d", fn.Name, i), e.Pos, checking)
		e.Maker = h.f.ID
		h.scopes, h.open, h.visible = nil, nil, map[string]bc.Binding{}
		for _, s := range constants {
			h.define(s)
		}
		h.enter()
		h.example = true
		for _, x := range xs {
			h.check(Value, x)
		}
		h.emit(e.Pos, bc.TupleOf, len(xs), nil)
		h.emit(e.Pos, bc.Return, 0, nil)
	}
}

// prepared lists the constants that a test needs before its example. A test does
// not run the steps of the file, so constants that depend on them are left out.
func (u *unit) prepared() (list []*statement) {
	constants, steps := map[string]*statement{}, map[string]bool{}
	var order []*statement
	for _, sec := range u.sections {
		for _, s := range sec.stmts {
			switch {
			case sec.context && (s.kind == "let" || s.kind == "constant"):
				constants[s.name] = nil // It is there already.
			case s.kind == "let":
				steps[s.name] = true
			case s.kind == "constant":
				if old, known := constants[s.name]; !known || old != nil {
					constants[s.name] = s // The last one counts.
					order = append(order, s)
				}
			}
		}
	}
	ready := map[string]bool{}
	var add func(name string) bool
	add = func(name string) bool {
		s, known := constants[name]
		if ok, seen := ready[name]; seen || !known || s == nil {
			return ok || known && s == nil
		}
		ready[name] = false // A constant that needs itself is never ready.
		if steps[name] {
			return false
		}
		for other := range s.reads {
			if !add(other) {
				return false
			}
		}
		ready[name] = true
		return true
	}
	for name := range u.reads {
		add(name)
	}
	return slices.DeleteFunc(order, func(s *statement) bool { return !ready[s.name] || constants[s.name] != s })
}

func (g *generator) task(t *task) {
	fn := t.fn
	g.enter()
	for i, n := range fn.Params {
		if def := t.defaults[i]; def != nil {
			g.paramDefault = true
			g.defaultArg(i, def)
			g.paramDefault = false
		}
		g.declare(n, bc.Binding{Slot: i})
	}
	for _, x := range t.kept {
		b, ok := g.find(x.name)
		if !ok {
			g.u.book.add(Meaning, x.pos, wordEnd(x.pos, x.name), x.name, problem(x.pos, noKept, x.name)).Kind = "KEPT"
		}
		if !g.checking {
			fn.Keeps = append(fn.Keeps, bc.Binding{Global: b.Global, Slot: b.Slot})
			g.u.p.Names = true
		}
	}
	if len(t.post) > 0 {
		g.emit(fn.Pos, bc.Snapshot, 0, nil)
	}
	for _, x := range t.pre {
		g.check(Condition, x)
		g.emit(x.pos, bc.CheckPre, 0, nil)
	}
	g.block(t.body)
	g.emit(fn.Pos, bc.ReturnVoid, 0, nil)
	if len(t.post) > 0 {
		fn.Post = len(fn.Code)
		g.post = true
		for _, x := range t.post {
			g.check(Condition, x)
			g.emit(x.pos, bc.CheckPost, 0, nil)
		}
		g.emit(fn.Pos, bc.Finish, 0, nil)
	}
}

type generator struct {
	visible                     map[string]bc.Binding
	checking                    bool
	size                        int // instructions passed while checking
	post, paramDefault, example bool
	loops                       []*loop
	cleanup                     []int
	caught                      []int
	u                           *unit
	f                           *bc.Func
	scopes                      []map[string]bc.Binding
	open                        []int // the first of f.Names in each scope
}

func (g *generator) enter() {
	g.scopes = append(g.scopes, map[string]bc.Binding{})
	g.open = append(g.open, len(g.f.Names))
}
func (g *generator) leave() {
	n := len(g.scopes) - 1
	g.close(g.open[n])
	g.scopes, g.open = g.scopes[:n], g.open[:n]
}

// close ends the names from a number on that are still in use.
func (g *generator) close(first int) {
	for i := first; i < len(g.f.Names); i++ {
		if n := &g.f.Names[i]; n.End == 0 {
			n.End = len(g.f.Code)
		}
	}
}
func (g *generator) slot() int { i := g.f.Slots; g.f.Slots++; return i }
func (g *generator) local(name, typ string, constant bool) bc.Binding {
	b := bc.Binding{Slot: g.slot(), Type: typ, Constant: constant}
	g.declare(name, b)
	return b
}

// declare makes a name known from here to the end of the scope.
func (g *generator) declare(name string, b bc.Binding) {
	if name == "" {
		return // "Repeat" counts, but nothing can use the number.
	}
	g.scopes[len(g.scopes)-1][name] = b
	if !g.checking {
		g.f.Names = append(g.f.Names, bc.Local{Name: name, Start: len(g.f.Code), Slot: b.Slot, Constant: b.Constant})
	}
}
func (g *generator) find(name string) (bc.Binding, bool) {
	for i := len(g.scopes) - 1; i >= 0; i-- {
		if b, ok := g.scopes[i][name]; ok {
			return b, true
		}
	}
	if b, ok := g.visible[name]; ok {
		if g.checking {
			g.u.reads[name] = true
		}
		return b, true
	}
	b, ok := g.u.globals[name]
	if ok && g.checking {
		g.u.reads[name] = true
	}
	return b, ok
}
func (g *generator) resolve(name string, p bc.Pos) bc.Binding {
	if b, ok := g.find(name); ok {
		return b
	}
	if what := g.u.sort(name); what != "" {
		g.u.book.add(Meaning, p, wordEnd(p, name), name, problem(p, noValue, name, what)).Kind = "KEPT"
	} else {
		g.u.book.add(Meaning, p, wordEnd(p, name), name, problem(p, "undefined name %q", name)).value = true
	}
	return bc.Binding{}
}
func (g *generator) emit(p bc.Pos, op bc.Op, n int, arg any) int {
	if g.checking {
		g.size++
		return -1
	}
	switch a := arg.(type) {
	case string:
		g.u.p.Names = g.u.p.Names || op == bc.Const && injection.In(a)
	case bc.CallSite:
		g.u.p.Names = g.u.p.Names || a.Task == "" && (a.Name == "readLine" || a.Name == "files.readText")
	}
	idx := len(g.f.Code)
	g.f.Code = append(g.f.Code, bc.Instr{Op: op, N: n, Arg: arg, Pos: p})
	return idx
}
func (g *generator) patch(i int) {
	if !g.checking {
		g.f.Code[i].N = len(g.f.Code)
	}
}
func (g *generator) requireTime(p bc.Pos) {
	for _, r := range g.u.refs {
		if r.path == "time" {
			return
		}
	}
	fail(p, noTime)
}

// measured counts the instructions while checking, so that the same walk can
// put them in their place later without moving them.
func (g *generator) measured(size *int, walk func()) {
	if !g.checking {
		g.f.Code = make([]bc.Instr, 0, *size)
	}
	walk()
	g.close(0)
	if g.checking {
		*size = g.size
	}
}

func (g *generator) expression(x *expr) {
	if g.example {
		exampleData(x)
	}
	p := x.pos
	switch x.op {
	case "const":
		g.emit(p, bc.Const, 0, x.val)
	case "name":
		g.variable(x)
	case "field":
		g.field(x)
	case "call", "construct":
		g.call(x, bc.CallValue)
	case "spawn":
		g.call(x, bc.Spawn)
	case "group":
		for _, job := range x.args {
			g.call(job, bc.Spawn)
		}
		g.emit(p, bc.CallValue, len(x.args), bc.CallSite{Name: "waitForResults"})
	case "task":
		t := g.u.tasks[x.name]
		_, shadowed := g.find(x.name)
		if t == nil || g.paramDefault || shadowed {
			g.u.book.missing("TASK", p, "unknown task %s", x.name)
		}
		g.emit(p, bc.Const, 0, bc.Task(t.fn.ID))
	case "isType":
		g.expression(x.args[0])
		g.emit(p, bc.Const, 0, g.u.typeID(x.args[1].val.(string), p))
		g.emit(p, bc.Binary, 0, "isType")
	case "length", "type", "clock":
		if g.paramDefault {
			fail(p, "cannot call a function in a default argument")
		}
		if x.op == "clock" {
			g.requireTime(p)
			g.emit(p, bc.CallValue, 0, bc.CallSite{Name: "time.now"})
		} else {
			g.expression(x.args[0])
			g.emit(p, bc.CallValue, 1, bc.CallSite{Name: x.op})
		}
	case "ask":
		g.expression(x.args[0])
		g.emit(p, bc.Print, 1, bc.PrintSpec{NoLF: true, Ask: true})
		g.emit(p, bc.CallValue, 0, bc.CallSite{Name: "readLine"})
	case "and", "or":
		g.shortCircuit(x)
	case "between":
		g.between(x)
	case "chain":
		g.chain(x)
	default:
		g.operation(x)
	}
}

// exampleData refuses what has to be calculated.
func exampleData(x *expr) {
	switch x.op {
	case "const", "list", "tuple", "dict", "field", "call", "overflow":
	case "neg", "pos":
		if x.args[0].op == "overflow" {
			break
		}
		switch x.args[0].val.(type) {
		case int64, float64:
		default:
			fail(x.pos, "expected signed numeric literal")
		}
	default:
		fail(x.pos, "expected literal example data")
	}
}

func (g *generator) variable(x *expr) {
	if g.post && !x.quoted && x.name == "result" {
		g.emit(x.pos, bc.Result, 0, nil)
		return
	}
	b := g.resolve(x.name, x.pos)
	if g.paramDefault && b.Global != "" {
		fail(x.pos, "default arguments cannot access globals")
	}
	g.emit(x.pos, bc.Load, 0, b)
}

// field reads a.b, where a can also be an enum, a module or the original inputs.
func (g *generator) field(x *expr) {
	if g.enum(x) {
		return
	}
	if g.example {
		fail(x.pos, "expected an enum item")
	}
	if root := x.args[0]; root.op == "name" {
		if g.post && !root.quoted && root.name == "original" {
			i := slices.Index(g.f.Params, x.name)
			if i < 0 {
				g.u.book.missing("", x.pos, "unknown original argument %s", x.name)
			}
			g.emit(x.pos, bc.Original, i, nil)
			return
		}
		if r := g.module(root.name); r != nil && r.module != nil {
			if g.paramDefault {
				fail(x.pos, "default arguments cannot access modules")
			}
			b, ok := r.module.globals[x.name]
			if !ok {
				g.u.book.missing("", x.pos, "unknown module variable %q", x.name)
			}
			g.emit(x.pos, bc.Load, 0, b)
			return
		}
	}
	g.expression(x.args[0])
	g.emit(x.pos, bc.FieldOf, 0, x.name)
}

func (g *generator) shortCircuit(x *expr) {
	p := x.pos
	g.expression(x.args[0])
	if x.op == "or" {
		g.emit(p, bc.Unary, 0, "not")
	}
	jump := g.emit(p, bc.JumpFalse, 0, nil)
	g.expression(x.args[1])
	g.emit(p, bc.CheckBool, 0, nil)
	g.otherwise(p, x.op == "or", jump)
}

// otherwise ends a condition. The jumps lead to a fixed answer.
func (g *generator) otherwise(p bc.Pos, answer bool, jumps ...int) {
	end := g.emit(p, bc.Jump, 0, nil)
	for _, i := range jumps {
		g.patch(i)
	}
	g.emit(p, bc.Const, 0, answer)
	g.patch(end)
}

func (g *generator) between(x *expr) {
	// The subject precedes the lower bound in the source.
	p, op := x.pos, x.val.(string)
	subject := bc.Binding{Slot: g.slot()}
	g.expression(x.args[0])
	g.emit(p, bc.Bind, 0, subject)
	g.expression(x.args[1])
	g.emit(p, bc.Load, 0, subject)
	g.emit(p, bc.Binary, 0, op)
	skip := g.emit(p, bc.JumpFalse, 0, nil)
	g.emit(p, bc.Load, 0, subject)
	g.expression(x.args[2])
	g.emit(p, bc.Binary, 0, op)
	g.otherwise(p, false, skip)
}

// chain compares a < b < c and reads each value once.
func (g *generator) chain(x *expr) {
	p, ops := x.pos, x.val.([]string)
	var stops []int
	shared := bc.Binding{Slot: g.slot()}
	g.expression(x.args[0])
	for i, op := range ops {
		last := i+1 == len(ops)
		g.expression(x.args[i+1])
		if !last {
			g.emit(p, bc.Bind, 0, shared)
			g.emit(p, bc.Load, 0, shared)
		}
		g.emit(p, bc.Binary, 0, op)
		if !last {
			stops = append(stops, g.emit(p, bc.JumpFalse, 0, nil))
			g.emit(p, bc.Load, 0, shared)
		}
	}
	g.otherwise(p, false, stops...)
}

// operation reads the values first and then does one thing with all of them.
func (g *generator) operation(x *expr) {
	for _, v := range x.args {
		g.expression(v)
	}
	switch x.op {
	case "tuple":
		g.emit(x.pos, bc.TupleOf, len(x.args), nil)
	case "list":
		g.emit(x.pos, bc.ListOf, len(x.args), nil)
	case "dict":
		g.emit(x.pos, bc.MapOf, len(x.args)/2, nil)
	case "index":
		g.emit(x.pos, bc.Index, 0, nil)
	case "slice":
		g.emit(x.pos, bc.Slice, 0, nil)
	default:
		op := bc.Binary
		if len(x.args) == 1 {
			op = bc.Unary
		}
		g.emit(x.pos, op, 0, x.op)
	}
}

// check walks one expression that is not part of a statement.
func (g *generator) check(want Want, x *expr) {
	if !g.checking {
		g.expression(x)
		return
	}
	defer func() {
		if e := caught(recover()); e != nil {
			g.u.book.expression(want, x, e)
		}
	}()
	g.expression(x)
}

// step walks one statement. While checking, a statement that does not work out
// becomes a hole and the walk goes on as if it had declared its name.
func (g *generator) step(s *statement, last bool) {
	if !g.checking {
		g.statement(s, last)
		return
	}
	saved := *g
	defer func() {
		e := caught(recover())
		if e == nil {
			return
		}
		*g = saved
		g.u.book.line(*s.line, len(g.u.book.holes), e)
		if s.kind == "let" || s.kind == "constant" {
			if len(g.scopes) > 0 {
				g.local(s.name, "", s.kind == "constant")
			} else {
				g.visible[s.name] = g.u.globals[s.name]
			}
		}
	}()
	g.statement(s, last)
}

func (g *generator) block(body []*statement) { g.enter(); g.sequence(body); g.leave() }
func (g *generator) sequence(body []*statement) {
	last := len(body) - 1
	for last >= 0 && (body[last].kind != "injection" || !g.obeys(body, last)) {
		last--
	}
	for i, s := range body {
		g.step(s, i == last)
	}
}

// obeys reports whether the names in a block of instructions will exist there.
func (g *generator) obeys(body []*statement, n int) bool {
	return injection.Find(body[n].name)[0].Known(func(name string) bool {
		if b, ok := g.find(name); ok {
			_, made := g.visible[name] // The steps of a file make its globals one by one.
			if g.visible == nil || b.Global == "" || made {
				return true
			}
		}
		return slices.ContainsFunc(body[:n], func(s *statement) bool {
			return (s.kind == "let" || s.kind == "constant") && s.name == name
		})
	})
}
func (g *generator) statement(s *statement, last bool) {
	p := s.pos
	if len(g.cleanup) > 0 && (s.kind == "return" || s.kind == "halt") {
		fail(p, "cannot exit a cleanup")
	}
	switch s.kind {
	case "injection":
		if last {
			g.emit(p, bc.Const, 0, s.name)
			g.emit(p, bc.Bind, 0, bc.Binding{Slot: g.slot()})
		}
	case "let", "constant":
		g.define(s)
	case "set", "append", "remove", "add", "subtract", "sort", "sortDescending":
		g.assignment(s)
	case "print":
		g.values(s.args)
		g.emit(p, bc.Print, len(s.args), s.spec)
	case "perform":
		g.call(s.args[0], bc.CallDiscard)
	case "if":
		g.choose(s)
	case "while":
		g.while(s)
	case "for", "repeat":
		g.each(s)
	case "match":
		g.match(s)
	case "break", "continue":
		g.leaveLoop(s)
	case "return":
		if g.f.Name == "<module>" {
			fail(p, noTask)
		}
		if len(s.args) == 0 {
			g.emit(p, bc.ReturnVoid, 0, nil)
		} else {
			g.expression(s.args[0])
			g.emit(p, bc.Return, 0, nil)
		}
	case "halt":
		g.expression(s.args[0])
		g.emit(p, bc.Halt, 0, nil)
	case "try", "with":
		g.attempt(s)
	case "raise":
		g.raise(s)
	case "reraise":
		if len(g.caught) == 0 {
			fail(p, "Reraise outside a handler")
		}
		g.emit(p, bc.Reraise, g.caught[len(g.caught)-1], nil)
	case "sleep":
		g.requireTime(p)
		g.expression(s.args[0])
		g.emit(p, bc.CallDiscard, 1, bc.CallSite{Name: "time.sleep"})
	case "wait":
		g.values(s.args)
		g.emit(p, bc.Wait, len(s.args), s.other == "any")
	case "cancel":
		g.emit(p, bc.Load, 0, g.resolve(s.name, p))
		g.emit(p, bc.Cancel, 0, nil)
	default:
		fail(p, "unsupported instruction %q", s.kind)
	}
}

func (g *generator) values(xs []*expr) {
	for _, x := range xs {
		g.expression(x)
	}
}

func (g *generator) define(s *statement) {
	typ, constant := g.u.typeID(s.other, s.pos), s.kind == "constant"
	if constant && g.checking && len(g.scopes) == 0 {
		all := g.u.reads
		g.u.reads = map[string]bool{}
		defer func() { s.reads, g.u.reads = g.u.reads, all }()
	}
	g.expression(s.args[0])
	var b bc.Binding
	if len(g.scopes) == 0 {
		b = g.u.globals[s.name]
		b.Type, b.Constant = typ, constant
		g.visible[s.name] = b
	} else {
		b = g.local(s.name, typ, constant)
	}
	g.emit(s.pos, bc.Bind, 0, b)
}

func (g *generator) choose(s *statement) {
	g.expression(s.args[0])
	skip := g.emit(s.pos, bc.JumpFalse, 0, nil)
	g.block(s.body)
	if len(s.alt) == 0 {
		g.patch(skip)
		return
	}
	end := g.emit(s.pos, bc.Jump, 0, nil)
	g.patch(skip)
	g.block(s.alt)
	g.patch(end)
}

func (g *generator) while(s *statement) {
	start := len(g.f.Code)
	g.expression(s.args[0])
	skip := g.emit(s.pos, bc.JumpFalse, 0, nil)
	g.loop(start, s.body)
	g.emit(s.pos, bc.Jump, start, nil)
	g.patch(skip)
}

func (g *generator) each(s *statement) {
	g.values(s.args)
	g.enter()
	it := bc.IterSpec{Slot: g.slot(), Key: g.local(s.name, "", false).Slot, Value: -1}
	if s.other != "" {
		it.Value = g.local(s.other, "", false).Slot
	}
	if s.kind == "repeat" {
		g.emit(s.pos, bc.Repeat, 1, it)
	} else {
		g.emit(s.pos, bc.Iter, len(s.args), it)
	}
	next := g.emit(s.pos, bc.Next, 0, it)
	g.loop(next, s.body)
	g.emit(s.pos, bc.Jump, next, nil)
	g.patch(next)
	g.leave()
}

func (g *generator) leaveLoop(s *statement) {
	if len(g.loops) == 0 || len(g.cleanup) > 0 && len(g.loops) <= g.cleanup[len(g.cleanup)-1] {
		fail(s.pos, "invalid loop control")
	}
	l := g.loops[len(g.loops)-1]
	if s.kind == "break" {
		l.stops = append(l.stops, g.emit(s.pos, bc.Leave, 0, nil))
	} else {
		g.emit(s.pos, bc.Leave, l.start, nil)
	}
}

func (g *generator) raise(s *statement) {
	kind := g.u.errorID(s.name, s.pos)
	if owner, n := g.u.owner(s.name); len(s.args) > 0 {
		g.expression(s.args[0])
	} else if owner.messages[n] != nil {
		g.emit(s.pos, bc.CallValue, 0, bc.CallSite{Name: n, Task: owner.prefix + "!" + n})
	} else {
		msg := s.name
		if d, ok := g.u.p.Errors[kind]; ok {
			msg = d.Message
		}
		g.emit(s.pos, bc.Const, 0, msg)
	}
	g.emit(s.pos, bc.Raise, 0, kind)
}
