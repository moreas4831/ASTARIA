package bytecode

import "testing"

func TestMalformedFrame(t *testing.T) {
	item := IterSpec{Slot: 0, Key: 1, Value: -1}
	value := Instr{Op: Const, Arg: int64(1)}
	ret := Instr{Op: ReturnVoid}
	next := Instr{Op: Next, N: 5, Arg: item}
	for name, f := range map[string]*Func{
		"value as target":          {Code: []Instr{value, value, {Op: Commit, N: 1}, ret}},
		"value as path":            {Code: []Instr{value, {Op: Prepare, N: 1, Arg: Path{Continue: true, Mode: "set", Keys: []string{"key"}}}, value, {Op: Commit, N: 1}, ret}},
		"value as stream":          {Code: []Instr{value, {Op: CallDiscard, N: 1, Arg: CallSite{Name: "files.close"}}, ret}},
		"leaked target":            {Code: []Instr{{Op: Prepare, Arg: Path{Mode: "set"}}, {Op: Return}}},
		"target across branch":     {Code: []Instr{value, {Op: JumpFalse, N: 4}, value, {Op: Jump, N: 5}, {Op: Prepare, Arg: Path{Mode: "set"}}, value, {Op: Commit, N: 1}, ret}},
		"dirty leave":              {Code: []Instr{value, {Op: Leave, N: 2}, {Op: Return}}},
		"missing original":         {Params: []string{"a"}, Post: 1, Code: []Instr{ret, {Op: Original}, {Op: CheckPost}, {Op: Finish}}},
		"bypassed snapshot":        {Post: 3, Code: []Instr{{Op: Jump, N: 2}, {Op: Snapshot}, ret, {Op: Finish}}},
		"missing caught error":     {Code: []Instr{{Op: Reraise}}},
		"unbound stream":           {Code: []Instr{{Op: Close}, ret}},
		"unknown global":           {Code: []Instr{{Op: Load, Arg: Binding{Global: "main.astr\x00ghost"}}, {Op: Return}}},
		"unknown type":             {Code: []Instr{value, {Op: Bind, Arg: Binding{Type: "Bogus"}}, ret}},
		"repeat arity":             {Code: []Instr{value, value, {Op: Repeat, N: 2, Arg: item}, next, {Op: Jump, N: 3}, ret}},
		"skipped iterator":         {Code: []Instr{{Op: Jump, N: 3}, value, {Op: Repeat, N: 1, Arg: item}, next, {Op: Jump, N: 3}, ret}},
		"damaged iterator":         {Code: []Instr{value, {Op: Repeat, N: 1, Arg: item}, {Op: Next, N: 6, Arg: item}, value, {Op: Bind, Arg: Binding{}}, {Op: Jump, N: 2}, ret}},
		"iterator as target":       {Code: []Instr{value, {Op: Repeat, N: 1, Arg: item}, {Op: Next, N: 7, Arg: item}, {Op: Prepare, Arg: Path{Mode: "set"}}, value, {Op: Commit, N: 1}, {Op: Jump, N: 2}, ret}},
		"fallthrough into finally": {Cleanups: []Cleanup{{0, 2, 3}}, Code: []Instr{value, {Op: Bind, Arg: Binding{}}, {Op: EndCleanup}, ret}},
		"fallthrough into catch":   {Handlers: []Handler{{Start: 0, End: 2, Target: 2, Limit: 3, Slot: 1, Kind: "Error"}}, Code: []Instr{value, {Op: Bind, Arg: Binding{}}, {Op: Leave, N: 3}, ret}},
	} {
		t.Run(name, func(t *testing.T) {
			f.Name = "Check"
			f.ID = "0/Check"
			f.Slots = 2
			for j := range f.Code {
				f.Code[j].Pos = Pos{File: "main.astr", Line: j + 1, Column: 1}
			}
			m := &Module{Path: "main.astr", Tasks: []*Func{f}}
			p := &Program{Main: m, Modules: []*Module{m}}
			if err := p.Verify(); err == nil {
				t.Error("accepted malformed program")
			}
		})
	}
}
