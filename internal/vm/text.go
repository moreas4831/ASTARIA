package vm

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	bc "astaria/internal/bytecode"
)

// Go ends the whole program when its stack or the memory is full, and no Catch
// could stop that. These limits turn both into ordinary errors.
const (
	longest = 1 << 31 // bytes in one text
	deepest = 10000   // values inside one another, when all of them are visited
)

func fitting(size int64) {
	if size > longest {
		fault("OverflowError", "The text would be longer than %d bytes.", int64(longest))
	}
}

func deeper(depth int) int {
	if depth == deepest {
		fault("RecursionError", "The value is nested more than %d levels deep.", deepest)
	}
	return depth + 1
}

// Display is the text that Print shows.
func Display(x any) string {
	switch v := x.(type) {
	case nil:
		return "null"
	case string:
		return v
	case float64:
		if size := math.Abs(v); size >= 1e-6 && size < 1e21 { // The same as in JSON.
			return strconv.FormatFloat(v, 'f', -1, 64)
		}
		return strconv.FormatFloat(v, 'g', -1, 64)
	case Type:
		return short(string(v))
	case bc.Task:
		return short(string(v))
	case bc.Enum:
		return short(v.Type) + "." + v.Name
	case record, Bytes, bc.Tuple, bc.List, bc.Dict:
		var w writer
		w.show(v, 0)
		return w.String()
	}
	return fmt.Sprint(x)
}

// quoted is how a value looks inside another one.
func quoted(x any) string {
	if s, ok := x.(string); ok {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return Display(x)
}

type writer struct{ strings.Builder }

func (w *writer) add(s string) {
	fitting(int64(w.Len()) + int64(len(s)))
	w.WriteString(s)
}

// row writes n items between two marks.
func (w *writer) row(open string, n int, gap, end string, item func(i int)) {
	w.add(open)
	for i := range n {
		if i > 0 {
			w.add(gap)
		}
		item(i)
	}
	w.add(end)
}

func (w *writer) show(x any, depth int) {
	depth = deeper(depth)
	switch v := x.(type) {
	case record:
		w.row(short(v.typ)+"(", len(v.fields), ", ", ")", func(i int) {
			w.add(asString(v.fields[i].Key) + "=")
			w.show(v.fields[i].Value, depth)
		})
	case Bytes:
		w.row("Bytes([", len(v), ", ", "])", func(i int) { w.add(strconv.Itoa(int(v[i]))) })
	case bc.Tuple:
		end := ")"
		if len(v) == 1 {
			end = ",)"
		}
		w.row("(", len(v), ", ", end, func(i int) { w.show(v[i], depth) })
	case bc.List:
		w.row("[", len(v), ", ", "]", func(i int) { w.show(v[i], depth) })
	case bc.Dict:
		w.row("{", len(v), ", ", "}", func(i int) {
			w.show(v[i].Key, depth)
			w.add(": ")
			w.show(v[i].Value, depth)
		})
	default:
		w.add(quoted(x))
	}
}

func writeJSON(v any) string {
	var w writer
	w.json(v, 0)
	return w.String()
}

func (w *writer) json(x any, depth int) {
	depth = deeper(depth)
	switch v := x.(type) {
	case record:
		w.json(v.fields, depth)
	case bc.Dict:
		w.row("{", len(v), ",", "}", func(i int) {
			w.json(asString(v[i].Key), depth)
			w.add(":")
			w.json(v[i].Value, depth)
		})
	case bc.Tuple:
		w.json(bc.List(v), depth)
	case bc.List:
		w.row("[", len(v), ",", "]", func(i int) { w.json(v[i], depth) })
	case nil, string, bool, int64, float64:
		var out strings.Builder
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		if e := enc.Encode(x); e != nil {
			fault("ValueError", "%v", e)
		}
		w.add(strings.TrimSuffix(out.String(), "\n"))
	default:
		fault("TypeError", "Cannot encode %s as JSON.", typeOf(x))
	}
}
