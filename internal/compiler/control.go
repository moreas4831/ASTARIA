package compiler

import (
	bc "astaria/internal/bytecode"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func (g *generator) module(name string) *ref {
	if _, bound := g.find(name); bound {
		return nil
	}
	return g.u.imports[name]
}
func (g *generator) enum(x *expr) bool {
	root := x.args[0]
	u := g.u
	if root.op == "field" && root.args[0].op == "name" {
		r := g.module(root.args[0].name)
		if r == nil || r.module == nil {
			return false
		}
		u = r.module
	} else if _, shadow := g.find(root.name); root.op != "name" || shadow {
		return false
	}
	d := u.types[root.name]
	if d == nil || d.items == nil {
		return false
	}
	v, ok := d.items[x.name]
	if !ok {
		g.u.book.missing("MEMBER", x.pos, "unknown enum item %s", x.name)
	}
	if g.paramDefault {
		fail(x.pos, "a default argument may only refer to earlier inputs")
	}
	g.emit(x.pos, bc.Const, 0, bc.Enum{Type: u.prefix + root.name, Name: x.name, Value: v})
	return true
}

func (g *generator) call(x *expr, op bc.Op) {
	if g.paramDefault {
		fail(x.pos, "cannot call a function in a default argument")
	}
	u, n := g.u.owner(x.name)
	root, _, _ := strings.Cut(x.name, ".")
	_, shadow := g.find(root)
	if u.types[n] != nil && (!shadow || x.op == "construct") {
		g.construct(x, u, n, op)
		return
	}
	if _, known := bc.Builtins[x.name]; (x.op == "construct" || len(x.keys) > 0) && !known && u.tasks[n] == nil && !shadow {
		g.u.book.missing("STRUCT", x.pos, "unknown struct %s", x.name)
	}
	if g.example || x.op == "construct" || len(x.keys) > 0 {
		fail(x.pos, "expected a struct constructor")
	}
	site, bound := g.site(x)
	count := len(x.args)
	if x.name == "" || bound && x.target != nil {
		site.Indirect = true
		count++
		g.expression(x.target)
	} else {
		arity, known := bc.Builtins[site.Name]
		if t := u.tasks[n]; t != nil {
			site.Task = t.fn.ID
			arity = bc.Arity{Min: t.fn.Required, Max: len(t.fn.Params)}
			if t.fn.Variadic {
				arity.Max = 65535
			}
		} else if !known || u != g.u {
			g.u.book.missing("TASK", x.pos, "unknown or unsupported function %q", x.name)
		}
		countInputs(x, site, arity)
	}
	stream := bc.StreamOp(site.Name) && site.Task == "" && !site.Indirect
	for i, v := range x.args {
		spread := len(site.Spread) > 0 && site.Spread[i]
		if i == 0 && stream {
			if spread {
				fail(x.pos, "stream operations require a local storage location")
			}
			g.path(v, "stream")
			continue
		}
		g.expression(v)
		if spread {
			g.emit(v.pos, bc.Unary, 0, "spread")
		}
	}
	g.emit(x.pos, op, count, site)
}

// site says what a call leads to, and whether that is a value with a name.
func (g *generator) site(x *expr) (site bc.CallSite, bound bool) {
	site.Name = x.name
	if slices.Contains(x.spread, true) {
		site.Spread = x.spread
	}
	_, bound = g.find(x.name)
	root, item, ok := strings.Cut(x.name, ".")
	if !ok {
		return site, bound
	}
	r := g.module(root)
	if r == nil {
		if _, ok := g.find(root); !ok {
			g.u.book.missing("", x.pos, noModule, root)
		}
		return site, true
	}
	if r.module == nil {
		site.Name = r.path + "." + item
	} else if _, ok := r.module.globals[item]; ok {
		bound = true
	}
	return site, bound
}

// countInputs checks the number of inputs. A literal spread has a known width. A
// dynamic one contributes at least zero, so excess fixed inputs still fail here.
func countInputs(x *expr, site bc.CallSite, arity bc.Arity) {
	width, dynamic := 0, false
	for i, v := range x.args {
		if len(site.Spread) == 0 || !site.Spread[i] {
			width++
		} else if v.op == "list" || v.op == "tuple" {
			width += len(v.args)
		} else {
			dynamic = true
		}
	}
	if !dynamic && width < arity.Min || width > arity.Max {
		fail(x.pos, "wrong argument count for %s: got %d, takes %s", x.name, width, takes(arity.Min, arity.Max))
	}
}

// takes says how many inputs there can be.
func takes(least, most int) string {
	switch {
	case most == 0:
		return "none"
	case least == most:
		return strconv.Itoa(least)
	case most > 1000: // It takes any number of them.
		return fmt.Sprintf("at least %d", least)
	case most == least+1:
		return fmt.Sprintf("%d or %d", least, most)
	}
	return fmt.Sprintf("%d to %d", least, most)
}

func (g *generator) path(x *expr, mode string) {
	var steps []*expr
	root := x
	for root.op == "index" || root.op == "field" {
		if root.op == "field" && root.args[0].op == "name" && g.module(root.args[0].name) != nil {
			break
		}
		steps = append(steps, root)
		root = root.args[0]
	}
	var b bc.Binding
	if root.op == "name" {
		b = g.resolve(root.name, x.pos)
	} else if root.op == "field" {
		u := g.u.imports[root.args[0].name].module
		if u == nil {
			fail(x.pos, "invalid module variable")
		}
		var ok bool
		b, ok = u.globals[root.name]
		if !ok {
			g.u.book.missing("", x.pos, "unknown module variable %s", root.name)
		}
	} else {
		fail(x.pos, "invalid assignment target")
	}
	if len(steps) == 0 && (mode == "set" || mode == "add" || mode == "subtract") {
		if b.Constant {
			fail(x.pos, "cannot reassign a constant")
		}
		g.emit(x.pos, bc.CheckConstant, 0, b)
	}
	if mode == "remove" && (len(steps) == 0 || steps[0].op != "index") {
		fail(x.pos, "Remove requires an indexed item")
	}
	if len(steps) > 0 && steps[len(steps)-1].op == "index" && (strings.TrimSuffix(b.Type, "?") == "Tuple" || strings.TrimSuffix(b.Type, "?") == "String") {
		fail(x.pos, "immutable target")
	}
	// Check each prefix before evaluating the next index. Keep the
	// normalized path on the stack until all targets can be committed.
	if len(steps) == 0 {
		g.emit(x.pos, bc.Prepare, 0, bc.Path{Root: b, Mode: mode})
		return
	}
	g.emit(x.pos, bc.Prepare, 0, bc.Path{Root: b, Mode: "prefix"})
	for i := len(steps) - 1; i >= 0; i-- {
		v := steps[i]
		path := bc.Path{Root: b, Mode: "prefix", Keys: []string{v.name}, Continue: true}
		if i == 0 {
			path.Mode = mode
		}
		count := 1
		if v.op == "index" {
			g.expression(v.args[1])
			count++
		}
		g.emit(v.pos, bc.Prepare, count, path)
	}
}

func (g *generator) assignment(s *statement) {
	for _, t := range s.targets {
		g.path(t, s.kind)
	}
	g.expression(s.args[0])
	g.emit(s.pos, bc.Commit, len(s.targets), nil)
}

type loop struct {
	start int
	stops []int
}

func (g *generator) loop(pc int, body []*statement) {
	l := &loop{start: pc}
	g.loops = append(g.loops, l)
	g.block(body)
	g.loops = g.loops[:len(g.loops)-1]
	if !g.checking {
		for _, i := range l.stops {
			g.f.Code[i].N = len(g.f.Code) + 1
		}
	}
}
func (g *generator) match(s *statement) {
	b := bc.Binding{Slot: g.slot()}
	g.expression(s.args[0])
	g.emit(s.pos, bc.Bind, 0, b)
	var ends []int
	for _, a := range s.alt {
		if len(a.args) == 0 {
			g.block(a.body)
			break
		}
		g.emit(a.pos, bc.Load, 0, b)
		g.expression(a.args[0])
		g.emit(a.pos, bc.Binary, 0, "==")
		skip := g.emit(a.pos, bc.JumpFalse, 0, nil)
		g.block(a.body)
		ends = append(ends, g.emit(a.pos, bc.Jump, 0, nil))
		g.patch(skip)
	}
	for _, i := range ends {
		g.patch(i)
	}
}

func (g *generator) attempt(s *statement) {
	var stream bc.Binding
	if s.kind == "with" {
		g.expression(s.args[0])
		g.enter()
		stream = g.local(s.name, "Stream", false)
		g.emit(s.pos, bc.Bind, 0, stream)
	}
	start := len(g.f.Code)
	g.enter()
	g.sequence(s.body)
	end := len(g.f.Code)
	g.block(s.success)
	g.leave()
	jumps := []int{g.emit(s.pos, bc.Leave, 0, nil)}
	var previous []string
	for _, a := range s.alt {
		g.enter()
		slot := g.slot()
		if a.other != "" {
			g.declare(a.other, bc.Binding{Slot: slot, Constant: true})
		}
		target := len(g.f.Code)
		g.caught = append(g.caught, slot)
		g.sequence(a.body)
		g.caught = g.caught[:len(g.caught)-1]
		g.leave()
		jumps = append(jumps, g.emit(a.pos, bc.Leave, 0, nil))
		for _, name := range a.kinds {
			k := g.u.errorID(name, a.pos)
			for _, old := range previous {
				if g.u.p.Matches(k, old) {
					fail(a.pos, "unreachable handler for %s", name)
				}
			}
			previous = append(previous, k)
			if !g.checking {
				g.f.Handlers = append(g.f.Handlers, bc.Handler{Start: start, End: end, Target: target, Limit: len(g.f.Code), Kind: k, Slot: slot})
			}
		}
	}
	if s.kind == "with" || len(s.cleanup) > 0 {
		target := len(g.f.Code)
		if s.kind == "with" {
			g.emit(s.pos, bc.Close, stream.Slot, nil)
			g.leave()
		} else {
			g.cleanup = append(g.cleanup, len(g.loops))
			g.block(s.cleanup)
			g.cleanup = g.cleanup[:len(g.cleanup)-1]
		}
		g.emit(s.pos, bc.EndCleanup, 0, nil)
		if !g.checking {
			g.f.Cleanups = append(g.f.Cleanups, bc.Cleanup{Start: start, Target: target, End: len(g.f.Code)})
		}
	}
	for _, j := range jumps {
		g.patch(j)
	}
}
