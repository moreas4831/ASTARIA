package bytecode

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

// RelativePath applies the same module path rules on every target,
// including when a Windows drive path is encountered on a Unix host.
func RelativePath(name string) bool {
	return name != "" && !path.IsAbs(name) && !strings.ContainsAny(name, "\\\x00") && (len(name) < 2 || name[1] != ':')
}

// Verify rebuilds links from stable IDs. Run this before any module initializer,
// both for newly generated programs and for files loaded by the standalone VM.
func (p *Program) Verify() error {
	if p == nil || len(p.Modules) == 0 || p.Main == nil || p.Main != p.Modules[len(p.Modules)-1] {
		return errors.New("invalid main module")
	}
	if p.SourceBytes < 0 || p.SourceBytes > int(^uint(0)>>1)-3 {
		return errors.New("invalid source size")
	}
	globals, err := p.verifyModules()
	if err != nil {
		return err
	}
	if err := p.verifyErrors(); err != nil {
		return err
	}
	if err := p.verifyTypes(); err != nil {
		return err
	}
	for _, f := range functions(p) {
		if err := p.verifyFunction(f, globals); err != nil {
			return err
		}
	}
	return nil
}

// verifyModules collects the tasks and the names of the globals.
func (p *Program) verifyModules() (globals map[string]bool, err error) {
	paths := map[string]bool{}
	globals = map[string]bool{}
	// Older SLBC images retain their original source names in every module.
	suffix := ".astr"
	if strings.HasSuffix(p.Main.Path, ".slop") {
		suffix = ".slop"
	}
	p.Functions = map[string]*Func{}
	for i, m := range p.Modules {
		if m == nil || !strings.HasSuffix(m.Path, suffix) || !RelativePath(m.Path) ||
			path.Clean(m.Path) != m.Path || paths[m.Path] {
			return nil, errors.New("invalid or duplicate module path")
		}
		paths[m.Path] = true
		for _, j := range m.Dependencies {
			if j < 0 || j >= i {
				return nil, errors.New("invalid dependency order")
			}
		}
		for _, fn := range m.Tasks {
			if fn == nil || fn.Name == "" || fn.ID != fmt.Sprintf("%d/%s", i, fn.Name) || p.Functions[fn.ID] != nil {
				return nil, errors.New("duplicate or missing task")
			}
			p.Functions[fn.ID] = fn
		}
		for _, s := range m.Init {
			if err := m.verifySection(s, globals); err != nil {
				return nil, err
			}
		}
		for _, f := range m.appendFunctions(nil) {
			for i := range f.Code {
				if f.Code[i].Pos.File != m.Path {
					return nil, errors.New("invalid instruction source")
				}
			}
		}
	}
	return globals, nil
}

func (m *Module) verifySection(s Section, globals map[string]bool) error {
	if s.Body == nil || len(s.Body.Params) != 0 || s.Body.Name != "<module>" || s.Body.Context != s.Context {
		return errors.New("invalid initializer")
	}
	for i := range s.Body.Code {
		in := &s.Body.Code[i]
		if in.Op != Bind {
			continue
		}
		if b, ok := in.Arg.(Binding); ok && b.Global != "" {
			file, name, _ := strings.Cut(b.Global, "\x00")
			if file != m.Path || name == "" || strings.ContainsRune(name, '\x00') {
				return errors.New("invalid global declaration")
			}
			globals[b.Global] = true
		}
	}
	return nil
}

func (p *Program) verifyErrors() error {
	for k := range p.Errors {
		if _, builtin := Parents[k]; builtin || k == "" {
			return errors.New("invalid error definition")
		}
		seen := map[string]bool{}
		for n := k; n != ""; {
			if _, ok := Parents[n]; ok {
				break
			}
			d, ok := p.Errors[n]
			if !ok || seen[n] || d.Parent == "" {
				return errors.New("invalid error hierarchy")
			}
			seen[n] = true
			n = d.Parent
		}
	}
	return nil
}

func (p *Program) verifyTypes() error {
	for _, d := range p.Types {
		if d.Name == "" || !p.validFields(d.Fields) {
			return errors.New("invalid type definition")
		}
		if d.Invariant == "" {
			continue
		}
		if f := p.Functions[d.Invariant]; f == nil || len(f.Params) != len(d.Fields) {
			return errors.New("invalid invariant")
		}
	}
	return nil
}

func (p *Program) verifyFunction(f *Func, globals map[string]bool) error {
	if !p.validType(f.Output) || !p.validFields(f.Fields) || f.Slots < len(f.Params) || f.Slots > 1<<20 || f.Required < 0 || f.Required > len(f.Params) || f.Variadic && f.Required >= len(f.Params) || f.Guards > 127 {
		return fmt.Errorf("invalid frame for %s", f.Name)
	}
	for _, e := range f.Examples {
		if h := p.Functions[e.Maker]; h == nil || len(h.Params) != 0 {
			return errors.New("invalid example")
		}
	}
	for _, n := range f.Names {
		if !p.Names || n.Name == "" || n.Slot < 0 || n.Slot >= f.Slots || n.Start < 0 || n.End < n.Start || n.End > len(f.Code) {
			return errors.New("invalid name")
		}
	}
	for _, b := range f.Keeps {
		input := b.Global == "" && b.Slot >= 0 && b.Slot < len(f.Params)
		if !p.Names || !input && !globals[b.Global] {
			return errors.New("invalid guardrail")
		}
	}
	for _, h := range f.Handlers {
		if h.Slot < 0 || h.Target < h.End || h.Limit <= h.Target || h.Limit > len(f.Code) || !p.Matches(h.Kind, "Error") {
			return errors.New("invalid handler range")
		}
	}
	o := operands{p: p, f: f, globals: globals}
	for pc := range f.Code {
		if i := &f.Code[pc]; !o.valid(pc, i) {
			return fmt.Errorf("%s: invalid operand in %s at instruction %d", i.Pos, f.Name, pc)
		}
	}
	if e := Verify(f); e != nil {
		return fmt.Errorf("%s: %w", f.Name, e)
	}
	if e := verifyRegions(f); e != nil {
		return fmt.Errorf("%s: %w", f.Name, e)
	}
	return nil
}

var (
	builtinTypes = strings.Fields(BuiltinTypes)
	oneOperand   = strings.Fields("not bool format pos neg blank empty spread overflow")
	twoOperands  = strings.Fields("== != in oneOf contains startsWith endsWith xor isType < > <= >= + - * / // % ^")
)

func (p *Program) validType(s string) bool {
	if s == "" {
		return true
	}
	name := strings.TrimSuffix(s, "?")
	_, ok := p.Types[name]
	return ok || slices.Contains(builtinTypes, name)
}
func (p *Program) validFields(fields []Field) bool {
	seen := map[string]bool{}
	for _, field := range fields {
		if field.Name == "" || seen[field.Name] || !p.validType(field.Type) {
			return false
		}
		seen[field.Name] = true
	}
	return true
}
