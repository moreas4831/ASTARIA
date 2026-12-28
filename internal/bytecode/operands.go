package bytecode

import "slices"

// operands checks N and Arg of each instruction in a function.
type operands struct {
	p       *Program
	f       *Func
	globals map[string]bool
}

func (o *operands) slot(v int) bool { return v >= 0 && v < o.f.Slots }

func (o *operands) binding(arg any) bool {
	b, ok := arg.(Binding)
	return ok && o.bound(b)
}

func (o *operands) bound(b Binding) bool {
	return o.p.validType(b.Type) && (b.Global == "" && o.slot(b.Slot) || b.Slot == 0 && o.globals[b.Global])
}

// branch reports whether an instruction may go to n. Conditions after a task,
// cleanups and handlers can only be entered in their own way.
func (o *operands) branch(pc, n int) bool {
	f := o.f
	if n >= len(f.Code) || f.Post > 0 && ((pc < f.Post) != (n < f.Post)) {
		return false
	}
	for _, r := range f.Cleanups {
		if (pc >= r.Target && pc < r.End) != (n >= r.Target && n < r.End) {
			return false
		}
	}
	for _, h := range f.Handlers {
		if (pc < h.Target || pc >= h.Limit) && n >= h.Target && n < h.Limit {
			return false
		}
	}
	return true
}

func (o *operands) valid(pc int, i *Instr) bool {
	f, n := o.f, i.N
	if n < 0 || n > len(f.Code)+f.Slots+len(f.Params) || i.Pos.Line < 1 || i.Pos.Column < 1 {
		return false
	}
	if n != 0 && !i.counts() {
		return false
	}
	switch i.Op {
	case Const:
		return o.constant(i.Arg)
	case Load, Bind:
		return o.binding(i.Arg)
	case CheckConstant:
		return i.Arg == nil || o.binding(i.Arg)
	case FieldOf, Unary, Binary, Raise, MakeStruct:
		name, ok := i.Arg.(string)
		return ok && o.named(i.Op, name, n)
	case Spawn, CallValue, CallDiscard:
		site, ok := i.Arg.(CallSite)
		return ok && o.call(site, n)
	case Prepare:
		path, ok := i.Arg.(Path)
		return ok && o.path(path, n)
	case Iter, Next, Repeat:
		spec, ok := i.Arg.(IterSpec)
		return ok && o.loop(pc, i, spec)
	case Print:
		a, ok := i.Arg.(PrintSpec)
		return ok && n > 0 && (!a.Separator || n > 1) && (!a.Ask || n == 1 && a == PrintSpec{NoLF: true, Ask: true})
	case Wait:
		_, ok := i.Arg.(bool)
		return ok && n > 0 && n <= 65533
	case IfPresent:
		j, ok := i.Arg.(int)
		return ok && j >= 0 && j < len(f.Params) && o.branch(pc, n)
	}
	return i.Arg == nil && o.plain(pc, i.Op, n)
}

// counts reports whether N means something to an instruction.
func (i *Instr) counts() bool {
	switch i.Op {
	case Commit, Original, Reraise, Close, Jump, JumpFalse, Leave, TupleOf, MapOf, ListOf,
		MakeStruct, Prepare, IfPresent, Iter, Next, Repeat, Print, Wait, Spawn, CallValue, CallDiscard:
		return true
	}
	return false
}

// plain checks an instruction that has nothing in Arg.
func (o *operands) plain(pc int, op Op, n int) bool {
	f := o.f
	switch op {
	case Jump, JumpFalse, Leave:
		return o.branch(pc, n)
	case Commit:
		return n > 0
	case Original:
		return n < len(f.Params) && pc >= f.Post && f.Post > 0
	case Snapshot:
		return f.Post > pc
	case CheckPost, Result, Finish:
		return f.Post > 0 && pc >= f.Post
	case EndCleanup:
		return slices.ContainsFunc(f.Cleanups, func(c Cleanup) bool { return pc == c.End-1 })
	case Reraise:
		return o.slot(n) && slices.ContainsFunc(f.Handlers, func(h Handler) bool { return h.Slot == n && h.Target <= pc && pc < h.Limit })
	case Close:
		return o.slot(n) && slices.ContainsFunc(f.Cleanups, func(c Cleanup) bool {
			if c.Target != pc || c.Start <= 0 || c.Start > pc || c.End != pc+2 {
				return false
			}
			prev := f.Code[c.Start-1]
			b, ok := prev.Arg.(Binding)
			return prev.Op == Bind && ok && b.Global == "" && b.Type == "Stream" && b.Slot == n
		})
	case TupleOf, ListOf, MapOf, Index, Slice, CheckBool, Return, ReturnVoid, CheckPre, Halt, CheckInvariant, Cancel:
		return true
	}
	return false
}

func (o *operands) constant(arg any) bool {
	switch v := arg.(type) {
	case nil, bool, string, int64, float64, Omitted:
		return true
	case Task:
		return o.p.Functions[string(v)] != nil
	case Enum:
		return o.p.Types[v.Type].Enum
	}
	return false
}

func (o *operands) named(op Op, name string, n int) bool {
	switch op {
	case FieldOf:
		return name != ""
	case Unary:
		return slices.Contains(oneOperand, name)
	case Binary:
		return slices.Contains(twoOperands, name)
	case Raise:
		return o.p.Matches(name, "Error")
	}
	d, ok := o.p.Types[name]
	return ok && !d.Enum && n == len(d.Fields)
}

var pathModes = []string{"stream", "remove", "append", "set", "prefix", "add", "subtract", "sort", "sortDescending"}

func (o *operands) path(path Path, n int) bool {
	if !o.bound(path.Root) || !slices.Contains(pathModes, path.Mode) {
		return false
	}
	if path.Mode == "remove" && (len(path.Keys) == 0 || path.Keys[len(path.Keys)-1] != "") {
		return false
	}
	if path.Continue {
		n--
		if len(path.Keys) != 1 {
			return false
		}
	}
	for _, key := range path.Keys {
		if key == "" {
			n--
		}
	}
	return n == 0
}

func (o *operands) loop(pc int, i *Instr, a IterSpec) bool {
	if !o.slot(a.Slot) || !o.slot(a.Key) || a.Slot == a.Key || a.Value != -1 && (!o.slot(a.Value) || a.Value == a.Slot || a.Value == a.Key) {
		return false
	}
	code := o.f.Code
	if i.Op == Next {
		return o.branch(pc, i.N) && pc > 0 && (code[pc-1].Op == Iter || code[pc-1].Op == Repeat) && code[pc-1].Arg == a
	}
	return i.N >= 1 && i.N <= 3 && (i.Op != Repeat || i.N == 1) && pc+1 < len(code) && code[pc+1].Op == Next && code[pc+1].Arg == a
}

func (o *operands) call(a CallSite, n int) bool {
	if a.Indirect {
		n--
		if a.Task != "" || n < 0 {
			return false
		}
	}
	if len(a.Spread) != 0 && len(a.Spread) != n {
		return false
	}
	if a.Indirect {
		return true
	}
	if a.Task != "" {
		fn := o.p.Functions[a.Task]
		return fn != nil && (len(a.Spread) > 0 || n >= fn.Required && (n <= len(fn.Params) || fn.Variadic))
	}
	if StreamOp(a.Name) && (n == 0 || len(a.Spread) != 0 && a.Spread[0]) {
		return false
	}
	arity, ok := Builtins[a.Name]
	return ok && (len(a.Spread) > 0 || n >= arity.Min && n <= arity.Max)
}
