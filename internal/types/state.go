// Package types finds the operations that always end in a TypeError when they are
// reached. It walks through the bytecode of a program with types in place of
// values, and asks the machine itself what each operation does with them.
package types

import (
	"slices"
	"strings"

	bc "astaria/internal/bytecode"
	"astaria/internal/vm"
)

// Value is what is known about a value before the program runs.
type Value struct {
	Kinds vm.Kinds
	Type  string    // the struct or enum, if it can only be one
	Items vm.Kinds  // what it contains, or 0 while it is empty
	From  *bc.Instr // what made it, or nil if there is more than one answer
	Named *bc.Instr // the variable it was just read from
	Input bool      // whether it is an input of the task that fails
	slot  int       // the number of the variable it came out of, from 1
	input int       // the input it was given as, from 1
	place *place    // set if this is not a value but something to change
}

// place is a prepared target of an assignment.
type place struct {
	slot  int
	root  bc.Binding
	steps int
	item  bool   // the last step is an index
	typ   string // of the field that it is
	now   Value
	mode  string
}

const (
	holding = vm.OfList | vm.OfTuple | vm.OfDictionary // kinds with Items
	custom  = vm.OfStruct | vm.OfEnum                  // kinds with a Type
)

// some is a value of which only the kinds are known.
func some(k vm.Kinds) Value {
	v := Value{Kinds: k}
	if k&holding != 0 {
		v.Items = vm.OfAnything
	}
	return v
}

// join is what is known of a value that is either a or b.
func join(a, b Value) Value {
	if a.Kinds == 0 && a.place == nil {
		return b
	}
	if b.Kinds == 0 && b.place == nil || a == b {
		return a
	}
	v := Value{Kinds: a.Kinds | b.Kinds, Items: a.Items | b.Items, place: a.place}
	if a.place != nil && b.place != nil {
		if now := join(a.place.now, b.place.now); now != a.place.now {
			both := *a.place
			both.now = now
			v.place = &both
		}
	}
	switch {
	case a.Kinds&custom == 0:
		v.Type = b.Type
	case b.Kinds&custom == 0 || a.Type == b.Type:
		v.Type = a.Type
	}
	if a.From == b.From {
		v.From = a.From
	}
	if a.Named == b.Named {
		v.Named = a.Named
	}
	if a.slot == b.slot {
		v.slot = a.slot
	}
	if a.input == b.input {
		v.input = a.input
	}
	return v
}

// slots are the variables. Most places know the same about most of them, so a
// copy shares its pieces with the original, and a piece never changes.
type slots []*piece
type piece [16]Value

func newSlots(n int) slots     { return slices.Repeat(slots{{}}, (n+len(piece{})-1)/len(piece{})) }
func (s slots) copy() slots    { return slices.Clone(s) }
func (s slots) at(i int) Value { return s[i/len(piece{})][i%len(piece{})] }
func (s slots) set(i int, v Value) {
	p := *s[i/len(piece{})]
	p[i%len(piece{})] = v
	s[i/len(piece{})] = &p
}

// state is what is known at one place in the code.
type state struct {
	slots slots
	stack []Value
}

func (s *state) copy() *state { return &state{s.slots.copy(), slices.Clone(s.stack)} }

// merge adds another way to get here, and reports whether that changed anything.
func (s *state) merge(o *state) (changed bool) {
	for i, other := range o.slots {
		if s.slots[i] == other {
			continue
		}
		if p := *s.slots[i]; merge(p[:], other[:]) {
			s.slots[i], changed = &p, true
		}
	}
	return merge(s.stack, o.stack) || changed
}

func merge(list, other []Value) (changed bool) {
	for i, v := range other {
		if v = join(list[i], v); v != list[i] {
			list[i], changed = v, true
		}
	}
	return changed
}

func (s *state) push(v Value) { s.stack = append(s.stack, v) }
func (s *state) pop() Value {
	v := s.stack[len(s.stack)-1]
	s.stack = s.stack[:len(s.stack)-1]
	return v
}
func (s *state) pull(n int) []Value {
	at := len(s.stack) - n
	list := append([]Value(nil), s.stack[at:]...)
	s.stack = s.stack[:at]
	return list
}

// constant describes a value that is written in the source.
func (a *analysis) constant(i *bc.Instr) Value {
	v := some(vm.KindOf(i.Arg))
	if e, ok := i.Arg.(bc.Enum); ok {
		v.Type = e.Type
	}
	v.From = i
	return v
}

// declared is any value of a type that is written in the source.
func (a *analysis) declared(typ string) Value {
	name, nullable := strings.CutSuffix(typ, "?")
	v := some(vm.OfAnything)
	if d, ok := a.prog.Types[name]; ok {
		v = Value{Kinds: vm.OfStruct, Type: name}
		if d.Enum {
			v.Kinds = vm.OfEnum
		}
	} else if k := vm.Named(name); k != 0 {
		v = some(k)
	}
	if nullable {
		v.Kinds |= vm.OfNull
	}
	return v
}

// typed narrows a value down to a type it has to have. It returns a fault if
// the value cannot have it. A whole number also passes for a Float if the
// machine converts it there.
func (a *analysis) typed(v Value, typ, kind string, converts bool) (Value, *vm.Fault) {
	if typ == "" || v.Kinds == 0 {
		return v, nil
	}
	want := a.declared(typ)
	kinds := v.Kinds & want.Kinds
	if converts && want.Kinds&vm.OfFloat != 0 && v.Kinds&vm.OfInteger != 0 {
		kinds |= vm.OfFloat
	}
	if kinds&custom != 0 && v.Type != "" && v.Type != want.Type {
		kinds &^= custom
	}
	if kinds == 0 {
		return want, vm.Mismatch(kind, strings.TrimSuffix(typ, "?"), a.Name(v))
	}
	if kinds != v.Kinds {
		v.Kinds = kinds
	}
	if kinds&custom != 0 {
		v.Type = want.Type
	}
	return v, nil
}
