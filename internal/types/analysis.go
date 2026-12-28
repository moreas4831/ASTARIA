package types

import (
	"slices"
	"strings"

	bc "astaria/internal/bytecode"
	"astaria/internal/injection"
	"astaria/internal/vm"
)

// Failure is an operation that cannot work with what it is given.
type Failure struct {
	At    *bc.Instr
	Op    string  // what the machine was asked to do
	Given []Value // what it was asked to do it with
	Fault *vm.Fault
	Via   *bc.Instr // the call that gave it what it cannot use, if it is an input
	Nth   int       // how many like it come before it at the same place, as in a + b + c
	typ   string    // the type that was needed, if it is one from the source
}

// Want is the type that a declaration asked for.
func (f *Failure) Want() string { return f.typ }

// call is a function together with what it is given. Nothing is reported about a
// single step inside it, because which steps run can depend on the inputs. Only
// a call that never comes back is wrong.
type call struct {
	in     []Value
	out    Value
	back   bool // it can come back
	other  bool // it can end in a way that has nothing to do with types
	busy   bool
	failed []*Failure
}

// contexts is how many different calls of one function are looked into.
const contexts = 8

// function is what has to be known about a function to walk through it.
type function struct {
	*bc.Func
	joins    []bool // places that can be reached from elsewhere
	calls    []*call
	shielded bool // something may be waiting for its errors
}

type analysis struct {
	prog      *bc.Program
	functions map[*bc.Func]*function
	globals   map[string]int
	shared    []Value // what tasks see in a global
	bound     []Value // everything a global was ever given
	loose     []bool  // globals that tasks change
	fenced    []bool  // globals that may hold injected instructions
}

// Check lists the operations of a program that are certain to fail.
func Check(prog *bc.Program) []*Failure {
	a := &analysis{prog: prog, functions: map[*bc.Func]*function{}, globals: map[string]int{}}
	a.survey()
	a.shared = make([]Value, len(a.globals))
	for i := range a.shared {
		a.shared[i] = some(vm.OfAnything)
	}
	// What a task finds in a global depends on the steps of the file, and those
	// steps call the tasks. The first round assumes nothing about globals.
	for range 2 {
		a.bound = make([]Value, len(a.globals))
		for _, f := range a.functions {
			f.calls = nil
		}
		if list := a.steps(); len(list) > 0 {
			return list
		}
		for i, v := range a.bound {
			if !a.loose[i] && v.Kinds != 0 {
				v.slot, v.Named = 0, nil
				a.shared[i] = v
			}
		}
	}
	var list []*Failure
	for _, mod := range prog.Modules {
		for _, fn := range mod.Tasks {
			if f := a.functions[fn]; !f.shielded && fn.Name[0] != '=' {
				w := &walk{analysis: a, function: f, call: &call{in: a.open(fn)}}
				w.start(nil)
				for _, x := range w.failed { // A call can fail for a reason that is listed already.
					if !slices.ContainsFunc(list, func(old *Failure) bool { return old.At == x.At }) {
						list = append(list, x)
					}
				}
			}
		}
	}
	return list
}

// steps follows the steps of every file in the order they run.
func (a *analysis) steps() []*Failure {
	globals := make([]Value, len(a.globals))
	for _, mod := range a.prog.Modules {
		for _, sec := range mod.Init {
			w := &walk{analysis: a, function: a.functions[sec.Body], call: &call{}, module: true}
			w.start(globals)
			if len(w.failed) > 0 || w.exit == nil {
				return w.failed
			}
			for i := range globals {
				globals[i] = w.exit.slots.at(sec.Body.Slots + i)
			}
		}
	}
	return nil
}

// open is a call that says nothing about the inputs.
func (a *analysis) open(fn *bc.Func) []Value {
	in := make([]Value, len(fn.Params))
	for i := range in {
		in[i] = some(vm.OfAnything)
		if i >= fn.Required {
			in[i].Kinds |= vm.OfOmitted
		}
		if fn.Variadic && i == len(in)-1 {
			in[i] = some(vm.OfList)
		}
		in[i].input = i + 1
	}
	return in
}

// survey numbers the globals and finds out who may be waiting for errors.
func (a *analysis) survey() {
	global := func(b bc.Binding) int {
		if b.Global == "" {
			return -1
		}
		i, ok := a.globals[b.Global]
		if !ok {
			i = len(a.globals)
			a.globals[b.Global] = i
			a.loose, a.fenced = append(a.loose, false), append(a.fenced, false)
		}
		return i
	}
	var values []*bc.Func // tasks that are passed around
	callees := map[*bc.Func][]*bc.Func{}
	indirect := map[*bc.Func]bool{}
	var shielded []*bc.Func
	set := map[string]bool{} // names that text may change
	var guarded bool         // a task that is passed around may be called under a Try
	add := func(fn *bc.Func, module bool) {
		f := &function{Func: fn, joins: make([]bool, len(fn.Code))}
		a.functions[fn] = f
		for _, h := range fn.Handlers {
			f.joins[h.Target] = true
		}
		for _, c := range fn.Cleanups {
			f.joins[c.Target] = true
		}
		if fn.Post != 0 {
			f.joins[fn.Post] = true
		}
		for pc := range fn.Code {
			switch i := &fn.Code[pc]; i.Op {
			case bc.Jump, bc.JumpFalse, bc.Next, bc.Leave, bc.IfPresent:
				f.joins[i.N] = true
			case bc.Load, bc.Bind:
				if n := global(i.Arg.(bc.Binding)); n >= 0 && i.Op == bc.Bind && fn.Context {
					a.fenced[n] = true
				}
			case bc.Prepare:
				if n := global(i.Arg.(bc.Path).Root); n >= 0 && !module && i.Arg.(bc.Path).Mode != "prefix" {
					a.loose[n] = true
				}
			case bc.Const:
				if id, ok := i.Arg.(bc.Task); ok {
					values = append(values, a.prog.Functions[string(id)])
				}
				for _, o := range orders(i.Arg) {
					for _, x := range o {
						set[x.Set] = true
					}
				}
			case bc.CallValue, bc.CallDiscard, bc.Spawn:
				site := i.Arg.(bc.CallSite)
				caught := i.Op == bc.Spawn || a.catches(fn, pc, "TypeError") || a.catches(fn, pc, "OutputFormatError")
				if callee := a.prog.Functions[site.Task]; callee != nil && caught {
					shielded = append(shielded, callee)
				} else if callee != nil {
					callees[fn] = append(callees[fn], callee)
				} else if site.Indirect {
					guarded = guarded || caught
					indirect[fn] = true
				}
			}
		}
	}
	for _, mod := range a.prog.Modules {
		for _, sec := range mod.Init {
			add(sec.Body, true)
		}
		for _, fn := range mod.Tasks {
			add(fn, false)
		}
	}
	for name, i := range a.globals {
		_, name, _ = strings.Cut(name, "\x00")
		a.loose[i] = a.loose[i] || set[name]
	}
	for guarded || len(shielded) > 0 {
		if guarded {
			shielded, values, guarded = append(shielded, values...), nil, false
			continue
		}
		fn := shielded[0]
		shielded = shielded[1:]
		if f := a.functions[fn]; !f.shielded {
			f.shielded = true
			shielded = append(shielded, callees[fn]...)
			guarded = indirect[fn] && len(values) > 0
		}
	}
}

// catches reports whether a Try around a place stops an error.
func (a *analysis) catches(fn *bc.Func, pc int, kind string) bool {
	return slices.ContainsFunc(fn.Handlers, func(h bc.Handler) bool {
		return h.Start <= pc && pc < h.End && a.prog.Matches(kind, h.Kind)
	})
}

// Name is the type of a value in the words of the source.
func (a *analysis) Name(v Value) string {
	if v.Kinds&custom == v.Kinds && v.Type != "" {
		return v.Type
	}
	return v.Kinds.String()
}

// invoke follows a call. The result has no kinds if it never comes back.
func (a *analysis) invoke(f *function, in []Value) *call {
	key := make([]Value, len(in))
	for i, v := range in {
		// Where an input came from does not change what happens to it.
		key[i] = Value{Kinds: v.Kinds, Type: v.Type, Items: v.Items, input: i + 1}
	}
	for _, c := range f.calls {
		if slices.Equal(c.in, key) {
			if c.busy {
				return &call{back: true, out: some(vm.OfAnything)}
			}
			return c
		}
	}
	if len(f.calls) >= contexts {
		return &call{back: true, out: some(vm.OfAnything)}
	}
	c := &call{in: key, busy: true}
	f.calls = append(f.calls, c)
	w := &walk{analysis: a, function: f, call: c}
	w.start(nil)
	c.busy = false
	return c
}

// arguments lines up what a call gives with the inputs of the function.
func (a *analysis) arguments(fn *bc.Func, given []Value) []Value {
	in := make([]Value, len(fn.Params))
	for i := range in {
		switch {
		case fn.Variadic && i == len(in)-1:
			in[i] = Value{Kinds: vm.OfList}
			for _, v := range given[min(i, len(given)):] {
				in[i].Items |= v.Kinds
			}
		case i < len(given):
			in[i] = given[i]
		default:
			in[i] = Value{Kinds: vm.OfOmitted}
		}
	}
	return in
}

// orders lists what text tells the machine to do.
func orders(v any) []injection.Orders {
	s, _ := v.(string)
	return injection.Find(s)
}
