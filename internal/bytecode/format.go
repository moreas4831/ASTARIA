package bytecode

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"reflect"
	"strconv"
	"unicode/utf8"
)

// The fixed-width instruction stream and its operand table are parallel.
// The type tag preserves int64, Float, task IDs and omitted arguments even
// when their JSON representations would otherwise be indistinguishable.
var operandTypes = []any{nil, false, int64(0), float64(0), "", int(0), Binding{}, CallSite{}, IterSpec{}, PrintSpec{}, Path{}, Task(""), Omitted{}, Enum{}}

type operand struct {
	Pos  Pos
	Data json.RawMessage
}
type metadata struct {
	Program *Program
	Lengths []int
}

const header = 16
const entries = 4
const directory = header + entries*20

var le = binary.LittleEndian

func functions(p *Program) (out []*Func) {
	for _, m := range p.Modules {
		if m == nil {
			return nil
		}
		out = m.appendFunctions(out)
	}
	return out
}

func (m *Module) appendFunctions(out []*Func) []*Func {
	out = append(out, m.Tasks...)
	for _, s := range m.Init {
		out = append(out, s.Body)
	}
	return out
}

// Keep the original instruction version for programs that need no
// extended operands. A v1 reader must reject extensions before execution.
func instructionVersion(i Instr) uint16 {
	switch a := i.Arg.(type) {
	case Path:
		switch a.Mode {
		case "add", "subtract", "sort", "sortDescending":
			return 4
		}
		if a.Continue || a.Mode == "prefix" {
			return 2
		}
	case PrintSpec:
		if a.Ask {
			return 4
		}
	case string:
		if i.Op == Binary && (a == "startsWith" || a == "endsWith") {
			return 4
		}
		if i.Op == Binary && a == "oneOf" {
			return 3
		}
		if i.Op == Unary && (a == "overflow" || a == "spread") {
			return 2
		}
	case CallSite:
		if a.Task == "" && !a.Indirect {
			switch a.Name {
			case "text.join", "text.trim", "text.lower", "text.upper", "collections.keys", "math.max", "math.min", "math.abs", "math.round":
				return 4
			case "text.split":
				if i.N != 1 || len(a.Spread) > 0 {
					return 4
				}
			}
		}
		if a.Name == "waitForResults" && a.Task == "" && !a.Indirect {
			return 3
		}
		if StreamOp(a.Name) && (i.Op == Spawn || len(a.Spread) > 0) {
			return 2
		}
	}
	return 1
}
func Encode(p *Program) ([]byte, error) {
	if e := p.Verify(); e != nil {
		return nil, e
	}
	meta := metadata{Program: p}
	version := uint16(1)
	if p.Names {
		version = 5
	}
	var code []byte
	var table []operand
	for _, f := range functions(p) {
		meta.Lengths = append(meta.Lengths, len(f.Code))
		for _, i := range f.Code {
			version = max(version, instructionVersion(i))
			tag := 0
			for ; tag < len(operandTypes); tag++ {
				if reflect.TypeOf(i.Arg) == reflect.TypeOf(operandTypes[tag]) {
					break
				}
			}
			if tag == len(operandTypes) {
				return nil, fmt.Errorf("unsupported operand %T", i.Arg)
			}
			data, e := json.Marshal(i.Arg)
			if e != nil {
				return nil, e
			}
			table = append(table, operand{i.Pos, data})
			code = append(code, byte(i.Op), byte(tag), 0, 0)
			code = le.AppendUint32(code, uint32(i.N))
		}
	}
	a, e := json.Marshal(meta)
	if e != nil {
		return nil, e
	}
	b, e := json.Marshal(table)
	if e != nil {
		return nil, e
	}
	out := make([]byte, directory)
	copy(out, "SLBC")
	le.PutUint16(out[4:], 1)
	le.PutUint16(out[6:], version)
	le.PutUint32(out[8:], uint32(len(p.Modules)-1))
	le.PutUint32(out[12:], entries)
	for j, data := range [][]byte{a, code, b, make([]byte, 4)} {
		row := out[header+j*20:]
		le.PutUint32(row, uint32(j+1))
		le.PutUint64(row[4:], uint64(len(out)))
		le.PutUint64(row[12:], uint64(len(data)))
		out = append(out, data...)
	}
	le.PutUint32(out[len(out)-4:], crc32.ChecksumIEEE(out[:len(out)-4]))
	return out, nil
}
func decodeJSON(src []byte, dest any) error {
	if !utf8.Valid(src) {
		return errors.New("invalid UTF-8")
	}
	d := json.NewDecoder(bytes.NewReader(src))
	d.UseNumber()
	d.DisallowUnknownFields()
	if e := d.Decode(dest); e != nil {
		return e
	}
	if d.InputOffset() != int64(len(src)) {
		return errors.New("trailing data")
	}
	return nil
}
func decodeArg(tag byte, data []byte) (any, error) {
	if int(tag) >= len(operandTypes) {
		return nil, errors.New("invalid operand tag")
	}
	if tag == 0 && string(data) == "null" {
		return nil, nil
	}
	if tag == 0 || string(data) == "null" {
		return nil, errors.New("invalid null operand")
	}
	dest := reflect.New(reflect.TypeOf(operandTypes[tag]))
	if e := decodeJSON(data, dest.Interface()); e != nil {
		return nil, e
	}
	v := dest.Elem().Interface()
	if item, ok := v.(Enum); ok {
		switch n := item.Value.(type) {
		case nil, string:
		case json.Number:
			i, e := strconv.ParseInt(string(n), 10, 64)
			if e != nil {
				return nil, e
			}
			item.Value = i
		default:
			return nil, errors.New("invalid enum value")
		}
		v = item
	}
	return v, nil
}

func Decode(src []byte) (*Program, error) {
	if len(src) < directory || string(src[:4]) != "SLBC" {
		return nil, errors.New("invalid SLBC header")
	}
	version := le.Uint16(src[6:])
	if le.Uint16(src[4:]) != 1 || (version < 1 || version > 5) {
		return nil, errors.New("unsupported SLBC version")
	}
	if le.Uint32(src[12:]) != entries {
		return nil, errors.New("invalid section count")
	}
	data, e := sections(src)
	if e != nil {
		return nil, e
	}
	var meta metadata
	var table []operand
	if e := decodeJSON(data[0], &meta); e != nil {
		return nil, e
	}
	p := meta.Program
	if p == nil || len(p.Modules) == 0 || int(le.Uint32(src[8:])) != len(p.Modules)-1 {
		return nil, errors.New("invalid entry module")
	}
	p.Main = p.Modules[len(p.Modules)-1]
	p.Names = version >= 5
	funcs := functions(p)
	if len(funcs) != len(meta.Lengths) {
		return nil, errors.New("invalid function table")
	}
	code := data[1]
	if e := decodeJSON(data[2], &table); e != nil {
		return nil, e
	}
	if len(code)%8 != 0 || len(code)/8 != len(table) {
		return nil, errors.New("invalid instruction count")
	}
	for j, f := range funcs {
		n := meta.Lengths[j]
		if f == nil || n < 1 || n > len(table) {
			return nil, errors.New("invalid function length")
		}
		f.Code = make([]Instr, n)
		for k, a := range table[:n] {
			if f.Code[k], e = decodeInstruction(code[8*k:], a, version); e != nil {
				return nil, e
			}
		}
		code = code[8*n:]
		table = table[n:]
	}
	if len(table) != 0 {
		return nil, errors.New("trailing instructions")
	}
	if e := p.Verify(); e != nil {
		return nil, e
	}
	return p, nil
}

// sections finds the parts of a file and checks that nothing in it is damaged.
func sections(src []byte) (data [entries][]byte, err error) {
	offset := uint64(directory)
	for j := range data {
		row := src[header+20*j:]
		length := le.Uint64(row[12:])
		if le.Uint32(row) != uint32(j+1) || le.Uint64(row[4:]) != offset || length > uint64(len(src))-offset {
			return data, fmt.Errorf("invalid section %d", j+1)
		}
		data[j] = src[offset : offset+length]
		offset += length
	}
	if offset != uint64(len(src)) || len(data[3]) != 4 || crc32.ChecksumIEEE(src[:len(src)-4]) != le.Uint32(data[3]) {
		return data, errors.New("SLBC checksum mismatch")
	}
	return data, nil
}

func decodeInstruction(code []byte, a operand, version uint16) (i Instr, err error) {
	if le.Uint16(code[2:]) != 0 {
		return i, errors.New("nonzero reserved bits")
	}
	arg, err := decodeArg(code[1], a.Data)
	if err != nil {
		return i, err
	}
	i = Instr{Op: Op(code[0]), N: int(le.Uint32(code[4:])), Arg: arg, Pos: a.Pos}
	if instructionVersion(i) > version {
		return i, errors.New("incompatible SLBC instruction version")
	}
	// Older compilers used resultsOf for direct result collection.
	if call, ok := arg.(CallSite); ok && version < 3 && call.Name == "resultsOf" && call.Task == "" && !call.Indirect {
		call.Name = "waitForResults"
		i.Arg = call
	}
	return i, nil
}
