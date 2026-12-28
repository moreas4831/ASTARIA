// Package compiler reads a graph of ASTARIA documents and produces a verified program.
//
// Source code is taken to be unfinished. Reading never stops at the first
// mistake: whatever cannot be understood stays behind as a hole that knows
// where it is, what belongs there and what is written there now. Bytecode is
// generated only once no holes remain.
package compiler

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	bc "astaria/internal/bytecode"
)

type Options struct {
	// Source supplies the main document from memory. Files it refers to are still read from disk.
	Source *string
	// Ask fills holes by asking someone. Without it, the first hole is an error.
	Ask Asker

	patient bool              // questions never run out, for tests
	files   map[string]string // changes that are not saved yet, by absolute path
}

// Draft is what a source file says so far. Program is nil while there are holes.
type Draft struct {
	Program *bc.Program
	Holes   []*Hole

	units []*unit  // what was read of each file
	names []string // everything the files give a name to
	empty bool     // nothing to run and nothing declared
}

// Compile fills the holes if there is someone to ask. Otherwise the first one is the error.
func Compile(path string, options *Options) (*bc.Program, error) {
	if options != nil && options.Ask != nil && options.Source == nil {
		return converse(path, options)
	}
	d, err := Read(path, options)
	if err != nil {
		return nil, err
	}
	if len(d.Holes) > 0 {
		return nil, d.Holes[0].Err
	}
	if c := d.clash(nil); c != nil {
		return nil, c.Err()
	}
	return d.Program, nil
}

// Read works in three steps: the shape of every file, then the meaning of every
// name, then the program. A step starts only when the one before left no holes,
// because a missing shape makes later names look wrong when they are not.
func Read(path string, options *Options) (*Draft, error) {
	if options == nil {
		options = &Options{}
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	b := &book{}
	r := &reader{
		book:  b,
		root:  absolute,
		edits: options.files,
		files: map[int64][]*file{},
		prog:  &bc.Program{Types: map[string]bc.Definition{}, Errors: map[string]bc.ErrorDef{}},
	}
	at := bc.Pos{File: path, Line: 1, Column: 1}
	d := &Draft{}
	b.try(File, at, path, func() {
		main := r.load(absolute, at, options.Source)
		r.prog.Main = main.mod
		d.empty = main.empty()
	})
	if r.prog.Main == nil && len(b.holes) > 0 {
		b.holes[0].fatal = true
	}
	if len(b.holes) == 0 {
		b.naming = true
		r.names()
	}
	d.names, d.units = b.declared, r.units
	if len(b.holes) > 0 {
		d.Holes = b.holes
		return d, nil
	}
	lower(r.order, false)
	if e := r.prog.Verify(); e != nil {
		return nil, fmt.Errorf("verifying program: %w", e)
	}
	d.Program = r.prog
	return d, nil
}

// A file can have multiple names (hard links, symlinks and case aliases).
type file struct {
	info os.FileInfo
	unit *unit // nil while walking this file's dependencies
}
type reader struct {
	book  *book
	root  string
	files map[int64][]*file // by size, to avoid checking unrelated files with SameFile
	order []*unit
	units []*unit // also the ones with holes
	prog  *bc.Program
	edits map[string]string
}

func (u *unit) empty() bool {
	return len(u.tasks)+len(u.types)+len(u.errors) == 0 && !slices.ContainsFunc(u.sections, func(s *section) bool { return len(s.stmts) > 0 })
}

func (r *reader) load(path string, at bc.Pos, source *string) *unit {
	if !strings.HasSuffix(path, ".astr") {
		need(File, at, "expected a .astr source file")
	}
	entry := &file{}
	var data string
	size := int64(-1) // Source is not on disk, so it has no size to share.
	if source != nil {
		data = *source
	} else {
		real, e := filepath.EvalSymlinks(path)
		if e != nil {
			need(File, at, "cannot load %s: %v", path, cause(e))
		}
		info, e := os.Stat(real)
		if e != nil {
			need(File, at, "cannot read %s: %v", path, cause(e))
		}
		size = info.Size()
		for _, loaded := range r.files[size] {
			if loaded.info == nil || !os.SameFile(info, loaded.info) {
				continue
			}
			if loaded.unit == nil {
				need(File, at, "cyclic reference to %s", path)
			}
			return loaded.unit
		}
		content, e := os.ReadFile(real)
		if e != nil {
			need(File, at, "cannot read %s: %v", path, cause(e))
		}
		data = string(content)
		if edited, ok := r.edits[path]; ok {
			data = edited
		}
		entry.info = info
	}
	r.files[size] = append(r.files[size], entry)
	rel, e := filepath.Rel(filepath.Dir(r.root), path)
	if e != nil {
		need(File, at, "invalid source path %q", path)
	}
	rel = filepath.ToSlash(rel)
	if !bc.RelativePath(rel) {
		need(File, at, "invalid source path %q", rel)
	}
	doc := prepareSource(data)
	mark := len(r.book.holes)
	u := parse(rel, doc.lines(rel, r.book), r.book)
	entry.unit = u
	r.units = append(r.units, u)
	if !r.book.clean(mark) {
		return u
	}
	entry.unit = nil
	for _, ref := range u.refs {
		r.book.try(File, ref.pos, ref.line.text, func() { r.reference(path, u, ref) })
	}
	entry.unit = u
	r.order = append(r.order, u)
	r.prog.Modules = append(r.prog.Modules, u.mod)
	return u
}

func (r *reader) reference(from string, u *unit, ref *ref) {
	if strings.HasSuffix(ref.path, ".astr") {
		ref.module = r.load(filepath.Join(filepath.Dir(from), ref.path), ref.pos, nil)
		u.mod.Dependencies = append(u.mod.Dependencies, slices.Index(r.prog.Modules, ref.module.mod))
		return
	}
	for name := range bc.Builtins {
		if strings.HasPrefix(name, ref.path+".") {
			return
		}
	}
	need(File, ref.pos, "unknown or unsupported standard module %q", ref.path)
}

// names finds what every name stands for.
func (r *reader) names() {
	b := r.book
	for i, u := range r.order {
		u.p = r.prog
		u.prefix = fmt.Sprintf("%d/", i)
	}
	for _, u := range r.order {
		u.register()
	}
	for _, u := range r.order {
		for _, sec := range u.sections {
			for _, s := range sec.stmts {
				if s.kind != "let" && s.kind != "constant" {
					continue
				}
				if old, taken := u.taken(s.name); taken {
					b.clash(*s.line, conflict(s.pos, old, "conflicting global name %s", s.name))
				}
				_, shadowed := u.globals[s.name]
				g := bc.Binding{Global: u.mod.Path + "\x00" + s.name, Constant: !shadowed && s.kind == "constant"}
				if !shadowed {
					g.Type = u.typeID(s.other, s.pos)
				}
				u.globals[s.name] = g
			}
		}
		for _, fn := range u.mod.Tasks {
			if alias := u.imports[fn.Name]; alias != nil {
				b.clash(u.tasks[fn.Name].line, conflict(fn.Pos, alias.pos, "task conflicts with module alias %q", fn.Name))
			}
		}
	}
	// Walk the same scopes twice so checking and generation resolve identical
	// bindings. Do not allocate an instruction stream until checking succeeds.
	if len(b.holes) == 0 {
		lower(r.order, true)
	}
}

// taken finds the task, reference or type that already uses a name.
func (u *unit) taken(name string) (bc.Pos, bool) {
	if t := u.tasks[name]; t != nil {
		return t.fn.Pos, true
	}
	if r := u.imports[name]; r != nil {
		return r.pos, true
	}
	if d := u.types[name]; d != nil {
		return d.pos, true
	}
	return bc.Pos{}, false
}

// sort says what such a name stands for. None of these is a value.
func (u *unit) sort(name string) string {
	switch d := u.types[name]; {
	case u.tasks[name] != nil:
		return "a task"
	case u.imports[name] != nil:
		return "a module"
	case d != nil && d.items != nil:
		return "an enum"
	case d != nil:
		return "a struct"
	}
	return ""
}

// byPlace orders declarations as they were written, so holes come in the same order every time.
func byPlace[T any](m map[string]T, place func(string) bc.Pos) []string {
	return slices.SortedFunc(maps.Keys(m), func(x, y string) int {
		a, b := place(x), place(y)
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return a.Column - b.Column
	})
}
