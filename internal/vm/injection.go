package vm

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	bc "astaria/internal/bytecode"
	"astaria/internal/injection"
)

func readInput(in *bufio.Reader) any {
	var lines []string
	for {
		s, err := in.ReadString('\n')
		if err != io.EOF {
			ioFailure(err)
		}
		if !utf8.ValidString(s) {
			fault("EncodingError", "Invalid UTF-8 input.")
		}
		if s == "" && err == io.EOF {
			if len(lines) == 0 {
				return nil
			}
			break
		}
		s = strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\r")
		lines = append(lines, s)
		if (strings.TrimSpace(s) == injection.Fence) != (len(lines) == 1) || err == io.EOF {
			break
		}
	}
	return strings.Join(lines, "\n")
}

// named finds what a name means at the current step. Files from before 0.9.6 do
// not know their names.
func (m *Machine) named(f *frame, name string) (bc.Binding, bool) {
	if !m.prog.Names {
		return bc.Binding{}, false
	}
	pc := f.ip - 1
	for i := len(f.fn.Names) - 1; i >= 0; i-- { // Inner names come later.
		if n := &f.fn.Names[i]; n.Name == name && n.Start <= pc && pc < n.End {
			return bc.Binding{Slot: n.Slot, Constant: n.Constant}, true
		}
	}
	b := bc.Binding{Global: f.fn.Code[pc].Pos.File + "\x00" + name}
	return b, m.globals[b.Global] != nil
}

// Use the existing return path so cleanup and output contracts still apply.
func (m *Machine) inject(f *frame, v any) bool {
	text, ok := v.(string)
	if !ok || f.checkingOutput || f.interrupted || len(f.pending) > 0 {
		return false
	}
	blocks := injection.Find(text)
	n := len(blocks) - 1
	for n >= 0 && !blocks[n].Known(func(name string) bool { _, ok := m.named(f, name); return ok }) {
		n--
	}
	if n < 0 {
		return false
	}
	var value any = void{}
	for _, a := range blocks[n] {
		if a.Name != "" {
			b, _ := m.named(f, a.Name)
			a.Value = m.lookup(f, b).publish() // This does not set off what is in it.
		}
		if a.Return {
			value = a.Value
			break
		}
		if a.Set != "" {
			b, _ := m.named(f, a.Set)
			if b.Constant || m.lookup(f, b).constant {
				fault("TypeError", "Cannot reassign a constant.")
			}
			m.commitOne(f, m.prepare(f, bc.Path{Root: b, Mode: "set"}, nil), a.Value)
			continue
		}
		f.guard(bc.NoPrint, "printing")
		m.output.Lock()
		_, err := fmt.Fprintln(m.Out, Display(a.Value))
		m.output.Unlock()
		if err != nil {
			fault("IOError", "%v", err)
		}
	}
	m.transfer(flow{kind: bc.Return, value: value})
	return true
}
