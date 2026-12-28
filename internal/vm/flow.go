package vm

import (
	bc "astaria/internal/bytecode"
)

// A transfer resumes at EndCleanup unless the cleanup raises a new fault.
type flow struct {
	kind   bc.Op
	to     int
	value  any
	err    *Fault
	region bc.Cleanup
}
type interrupt struct{}

func (m *Machine) inCleanup() bool {
	for i := len(m.frames) - 1; i >= 0; i-- {
		if len(m.frames[i].pending) > 0 {
			return true
		}
	}
	return false
}
func (m *Machine) interrupt() {
	m.unwinding = true
	for _, f := range m.frames {
		f.interrupted = true
	}
	if m.exiting() {
		m.exited = true
		m.Code = m.code()
	} else {
		m.cancelled = true
	}
	m.transfer(flow{kind: bc.Halt})
}

func (m *Machine) capture(e *Fault) {
	if len(e.Trace) > 0 {
		return
	}
	m.appendTrace(e)
}
func (m *Machine) appendTrace(e *Fault) {
	for i := len(m.frames) - 1; i >= 0; i-- {
		f := m.frames[i]
		pc := f.ip - 1
		e.Trace = append(e.Trace, f.fn.Code[pc].Pos)
		e.Tasks = append(e.Tasks, f.fn.Name)
		if e.Context != nil || f.checkingOutput {
			continue
		}
		// A catch can enclose a finally or vice versa. The most recently
		// entered scope carrying an error is the immediate cause.
		nearest := -1
		for _, h := range f.fn.Handlers {
			if h.Target <= pc && pc < h.Limit && h.Target > nearest {
				e.Context, _ = f.locals[h.Slot].v.(*Fault)
				nearest = h.Target
			}
		}
		for _, p := range f.pending {
			if p.err != nil && p.region.Target > nearest {
				e.Context, nearest = p.err, p.region.Target
			}
		}
	}
	if m.caller != nil {
		m.caller.appendTrace(e)
	}
}

// Handlers and cleanups are emitted innermost first. A handler within the
// current protected range runs before its own finally clause.
func (m *Machine) transfer(a flow) {
	for len(m.frames) > 0 {
		n := len(m.frames) - 1
		f := m.frames[n]
		pc := f.ip - 1
		dest := -1
		var catch *bc.Handler
		if a.kind == bc.Leave {
			dest = a.to
		}
		if a.err != nil && !f.checkingOutput {
			for i := range f.fn.Handlers {
				h := &f.fn.Handlers[i]
				// A cleanup may handle its own errors, but must never
				// resume ordinary code after cancellation or program exit.
				if f.interrupted && (len(f.pending) == 0 || h.Target < f.pending[0].region.Target || h.Target >= f.pending[0].region.End) {
					continue
				}
				if h.Start <= pc && pc < h.End && m.prog.Matches(a.err.Kind, h.Kind) {
					catch = h
					dest = h.Target
					break
				}
			}
		}
		var next *bc.Cleanup
		for i := range f.fn.Cleanups {
			r := &f.fn.Cleanups[i]
			if r.Start <= pc && pc < r.Target && (dest < r.Start || dest >= r.Target) {
				next = r
				dest = r.Target
				break
			}
		}
		for len(f.pending) > 0 {
			j := len(f.pending) - 1
			r := f.pending[j].region
			if dest >= r.Target && dest < r.End {
				break
			}
			f.pending = f.pending[:j]
		}
		f.stack = nil
		if next != nil {
			a.region = *next
			f.pending = append(f.pending, a)
			f.ip = next.Target
			return
		}
		if catch != nil {
			f.locals[catch.Slot].v = a.err
			f.ip = dest
			return
		}
		switch a.kind {
		case bc.Leave:
			f.ip = dest
			return
		case bc.Return:
			// Contract failures belong to the caller, outside all body handlers.
			f.checkingOutput = true
			validate(f.fn, a.value)
			if f.fn.Post != 0 {
				f.returning = a.value
				f.ip = f.fn.Post
			} else {
				m.finish(f, a.value)
			}
			return
		}
		m.frames = m.frames[:n]
	}
	m.failure = a.err
}
