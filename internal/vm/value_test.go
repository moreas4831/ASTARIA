package vm

import (
	"math"
	"testing"

	bc "astaria/internal/bytecode"
)

func TestEquality(t *testing.T) {
	if equal(int64(9007199254740993), 9007199254740992.0) {
		t.Fatal("rounded large integer")
	}
	if equal(float64(1<<63), int64(math.MaxInt64)) {
		t.Fatal("rounded int64 maximum")
	}
	if !equal(float64(1<<62), int64(1<<62)) {
		t.Fatal("exact power of two")
	}
	a := put(put(nil, "x", nil), int64(1), bc.List{false, true})
	b := put(put(nil, 1.0, bc.List{false, true}), "x", nil)
	if !equal(a, b) || equal(a, replace(b, "x", int64(1))) {
		t.Fatal("dictionary equality or copy")
	}
	if !equal(a, b) {
		t.Fatal("copy changed source")
	}
}

func TestRuntimeFaults(t *testing.T) {
	for _, tt := range []struct {
		op   string
		x, y any
		kind string
	}{
		{"+", int64(math.MaxInt64), int64(1), "OverflowError"},
		{"-", int64(math.MinInt64), int64(1), "OverflowError"},
		{"*", int64(-1), int64(math.MinInt64), "OverflowError"},
		{"//", int64(math.MinInt64), int64(-1), "OverflowError"},
		{"^", int64(2), int64(63), "OverflowError"},
		{"^", int64(-1), 0.5, "ArithmeticError"},
		{"%", int64(1), int64(0), "DivisionByZeroError"},
		{"/", int64(5), 0.0, "DivisionByZeroError"},
		{"%", "x", int64(2), "TypeError"},
	} {
		t.Run(tt.op, func(t *testing.T) {
			defer func() {
				r := recover()
				if e, ok := r.(*Fault); !ok || e.Kind != tt.kind {
					t.Fatalf("got %v, want %s", r, tt.kind)
				}
			}()
			binary(tt.op, tt.x, tt.y)
		})
	}
}

// Every walk through a value has to end in an error that a program can catch.
func TestDeepValues(t *testing.T) {
	nest := func(n int) (x any) {
		x = bc.List{}
		for range n {
			x = bc.List{x}
		}
		return x
	}
	key := any(bc.Tuple{})
	for range 2 * deepest {
		key = bc.Tuple{key}
	}
	x, y := nest(2*deepest), nest(2*deepest)
	for name, walk := range map[string]func(){
		"display": func() { Display(x) },
		"json":    func() { writeJSON(x) },
		"equal":   func() { equal(x, y) },
		"key":     func() { put(nil, key, true) },
	} {
		func() {
			defer func() {
				r := recover()
				if e, ok := r.(*Fault); !ok || e.Kind != "RecursionError" {
					t.Errorf("%s: got %v", name, r)
				}
			}()
			walk()
		}()
	}
	if s := Display(nest(1000)); len(s) != 2002 || !equal(nest(1000), nest(1000)) {
		t.Error("a thousand levels are fine")
	}
}

func TestDisplayNumbers(t *testing.T) {
	for x, want := range map[float64]string{
		1500000: "1500000", 1234567.5: "1234567.5", -2.5e9: "-2500000000", 0.00001: "0.00001", 0: "0", 0.1: "0.1",
		1e20: "100000000000000000000", 1e21: "1e+21", 1e-6: "0.000001", 1e-7: "1e-07",
	} {
		if got := Display(x); got != want {
			t.Errorf("%g: got %s, want %s", x, got, want)
		}
	}
}
