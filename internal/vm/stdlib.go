package vm

import (
	"errors"

	"math"
	"math/big"
	"os"
	"regexp"
	"strconv"
	"strings"

	bc "astaria/internal/bytecode"
)

func ioFailure(err error) {
	if err == nil {
		return
	}
	kind := "IOError"
	switch {
	case errors.Is(err, os.ErrNotExist):
		kind = "FileNotFoundError"
	case errors.Is(err, os.ErrExist):
		kind = "FileExistsError"
	case errors.Is(err, os.ErrPermission):
		kind = "PermissionError"
	}
	fault(kind, "%v", err)
}
func utf8Only(args []any, index int) {
	if len(args) > index && !strings.EqualFold(asString(args[index]), "UTF-8") {
		fault("EncodingError", "Only UTF-8 is supported in this version.")
	}
}
func toInteger(v any) any {
	switch n := v.(type) {
	case string:
		i, err := strconv.ParseInt(n, 10, 64)
		if errors.Is(err, strconv.ErrRange) {
			overflow()
		}
		if err != nil {
			fault("ValueError", "Invalid Integer.")
		}
		return i
	case int64:
		return n
	case float64:
		if n >= 1<<63 || n < math.MinInt64 {
			overflow()
		}
		return int64(n)
	}
	fault("TypeError", "Invalid Integer conversion.")
	return nil
}

func toFloat(v any) any {
	s, ok := v.(string)
	if !ok {
		return number(v)
	}
	if !decimal.MatchString(s) {
		fault("ValueError", "Invalid Float.")
	}
	n, err := strconv.ParseFloat(s, 64)
	if errors.Is(err, strconv.ErrRange) {
		overflow()
	}
	if err != nil {
		fault("ValueError", "Invalid Float.")
	}
	return finite(n)
}

func toBytes(v any) any {
	xs, ok := v.(bc.List)
	if !ok {
		fault("TypeError", "Bytes requires a List.")
	}
	data := make(Bytes, len(xs))
	for i, x := range xs {
		data[i] = octet(x)
	}
	return data
}

func splitText(_ *Machine, _ *frame, args []any) any {
	s := asString(args[0])
	if len(args) == 1 {
		return stringsList(strings.Fields(s))
	}
	gap := asString(args[1])
	if gap == "" {
		fault("ValueError", "The separator cannot be empty.")
	}
	return stringsList(strings.Split(s, gap))
}

func joinText(_ *Machine, _ *frame, args []any) any {
	items := list(args[0])
	var w writer
	w.row("", len(items), asString(args[1]), "", func(i int) { w.add(Display(items[i])) })
	return w.String()
}

func textLines(_ *Machine, _ *frame, args []any) any {
	var list bc.List
	for line := range strings.FieldsFuncSeq(asString(args[0]), func(r rune) bool { return r == '\r' || r == '\n' }) {
		if strings.TrimSpace(line) != "" {
			list = append(list, line)
		}
	}
	return list
}

func repeatText(_ *Machine, _ *frame, args []any) any {
	s, n := asString(args[0]), integer(args[1])
	if n < 0 {
		fault("ValueError", "Negative repetition count.")
	}
	if s == "" {
		return ""
	}
	fitting(min(n, longest+1) * int64(len(s)))
	return strings.Repeat(s, int(n))
}

func absolute(v any) any {
	if n, ok := v.(int64); ok {
		if n < 0 {
			return unary("neg", n)
		}
		return n
	}
	return math.Abs(number(v))
}

// extreme finds the largest value, or the smallest one if sign is negative.
func extreme(args []any, sign int) any {
	items := bc.List(args)
	if len(args) == 1 && !isNumber(args[0]) {
		items = list(args[0])
	}
	if len(items) == 0 {
		fault("ValueError", "Cannot choose from an empty list.")
	}
	number(items[0])
	best := items[0]
	for _, v := range items[1:] {
		number(v)
		if compare(v, best)*sign > 0 {
			best = v
		}
	}
	return best
}

func dictionary(v any) bc.Dict {
	d, ok := v.(bc.Dict)
	if !ok {
		fault("TypeError", "Expected Dictionary.")
	}
	return d
}

func keysOf(_ *Machine, _ *frame, args []any) any {
	d := dictionary(args[0])
	keys := make(bc.List, len(d))
	for i, p := range d {
		keys[i] = p.Key
	}
	return keys
}

func getOr(_ *Machine, _ *frame, args []any) any {
	if s, ok := args[0].(*slot); ok {
		args[0] = s.v
		if d, ok := s.v.(bc.Dict); ok {
			if i := s.search(args[1]); i >= 0 {
				return d[i].Value
			}
			return args[2]
		}
	}
	d := dictionary(args[0])
	if i := find(d, args[1]); i >= 0 {
		return d[i].Value
	}
	return args[2]
}

// round works on the decimal digits Print shows, so 2.675 to two places
// gives 2.68. Halves move away from zero.
func round(args []any) any {
	digits := int64(0)
	if len(args) == 2 {
		if digits = integer(args[1]); digits < 0 || digits > 15 {
			fault("ValueError", "Decimal places must be between 0 and 15.")
		}
	}
	number(args[0])
	x, ok := args[0].(float64)
	if !ok {
		return args[0]
	}
	exact, _ := new(big.Rat).SetString(strconv.FormatFloat(x, 'g', -1, 64))
	s := exact.FloatString(int(digits))
	if len(args) == 1 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			overflow()
		}
		return n
	}
	n, _ := strconv.ParseFloat(s, 64)
	return n + 0 // avoid a negative zero
}

var decimal = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
