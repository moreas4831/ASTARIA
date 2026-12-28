package bytecode

import "testing"

func TestVerify(t *testing.T) {
	for name, code := range map[string][]Instr{
		"empty":          nil,
		"negative arity": {{Op: ListOf, N: -1}, {Op: Return}},
		"underflow":      {{Op: Binary}, {Op: Return}},
		"dirty exit":     {{Op: Const}, {Op: ReturnVoid}},
		"invalid jump":   {{Op: Jump, N: 4}},
		"fallthrough":    {{Op: Const}},
		"unknown":        {{Op: 255}},
		"join":           {{Op: Const}, {Op: JumpFalse, N: 3}, {Op: Const}, {Op: ReturnVoid}},
		"loop":           {{Op: Const}, {Op: Jump, N: 0}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := Verify(&Func{Code: code}); err == nil {
				t.Fatal("accepted invalid bytecode")
			}
		})
	}
	f := &Func{Code: []Instr{{Op: Const}, {Op: JumpFalse, N: 3}, {Op: Jump, N: 0}, {Op: ReturnVoid}}}
	if err := Verify(f); err != nil {
		t.Fatal(err)
	}
	f.Handlers = []Handler{{Start: 0, End: 1, Target: 3, Slot: -1}}
	if err := Verify(f); err != nil {
		t.Fatal(err)
	}
	f.Handlers[0].Target = 1
	if err := Verify(f); err == nil {
		t.Fatal("accepted handler requiring a non-empty stack")
	}
}
