package vm

import (
	"fmt"
	"math"
	"slices"
	"strings"

	bc "astaria/internal/bytecode"
	"astaria/internal/injection"
)

// Containers are values, so one that the program can reach twice must not
// change. A slot whose storage nobody else can reach is private, and updates
// happen in place. Handing out the value publishes it, and the next update
// copies it first.
func (s *slot) publish() any {
	s.private = false
	return s.v
}

func (s *slot) assign(v any) {
	s.v = v
	s.private = false
	s.deferred = false
	s.keys = nil
	s.searched = 0
}

// search finds a key in the dictionary of a slot. Once the searches have cost
// more than an index would, it makes one, which stays until the next assign.
func (s *slot) search(k any) int {
	d := s.v.(bc.Dict)
	if s.keys == nil {
		if s.searched <= 4*len(d) || len(d) < 16 {
			i := find(d, k)
			if s.searched += i + 1; i < 0 {
				s.searched += len(d)
			}
			return i
		}
		s.keys = make(map[any]int, len(d))
		for i, p := range d {
			s.keys[canonical(p.Key)] = i
		}
	}
	checkKey(k)
	if i, ok := s.keys[canonical(k)]; ok {
		return i
	}
	return -1
}

type tupleKey string

// canonical gives equal keys the same Go value, which a Go map can hold.
func canonical(k any) any {
	switch v := k.(type) {
	case float64:
		if v == math.Trunc(v) && v >= math.MinInt64 && v < math.MaxInt64 {
			return int64(v)
		}
	case bc.Tuple:
		var b strings.Builder
		for _, e := range v {
			e = canonical(e)
			fmt.Fprintf(&b, "%T%q", e, fmt.Sprint(e))
		}
		return tupleKey(b.String())
	}
	return k
}

// borrows tells whether the value being loaded is only looked at: the code
// goes straight to an instruction that takes something out of the container,
// and nothing before that can run a task or change a variable.
func (m *Machine) borrows(f *frame, code []bc.Instr) bool {
	above := 0 // values on the stack over the container
	for i := range code {
		switch in := &code[i]; in.Op {
		case bc.Const:
			if injection.In(in.Arg) {
				return false
			}
			above++
		case bc.Load:
			if m.commands(f, in.Arg.(bc.Binding)) {
				return false
			}
			above++
		case bc.Index:
			if above < 2 {
				return above == 1
			}
			above--
		case bc.Binary:
			if above < 2 {
				return above == 1 && in.Arg == "contains" || above == 0 && in.Arg == "in"
			}
			above--
		case bc.Unary:
			if above == 0 {
				return in.Arg == "empty"
			}
		case bc.TupleOf:
			if above < in.N {
				return false
			}
			above += 1 - in.N
		case bc.CallValue:
			site := in.Arg.(bc.CallSite)
			if site.Task != "" || site.Indirect || len(site.Spread) > 0 {
				return false
			}
			switch {
			case site.Name == "length" && above > 0:
			case site.Name == "length":
				return true
			default:
				return site.Name == "collections.get" && above == 2
			}
		default:
			return false
		}
	}
	return false
}

// commands tells whether loading a variable may run commands in its text.
func (m *Machine) commands(f *frame, b bc.Binding) bool {
	if b.Global == "" {
		return f.locals[b.Slot].deferred
	}
	s := m.globals[b.Global]
	return s == nil || s.deferred
}

// steady tells whether nothing can change the root of a path while its
// indexes are evaluated.
func (m *Machine) steady(f *frame, code []bc.Instr) bool {
	for i := range code {
		switch in := &code[i]; in.Op {
		case bc.Const:
			if injection.In(in.Arg) {
				return false
			}
		case bc.Load:
			if m.commands(f, in.Arg.(bc.Binding)) {
				return false
			}
		case bc.Index, bc.Binary, bc.Unary, bc.TupleOf:
		case bc.CallValue:
			if site := in.Arg.(bc.CallSite); site.Name != "length" || site.Task != "" || site.Indirect || len(site.Spread) > 0 {
				return false
			}
		case bc.Prepare:
			if in.Arg.(bc.Path).Mode != "prefix" {
				return true
			}
		default:
			return false
		}
	}
	return false
}

// storeOne updates a target without struct fields, and copies only what the
// program can still reach another way. It leaves the rest to update.
func (m *Machine) storeOne(l location, v any) bool {
	s := l.root
	if len(l.steps) == 0 {
		switch l.mode {
		case "set", "stream":
			s.assign(checkType(v, s.typ))
			return true
		case "append":
			switch a := s.v.(type) {
			case bc.List:
				if !s.private {
					a = slices.Clone(a)
				}
				s.v = append(a, v)
			case Bytes:
				b := octet(v)
				if !s.private {
					a = slices.Clone(a)
				}
				s.v = append(a, b)
			default:
				return false
			}
			s.private = true
			return true
		}
		return false
	}
	if slices.ContainsFunc(l.steps, func(s step) bool { return s.field != "" }) || len(l.steps) == 1 && l.mode == "remove" {
		return false
	}
	key := l.steps[0].key
	switch s.v.(type) {
	case bc.List, bc.Dict:
	default:
		return false
	}
	if len(l.steps) > 1 || l.mode != "set" {
		v = m.update(location{steps: l.steps[1:], mode: l.mode}, index(s, key), v)
	}
	switch a := s.v.(type) {
	case bc.List:
		i := offset(key, len(a))
		if !s.private {
			a = slices.Clone(a)
		}
		a[i] = v
		s.v = a
	case bc.Dict:
		i := s.search(key)
		if !s.private {
			a = slices.Clone(a)
		}
		if i >= 0 {
			a[i].Value = v
		} else {
			if s.keys != nil {
				s.keys[canonical(key)] = len(a)
			}
			a = append(a, bc.Pair{Key: key, Value: v})
		}
		s.v = a
	}
	s.private = true
	return true
}
