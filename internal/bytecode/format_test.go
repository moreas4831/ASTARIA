package bytecode

import (
	"bytes"
	"hash/crc32"
	"os"
	"testing"
)

func TestRoundTripAndVerification(t *testing.T) {
	pos := Pos{File: "main.astr", Line: 1, Column: 1}
	fn := &Func{Name: "<module>", Code: []Instr{{Op: Jump, N: 1, Pos: pos}, {Op: ReturnVoid, Pos: pos}}}
	m := &Module{Path: pos.File, Init: []Section{{Body: fn}}}
	raw, e := Encode(&Program{Main: m, Modules: []*Module{m}})
	if e != nil {
		t.Fatal(e)
	}
	p, e := Decode(raw)
	if e != nil {
		t.Fatal(e)
	}
	second, e := Encode(p)
	if e != nil || !bytes.Equal(second, raw) {
		t.Fatal("unstable encoding", e)
	}
	code := le.Uint64(raw[header+20+4:])
	for _, index := range []uint64{header, header + 4, header + 6, header + 12, code, code + 1, code + 2, code + 4} {
		bad := bytes.Clone(raw)
		bad[index] = 255
		le.PutUint32(bad[len(bad)-4:], crc32.ChecksumIEEE(bad[:len(bad)-4]))
		if _, e := Decode(bad); e == nil {
			t.Errorf("accepted invalid byte %d", index)
		}
	}
}
func FuzzDecode(f *testing.F) {
	f.Add([]byte("SLBC"))
	for _, v := range []string{"v1", "v2", "v3"} {
		raw, e := os.ReadFile("../../cmd/astaria/testdata/slbc060/" + v + ".slbc")
		if e != nil {
			f.Fatal(e)
		}
		f.Add(raw)
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		// Exercise the validator beyond the checksum even after a mutation.
		if len(raw) >= directory+4 {
			raw = bytes.Clone(raw)
			le.PutUint32(raw[len(raw)-4:], crc32.ChecksumIEEE(raw[:len(raw)-4]))
		}
		_, _ = Decode(raw)
	})
}

func TestExtendedOperands(t *testing.T) {
	pos := Pos{File: "main.astr", Line: 1, Column: 1}
	f := &Func{Name: "<module>", Code: []Instr{
		{Op: Const, Arg: "1e400", Pos: pos},
		{Op: Unary, Arg: "overflow", Pos: pos},
		{Op: Return, Pos: pos},
	}}
	m := &Module{Path: pos.File, Init: []Section{{Body: f}}}
	raw, e := Encode(&Program{Main: m, Modules: []*Module{m}})
	if e != nil {
		t.Fatal(e)
	}
	if le.Uint16(raw[6:]) != 2 {
		t.Fatal("missing version marker")
	}
	if _, e := Decode(raw); e != nil {
		t.Fatal(e)
	}
	le.PutUint16(raw[6:], 1)
	le.PutUint32(raw[len(raw)-4:], crc32.ChecksumIEEE(raw[:len(raw)-4]))
	if _, e := Decode(raw); e == nil {
		t.Fatal("accepted extended operand under version 1")
	}
}

// Programs that use additions from 1.0.0 must not reach an older runner.
func TestVersionFour(t *testing.T) {
	pos := Pos{File: "main.astr", Line: 1, Column: 1}
	one, text := Instr{Op: Const, Arg: int64(1), Pos: pos}, Instr{Op: Const, Arg: "a", Pos: pos}
	ret := Instr{Op: ReturnVoid, Pos: pos}
	b := Binding{Slot: 0}
	target := func(mode string) []Instr {
		return []Instr{one, {Op: Bind, Arg: b, Pos: pos}, {Op: Prepare, Arg: Path{Root: b, Mode: mode}, Pos: pos}, one, {Op: Commit, N: 1, Pos: pos}, ret}
	}
	call := func(n int, name string) []Instr {
		code := []Instr{}
		for range n {
			code = append(code, text)
		}
		return append(code, Instr{Op: CallDiscard, N: n, Arg: CallSite{Name: name}, Pos: pos}, ret)
	}
	for _, tc := range []struct {
		version uint16
		code    []Instr
	}{
		{4, target("add")}, {4, target("subtract")}, {4, target("sort")}, {4, target("sortDescending")}, {1, target("set")},
		{4, []Instr{text, text, {Op: Binary, Arg: "startsWith", Pos: pos}, {Op: Bind, Arg: b, Pos: pos}, ret}},
		{4, []Instr{text, {Op: Print, N: 1, Arg: PrintSpec{NoLF: true, Ask: true}, Pos: pos}, ret}},
		{1, []Instr{text, {Op: Print, N: 1, Arg: PrintSpec{NoLF: true}, Pos: pos}, ret}},
		{4, call(2, "text.split")}, {1, call(1, "text.split")}, {4, call(1, "text.trim")}, {4, call(2, "math.max")}, {4, call(1, "collections.keys")},
	} {
		m := &Module{Path: pos.File, Init: []Section{{Body: &Func{Name: "<module>", Slots: 1, Code: tc.code}}}}
		raw, err := Encode(&Program{Main: m, Modules: []*Module{m}})
		if err != nil {
			t.Fatal(err, tc.code)
		}
		if got := le.Uint16(raw[6:]); got != tc.version {
			t.Fatalf("version %d, want %d: %v", got, tc.version, tc.code)
		}
		if tc.version == 1 {
			if bytes.Contains(raw, []byte(`"Ask"`)) {
				t.Fatal("an older reader rejects the new field")
			}
			continue
		}
		if _, err := Decode(raw); err != nil {
			t.Fatal(err)
		}
		le.PutUint16(raw[6:], 3)
		le.PutUint32(raw[len(raw)-4:], crc32.ChecksumIEEE(raw[:len(raw)-4]))
		if _, err := Decode(raw); err == nil {
			t.Fatal("accepted under version 3", tc.code)
		}
	}
}

func TestEnglishOperands(t *testing.T) {
	pos := Pos{File: "english.astr", Line: 1, Column: 1}
	for _, op := range []Instr{
		{Op: Binary, Arg: "oneOf", Pos: pos},
		{Op: CallValue, N: 2, Arg: CallSite{Name: "waitForResults"}, Pos: pos},
	} {
		f := &Func{Name: "<module>", Code: []Instr{
			{Op: Const, Arg: int64(1), Pos: pos}, {Op: Const, Arg: int64(2), Pos: pos}, op, {Op: Return, Pos: pos},
		}}
		m := &Module{Path: pos.File, Init: []Section{{Body: f}}}
		raw, err := Encode(&Program{Main: m, Modules: []*Module{m}})
		if err != nil {
			t.Fatal(err)
		}
		if le.Uint16(raw[6:]) != 3 {
			t.Fatal("expected version 3", op)
		}
		if _, err := Decode(raw); err != nil {
			t.Fatal(err)
		}
		le.PutUint16(raw[6:], 2)
		le.PutUint32(raw[len(raw)-4:], crc32.ChecksumIEEE(raw[:len(raw)-4]))
		if _, err := Decode(raw); err == nil {
			t.Fatal("accepted new operand under version 2", op)
		}
		if op.Op == CallValue {
			// The operand table stores JSON. Pad the shorter legacy name
			// with whitespace so the original section lengths stay valid.
			old := bytes.Replace(raw, []byte(`"waitForResults"`), []byte(`"resultsOf"     `), 1)
			le.PutUint32(old[len(old)-4:], crc32.ChecksumIEEE(old[:len(old)-4]))
			p, err := Decode(old)
			if err != nil {
				t.Fatal(err)
			}
			if p.Main.Init[0].Body.Code[2].Arg.(CallSite).Name != "waitForResults" {
				t.Fatal("legacy builtin was not migrated")
			}
		}
	}
}

func TestKeptNames(t *testing.T) {
	pos := Pos{File: "main.astr", Line: 1, Column: 1}
	build := func(names bool, b Binding) error {
		task := &Func{Name: "T", ID: "0/T", Pos: pos, Params: []string{"n"}, Required: 1, Slots: 2, Code: []Instr{{Op: ReturnVoid, Pos: pos}}, Keeps: []Binding{b}}
		body := &Func{Name: "<module>", Code: []Instr{{Op: Const, Arg: int64(1), Pos: pos}, {Op: Bind, Arg: Binding{Global: pos.File + "\x00x"}, Pos: pos}, {Op: ReturnVoid, Pos: pos}}}
		m := &Module{Path: pos.File, Init: []Section{{Body: body}}, Tasks: []*Func{task}}
		raw, err := Encode(&Program{Main: m, Modules: []*Module{m}, Names: names})
		if err != nil {
			return err
		}
		p, err := Decode(raw)
		if err == nil && (len(p.Main.Tasks[0].Keeps) != 1 || p.Main.Tasks[0].Keeps[0] != b) {
			t.Error("lost", b)
		}
		return err
	}
	for _, good := range []Binding{{Slot: 0}, {Global: pos.File + "\x00x"}} {
		if err := build(true, good); err != nil {
			t.Error(good, err)
		}
		if build(false, good) == nil {
			t.Error("accepted without the version", good)
		}
	}
	for _, bad := range []Binding{{Slot: 1}, {Slot: -1}, {Global: "x"}} {
		if build(true, bad) == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestNameTables(t *testing.T) {
	pos := Pos{File: "main.astr", Line: 1, Column: 1}
	build := func(names bool, n Local) error {
		fn := &Func{Name: "<module>", Slots: 1, Code: []Instr{{Op: Jump, N: 1, Pos: pos}, {Op: ReturnVoid, Pos: pos}}, Names: []Local{n}}
		m := &Module{Path: pos.File, Init: []Section{{Body: fn}}}
		raw, err := Encode(&Program{Main: m, Modules: []*Module{m}, Names: names})
		if err != nil {
			return err
		}
		p, err := Decode(raw)
		if err == nil && (!p.Names || p.Main.Init[0].Body.Names[0] != n) {
			t.Error("lost names")
		}
		// An older version has no names.
		raw[6] = 4
		le.PutUint32(raw[len(raw)-4:], crc32.ChecksumIEEE(raw[:len(raw)-4]))
		if _, err := Decode(raw); err == nil {
			t.Error("accepted names in version 4")
		}
		return err
	}
	good := Local{Name: "x", Start: 1, End: 2}
	if err := build(true, good); err != nil {
		t.Fatal(err)
	}
	if build(false, good) == nil {
		t.Error("accepted names without the version")
	}
	for _, bad := range []Local{{Start: 0, End: 1}, {Name: "x", End: 3}, {Name: "x", Start: -1}, {Name: "x", Start: 2, End: 1}, {Name: "x", Slot: 1}, {Name: "x", Slot: -1}} {
		if build(true, bad) == nil {
			t.Error("accepted", bad)
		}
	}
}
