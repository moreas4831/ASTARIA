package vm

import (
	"slices"
	"sync"

	bc "astaria/internal/bytecode"
)

// Kinds is a set of types, one bit for each.
type Kinds uint32

const (
	OfNull Kinds = 1 << iota
	OfBoolean
	OfInteger
	OfFloat
	OfString
	OfList
	OfTuple
	OfDictionary
	OfBytes
	OfType
	OfTask
	OfStream
	OfJob
	OfError
	OfEnum
	OfStruct
	OfOmitted // an input or a bound that was left out
	OfNothing // what a task without a result gives back

	OfAnything = OfOmitted - 1
)

// samples has a few values of every kind, in the order of the bits. They reach
// every branch that depends on a type.
var samples = [...][]any{
	{nil}, {true, false}, {int64(1), int64(-1)}, {1.0, 0.5}, {"", "a"},
	{bc.List{}, bc.List{int64(1)}}, {bc.Tuple{}, bc.Tuple{int64(1)}}, {bc.Dict{}, bc.Dict{{Key: "a", Value: int64(1)}}}, {Bytes{}, Bytes{1}},
	{Type("Null")}, {bc.Task("")}, {stream{}}, {&job{}}, {&Fault{Trace: []bc.Pos{{}}, Tasks: []string{""}}},
	{bc.Enum{Type: "enum"}}, {record{typ: "struct"}}, {bc.Omitted{}}, {void{}},
}

// KindOf is the bit of a value.
func KindOf(x any) Kinds {
	switch x.(type) {
	case record:
		return OfStruct
	case bc.Enum:
		return OfEnum
	}
	for i, list := range samples {
		if typeOf(list[0]) == typeOf(x) {
			return 1 << i
		}
	}
	return OfOmitted
}

// results lists the functions that have no effect outside the program, and what
// they give back.
var results = map[string]Kinds{
	"length": OfInteger, "type": OfType, "String": OfString, "Integer": OfInteger, "Float": OfFloat, "Bytes": OfBytes,
	"text.split": OfList, "text.join": OfString, "text.lines": OfList, "text.repeat": OfString,
	"text.trim": OfString, "text.lower": OfString, "text.upper": OfString,
	"collections.keys": OfList, "collections.get": OfAnything,
	"math.sqrt": OfFloat, "math.abs": OfInteger | OfFloat, "math.max": OfInteger | OfFloat, "math.min": OfInteger | OfFloat, "math.round": OfInteger | OfFloat,
	"bitwise.not": OfInteger, "bitwise.and": OfInteger, "bitwise.or": OfInteger, "bitwise.xor": OfInteger,
	"bitwise.shift_left": OfInteger, "bitwise.shift_right": OfInteger,
	"time.parse": OfInteger, "time.format": OfString,
	"json.parse": OfAnything, "json.stringify": OfString, "csv.parse": OfList, "csv.stringify": OfString,
	"regex.matches": OfBoolean, "regex.findAll": OfList, "regex.replace": OfString,
}

// effects is the same for functions that must not be tried out.
var effects = map[string]Kinds{
	"readLine": OfString | OfNull, "os.getenv": OfString | OfNull, "os.name": OfString, "os.cwd": OfString,
	"time.now": OfInteger, "time.sleep": OfNothing, "random.integer": OfInteger, "random.float": OfFloat,
	"files.readText": OfString, "files.readBytes": OfBytes, "files.openText": OfStream, "files.openBytes": OfStream,
}

type trial struct {
	op      string
	a, b, c Kinds
}
type verdict struct {
	kinds Kinds
	fault *Fault
}

var verdicts sync.Map // from trial to verdict

// Outcome tries an operation on samples of every kind its operands can have. It
// returns the kinds that can come out, or the fault if there is always a
// TypeError. The operation itself decides, so the two can never disagree.
func Outcome(op string, operands ...Kinds) (Kinds, *Fault) {
	known, tried := results[op]
	if _, function := bc.Builtins[op]; function && !tried {
		if known = effects[op]; known == 0 {
			known = OfAnything
		}
		return known, nil
	}
	if len(operands) > 3 {
		return OfAnything, nil
	}
	t := trial{op: op}
	open := true
	for i, k := range operands {
		*[...]*Kinds{&t.a, &t.b, &t.c}[i] = k
		open = open && k == OfAnything
	}
	if open && !tried {
		return OfAnything, nil // Something always works.
	}
	if v, ok := verdicts.Load(t); ok {
		return v.(verdict).kinds, v.(verdict).fault
	}
	var v verdict
	possible := false
	args := make([]any, len(operands))
	var try func(i int)
	try = func(i int) {
		if i < len(args) {
			for bit, list := range slices.Backward(samples[:]) { // Null says the least about a mistake.
				if operands[i]&(1<<bit) != 0 {
					for _, x := range list {
						args[i] = x
						try(i + 1)
					}
				}
			}
			return
		}
		x, e := attempt(func() any { return perform(op, append([]any(nil), args...)) })
		switch {
		case e == nil:
			possible = true
			v.kinds |= KindOf(x)
		case e.Kind != "TypeError":
			possible = true
		case v.fault == nil:
			v.fault = e
		}
	}
	try(0)
	if possible {
		v.fault = nil
		if tried {
			v.kinds = known
		} else if v.kinds == 0 {
			v.kinds = OfAnything
		}
	}
	verdicts.Store(t, v)
	return v.kinds, v.fault
}

// Apply does an operation on values that are known, and returns what it raises.
func Apply(op string, args ...any) *Fault {
	_, e := attempt(func() any { return perform(op, args) })
	return e
}

// attempt catches what an operation raises.
func attempt(do func() any) (x any, e *Fault) {
	defer func() {
		if r := recover(); r != nil {
			var ok bool
			if e, ok = r.(*Fault); !ok {
				panic(r)
			}
		}
	}()
	return do(), nil
}

// perform does one operation the way the machine does.
func perform(op string, args []any) any {
	switch op {
	case "each", "pairs":
		newIterator(args, op == "pairs")
		return nil
	case "index":
		return index(args[0], args[1])
	case "slice":
		return slice(args[0], args[1], args[2])
	case "place": // a[b] as something to change
		return replace(args[0], args[1], int64(1))
	case "append":
		return (&Machine{}).update(location{mode: op}, args[0], args[1])
	case "add", "subtract", "sort", "sortDescending":
		return changed(op, args[0], args[1])
	case "integer":
		return integer(args[0])
	case "text":
		return asString(args[0])
	case "job":
		return asJob(args[0])
	}
	if run := natives[op]; run != nil {
		return run(nil, nil, args)
	}
	if len(args) == 1 {
		return unary(op, args[0])
	}
	return binary(op, args[0], args[1])
}

// Member tries to read a field of something that is not a struct.
func Member(from Kinds, name string) (Kinds, *Fault) {
	var kinds Kinds
	var fault *Fault
	for bit, list := range samples {
		if from&(1<<bit) == 0 {
			continue
		}
		if from&(1<<bit) == OfEnum && name == "value" {
			return OfAnything, nil
		}
		x, e := attempt(func() any { return field(list[0], name) })
		if e == nil {
			kinds |= KindOf(x)
		} else if fault == nil {
			fault = e
		}
	}
	if name == "context" && kinds != 0 {
		kinds |= OfError
	}
	if kinds != 0 {
		fault = nil
	}
	return kinds, fault
}

// Mismatch is the fault for a value that does not have the type it needs.
func Mismatch(kind, want, got string) *Fault {
	return &Fault{Kind: kind, Message: "Expected " + short(want) + ", got " + short(got) + "."}
}

// Named turns a built-in type into its bit, or returns 0.
func Named(typ string) Kinds {
	for i, list := range samples[:len(samples)-2] {
		if typeOf(list[0]) == typ {
			return 1 << i
		}
	}
	return 0
}

// String is the name of a type. Null only counts if there is no other.
func (k Kinds) String() string {
	for i, list := range slices.Backward(samples[:]) {
		if k&(1<<i) != 0 {
			return typeOf(list[0])
		}
	}
	return ""
}
