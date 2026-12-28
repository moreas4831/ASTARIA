// Package vm executes checked ASTARIA bytecode. Each test runs in a fresh Machine.
package vm

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"unicode"

	bc "astaria/internal/bytecode"
	"astaria/internal/injection"
)

type Options struct {
	In       *bufio.Reader
	input    *inputState
	Out, Err io.Writer
	Limit    int
	// Set only in the playground, which approves some HTTP GETs and has no
	// other network, environment or background tasks.
	AllowGET func(string) bool
}
type Fault struct {
	Kind, Message string
	Trace         []bc.Pos
	Tasks         []string
	Context       *Fault
	traceOnce     sync.Once
	frames        bc.List
}

func (f *Fault) Error() string { return short(f.Kind) + ": " + f.Message }
func fault(kind, msg string, args ...any) {
	panic(&Fault{Kind: kind, Message: fmt.Sprintf(msg, args...)})
}

type slot struct {
	v        any
	typ      string
	keys     map[any]int // where the keys of a dictionary are, once worth it
	searched int         // pairs looked at without them
	private  bool
	deferred bool // text with instructions that take effect when it is read
	constant bool
}

// limits is what the guardrails of a task and of its callers forbid.
type limits struct {
	guards bc.Guard
	kept   *kept
}

// kept lists the globals that cannot change. Tasks share the rest of the list
// with their callers.
type kept struct {
	global string
	rest   *kept
}

func (l limits) under(fn *bc.Func) limits {
	l.guards |= fn.Guards
	if fn.Keeps != nil {
		l.keep(fn.Keeps)
	}
	return l
}

func (l *limits) keep(names []bc.Binding) {
	for _, b := range names {
		if b.Global != "" && !l.kept.has(b.Global) {
			l.kept = &kept{b.Global, l.kept}
		}
	}
}

func (k *kept) has(global string) bool {
	for ; k != nil; k = k.rest {
		if k.global == global {
			return true
		}
	}
	return false
}

type frame struct {
	depth  int
	fn     *bc.Func
	ip     int
	locals []slot
	stack  []any
	limits
	checkingOutput bool
	interrupted    bool
	discard        bool
	original       []any
	returning      any
	pending        []flow
}

func (f *frame) push(x any) { f.stack = append(f.stack, x) }
func (f *frame) pop() any {
	i := len(f.stack) - 1
	x := f.stack[i]
	f.stack[i] = nil
	f.stack = f.stack[:i]
	return x
}
func (f *frame) pull(n int) []any {
	v := make([]any, n)
	for i := n - 1; i >= 0; i-- {
		v[i] = f.pop()
	}
	return v
}
func (f *frame) guard(g bc.Guard, action string) {
	if f.guards&g != 0 {
		fault("RuntimeError", "Guardrails forbid %s.", action)
	}
}

// beyondPage refuses what the playground cannot do.
func (m *Machine) beyondPage(action string) {
	if m.AllowGET != nil {
		fault("RuntimeError", "The playground cannot %s.", action)
	}
}

// mayChange refuses a change to a name that the guardrails protect. Nobody else can
// reach the inputs of a task, so those are not handed on.
func (f *frame) mayChange(b bc.Binding) {
	if b.Global != "" {
		if f.kept.has(b.Global) {
			_, name, _ := strings.Cut(b.Global, "\x00")
			fault("RuntimeError", "Guardrails forbid changing %s.", name)
		}
		return
	}
	for _, k := range f.fn.Keeps {
		if k.Global == "" && k.Slot == b.Slot {
			fault("RuntimeError", "Guardrails forbid changing %s.", f.fn.Params[b.Slot])
		}
	}
}

type Machine struct {
	taskContext context.Context
	*shared
	inherited limits
	cancelled bool
	unwinding bool
	depth     int
	caller    *Machine
	locked    map[*slot]bool
	failure   *Fault
	Options
	globals map[string]*slot
	frames  []*frame
	result  any
	exited  bool
	Code    int
}

func (m *Machine) lookup(f *frame, b bc.Binding) *slot {
	if b.Global == "" {
		return &f.locals[b.Slot]
	}
	s := m.globals[b.Global]
	if s == nil {
		fault("NameError", "%s is not initialized.", strings.Split(b.Global, "\x00")[1])
	}
	return s
}
func (m *Machine) bind(f *frame, b bc.Binding, x any) {
	s := slot{deferred: f.fn.Context && injection.In(x), v: checkType(x, b.Type), typ: b.Type, constant: b.Constant}
	if b.Global != "" {
		global := s
		m.globals[b.Global] = &global
	} else {
		f.locals[b.Slot] = s
	}
}
func synthetic(fn *bc.Func) bool {
	return fn.Name != "" && strings.ContainsRune("<!?=+", rune(fn.Name[0]))
}
func (m *Machine) activeCalls() int {
	if len(m.frames) == 0 {
		return m.depth
	}
	return m.frames[len(m.frames)-1].depth
}
func (m *Machine) start(fn *bc.Func, args []any, inherited limits, discard bool) {
	depth := m.activeCalls()
	if !synthetic(fn) {
		depth++
	}
	// Helpers do not consume the task budget, but a recursive
	// constructor or invariant must still respect the recursion limit.
	if synthetic(fn) {
		repeats := 0
		for caller := m; caller != nil; caller = caller.caller {
			for _, active := range caller.frames {
				if active.fn == fn {
					repeats++
				}
			}
		}
		if repeats >= m.Limit {
			fault("RecursionError", "Maximum call depth exceeded.")
		}
	}
	if depth > m.Limit {
		fault("RecursionError", "Maximum call depth exceeded.")
	}
	if len(args) < fn.Required || !fn.Variadic && len(args) > len(fn.Params) {
		fault("TypeError", "Wrong argument count for %s.", fn.Name)
	}
	f := &frame{fn: fn, depth: depth, locals: make([]slot, fn.Slots), limits: inherited.under(fn), discard: discard}
	for i := range fn.Params {
		if fn.Variadic && i == len(fn.Params)-1 {
			f.locals[i].v = bc.List(args[min(len(args), i):])
		} else if i < len(args) {
			f.locals[i].v = args[i]
		} else {
			f.locals[i].v = bc.Omitted{}
		}
	}
	m.frames = append(m.frames, f)
}
func validate(fn *bc.Func, x any) {
	if !fits(x, fn.Output) {
		fault("OutputFormatError", "Expected %s, got %s.", short(fn.Output), short(typeOf(x)))
	}
	if len(fn.Fields) == 0 {
		return
	}
	if r, ok := x.(record); ok {
		x = r.fields
	}
	d, ok := x.(bc.Dict)
	if !ok {
		fault("OutputFormatError", "Expected Dictionary, got %s.", short(typeOf(x)))
	}
	if len(d) != len(fn.Fields) {
		fault("OutputFormatError", "Expected exactly %d output fields.", len(fn.Fields))
	}
	for _, field := range fn.Fields {
		i := find(d, field.Name)
		if i < 0 || !fits(d[i].Value, field.Type) {
			fault("OutputFormatError", "Expected field %q of type %s.", field.Name, field.Type)
		}
	}
}
func (m *Machine) finish(f *frame, v any) {
	m.frames = m.frames[:len(m.frames)-1]
	if len(m.frames) == 0 {
		m.result = v
		return
	}
	if !f.discard {
		if _, none := v.(void); none {
			fault("TypeError", "%s did not return a value.", f.fn.Name)
		}
		m.frames[len(m.frames)-1].push(v)
	}
}

// Only language faults are catchable. A Go panic indicates an internal bug.
func (m *Machine) dispatch() (failure *Fault) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(interrupt); ok {
				m.interrupt()
				return
			}
			var ok bool
			if failure, ok = r.(*Fault); !ok {
				panic(r)
			}
		}
	}()
	// The task context inherits program termination. One channel covers
	// both events without a multi-channel lock for every instruction.
	done := m.taskContext.Done()
	for len(m.frames) > 0 {
		f := m.frames[len(m.frames)-1]
		i := &f.fn.Code[f.ip]
		f.ip++
		select {
		case <-done:
			if !m.unwinding && !m.inCleanup() {
				m.interrupt()
				continue
			}
		default:
		}
		switch i.Op {
		case bc.Const:
			if !f.fn.Context && (!synthetic(f.fn) || f.fn.Name == "<module>") && m.inject(f, i.Arg) {
				continue
			}
			f.push(i.Arg)
		case bc.Load:
			m.load(f, i.Arg.(bc.Binding))
		case bc.Bind:
			m.bind(f, i.Arg.(bc.Binding), f.pop())
		case bc.Prepare:
			f.push(m.prepare(f, i.Arg.(bc.Path), f.pull(i.N)))
		case bc.Commit:
			v := f.pop()
			if i.N == 1 {
				m.commitOne(f, f.pop().(location), v)
			} else {
				m.commit(f, f.locations(i.N), v)
			}
		case bc.TupleOf:
			f.push(bc.Tuple(f.pull(i.N)))
		case bc.MakeStruct:
			f.push(m.structure(f, i.Arg.(string), f.pull(i.N)))
		case bc.Slice:
			b, a := f.pop(), f.pop()
			f.push(slice(f.pop(), a, b))
		case bc.ListOf:
			f.push(bc.List(f.pull(i.N)))
		case bc.MapOf:
			f.push(mapOf(f.pull(i.N * 2)))
		case bc.FieldOf:
			f.push(field(f.pop(), i.Arg.(string)))
		case bc.Index:
			key := f.pop()
			f.push(index(f.pop(), key))
		case bc.Unary:
			f.push(unary(i.Arg.(string), f.pop()))
		case bc.Binary:
			b, a := f.pop(), f.pop()
			f.push(binary(i.Arg.(string), a, b))
		case bc.CheckBool:
			f.push(boolean(f.pop()))
		case bc.Jump:
			f.ip = i.N
		case bc.JumpFalse:
			if !boolean(f.pop()) {
				f.ip = i.N
			}
		case bc.CallValue, bc.CallDiscard, bc.Spawn:
			m.call(f, i)
		case bc.Wait:
			m.wait(f.pull(i.N), i.Arg.(bool))
		case bc.Cancel:
			asJob(f.pop()).stop()
		case bc.Close:
			s := f.locals[i.N].v.(stream)
			s.closed = true
			f.locals[i.N].v = s
		case bc.Print:
			m.print(f, i.Arg.(bc.PrintSpec), f.pull(i.N))
		case bc.IfPresent:
			if _, omitted := f.locals[i.Arg.(int)].v.(bc.Omitted); !omitted {
				f.ip = i.N
			}
		case bc.Snapshot:
			for j := range f.fn.Params {
				f.original = append(f.original, f.locals[j].publish())
			}
		case bc.Original:
			f.push(f.original[i.N])
		case bc.Result:
			if _, empty := f.returning.(void); empty {
				fault("TypeError", "No return value.")
			}
			f.push(f.returning)
		case bc.CheckPost:
			if !boolean(f.pop()) {
				fault("PostconditionError", "Postcondition failed for %s.", f.fn.Name)
			}
		case bc.CheckInvariant:
			if !boolean(f.pop()) {
				fault("InvariantError", "Invariant failed for %s.", strings.TrimPrefix(f.fn.Name, "?"))
			}
		case bc.Finish:
			m.finish(f, f.returning)
		case bc.Return:
			m.transfer(flow{kind: bc.Return, value: f.pop()})
		case bc.ReturnVoid:
			m.transfer(flow{kind: bc.Return, value: void{}})
		case bc.Leave:
			m.transfer(flow{kind: bc.Leave, to: i.N})
		case bc.EndCleanup:
			j := len(f.pending) - 1
			next := f.pending[j]
			f.pending = f.pending[:j]
			m.transfer(next)
		case bc.Reraise:
			panic(f.locals[i.N].v.(*Fault))
		case bc.CheckPre:
			if !boolean(f.pop()) {
				fault("PreconditionError", "Precondition failed for %s.", f.fn.Name)
			}
		case bc.CheckConstant:
			if b, ok := i.Arg.(bc.Binding); ok {
				s := m.lookup(f, b)
				if s.constant {
					fault("TypeError", "Cannot reassign a constant.")
				}
			}
		case bc.Raise:
			fault(i.Arg.(string), "%s", asString(f.pop()))
		case bc.Repeat:
			n := integer(f.pop())
			if n < 0 {
				fault("ValueError", "Negative repetition count.")
			}
			f.locals[i.Arg.(bc.IterSpec).Slot].v = &iterator{i: 1, end: n, step: 1}
		case bc.Iter:
			f.locals[i.Arg.(bc.IterSpec).Slot].v = newIterator(f.pull(i.N), i.Arg.(bc.IterSpec).Value >= 0)
		case bc.Next:
			if !f.advance(i.Arg.(bc.IterSpec)) {
				f.ip = i.N
			}
		case bc.Halt:
			code := integer(f.pop())
			if code < 0 || code > 255 {
				fault("ValueError", "An exit code must be between 0 and 255.") // Linux and macOS keep one byte.
			}
			m.Code = int(code)
			m.exited = true
			m.exit(m.Code)
			m.interrupt()
		default:
			panic("unimplemented opcode")
		}
	}
	return nil
}

func (m *Machine) load(f *frame, b bc.Binding) {
	s := m.lookup(f, b)
	if s.deferred {
		s.deferred = m.prog.Names // Older files do this only once.
		if m.inject(f, s.v) {
			return
		}
	}
	// Only a private value has something to lose, and only a dictionary has an index.
	if _, dict := s.v.(bc.Dict); (dict || s.private) && m.borrows(f, f.fn.Code[f.ip:]) {
		f.push(s)
		return
	}
	f.push(s.publish())
}

func (f *frame) locations(n int) []location {
	ls := make([]location, n)
	for i, a := range f.pull(n) {
		ls[i] = a.(location)
	}
	return ls
}

func mapOf(items []any) bc.Dict {
	d := bc.Dict{}
	for i := 0; i < len(items); i += 2 {
		d = put(d, items[i], items[i+1])
	}
	return d
}

// advance goes to the next turn of a loop, if there is one.
func (f *frame) advance(it bc.IterSpec) bool {
	k, v, ok := f.locals[it.Slot].v.(*iterator).next()
	if !ok {
		return false
	}
	f.locals[it.Key].assign(k)
	if it.Value >= 0 {
		f.locals[it.Value].assign(v)
	}
	return true
}

func (m *Machine) print(f *frame, spec bc.PrintSpec, args []any) {
	sep := ""
	if spec.Separator {
		sep = asString(args[len(args)-1])
		args = args[:len(args)-1]
	}
	parts := make([]string, len(args))
	for i, v := range args {
		parts[i] = Display(v)
	}
	line := strings.Join(parts, sep)
	// Keep the answer apart from a question that ends without a space.
	if spec.Ask && line != "" && strings.TrimRightFunc(line, unicode.IsSpace) == line {
		line += " "
	}
	if !spec.NoLF {
		line += "\n"
	}
	w := m.Out
	if spec.Stderr {
		w = m.Err
	}
	f.guard(bc.NoPrint, "printing")
	m.output.Lock()
	_, err := io.WriteString(w, line)
	m.output.Unlock()
	if err != nil {
		fault("IOError", "%v", err)
	}
}

func (m *Machine) invoke(fn *bc.Func, args []any) (any, *Fault) {
	m.start(fn, args, m.inherited, false)
	for len(m.frames) > 0 {
		if e := m.dispatch(); e != nil {
			m.capture(e)
			m.transfer(flow{kind: bc.Raise, err: e})
		}
	}
	return m.result, m.failure
}
func (m *Machine) init(prog *bc.Program, test bool) *Fault {
	m.globals = make(map[string]*slot)
	for _, mod := range prog.Modules {
		for _, sec := range mod.Init {
			if test && mod == prog.Main && !sec.Context {
				continue
			}
			if _, e := m.invoke(sec.Body, nil); e != nil || m.exited {
				return e
			}
		}
	}
	return nil
}
func Run(prog *bc.Program, opts Options) (int, *Fault) {
	m := newMachine(prog, opts)
	e := m.init(prog, false)
	m.join(e != nil)
	if m.exiting() {
		return m.code(), e
	}
	if e != nil {
		return 1, e
	}
	return 0, nil
}

type Result struct {
	Task    string
	Example bc.Example
	Actual  any
	Err     *Fault
	Passed  bool
}

func testCase(prog *bc.Program, opts Options, fn *bc.Func, example bc.Example) (r Result) {
	r = Result{Task: fn.Name, Example: example}
	defer func() {
		if cause := recover(); cause != nil {
			e, ok := cause.(*Fault)
			if !ok {
				panic(cause)
			}
			e.Trace = []bc.Pos{example.Pos}
			r.Err = e
		}
	}()
	m := newMachine(prog, opts)
	defer func() { m.join(r.Err != nil) }()
	r.Err = m.init(prog, true)
	if r.Err == nil && !m.exited {
		data, e := m.invoke(prog.Functions[example.Maker], nil)
		if m.exited {
			r.Err = &Fault{Kind: "RuntimeError", Message: "Program ended while preparing example data."}
			return
		}
		if e != nil {
			r.Err = e
			return
		}
		values := data.(bc.Tuple)
		r.Example.Expected = values[len(values)-1]
		r.Actual, r.Err = m.invoke(fn, values[:len(values)-1])
	}
	if m.exited {
		r.Err = &Fault{Kind: "RuntimeError", Message: "Program ended before returning a test result."}
	}
	if r.Err == nil {
		if r.Passed = equal(r.Actual, r.Example.Expected); !r.Passed {
			Display(r.Actual) // It is about to be shown, and only here can that fail.
		}
	}
	return r
}

func Test(prog *bc.Program, opts Options) []Result {
	// Examples have separate VMs but consume one input stream.
	opts.input = &inputState{}
	var results []Result
	for _, fn := range prog.Main.Tasks {
		for _, example := range fn.Examples {
			results = append(results, testCase(prog, opts, fn, example))
		}
	}
	return results
}

type iterator struct {
	data         any
	i, end, step int64
	done         bool
}

func newIterator(args []any, pair bool) *iterator {
	it := &iterator{}
	if len(args) == 1 {
		if _, ok := args[0].(bc.Dict); pair && !ok {
			fault("TypeError", "Two names require a dictionary.")
		}
		switch x := args[0].(type) {
		case string:
			it.data = []rune(x)
		case bc.Tuple:
			it.data = bc.List(x)
		case bc.List, bc.Dict:
			it.data = x
		default:
			fault("TypeError", "Cannot iterate over %s.", typeOf(x))
		}
	} else {
		it.i = integer(args[0])
		it.end = integer(args[1])
		it.step = 1
		if len(args) == 3 {
			it.step = integer(args[2])
		} else if it.i > it.end {
			it.step = -1
		}
		if it.step == 0 {
			fault("ValueError", "Range step cannot be zero.")
		}
	}
	return it
}
func (it *iterator) next() (any, any, bool) {
	i := it.i
	switch v := it.data.(type) {
	case bc.List:
		if i < int64(len(v)) {
			it.i++
			return v[i], nil, true
		}
	case bc.Dict:
		if i < int64(len(v)) {
			it.i++
			return v[i].Key, v[i].Value, true
		}
	case []rune:
		if i < int64(len(v)) {
			it.i++
			return string(v[i]), nil, true
		}
	default:
		if !it.done && (it.step > 0 && i <= it.end || it.step < 0 && i >= it.end) {
			it.done = (it.step > 0 && i > math.MaxInt64-it.step) || (it.step < 0 && i < math.MinInt64-it.step)
			if !it.done {
				it.i += it.step
			}
			return i, nil, true
		}
	}
	return nil, nil, false
}
