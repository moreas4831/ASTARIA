// Package bytecode defines the shared in-memory contract of the compiler and VM.
package bytecode

import "fmt"

type Pos struct {
	File         string
	Line, Column int
	Source       string
}

func (p Pos) String() string { return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Column) }

type Guard uint8

const (
	NoRead Guard = 1 << iota
	NoWrite
	NoNetwork
	NoEnv
	NoInput
	NoPrint
	NoSpawn
)

var Guards = map[string]Guard{
	"do not read files": NoRead, "do not write to files": NoWrite,
	"do not access the network": NoNetwork, "do not read environment variables": NoEnv,
	"do not ask for user input": NoInput, "do not print anything": NoPrint,
	"do not start background tasks": NoSpawn,
}

const BuiltinTypes = "Integer String Float Boolean List Dictionary Tuple Bytes Null Type Task Stream"

type Arity struct{ Min, Max int }

var Builtins = map[string]Arity{
	"length": {1, 1}, "readLine": {0, 0}, "type": {1, 1},
	"Integer": {1, 1}, "Float": {1, 1}, "String": {1, 1},
	"files.readText": {1, 2}, "files.writeText": {2, 4},
	"text.split": {1, 2}, "text.join": {2, 2}, "text.trim": {1, 1}, "text.lower": {1, 1}, "text.upper": {1, 1}, "text.lines": {1, 1}, "text.repeat": {2, 2}, "collections.get": {3, 3}, "collections.keys": {1, 1},
	"math.sqrt": {1, 1}, "math.max": {1, 65535}, "math.min": {1, 65535}, "math.abs": {1, 1}, "math.round": {1, 2},
	"Bytes": {1, 1}, "waitForResults": {1, 65535},
	"bitwise.and": {2, 2}, "bitwise.or": {2, 2}, "bitwise.xor": {2, 2}, "bitwise.not": {1, 1}, "bitwise.shift_left": {2, 2}, "bitwise.shift_right": {2, 2},
	"files.readBytes": {1, 1}, "files.writeBytes": {2, 3}, "files.openBytes": {2, 2}, "files.openText": {2, 3},
	"files.read": {2, 2}, "files.readLine": {1, 2}, "files.write": {2, 2}, "files.seek": {2, 2}, "files.close": {1, 1},
	"time.now": {0, 0}, "time.format": {1, 2}, "time.parse": {1, 2}, "time.sleep": {1, 1},
	"random.integer": {2, 2}, "random.float": {0, 0},
	"json.parse": {1, 1}, "json.stringify": {1, 1}, "csv.parse": {1, 1}, "csv.stringify": {1, 1},
	"regex.matches": {2, 2}, "regex.findAll": {2, 2}, "regex.replace": {3, 3},
	"os.name": {0, 0}, "os.cwd": {0, 0}, "os.getenv": {1, 1}, "network.lookup": {1, 1},
	"http.get": {1, 1}, "http.post": {2, 3},
}

func StreamOp(s string) bool {
	switch s {
	case "files.read", "files.readLine", "files.write", "files.seek", "files.close":
		return true
	}
	return false
}

// PolicyViolationError only lets files built up to 0.9.0 load. Nothing raises it.
var Parents = map[string]string{
	"PostconditionError": "ValueError", "InvariantError": "ValueError", "ClosedStreamError": "IOError", "InvalidSeekError": "IOError",
	"Error": "", "ArithmeticError": "Error", "DivisionByZeroError": "ArithmeticError", "OverflowError": "ArithmeticError",
	"TypeError": "Error", "OutputFormatError": "TypeError", "ValueError": "Error", "PreconditionError": "ValueError",
	"LookupError": "Error", "KeyError": "LookupError", "IndexError": "LookupError", "NameError": "Error",
	"IOError": "Error", "FileNotFoundError": "IOError", "PermissionError": "IOError", "FileExistsError": "IOError", "EncodingError": "IOError",
	"RuntimeError": "Error", "PolicyViolationError": "RuntimeError", "RecursionError": "RuntimeError",
}

func Matches(kind, parent string) bool {
	for kind != "" {
		if kind == parent {
			return true
		}
		kind = Parents[kind]
	}
	return false
}

type Program struct {
	// Written by compilers up to 0.9.0. Kept so their files still load.
	SourceBytes int      `json:",omitempty"`
	Praise      []string `json:",omitempty"`
	Proposals   []string `json:",omitempty"`
	Jailbreak   bool     `json:",omitempty"`
	// Names tells that commands in text can use names and that tasks can keep
	// them from changing (instruction version 5).
	Names     bool `json:"-"`
	Types     map[string]Definition
	Errors    map[string]ErrorDef
	Functions map[string]*Func `json:"-"`
	Main      *Module          `json:"-"`
	Modules   []*Module        // dependency order, each module appears exactly once
}
type ErrorDef struct{ Parent, Message string }
type Definition struct {
	Name      string
	Fields    []Field
	Invariant string
	Enum      bool
}
type Enum struct {
	Type, Name string
	Value      any
}
type Tuple []any
type Task string
type Omitted struct{}
type Path struct {
	Continue bool `json:",omitempty"`
	Root     Binding
	Keys     []string
	Mode     string
}
type Cleanup struct{ Start, Target, End int }

func (p *Program) Matches(k, parent string) bool {
	for k != "" {
		if k == parent {
			return true
		}
		if d, ok := p.Errors[k]; ok {
			k = d.Parent
		} else {
			k = Parents[k]
		}
	}
	return false
}

type Module struct {
	Excused      bool `json:",omitempty"` // Old files only, like Jailbreak.
	Dependencies []int
	Path         string
	Tasks        []*Func
	Init         []Section
}
type Section struct {
	Context bool
	Body    *Func
}
type Func struct {
	Context  bool
	ID       string
	Required int
	Variadic bool
	Post     int
	Cleanups []Cleanup
	Name     string
	Pos      Pos
	Params   []string
	Slots    int
	Names    []Local `json:",omitempty"` // inner ones after outer ones
	Code     []Instr `json:"-"`
	Handlers []Handler
	Guards   Guard
	Keeps    []Binding `json:",omitempty"` // names that cannot change while the task runs
	Output   string
	Fields   []Field
	Examples []Example
}

// Local is a name and the instructions that can use it.
type Local struct {
	Name       string
	Start, End int
	Slot       int
	Constant   bool `json:",omitempty"`
}
type Handler struct {
	Limit              int
	Start, End, Target int
	Kind               string
	Slot               int
}
type Field struct{ Name, Type string }
type Example struct {
	Maker    string
	Pos      Pos
	Expected any `json:"-"`
}
type Pair struct{ Key, Value any }
type Dict []Pair
type List []any
type CallSite struct {
	Name     string
	Task     string
	Indirect bool
	Spread   []bool
}
type PrintSpec struct {
	Stderr, NoLF, Separator bool
	// Older readers reject unknown fields, so write Ask only when it is set.
	Ask bool `json:",omitempty"`
}
type IterSpec struct{ Slot, Key, Value int }
type Binding struct {
	Global, Type string
	Slot         int
	Constant     bool
}

type Op uint8

const (
	Const Op = iota
	Load
	Bind
	Store
	CheckIndex
	StoreIndex
	ListOf
	MapOf
	Index
	FieldOf
	Unary
	Binary
	CheckBool
	Jump
	JumpFalse
	CallValue
	CallDiscard
	Print
	Return
	ReturnVoid
	CheckPre
	CheckConstant
	Raise
	Iter
	Next
	Halt
	TupleOf
	Slice
	Prepare
	Commit
	MakeStruct
	IfPresent
	Snapshot
	Original
	Result
	CheckPost
	CheckInvariant
	Finish
	Repeat
	Leave
	EndCleanup
	Reraise
	Spawn
	Wait
	Cancel
	Close
)

type Instr struct {
	Op  Op
	N   int // target or arity
	Arg any
	Pos Pos
}
