package vm

import (
	"math"
	"math/rand/v2"
	"runtime"
	"strings"
	"time"

	bc "astaria/internal/bytecode"
)

// native is a function that the VM brings along.
type native func(m *Machine, f *frame, args []any) any

// natives has every name in bytecode.Builtins, except for those on files.
var natives map[string]native

func init() {
	natives = map[string]native{
		"length":         func(_ *Machine, _ *frame, a []any) any { return length(a[0]) },
		"type":           func(_ *Machine, _ *frame, a []any) any { return Type(typeOf(a[0])) },
		"String":         func(_ *Machine, _ *frame, a []any) any { return Display(a[0]) },
		"Integer":        func(_ *Machine, _ *frame, a []any) any { return toInteger(a[0]) },
		"Float":          func(_ *Machine, _ *frame, a []any) any { return toFloat(a[0]) },
		"Bytes":          func(_ *Machine, _ *frame, a []any) any { return toBytes(a[0]) },
		"waitForResults": func(m *Machine, _ *frame, a []any) any { return m.results(a) },
		"readLine": func(m *Machine, f *frame, _ []any) any {
			f.guard(bc.NoInput, "standard input")
			return m.nextInput()
		},

		"text.split":  splitText,
		"text.join":   joinText,
		"text.lines":  textLines,
		"text.repeat": repeatText,
		"text.trim":   func(_ *Machine, _ *frame, a []any) any { return strings.TrimSpace(asString(a[0])) },
		"text.lower":  func(_ *Machine, _ *frame, a []any) any { return strings.ToLower(asString(a[0])) },
		"text.upper":  func(_ *Machine, _ *frame, a []any) any { return strings.ToUpper(asString(a[0])) },

		"collections.keys": keysOf,
		"collections.get":  getOr,

		"math.sqrt":  func(_ *Machine, _ *frame, a []any) any { return finite(math.Sqrt(number(a[0]))) },
		"math.abs":   func(_ *Machine, _ *frame, a []any) any { return absolute(a[0]) },
		"math.max":   func(_ *Machine, _ *frame, a []any) any { return extreme(a, 1) },
		"math.min":   func(_ *Machine, _ *frame, a []any) any { return extreme(a, -1) },
		"math.round": func(_ *Machine, _ *frame, a []any) any { return round(a) },

		"bitwise.not":         func(_ *Machine, _ *frame, a []any) any { return ^integer(a[0]) },
		"bitwise.and":         func(_ *Machine, _ *frame, a []any) any { return integer(a[0]) & integer(a[1]) },
		"bitwise.or":          func(_ *Machine, _ *frame, a []any) any { return integer(a[0]) | integer(a[1]) },
		"bitwise.xor":         func(_ *Machine, _ *frame, a []any) any { return integer(a[0]) ^ integer(a[1]) },
		"bitwise.shift_left":  func(_ *Machine, _ *frame, a []any) any { return shiftLeft(integer(a[0]), integer(a[1])) },
		"bitwise.shift_right": func(_ *Machine, _ *frame, a []any) any { return integer(a[0]) >> places(a[1]) },

		"os.name":   func(*Machine, *frame, []any) any { return runtime.GOOS },
		"os.cwd":    workingFolder,
		"os.getenv": environment,

		"time.now":    func(*Machine, *frame, []any) any { return time.Now().UnixMilli() },
		"time.parse":  parseTime,
		"time.format": formatTime,
		"time.sleep":  sleep,

		"random.float":   func(*Machine, *frame, []any) any { return rand.Float64() },
		"random.integer": randomInteger,

		"json.parse":     parseJSON,
		"json.stringify": func(_ *Machine, _ *frame, a []any) any { return writeJSON(a[0]) },
		"csv.parse":      parseCSV,
		"csv.stringify":  writeCSV,

		"regex.matches": func(_ *Machine, _ *frame, a []any) any { return expression(a[0]).MatchString(asString(a[1])) },
		"regex.findAll": func(_ *Machine, _ *frame, a []any) any {
			return stringsList(expression(a[0]).FindAllString(asString(a[1]), -1))
		},
		"regex.replace": func(_ *Machine, _ *frame, a []any) any {
			return expression(a[0]).ReplaceAllString(asString(a[1]), asString(a[2]))
		},

		"network.lookup": lookupHost,
		"http.get":       func(m *Machine, f *frame, a []any) any { return m.request(f, "GET", a) },
		"http.post":      func(m *Machine, f *frame, a []any) any { return m.request(f, "POST", a) },
	}
}

func (m *Machine) builtin(f *frame, name string, args []any) any {
	if run := natives[name]; run != nil {
		return run(m, f, args)
	}
	if strings.HasPrefix(name, "files.") {
		return m.fileOp(f, name, args)
	}
	panic("unknown builtin " + name)
}
