package vm

import (
	bc "astaria/internal/bytecode"
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
)

type shared struct {
	prog          *bc.Program
	output, files sync.Mutex
	fileVersion   uint64 // protected by files, shared across paths and aliases
	jobs          sync.WaitGroup
	serial        atomic.Uint64
	ctx           context.Context
	stop          context.CancelFunc
	exitCode      atomic.Int64
	fatal         chan any
}

func newMachine(p *bc.Program, o Options) *Machine {
	if o.input == nil && o.In != nil {
		o.input = &inputState{}
	}
	if o.Limit <= 0 {
		o.Limit = 1000
	}
	ctx, stop := context.WithCancel(context.Background())
	return &Machine{taskContext: ctx, shared: &shared{prog: p, ctx: ctx, stop: stop, fatal: make(chan any, 1)}, Options: o, locked: map[*slot]bool{}}
}
func (m *Machine) child() *Machine {
	return &Machine{taskContext: m.taskContext, shared: m.shared, Options: m.Options, globals: map[string]*slot{}, locked: map[*slot]bool{}}
}
func (m *Machine) exit(code int) { m.exitCode.CompareAndSwap(0, int64(code)<<1|1); m.stop() }
func (m *Machine) exiting() bool { return m.exitCode.Load() != 0 }
func (m *Machine) code() int     { return int(m.exitCode.Load() >> 1) }
func (m *Machine) join(abort bool) {
	if abort {
		m.stop()
	}
	m.jobs.Wait()
	m.stop()
	select {
	case fatal := <-m.fatal:
		panic(fatal)
	default:
	}
}
func (m *Machine) operationContext() context.Context {
	if m.unwinding || m.inCleanup() {
		return context.WithoutCancel(m.taskContext)
	}
	return m.taskContext
}

type job struct {
	id     uint64
	done   chan struct{}
	stop   context.CancelFunc
	result record
}

func asJob(v any) *job {
	j, ok := v.(*job)
	if !ok {
		fault("TypeError", "Expected task handle.")
	}
	return j
}
func (j *job) String() string { return fmt.Sprintf("Task(%d)", j.id) }

func (m *Machine) call(f *frame, i *bc.Instr) {
	site := i.Arg.(bc.CallSite)
	args := f.pull(i.N)
	if site.Indirect {
		t, ok := args[0].(bc.Task)
		if !ok {
			fault("TypeError", "%s is not callable.", typeOf(args[0]))
		}
		site.Task = string(t)
		args = args[1:]
	}
	if len(site.Spread) > 0 {
		var out []any
		for j, v := range args {
			if !site.Spread[j] {
				out = append(out, v)
				continue
			}
			switch a := v.(type) {
			case bc.List:
				out = append(out, a...)
			case bc.Tuple:
				out = append(out, a...)
			default:
				fault("TypeError", "Expected a list or tuple after ...")
			}
		}
		args = out
	}
	if i.Op == bc.Spawn {
		m.beyondPage("start background tasks")
		f.guard(bc.NoSpawn, "starting background tasks")
		f.push(m.spawn(site, args, f.limits, i.Pos))
		return
	}
	if site.Task != "" {
		m.start(m.prog.Functions[site.Task], args, f.limits, i.Op == bc.CallDiscard)
		return
	}
	a := bc.Builtins[site.Name]
	if len(args) < a.Min || len(args) > a.Max {
		fault("TypeError", "Wrong argument count for %s.", site.Name)
	}
	v := m.builtin(f, site.Name, args)
	if site.Name == "files.readText" || site.Name == "readLine" {
		if s, ok := v.(string); ok {
			if m.inject(f, s) {
				return
			}
		}
	}
	if i.Op == bc.CallValue {
		if _, empty := v.(void); empty {
			if f.fn.Name != "<background call>" {
				fault("TypeError", "%s did not return a value.", site.Name)
			}
		}
		f.push(v)
	}
}
func (m *Machine) spawn(site bc.CallSite, args []any, inherited limits, pos bc.Pos) *job {
	ctx, stop := context.WithCancel(m.ctx)
	j := &job{id: m.serial.Add(1), done: make(chan struct{}), stop: stop}
	child := m.child()
	child.taskContext = ctx
	child.inherited = inherited
	for k, v := range m.globals {
		v.publish()
		copy := *v
		copy.keys = nil // The index belongs to one task.
		child.globals[k] = &copy
	}
	// A borrowed stream location must point into the child's snapshot.
	if len(args) > 0 {
		if loc, ok := args[0].(location); ok {
			loc.root.publish()
			copy := *loc.root
			copy.keys = nil
			detached := &copy
			for name, s := range m.globals {
				if s == loc.root {
					detached = child.globals[name]
					break
				}
			}
			loc.root = detached
			args[0] = loc
		}
	}
	m.jobs.Add(1)
	go func() {
		defer m.jobs.Done()
		defer close(j.done)
		defer stop()
		defer func() {
			if r := recover(); r != nil {
				if e, ok := r.(*Fault); ok {
					e.Trace = []bc.Pos{pos}
					e.Tasks = []string{site.Name}
					j.complete(nil, e, false)
				} else {
					select {
					case m.fatal <- r:
					default:
					}
					m.stop()
				}
			}
		}()
		fn := m.prog.Functions[site.Task]
		if fn == nil {
			site.Indirect = false
			site.Spread = nil
			fn = &bc.Func{Name: "<background call>"}
			for _, v := range args {
				fn.Code = append(fn.Code, bc.Instr{Pos: pos, Op: bc.Const, Arg: v})
			}
			fn.Code = append(fn.Code, bc.Instr{Pos: pos, Op: bc.CallValue, Arg: site, N: len(args)}, bc.Instr{Pos: pos, Op: bc.Return})
			args = nil
		}
		v, e := child.invoke(fn, args)
		j.complete(v, e, child.cancelled || child.exited)
	}()
	return j
}
func (j *job) complete(v any, e *Fault, cancelled bool) {
	status := "succeeded"
	var fields bc.Dict
	if e != nil {
		status = "failed"
		fields = put(fields, "error", e)
	} else if cancelled {
		status = "cancelled"
	} else {
		_, empty := v.(void)
		fields = put(fields, "hasValue", !empty)
		if !empty {
			fields = put(fields, "value", v)
		}
	}
	j.result = record{"TaskResult", append(bc.Dict{{Key: "status", Value: status}}, fields...)}
}
func (m *Machine) wait(args []any, anyOf bool) []*job {
	jobs := make([]*job, len(args))
	for i, a := range args {
		jobs[i] = asJob(a)
	}
	cancel := m.operationContext().Done()
	if anyOf {
		var cases []reflect.SelectCase
		add := func(ch <-chan struct{}) {
			cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(ch)})
		}
		add(cancel)
		for _, j := range jobs {
			add(j.done)
		}
		if i, _, _ := reflect.Select(cases); i == 0 {
			panic(interrupt{})
		}
	} else {
		for _, j := range jobs {
			select {
			case <-j.done:
			case <-cancel:
				panic(interrupt{})
			}
		}
	}
	return jobs
}
func (m *Machine) results(args []any) bc.List {
	jobs := m.wait(args, false)
	slices.SortStableFunc(jobs, func(a, b *job) int { return int(a.id - b.id) })
	var vs bc.List
	for _, j := range jobs {
		vs = append(vs, j.result)
	}
	return vs
}
