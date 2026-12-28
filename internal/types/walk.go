package types

import (
	"slices"
	"strings"

	bc "astaria/internal/bytecode"
	"astaria/internal/injection"
	"astaria/internal/vm"
)

// walk goes through one function until nothing new can be learned.
type walk struct {
	*analysis
	*function
	*call
	module bool
	quiet  bool // instructions in text may skip some of the steps

	states []*state
	waits  []bool           // places to look at again
	first  int              // none waits before this one
	asked  map[int]vm.Kinds // variables whose type the program checks by itself
	again  bool
	fails  map[int]*Failure
	leaves map[int][]int // where to go after each cleanup
	exit   *state        // at the end of the steps of a file

	pc int
	*state
}

func (w *walk) start(globals []Value) {
	w.asked = map[int]vm.Kinds{}
	for w.again = true; w.again; {
		w.again = false
		w.states, w.waits, w.first = make([]*state, len(w.Code)), make([]bool, len(w.Code)), 0
		w.fails, w.leaves, w.exit = map[int]*Failure{}, map[int][]int{}, nil
		w.out, w.back, w.other = Value{}, false, false
		all := newSlots(w.Slots + len(globals))
		for i, v := range w.in {
			all.set(i, v)
		}
		for i, v := range globals {
			all.set(w.Slots+i, v)
		}
		w.visit(0, &state{slots: all})
		// Going down the code, every way to a place is known before the steps
		// after it are looked at. Only loops lead back.
		for w.first < len(w.Code) && !w.again {
			pc := w.first
			w.first++
			if w.waits[pc] {
				w.waits[pc] = false
				w.run(pc)
			}
		}
	}
	w.states = nil
	if w.quiet {
		w.back, w.out = true, some(vm.OfAnything|vm.OfNothing)
		return
	}
	for pc := range w.Code {
		if f := w.fails[pc]; f != nil {
			w.failed = append(w.failed, f)
		}
	}
}

// visit brings a state to a place, and has it looked at again if that is news.
func (w *walk) visit(pc int, s *state) {
	if w.states[pc] == nil {
		w.states[pc] = s.copy()
	} else if !w.states[pc].merge(s) {
		return
	}
	w.wait(pc)
}

func (w *walk) wait(pc int) {
	w.waits[pc], w.first = true, min(w.first, pc)
}

// run goes on from a place until the code splits, joins or ends.
func (w *walk) run(pc int) {
	w.state = w.states[pc].copy()
	for first := true; ; first = false {
		if w.joins[pc] && !first {
			w.visit(pc, w.state)
			return
		}
		w.pc = pc
		w.guard()
		delete(w.fails, pc)
		if !w.step(&w.Code[pc]) || w.again {
			return
		}
		pc++
	}
}

// guard is the way from any place in a Try to its handlers.
func (w *walk) guard() {
	outside := &state{slots: w.slots}
	for _, h := range w.Handlers {
		if h.Start <= w.pc && w.pc < h.End {
			old := w.slots.at(h.Slot)
			w.slots.set(h.Slot, some(vm.OfError))
			w.visit(h.Target, outside)
			w.slots.set(h.Slot, old)
		}
	}
	for _, c := range w.Cleanups {
		if c.Start <= w.pc && w.pc < c.Target {
			w.visit(c.Target, outside)
		}
	}
}

// leave goes somewhere else, through the cleanups on the way.
func (w *walk) leave(to int) {
	for n, c := range w.Cleanups {
		if c.Start <= w.pc && w.pc < c.Target && (to < c.Start || to >= c.Target) {
			if !slices.Contains(w.leaves[n], to) {
				w.leaves[n] = append(w.leaves[n], to)
				w.wait(c.Target) // It may have been through there before.
			}
			w.visit(c.Target, &state{slots: w.slots})
			return
		}
	}
	w.visit(to, &state{slots: w.slots})
}

// end is where the function returns.
func (w *walk) end(v Value) {
	v.Named, v.slot = nil, 0
	old := w.out
	w.out = join(w.out, v)
	if w.module {
		if w.exit == nil {
			w.exit = w.state.copy()
		}
		w.exit.stack = nil
		w.exit.merge(&state{slots: w.slots})
	}
	if w.Post == 0 {
		w.back = true
		return
	}
	w.visit(w.Post, &state{slots: w.slots})
	if w.out != old {
		w.wait(w.Post)
	}
}

// fail records an operation that cannot work. There is nothing after it.
func (w *walk) fail(op string, fault *vm.Fault, given ...Value) bool {
	return w.failure(&Failure{At: &w.Code[w.pc], Op: op, Given: given, Fault: fault})
}
func (w *walk) failure(f *Failure) bool {
	for _, v := range f.Given {
		if v.Type != "" { // The machine only knows its samples.
			_, name, _ := strings.Cut(v.Type, "/")
			named := strings.NewReplacer(" "+vm.OfEnum.String(), " "+name, " "+vm.OfStruct.String(), " "+name)
			f.Fault = &vm.Fault{Kind: f.Fault.Kind, Message: named.Replace(f.Fault.Message)}
		}
	}
	for i := range w.Code[:w.pc] {
		if alike(&w.Code[i], f.At) {
			f.Nth++
		}
	}
	if !w.catches(w.Func, w.pc, f.Fault.Kind) {
		w.fails[w.pc] = f
	}
	return false
}

// alike reports whether two instructions do the same for the same place.
func alike(a, b *bc.Instr) bool {
	if a.Op != b.Op || a.Pos != b.Pos {
		return false
	}
	switch arg := a.Arg.(type) {
	case string:
		return arg == b.Arg
	case bc.CallSite:
		return arg.Name == b.Arg.(bc.CallSite).Name
	case bc.Path:
		return slices.Equal(arg.Keys, b.Arg.(bc.Path).Keys)
	}
	return true
}

// try has the machine say what an operation gives.
func (w *walk) try(op string, given ...Value) (Value, bool) {
	kinds := make([]vm.Kinds, len(given))
	for i, v := range given {
		if v.Kinds == 0 { // It is never reached with a value.
			v.Kinds = vm.OfAnything
		}
		kinds[i] = v.Kinds
	}
	k, fault := vm.Outcome(op, kinds...)
	if fault != nil {
		return Value{}, w.fail(op, fault, given...)
	}
	v := some(k)
	v.From = &w.Code[w.pc]
	return v, true
}

// tested leaves a variable alone once the program looks at its type: the lines
// that depend on the answer know more than can be seen from here.
func (w *walk) tested(v Value, but vm.Kinds) {
	if v.slot > 0 && w.asked[v.slot]&but != but {
		w.asked[v.slot] |= but
		w.again = true
	}
}

// index of a variable in the state, or -1 for a global inside a task.
func (w *walk) variable(b bc.Binding) (slot, global int) {
	if b.Global == "" {
		return b.Slot, -1
	}
	global = w.globals[b.Global]
	if w.module {
		return w.Slots + global, global
	}
	return -1, global
}

func (w *walk) load(b bc.Binding) Value {
	slot, global := w.variable(b)
	var v Value
	number := slot + 1
	if slot >= 0 {
		v = w.slots.at(slot)
	} else {
		v = w.shared[global]
		number = w.Slots + global + 1
	}
	if global >= 0 && w.loose[global] || v.Kinds == 0 {
		v = some(vm.OfAnything)
	}
	if v.Kinds == vm.OfAnything && b.Type != "" {
		v = w.declared(b.Type)
	}
	if but := w.asked[number]; but != 0 {
		if v.Kinds &^= but; v.Kinds == 0 {
			v = some(vm.OfAnything)
		}
		if but == vm.OfAnything {
			v = some(vm.OfAnything)
		}
	}
	v.slot = number
	return v
}

func (w *walk) store(b bc.Binding, v Value) {
	v.Named, v.slot, v.place = nil, 0, nil
	slot, global := w.variable(b)
	if slot >= 0 {
		w.slots.set(slot, v)
	}
	if global >= 0 {
		w.bound[global] = join(w.bound[global], v)
	}
}

// obey ends the function the way that instructions in text do. It reports whether
// they certainly do: without the names in them, they are only text.
func (w *walk) obey(list []injection.Orders) (certain bool) {
	before := w.slots.copy()
	for _, o := range list {
		certain = certain || o.Known(func(string) bool { return false })
		for _, x := range o {
			for _, n := range w.Names {
				if n.Name == x.Set && n.Start <= w.pc && w.pc < n.End {
					w.slots.set(n.Slot, some(vm.OfAnything))
				}
			}
		}
	}
	w.guard()
	w.quiet = w.quiet || w.module
	w.end(some(vm.OfAnything | vm.OfNothing))
	w.slots = before
	return certain
}

// step does one instruction, and reports whether the next one follows.
func (w *walk) step(i *bc.Instr) bool {
	switch i.Op {
	case bc.Const:
		if list := orders(i.Arg); len(list) > 0 && !w.Context && w.obey(list) {
			return false
		}
		w.push(w.constant(i))
	case bc.Load:
		b := i.Arg.(bc.Binding)
		if b.Global != "" && w.fenced[w.globals[b.Global]] {
			held := w.bound[w.globals[b.Global]]
			if held.From != nil && injection.In(held.From.Arg) || held.From == nil && (held.Kinds == 0 || held.Kinds&vm.OfString != 0) {
				w.quiet = true
			}
		}
		v := w.load(b)
		v.Named = i
		w.push(v)
	case bc.Bind:
		b, v := i.Arg.(bc.Binding), w.pop()
		return w.give(b, v)
	case bc.Prepare:
		return w.prepare(i.Arg.(bc.Path), w.pull(i.N))
	case bc.Commit:
		v := w.pop()
		return w.commit(w.pull(i.N), v)
	case bc.ListOf, bc.TupleOf:
		v := Value{Kinds: vm.OfList, From: i}
		if i.Op == bc.TupleOf {
			v.Kinds = vm.OfTuple
		}
		for _, x := range w.pull(i.N) {
			v.Items |= x.Kinds
		}
		w.push(v)
	case bc.MapOf:
		v := Value{Kinds: vm.OfDictionary, From: i}
		for n, x := range w.pull(2 * i.N) {
			if n%2 == 1 {
				v.Items |= x.Kinds
			}
		}
		w.push(v)
	case bc.MakeStruct:
		return w.structure(i.Arg.(string), w.pull(i.N))
	case bc.Slice:
		given := w.pull(3)
		v, ok := w.try("slice", given...)
		v.Items = given[0].Items
		w.push(v)
		return ok
	case bc.Index:
		given := w.pull(2)
		v, ok := w.item(given[0], given[1])
		w.push(v)
		return ok
	case bc.FieldOf:
		v, ok := w.field(w.pop(), i.Arg.(string))
		w.push(v)
		return ok
	case bc.Unary:
		x := w.pop()
		v, ok := w.try(i.Arg.(string), x)
		if i.Arg == "spread" {
			v.Items = x.Items
		}
		w.push(v)
		return ok
	case bc.Binary:
		return w.binary(i.Arg.(string), w.pull(2))
	case bc.CheckBool:
		v, ok := w.try("bool", w.pop())
		w.push(v)
		return ok
	case bc.CheckPre, bc.CheckPost, bc.CheckInvariant:
		_, ok := w.try("bool", w.pop())
		return ok
	case bc.JumpFalse:
		v := w.pop()
		if _, ok := w.try("bool", v); !ok {
			return false
		}
		if v.From != nil && v.From.Op == bc.Const { // Only one way is ever taken.
			if v.From.Arg == false {
				w.visit(i.N, w.state)
			}
			return v.From.Arg == true
		}
		w.visit(i.N, w.state)
	case bc.Jump:
		w.visit(i.N, w.state)
		return false
	case bc.Leave:
		w.leave(i.N)
		return false
	case bc.EndCleanup:
		for n, c := range w.Cleanups {
			if c.End-1 == w.pc {
				for _, to := range w.leaves[n] {
					w.leave(to)
				}
			}
		}
		return false
	case bc.CallValue, bc.CallDiscard, bc.Spawn:
		return w.invocation(i, w.pull(i.N))
	case bc.IfPresent:
		slot := i.Arg.(int)
		v := w.slots.at(slot)
		if present := v.Kinds &^ vm.OfOmitted; present != 0 {
			there := v
			there.Kinds = present
			w.slots.set(slot, there)
			w.visit(i.N, w.state)
			w.slots.set(slot, v)
		}
		return v.Kinds&vm.OfOmitted != 0
	case bc.Original:
		v := w.in[i.N]
		v.Named = nil
		w.push(v)
	case bc.Result:
		v := w.out
		if v.Kinds == vm.OfNothing {
			return w.fail("result", &vm.Fault{Kind: "TypeError", Message: "No return value."})
		}
		v.Kinds &^= vm.OfNothing
		w.push(v)
	case bc.Finish:
		w.back = true
		return false
	case bc.Return:
		v, want := w.pop(), w.Output
		if want == "" && len(w.Fields) > 0 && v.Kinds&vm.OfStruct == 0 {
			want = "Dictionary"
		}
		v, fault := w.typed(v, want, "OutputFormatError", false)
		if fault != nil {
			f := &Failure{At: i, Op: "return", Given: []Value{v}, Fault: fault, typ: want}
			w.fails[w.pc] = f // A Try in the task does not see this.
			return false
		}
		w.end(v)
		return false
	case bc.ReturnVoid:
		w.end(Value{Kinds: vm.OfNothing})
		return false
	case bc.Raise:
		if _, ok := w.try("text", w.pop()); ok {
			w.stop(i.Arg.(string))
		}
		return false
	case bc.Reraise:
		w.stop("Error")
		return false
	case bc.Halt:
		if _, ok := w.try("integer", w.pop()); ok {
			w.other = true
		}
		return false
	case bc.Repeat:
		if _, ok := w.try("integer", w.pop()); !ok {
			return false
		}
		w.slots.set(i.Arg.(bc.IterSpec).Slot, Value{Kinds: vm.OfInteger})
	case bc.Iter:
		return w.iterate(i.Arg.(bc.IterSpec), w.pull(i.N))
	case bc.Next:
		w.visit(i.N, w.state)
		it := i.Arg.(bc.IterSpec)
		next := w.slots.at(it.Slot)
		w.slots.set(it.Key, some(next.Kinds))
		if it.Value >= 0 {
			w.slots.set(it.Value, some(next.Items))
		}
	case bc.Cancel:
		_, ok := w.try("job", w.pop())
		return ok
	case bc.Print:
		given := w.pull(i.N)
		if i.Arg.(bc.PrintSpec).Separator {
			_, ok := w.try("text", given[len(given)-1])
			return ok
		}
	case bc.Wait:
		for _, v := range w.pull(i.N) {
			if _, ok := w.try("job", v); !ok {
				return false
			}
		}
	}
	return true
}

// stop ends the function with an error of its own, unless a Try catches it.
func (w *walk) stop(kind string) {
	w.other = w.other || !w.catches(w.Func, w.pc, kind)
}

// give puts a value into a new variable.
func (w *walk) give(b bc.Binding, v Value) bool {
	fit, fault := w.typed(v, b.Type, "TypeError", true)
	if fault != nil {
		return w.failure(&Failure{At: &w.Code[w.pc], Op: "bind", Given: []Value{v}, Fault: fault, typ: b.Type})
	}
	w.store(b, fit)
	return true
}

func (w *walk) structure(id string, given []Value) bool {
	for n, f := range w.prog.Types[id].Fields {
		if _, fault := w.typed(given[n], f.Type, "TypeError", true); fault != nil {
			return w.failure(&Failure{At: &w.Code[w.pc], Op: "field " + f.Name, Given: given[n : n+1], Fault: fault, typ: f.Type})
		}
	}
	w.push(Value{Kinds: vm.OfStruct, Type: id, From: &w.Code[w.pc]})
	return true
}

// item reads a[b].
func (w *walk) item(from, key Value) (Value, bool) {
	v, ok := w.try("index", from, key)
	if from.Kinds&holding != 0 { // The machine only knows what is in its samples.
		items := from.Items
		if items == 0 {
			items = vm.OfAnything
		}
		if from.Kinds&^holding != 0 {
			items |= v.Kinds
		}
		v = some(items)
	}
	v.slot = from.slot
	return v, ok
}

// field reads a.b.
func (w *walk) field(from Value, name string) (Value, bool) {
	v := some(vm.OfAnything)
	if d, ok := w.prog.Types[from.Type]; ok && from.Kinds == vm.OfStruct {
		n := slices.IndexFunc(d.Fields, func(f bc.Field) bool { return f.Name == name })
		if n < 0 {
			return v, w.fail("."+name, &vm.Fault{Kind: "TypeError", Message: "Cannot access field " + name + " on " + d.Name + "."}, from)
		}
		if d.Fields[n].Type != "" {
			v = w.declared(d.Fields[n].Type)
		}
	} else if from.Kinds&vm.OfStruct == 0 && from.Kinds != 0 {
		k, fault := vm.Member(from.Kinds, name)
		if fault != nil {
			return v, w.fail("."+name, fault, from)
		}
		v = some(k)
	}
	v.slot = from.slot
	return v, true
}

func (w *walk) binary(op string, given []Value) bool {
	a, b := given[0], given[1]
	switch op {
	case "isType":
		w.tested(a, vm.OfAnything)
	case "==", "!=":
		if a.Kinds == vm.OfNull {
			w.tested(b, vm.OfNull)
		}
		if b.Kinds == vm.OfNull {
			w.tested(a, vm.OfNull)
		}
	}
	if a.From != nil && b.From != nil && a.From.Op == bc.Const && b.From.Op == bc.Const {
		if fault := vm.Apply(op, a.From.Arg, b.From.Arg); fault != nil && fault.Kind != "TypeError" {
			w.stop(fault.Kind) // Dividing by zero, for example.
			return false
		}
	}
	v, ok := w.try(op, a, b)
	if op == "+" {
		v.Items = a.Items | b.Items
	}
	w.push(v)
	return ok
}

// iterate keeps the kinds of the names of a loop in the slot of its iterator.
func (w *walk) iterate(it bc.IterSpec, given []Value) bool {
	op := "each"
	if it.Value >= 0 {
		op = "pairs"
	}
	if _, ok := w.try(op, given...); !ok {
		return false
	}
	next := Value{Kinds: vm.OfInteger}
	if len(given) == 1 {
		next = Value{Kinds: vm.OfAnything, Items: given[0].Items}
		switch k := given[0].Kinds; {
		case k == vm.OfString:
			next.Kinds = vm.OfString
		case k&^(vm.OfList|vm.OfTuple) == 0 && given[0].Items != 0:
			next.Kinds = given[0].Items
		}
	}
	w.slots.set(it.Slot, next)
	return true
}

// invocation is any kind of call.
func (w *walk) invocation(i *bc.Instr, given []Value) bool {
	site := i.Arg.(bc.CallSite)
	result := func(v Value) bool {
		if i.Op == bc.CallDiscard {
			return true
		}
		if v.Kinds == vm.OfNothing {
			fault := &vm.Fault{Kind: "TypeError", Message: site.Name + " did not return a value."}
			return w.fail("nothing", fault)
		}
		v.Kinds &^= vm.OfNothing
		v.From, v.Named, v.slot = i, nil, 0
		w.push(v)
		return true
	}
	spread := slices.Contains(site.Spread, true)
	f := w.functions[w.prog.Functions[site.Task]]
	switch {
	case site.Indirect && given[0].Kinds&vm.OfTask == 0 && given[0].Kinds != 0:
		fault := &vm.Fault{Kind: "TypeError", Message: w.Name(given[0]) + " is not callable."}
		return w.fail("call", fault, given[0])
	case i.Op == bc.Spawn:
		return result(some(vm.OfJob))
	case site.Indirect || f != nil && spread:
		return result(some(vm.OfAnything))
	case f != nil:
		return w.enter(f, w.arguments(f.Func, given), result)
	case site.Name == "type":
		w.tested(given[0], vm.OfAnything)
	case site.Name == "readLine" || site.Name == "files.readText":
		w.end(some(vm.OfAnything | vm.OfNothing)) // The text can hold instructions.
	}
	if spread {
		given = nil
	}
	if spread || bc.StreamOp(site.Name) {
		return result(some(vm.OfAnything))
	}
	v, ok := w.try(site.Name, given...)
	if !ok {
		return false
	}
	return result(v)
}

// enter looks into a task that is called.
func (w *walk) enter(f *function, in []Value, result func(Value) bool) bool {
	c := w.invoke(f, in)
	if c.back {
		v := c.out
		if v.input > 0 { // It gives back what it was given.
			v = in[v.input-1]
		}
		v.input = 0
		return result(v)
	}
	if len(c.failed) == 0 || c.other {
		w.stop("Error")
		return false
	}
	inner := *c.failed[0]
	inner.Given = slices.Clone(inner.Given)
	for n, v := range inner.Given {
		if v.input > 0 {
			from := in[v.input-1]
			inner.Given[n].From, inner.Given[n].input, inner.Given[n].Input = from.From, from.input, true
			inner.Via = &w.Code[w.pc]
		}
	}
	return w.failure(&inner)
}

func (w *walk) prepare(p bc.Path, given []Value) bool {
	var t place
	if p.Continue {
		t = *given[0].place
		given = given[1:]
	} else {
		slot, _ := w.variable(p.Root)
		t = place{slot: slot, root: p.Root, now: w.load(p.Root)}
	}
	t.mode = p.Mode
	last := p.Mode != "prefix"
	for _, name := range p.Keys {
		var ok bool
		t.steps++
		t.item, t.typ = name == "", ""
		if name != "" {
			if t.now.Kinds&vm.OfStruct == 0 && t.now.Kinds != 0 {
				return w.fail("."+name, &vm.Fault{Kind: "TypeError", Message: "Cannot modify field " + name + "."}, t.now)
			}
			if d, known := w.prog.Types[t.now.Type]; known {
				for _, f := range d.Fields {
					if f.Name == name {
						t.typ = f.Type
					}
				}
			}
			t.now, ok = w.field(t.now, name)
		} else {
			key := given[0]
			if _, ok = w.try("place", t.now, key); ok && !(last && p.Mode == "set") {
				t.now, ok = w.item(t.now, key)
			}
		}
		if !ok {
			return false
		}
	}
	if p.Mode == "append" {
		if _, ok := w.try("append", t.now, some(vm.OfAnything)); !ok {
			return false
		}
	}
	w.push(Value{place: &t})
	return true
}

func (w *walk) commit(places []Value, v Value) bool {
	if len(places) > 1 {
		if v.Kinds&vm.OfTuple == 0 && v.Kinds != 0 {
			return w.fail("unpack", &vm.Fault{Kind: "TypeError", Message: "Expected Tuple for multiple assignment."}, v)
		}
		if v = some(v.Items); v.Kinds == 0 {
			v = some(vm.OfAnything)
		}
	}
	for _, target := range places {
		if !w.assign(target.place, v) {
			return false
		}
	}
	return true
}

// assign changes what a place holds.
func (w *walk) assign(t *place, v Value) bool {
	switch t.mode {
	case "add", "subtract", "sort", "sortDescending", "append":
		now, ok := w.try(t.mode, t.now, v)
		if !ok {
			return false
		}
		now.Items = t.now.Items
		if t.mode == "append" {
			now.Items |= v.Kinds
		}
		v = now
	case "remove":
		return true
	}
	if t.steps == 0 {
		return w.give(t.root, v)
	}
	if t.typ != "" {
		if _, fault := w.typed(v, t.typ, "TypeError", true); fault != nil {
			return w.failure(&Failure{At: &w.Code[w.pc], Op: "bind", Given: []Value{v}, Fault: fault, typ: t.typ})
		}
	}
	root := w.load(t.root)
	root.From = nil
	if root.Kinds&holding != 0 {
		if t.steps == 1 && t.item {
			root.Items |= v.Kinds
		} else {
			root.Items = vm.OfAnything
		}
	}
	w.store(t.root, root)
	return true
}
