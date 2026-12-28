package bytecode

import "fmt"

// holdsStream reports whether a reserved slot belongs to a With block, whose
// stream can be read and written.
func (f *Func) holdsStream(slot, owner int) bool {
	b, ok := f.Code[owner].Arg.(Binding)
	return ok && f.Code[owner].Op == Bind && b.Slot == slot
}

// The VM keeps iterators, caught errors and With streams in dedicated
// locals. These values are not interchangeable with arbitrary user values.
// Check their producers and control-flow boundaries before entering the VM.
func verifyRegions(f *Func) error {
	n := len(f.Code)
	snapshot := -1
	type interval struct{ start, end int }
	var protected []interval
	reserved := map[int]int{} // slot -> instruction establishing it
	reserve := func(slot, pc int) bool {
		if old, ok := reserved[slot]; ok {
			return old == pc
		}
		reserved[slot] = pc
		return slot >= len(f.Params)
	}
	for _, h := range f.Handlers {
		if h.Target <= 0 || h.Limit > n || f.Code[h.Target-1].Op != Leave || f.Code[h.Limit-1].Op != Leave || !reserve(h.Slot, h.Target) {
			return fmt.Errorf("invalid handler entry at %d", h.Target)
		}
	}
	for _, r := range f.Cleanups {
		if f.Code[r.Target-1].Op != Leave {
			return fmt.Errorf("invalid cleanup entry at %d", r.Target)
		}
		if i := f.Code[r.Target]; i.Op == Close {
			if !reserve(i.N, r.Start-1) {
				return fmt.Errorf("invalid stream slot at %d", r.Target)
			}
			protected = append(protected, interval{r.Start, r.Target})
		}
	}
	for pc, i := range f.Code {
		switch i.Op {
		case Next:
			it := i.Arg.(IterSpec)
			if i.N <= pc+1 || f.Code[i.N-1].Op != Jump || f.Code[i.N-1].N != pc || !reserve(it.Slot, pc-1) {
				return fmt.Errorf("invalid loop at %d", pc)
			}
			protected = append(protected, interval{pc, i.N})
		case Snapshot:
			if snapshot != -1 {
				return fmt.Errorf("duplicate snapshot at %d", pc)
			}
			snapshot = pc
		}
	}
	if f.Post > 0 && (snapshot < 0 || f.Code[f.Post-1].Op != ReturnVoid || f.Code[n-1].Op != Finish) {
		return fmt.Errorf("invalid postcondition entry at %d", f.Post)
	}
	for pc, i := range f.Code {
		if snapshot >= 0 && pc < snapshot && (i.Op == Return || i.Op == ReturnVoid) {
			return fmt.Errorf("return before snapshot at %d", pc)
		}
		switch i.Op {
		case Bind:
			b := i.Arg.(Binding)
			if owner, ok := reserved[b.Slot]; ok && b.Global == "" && owner != pc {
				return fmt.Errorf("reserved slot at %d", pc)
			}
		case Prepare:
			root := i.Arg.(Path).Root
			if owner, ok := reserved[root.Slot]; ok && root.Global == "" && !f.holdsStream(root.Slot, owner) {
				return fmt.Errorf("reserved target at %d", pc)
			}
		case Iter, Repeat:
			a := i.Arg.(IterSpec)
			_, key := reserved[a.Key]
			_, value := reserved[a.Value]
			if key || value {
				return fmt.Errorf("reserved iterator output at %d", pc)
			}
		case Jump, JumpFalse, Next, Leave, IfPresent:
			if snapshot >= 0 && (pc < snapshot && i.N > snapshot || pc > snapshot && i.N <= snapshot) {
				return fmt.Errorf("invalid branch across snapshot at %d", pc)
			}
			for _, r := range protected {
				if i.N >= r.start && i.N < r.end && (pc < r.start || pc >= r.end) {
					return fmt.Errorf("branch skips initialization at %d", pc)
				}
			}
		}
	}
	return nil
}
