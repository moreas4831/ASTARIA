package vm

import (
	bc "astaria/internal/bytecode"
	"slices"
)

func octet(v any) byte {
	n := integer(v)
	if n < 0 || n > 255 {
		fault("ValueError", "Expected a byte between 0 and 255.")
	}
	return byte(n)
}
func slice(x, a, b any) any {
	n := length(x)
	bound := func(v any, def int64) int64 {
		if _, ok := v.(bc.Omitted); ok {
			return def
		}
		i := integer(v)
		if i < 0 {
			i += n
		}
		return min(n, max(0, i))
	}
	start := bound(a, 0)
	end := max(start, bound(b, n))
	switch v := x.(type) {
	case bc.List:
		return v[start:end]
	case bc.Tuple:
		return v[start:end]
	case string:
		return string([]rune(v)[start:end])
	case Bytes:
		return v[start:end]
	}
	fault("TypeError", "Cannot slice %s.", typeOf(x))
	return nil
}

func field(x any, k string) any {
	switch v := x.(type) {
	case record:
		if i := find(v.fields, k); i >= 0 {
			return v.fields[i].Value
		}
	case bc.Enum:
		if k == "value" {
			if v.Value == nil {
				fault("ValueError", "%s has no raw value.", Display(v))
			}
			return v.Value
		}
	case *Fault:
		switch k {
		case "type":
			return short(v.Kind)
		case "message":
			return v.Message
		case "context":
			if v.Context == nil {
				return nil
			}
			return v.Context
		case "task":
			return v.Tasks[0]
		case "trace":
			v.traceOnce.Do(func() {
				for i := len(v.Trace) - 1; i >= 0; i-- {
					p := v.Trace[i]
					v.frames = append(v.frames, record{"StackFrame", bc.Dict{{Key: "task", Value: v.Tasks[i]}, {Key: "file", Value: p.File}, {Key: "line", Value: int64(p.Line)}, {Key: "column", Value: int64(p.Column)}}})
				}
			})
			return v.frames
		case "file":
			return v.Trace[0].File
		case "line":
			return int64(v.Trace[0].Line)
		case "column":
			return int64(v.Trace[0].Column)
		}
	}
	fault("TypeError", "Cannot access field %s on %s.", k, short(typeOf(x)))
	return nil
}

func (m *Machine) structure(f *frame, id string, args []any) record {
	def := m.prog.Types[id]
	r := record{typ: id}
	for i, v := range args {
		k := def.Fields[i]
		r.fields = append(r.fields, bc.Pair{Key: k.Name, Value: checkType(v, k.Type)})
	}
	m.invariant(f, r)
	return r
}
func (m *Machine) invariant(f *frame, r record) {
	def := m.prog.Types[r.typ]
	if def.Invariant == "" {
		return
	}
	args := make([]any, len(r.fields))
	for i, p := range r.fields {
		args[i] = p.Value
	}
	sub := m.child()
	sub.globals = m.globals
	sub.depth = m.activeCalls()
	sub.caller = m
	sub.unwinding = m.unwinding || m.inCleanup()
	sub.inherited = f.limits
	sub.locked = m.locked
	if _, e := sub.invoke(m.prog.Functions[def.Invariant], args); e != nil {
		panic(e)
	}
	if sub.cancelled {
		panic(interrupt{})
	}
	if sub.exited {
		m.exited = true
		m.Code = sub.Code
		panic(interrupt{})
	}
}

type step struct {
	field string
	key   any
}

func (s step) read(x any) any {
	if s.field != "" {
		return field(x, s.field)
	}
	return index(x, s.key)
}

type location struct {
	current any
	root    *slot
	steps   []step
	mode    string
	steady  bool // the root cannot change before the path is complete
}

func (l location) value() any {
	v := l.root.v
	for _, s := range l.steps {
		v = s.read(v)
	}
	return v
}
func (m *Machine) prepare(f *frame, p bc.Path, keys []any) location {
	var l location
	if p.Continue {
		prev, ok := keys[0].(location)
		if !ok || prev.mode != "prefix" {
			fault("TypeError", "Invalid target path.")
		}
		l, keys = prev, keys[1:]
	} else {
		f.mayChange(p.Root)
		l.root = m.lookup(f, p.Root)
		if p.Mode != "prefix" || m.steady(f, f.fn.Code[f.ip:]) {
			l.steady = true
			l.current = l.root.v
		} else {
			l.current = l.root.publish()
		}
	}
	l.mode = p.Mode
	x := l.current
	for i, k := range p.Keys {
		s := step{field: k}
		if k != "" {
			if _, ok := m.prog.Types[typeOf(x)]; !ok {
				fault("TypeError", "Cannot modify field %s.", k)
			}
			x = field(x, k)
		} else {
			s.key, keys = keys[0], keys[1:]
			switch v := x.(type) {
			case bc.List:
				s.key = int64(offset(s.key, len(v)))
			case Bytes:
				s.key = int64(offset(s.key, len(v)))
			case bc.Dict:
				checkKey(s.key)
			default:
				fault("TypeError", "Cannot modify an item in %s.", typeOf(v))
			}
			if i < len(p.Keys)-1 || p.Mode != "set" {
				if l.steady && len(l.steps) == 0 {
					x = l.root
				}
				x = index(x, s.key)
			}
		}
		l.steps = append(l.steps, s)
	}
	l.current = x
	if p.Mode == "append" {
		switch x.(type) {
		case bc.List, Bytes:
		default:
			fault("TypeError", "Append requires List or Bytes.")
		}
	}
	return l
}
func overlaps(a, b location) bool {
	if a.root != b.root {
		return false
	}
	for i := 0; i < min(len(a.steps), len(b.steps)); i++ {
		x, y := a.steps[i], b.steps[i]
		if x.field != y.field || !equal(x.key, y.key) {
			return false
		}
	}
	return true
}
func (m *Machine) update(l location, x, v any) any {
	if len(l.steps) == 0 {
		if l.mode == "append" {
			switch a := x.(type) {
			case bc.List:
				return append(slices.Clone(a), v)
			case Bytes:
				return append(slices.Clone(a), octet(v))
			}
			fault("TypeError", "Cannot append to %s.", typeOf(x))
		}
		return changed(l.mode, x, v)
	}
	s := l.steps[0]
	l.steps = l.steps[1:]
	if len(l.steps) == 0 && l.mode == "remove" {
		switch a := x.(type) {
		case bc.List:
			i := offset(s.key, len(a))
			return slices.Delete(slices.Clone(a), i, i+1)
		case Bytes:
			i := offset(s.key, len(a))
			return slices.Delete(slices.Clone(a), i, i+1)
		case bc.Dict:
			i := find(a, s.key)
			if i < 0 {
				fault("KeyError", "Missing key.")
			}
			return slices.Delete(slices.Clone(a), i, i+1)
		}
	}
	if len(l.steps) > 0 || l.mode != "set" && l.mode != "remove" {
		v = m.update(l, s.read(x), v)
	}
	if s.field != "" {
		a, ok := x.(record)
		if !ok {
			fault("TypeError", "Expected struct.")
		}
		i := find(a.fields, s.field)
		if i < 0 {
			fault("TypeError", "Missing field %s.", s.field)
		}
		// The right-hand side can replace the root after path preparation.
		// Built-in records such as TaskResult have no writable fields.
		def, ok := m.prog.Types[a.typ]
		if !ok || i >= len(def.Fields) || def.Fields[i].Name != s.field {
			fault("TypeError", "Cannot modify field %s.", s.field)
		}
		a.fields = slices.Clone(a.fields)
		a.fields[i].Value = checkType(v, def.Fields[i].Type)
		return a
	}
	return replace(x, s.key, v)
}

// changed applies a command that computes the new value from the current one.
func changed(mode string, x, v any) any {
	switch mode {
	case "add", "subtract":
		command, op := "Add", "+"
		if mode == "subtract" {
			command, op = "Subtract", "-"
		}
		if _, ok := x.(bc.List); ok && mode == "add" {
			fault("TypeError", "Add works with numbers. Use Append to put an item in a list.")
		}
		for _, n := range []any{x, v} {
			if !isNumber(n) {
				fault("TypeError", "%s works with numbers, got %s.", command, short(typeOf(n)))
			}
		}
		return binary(op, x, v)
	case "sort", "sortDescending":
		a, ok := x.(bc.List)
		if !ok {
			fault("TypeError", "Sort requires a List, got %s.", short(typeOf(x)))
		}
		for _, e := range a {
			_, text := e.(string)
			_, first := a[0].(string)
			if !text && !isNumber(e) || text != first {
				fault("TypeError", "Sort requires a list of only numbers or only strings.")
			}
		}
		a = slices.Clone(a)
		slices.SortStableFunc(a, func(p, q any) int {
			if mode == "sortDescending" {
				return compare(q, p)
			}
			return compare(p, q)
		})
		return a
	}
	return v
}

func (m *Machine) checkWritable(root *slot) {
	if m.locked[root] {
		fault("RuntimeError", "Cannot modify a value during its invariant check.")
	}
}

// commitOne writes to a single target. Only a struct has checks to pass, so
// anything else can be written at once.
func (m *Machine) commitOne(f *frame, l location, v any) {
	m.checkWritable(l.root)
	if m.storeOne(l, v) {
		return
	}
	if slices.ContainsFunc(l.steps, func(s step) bool { return s.field != "" }) {
		m.commit(f, []location{l}, v)
		return
	}
	l.root.assign(checkType(m.update(l, l.root.v, v), l.root.typ))
}

// Group writes by root and validate the final candidate, innermost first.
// A failing check leaves every target untouched, including sibling fields.
func (m *Machine) commit(f *frame, locs []location, v any) {
	vs := []any{v}
	if len(locs) > 1 {
		t, ok := v.(bc.Tuple)
		if !ok {
			fault("TypeError", "Expected Tuple for multiple assignment.")
		}
		if len(t) != len(locs) {
			fault("ValueError", "Wrong number of values.")
		}
		vs = t
	}
	pending := map[*slot]any{}
	var checks []location
	for i, l := range locs {
		m.checkWritable(l.root)
		for _, prev := range locs[:i] {
			if overlaps(l, prev) {
				fault("ValueError", "Overlapping assignment targets.")
			}
		}
		x, ok := pending[l.root]
		if !ok {
			x = l.root.v
		}
		pending[l.root] = checkType(m.update(l, x, vs[i]), l.root.typ)
		for j, s := range l.steps {
			if s.field != "" {
				c := location{root: l.root, steps: l.steps[:j]}
				if !slices.ContainsFunc(checks, func(old location) bool { return len(old.steps) == j && overlaps(c, old) }) {
					checks = append(checks, c)
				}
			}
		}
	}
	for k := range pending {
		m.locked[k] = true
		defer delete(m.locked, k)
	}
	slices.SortStableFunc(checks, func(a, b location) int { return len(b.steps) - len(a.steps) })
	for _, c := range checks {
		x := pending[c.root]
		for _, s := range c.steps {
			x = s.read(x)
		}
		m.invariant(f, x.(record))
	}
	for k, x := range pending {
		k.assign(x)
	}
}
