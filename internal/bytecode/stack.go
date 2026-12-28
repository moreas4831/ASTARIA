package bytecode

import (
	"errors"
	"fmt"
)

// Verify checks the stack height at every reachable instruction and join.
// Handlers begin with an empty operand stack. Caught errors go into slots.
func Verify(f *Func) error {
	s := stackCheck{f: f, tops: make([]*location, len(f.Code)), depth: make([]int, len(f.Code))}
	for i := range s.depth {
		s.depth[i] = -1
	}
	if err := s.entries(); err != nil {
		return err
	}
	for len(s.todo) > 0 {
		pc := s.todo[len(s.todo)-1]
		s.todo = s.todo[:len(s.todo)-1]
		if err := s.step(pc); err != nil {
			return err
		}
	}
	return nil
}

// Prepared locations are VM-internal handles. Track just their stack
// positions, sharing the immutable chain across branches. Comparing
// depth alone cannot distinguish a value from a target for Commit.
type location struct {
	at   int
	path Path
	prev *location
}

type stackCheck struct {
	f     *Func
	tops  []*location // at each instruction
	depth []int       // at each instruction, or -1 if it was not reached
	todo  []int
	top   *location
}

func (s *stackCheck) visit(pc, h int) error {
	if pc < 0 || pc >= len(s.f.Code) {
		return fmt.Errorf("invalid target %d", pc)
	}
	if s.depth[pc] < 0 {
		s.depth[pc] = h
		s.tops[pc] = s.top
		s.todo = append(s.todo, pc)
	} else if s.depth[pc] != h || s.tops[pc] != s.top {
		return fmt.Errorf("inconsistent stack depth at %d", pc)
	}
	return nil
}

// entries visits every place where execution can start.
func (s *stackCheck) entries() error {
	f, n := s.f, len(s.f.Code)
	starts := []int{0}
	if f.Post != 0 {
		starts = append(starts, f.Post)
	}
	for _, r := range f.Cleanups {
		if r.Start < 0 || r.Target <= r.Start || r.End <= r.Target || r.End > n || f.Code[r.End-1].Op != EndCleanup {
			return errors.New("invalid cleanup")
		}
		starts = append(starts, r.Target)
	}
	for _, r := range f.Handlers {
		if r.Start < 0 || r.Start >= r.End || r.End > n || r.Slot < -1 || r.Slot >= f.Slots {
			return errors.New("invalid handler")
		}
		starts = append(starts, r.Target)
	}
	for _, pc := range starts {
		if err := s.visit(pc, 0); err != nil {
			return err
		}
	}
	return nil
}

// effect says how many values an instruction takes and leaves.
func (i Instr) effect() (pop, push int, known bool) {
	switch i.Op {
	case Const, Load, Original, Result:
		return 0, 1, true
	case Bind, Store, JumpFalse, CheckPre, CheckPost, CheckInvariant, Raise, Return, Halt, Cancel, Repeat:
		return 1, 0, true
	case FieldOf, Unary, CheckBool, CheckIndex:
		return 1, 1, true
	case Index, Binary:
		return 2, 1, true
	case StoreIndex:
		return 2, 0, true
	case Slice:
		return 3, 1, true
	case ListOf, TupleOf, CallValue, Spawn, MakeStruct, Prepare:
		return i.N, 1, true
	case MapOf:
		return 2 * i.N, 1, true
	case Print, CallDiscard, Iter, Wait:
		return i.N, 0, true
	case Commit:
		return i.N + 1, 0, true
	case Next, Jump, CheckConstant, ReturnVoid, Snapshot, Finish, Leave, EndCleanup, Reraise, IfPresent, Close:
		return 0, 0, true
	}
	return 0, 0, false
}

func (s *stackCheck) step(pc int) error {
	i := s.f.Code[pc]
	s.top = s.tops[pc]
	pop, push, known := i.effect()
	if !known {
		return fmt.Errorf("unknown opcode at %d", pc)
	}
	if pop < 0 || s.depth[pc] < pop {
		return fmt.Errorf("stack underflow at %d", pc)
	}
	base := s.depth[pc] - pop
	if err := s.locations(pc, i, base); err != nil {
		return err
	}
	h := base + push
	switch i.Op {
	case Return, ReturnVoid, Raise, Halt, Finish, EndCleanup, Reraise:
		if h != 0 {
			return fmt.Errorf("unbalanced exit at %d", pc)
		}
		return nil
	case Jump, JumpFalse, Next, Leave, IfPresent:
		if err := s.visit(i.N, h); err != nil || i.Op == Jump || i.Op == Leave {
			return err
		}
	}
	return s.visit(pc+1, h)
}

// consume takes the location that has to be at a height of the stack.
func (s *stackCheck) consume(at int, mode string) bool {
	if s.top == nil || s.top.at != at {
		return false
	}
	if had := s.top.path.Mode; mode == "" && (had == "stream" || had == "prefix") || mode != "" && had != mode {
		return false
	}
	s.top = s.top.prev
	return true
}

// locations checks that prepared locations only go where they can be used.
func (s *stackCheck) locations(pc int, i Instr, base int) error {
	switch i.Op {
	case Commit:
		for j := i.N - 1; j >= 0; j-- {
			if !s.consume(base+j, "") {
				return fmt.Errorf("invalid assignment at %d", pc)
			}
		}
	case Prepare:
		if p, ok := i.Arg.(Path); ok && p.Continue && (s.top == nil || s.top.path.Root != p.Root || !s.consume(base, "prefix")) {
			return fmt.Errorf("invalid path at %d", pc)
		}
	case CallValue, CallDiscard, Spawn:
		if a, ok := i.Arg.(CallSite); ok && !a.Indirect && a.Task == "" && StreamOp(a.Name) && !s.consume(base, "stream") {
			return fmt.Errorf("invalid stream argument at %d", pc)
		}
	case Leave:
		// transfer discards the current stack before resuming.
		if base != 0 {
			return fmt.Errorf("unbalanced leave at %d", pc)
		}
	}
	if s.top != nil && s.top.at >= base {
		return fmt.Errorf("unexpected storage location at %d", pc)
	}
	if i.Op == Prepare {
		p, ok := i.Arg.(Path)
		if !ok {
			return fmt.Errorf("invalid path at %d", pc)
		}
		s.top = &location{base, p, s.top}
	}
	return nil
}
