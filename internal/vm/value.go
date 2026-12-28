package vm

import (
	"math"
	"math/big"
	"slices"
	"strings"
	"unicode/utf8"

	bc "astaria/internal/bytecode"
)

type Type string
type void struct{}
type Bytes []byte
type record struct {
	typ    string
	fields bc.Dict
}

func short(s string) string {
	_, n, ok := strings.Cut(s, "/")
	if ok {
		return n
	}
	return s
}

func typeOf(x any) string {
	switch x.(type) {
	case nil:
		return "Null"
	case bool:
		return "Boolean"
	case int64:
		return "Integer"
	case float64:
		return "Float"
	case string:
		return "String"
	case bc.List:
		return "List"
	case bc.Tuple:
		return "Tuple"
	case Bytes:
		return "Bytes"
	case record:
		return x.(record).typ
	case bc.Enum:
		return x.(bc.Enum).Type
	case bc.Task:
		return "Task"
	case stream:
		return "Stream"
	case *job:
		return "Job"
	case bc.Dict:
		return "Dictionary"
	case *Fault:
		return "Error"
	case Type:
		return "Type"
	case void:
		return "no value"
	}
	return "unknown"
}
func fits(x any, typ string) bool {
	return typ == "" || x == nil && strings.HasSuffix(typ, "?") || typeOf(x) == strings.TrimSuffix(typ, "?")
}
func checkType(x any, t string) any {
	if fits(x, t) {
		return x
	}
	if n, ok := x.(int64); ok && strings.TrimSuffix(t, "?") == "Float" {
		return float64(n)
	}
	fault("TypeError", "Expected %s, got %s.", short(t), short(typeOf(x)))
	return nil
}
func asString(x any) string {
	v, ok := x.(string)
	if !ok {
		fault("TypeError", "Expected String, got %s.", typeOf(x))
	}
	return v
}
func integer(x any) int64 {
	n, ok := x.(int64)
	if !ok {
		fault("TypeError", "Expected Integer, got %s.", typeOf(x))
	}
	return n
}
func boolean(x any) bool {
	v, ok := x.(bool)
	if !ok {
		fault("TypeError", "Expected Boolean, got %s.", typeOf(x))
	}
	return v
}
func number(x any) float64 {
	switch v := x.(type) {
	case int64:
		return float64(v)
	case float64:
		return v
	}
	fault("TypeError", "Expected a number, got %s.", typeOf(x))
	return 0
}
func isNumber(x any) bool {
	switch x.(type) {
	case int64, float64:
		return true
	}
	return false
}
func compare(a, b any) int {
	if s, ok := a.(string); ok {
		return strings.Compare(s, asString(b))
	}
	// Do not round a large integer when comparing it to a float.
	if i, ok := a.(int64); ok {
		if j, ok := b.(int64); ok {
			if i < j {
				return -1
			}
			if i > j {
				return 1
			}
			return 0
		}
		return new(big.Float).SetInt64(i).Cmp(big.NewFloat(number(b)))
	}
	if _, ok := b.(int64); ok {
		return -compare(b, a)
	}
	x, y := number(a), number(b)
	if x < y {
		return -1
	}
	if x > y {
		return 1
	}
	return 0
}
func equal(a, b any) bool { return same(a, b, 0) }

func same(a, b any, depth int) bool {
	if isNumber(a) && isNumber(b) {
		return compare(a, b) == 0
	}
	depth = deeper(depth)
	switch x := a.(type) {
	case stream:
		y, ok := b.(stream)
		return ok && x.path == y.path && x.mode == y.mode && x.pos == y.pos &&
			x.binary == y.binary && x.closed == y.closed
	case bc.Tuple:
		y, ok := b.(bc.Tuple)
		return ok && same(bc.List(x), bc.List(y), depth)
	case Bytes:
		y, ok := b.(Bytes)
		return ok && string(x) == string(y)
	case record:
		y, ok := b.(record)
		return ok && x.typ == y.typ && same(x.fields, y.fields, depth)
	case bc.List:
		y, ok := b.(bc.List)
		if !ok || len(x) != len(y) {
			return false
		}
		for i, v := range x {
			if !same(v, y[i], depth) {
				return false
			}
		}
		return true
	case bc.Dict:
		y, ok := b.(bc.Dict)
		if !ok || len(x) != len(y) {
			return false
		}
		for _, v := range x {
			i := find(y, v.Key)
			if i < 0 || !same(v.Value, y[i].Value, depth) {
				return false
			}
		}
		return true
	}
	return a == b
}
func checkKey(k any) { checkPart(k, 0) }

func checkPart(k any, depth int) {
	switch v := k.(type) {
	case bc.Tuple:
		depth = deeper(depth)
		for _, e := range v {
			checkPart(e, depth)
		}
	case string, int64, float64, bool, nil, Type, bc.Enum:
	default:
		fault("TypeError", "Invalid dictionary key %s.", typeOf(k))
	}
}
func find(d bc.Dict, k any) int {
	checkKey(k)
	for i, p := range d {
		if equal(p.Key, k) {
			return i
		}
	}
	return -1
}
func put(d bc.Dict, k, v any) bc.Dict {
	if i := find(d, k); i >= 0 {
		d[i].Value = v
		return d
	}
	return append(d, bc.Pair{Key: k, Value: v})
}
func offset(x any, n int) int {
	i := integer(x)
	if i < 0 {
		i += int64(n)
	}
	if i < 0 || i >= int64(n) {
		fault("IndexError", "Index %v is outside a sequence of length %d.", x, n)
	}
	return int(i)
}
func index(x, key any) any {
	switch v := x.(type) {
	case *slot:
		if d, ok := v.v.(bc.Dict); ok {
			i := v.search(key)
			if i < 0 {
				missing(key)
			}
			return d[i].Value
		}
		return index(v.v, key)
	case bc.Tuple:
		return v[offset(key, len(v))]
	case Bytes:
		return int64(v[offset(key, len(v))])
	case string:
		r := []rune(v)
		return string(r[offset(key, len(r))])
	case bc.List:
		return v[offset(key, len(v))]
	case bc.Dict:
		i := find(v, key)
		if i < 0 {
			missing(key)
		}
		return v[i].Value
	}
	fault("TypeError", "Cannot index %s.", typeOf(x))
	return nil
}
func missing(key any) { fault("KeyError", "The key %s does not exist.", quoted(key)) }

// Containers are immutable once visible to the program. Replace the modified
// container so passing a list or dictionary cannot mutate the caller's value.
func replace(x, key, value any) any {
	switch v := x.(type) {
	case Bytes:
		r := append(Bytes(nil), v...)
		r[offset(key, len(r))] = octet(value)
		return r
	case bc.List:
		r := append(bc.List(nil), v...)
		r[offset(key, len(r))] = value
		return r
	case bc.Dict:
		return put(append(bc.Dict(nil), v...), key, value)
	}
	fault("TypeError", "Cannot modify an item in %s.", typeOf(x))
	return nil
}
func contains(a, b any) bool {
	switch v := a.(type) {
	case *slot:
		if _, ok := v.v.(bc.Dict); ok {
			return v.search(b) >= 0
		}
		return contains(v.v, b)
	case bc.Tuple:
		return contains(bc.List(v), b)
	case string:
		return strings.Contains(v, asString(b))
	case bc.List:
		for _, x := range v {
			if equal(x, b) {
				return true
			}
		}
		return false
	case bc.Dict:
		return find(v, b) >= 0
	}
	fault("TypeError", "Cannot search %s.", typeOf(a))
	return false
}
func length(x any) int64 {
	switch v := x.(type) {
	case *slot:
		return length(v.v)
	case bc.Tuple:
		return int64(len(v))
	case Bytes:
		return int64(len(v))
	case string:
		return int64(utf8.RuneCountInString(v))
	case bc.List:
		return int64(len(v))
	case bc.Dict:
		return int64(len(v))
	}
	fault("TypeError", "Cannot take the length of %s.", typeOf(x))
	return 0
}
func unary(op string, x any) any {
	switch op {
	case "not":
		return !boolean(x)
	case "bool":
		return boolean(x)
	case "overflow":
		overflow()
	case "spread":
		return list(x)
	case "format":
		return Display(x)
	case "pos":
		number(x)
		return x
	case "neg":
		if i, ok := x.(int64); ok {
			if i == math.MinInt64 {
				overflow()
			}
			return -i
		}
		return -number(x)
	case "blank":
		return strings.TrimSpace(asString(x)) == ""
	case "empty":
		return length(x) == 0
	}
	panic("invalid unary operator")
}

func overflow() { fault("OverflowError", "Numeric overflow.") }
func finite(x float64) float64 {
	if math.IsInf(x, 0) {
		overflow()
	}
	if math.IsNaN(x) {
		fault("ArithmeticError", "Result is not a real number.")
	}
	return x
}
func mult(i, j int64) int64 {
	k := i * j
	if i != 0 && (k/i != j || i == -1 && j == math.MinInt64) {
		overflow()
	}
	return k
}
func binary(op string, a, b any) any {
	switch op {
	case "==":
		return equal(a, b)
	case "!=":
		return !equal(a, b)
	case "<":
		return compare(a, b) < 0
	case ">":
		return compare(a, b) > 0
	case "<=":
		return compare(a, b) <= 0
	case ">=":
		return compare(a, b) >= 0
	case "oneOf":
		return contains(list(b), a)
	case "in":
		return contains(b, a)
	case "contains":
		return contains(a, b)
	case "startsWith":
		return strings.HasPrefix(asString(a), asString(b))
	case "endsWith":
		return strings.HasSuffix(asString(a), asString(b))
	case "xor":
		return boolean(a) != boolean(b)
	case "isType":
		return fits(a, asString(b))
	case "+":
		switch s := a.(type) {
		case bc.Tuple:
			t, ok := b.(bc.Tuple)
			if !ok {
				fault("TypeError", "Expected Tuple.")
			}
			return slices.Concat(s, t)
		case string:
			t := asString(b)
			fitting(int64(len(s)) + int64(len(t)))
			return s + t
		case bc.List:
			t, ok := b.(bc.List)
			if !ok {
				fault("TypeError", "Expected List.")
			}
			return slices.Concat(s, t)
		}
	}
	i, whole := a.(int64)
	j, both := b.(int64)
	divides := op == "/" || op == "//" || op == "%"
	if whole && both {
		if divides && j == 0 {
			divisionByZero()
		}
		if op != "/" && (op != "^" || j >= 0) {
			return integers(op, i, j)
		}
	} else if op == "%" {
		fault("TypeError", "Remainder requires integers.")
	}
	x, y := number(a), number(b)
	if divides && y == 0 {
		divisionByZero()
	}
	return floats(op, x, y)
}

func divisionByZero() { fault("DivisionByZeroError", "Division by zero.") }

func integers(op string, i, j int64) int64 {
	switch op {
	case "+":
		k := i + j
		if (j > 0 && k < i) || (j < 0 && k > i) {
			overflow()
		}
		return k
	case "-":
		k := i - j
		if (j < 0 && k < i) || (j > 0 && k > i) {
			overflow()
		}
		return k
	case "*":
		return mult(i, j)
	case "//", "%":
		if i == math.MinInt64 && j == -1 && op == "//" {
			overflow()
		}
		q, r := i/j, i%j
		if r != 0 && (r < 0) != (j < 0) {
			q--
			r += j
		}
		if op == "%" {
			return r
		}
		return q
	case "^":
		return power(i, j)
	}
	panic("invalid binary operator")
}

func power(i, j int64) int64 {
	result := int64(1)
	for j > 0 {
		if j&1 == 1 {
			result = mult(result, i)
		}
		j >>= 1
		if j != 0 {
			i = mult(i, i)
		}
	}
	return result
}

func floats(op string, x, y float64) float64 {
	switch op {
	case "+":
		return finite(x + y)
	case "-":
		return finite(x - y)
	case "*":
		return finite(x * y)
	case "/":
		return finite(x / y)
	case "//":
		return finite(math.Floor(x / y))
	case "^":
		return finite(math.Pow(x, y))
	}
	panic("invalid binary operator")
}
