package compiler

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	bc "astaria/internal/bytecode"
)

// Some answers start something with a place of its own: a section of the file,
// a declaration, or a part of a task. They can be said at any time, and go
// where the grammar wants them.

// part handles such an answer. It reports false for anything else.
func (s *spot) part(answer string) (bool, error) {
	t, a := s.t, strings.TrimSpace(answer)
	marks := len(a) - len(strings.TrimLeft(a, "#"))
	words := strings.TrimRight(strings.TrimSpace(a[marks:]), ".:")
	if marks == 0 && areaOf(s.f, s.header).heads != nil && s.quoting() {
		return false, nil // Everything is text there.
	}
	for _, p := range areas {
		if p.title == "" || marks == 1 && p.level != ofFile || marks == 2 && p.level == ofFile || marks > 2 {
			continue
		}
		name := strings.TrimPrefix(p.title, "# ")
		if strings.EqualFold(words, name) || (p.level == ofFile || p.level == ofTask) && oneOf(words, p.says) || p.level == ofType && oneOf(words, p.says) && s.among(structHeads...) > 0 {
			if p.title == "# Guardrails" && marks == 0 && s.task() > 0 {
				continue // Without the mark it is about the task.
			}
			if p.title == "Instructions" && (s.task() == 0 || !s.beforeSteps()) {
				continue
			}
			if p.title == "# Instructions" && marks == 0 && s.task() > 0 && s.beforeSteps() {
				continue
			}
			if last := s.declared(slices.Concat(structHeads, []string{"task", "given"})...); p.title == "Constraints" && last > 0 && s.f.declares(last, structHeads) {
				p = areaCalled("at all times") // A struct has no others.
			}
			return true, s.open(p, "")
		}
		if rest, ok := cutWord(words, "context"); ok && p.title == "# Context" && marks < 2 && len(strings.Fields(rest)) <= 3 && rest != "" {
			return true, s.open(p, rest)
		}
	}
	if m := importing().FindStringSubmatch(a); m != nil && (standard(strings.ToLower(m[1]))) {
		return true, s.open(areaCalled("# references"), strings.ToLower(m[1]))
	}
	if m := inputs().FindStringSubmatch(a); m != nil {
		return true, s.inputs(s.task(), m[1])
	}
	if m := taking().FindStringSubmatch(a); m != nil && areaOf(s.f, s.header).title != "Examples" {
		if task := s.among("task", "given"); task > 0 {
			if _, ok := parameters(listed(m[1])); ok {
				return true, s.inputs(task, m[1])
			}
		}
	}
	if marks == 1 {
		if s.f.first(0) > 0 {
			return true, unreadable("A title has to be the first line of the file.")
		}
		e := t.edit(s.f)
		e.insert(1, []string{"# " + words + strings.TrimLeft(a[marks:], " ")[len(words):]})
		return true, t.accept(e, answer)
	}
	if marks == 2 { // a text in the context
		return true, s.open(areaCalled("# context"), words)
	}
	rows, err := s.r.declaration(a)
	if rows == nil {
		return err != nil, err
	}
	e := t.edit(s.f)
	e.blocks = nil
	e.append(rows)
	return true, t.accept(e, answer)
}

func cutWord(s, w string) (string, bool) {
	if !hasPrefixWord(s, w) {
		return "", false
	}
	return strings.TrimLeft(s[len(w):], " :"), true
}

func (s *spot) quoting() bool { return s.header > 0 && strings.HasPrefix(s.head(), "## `") }

var structHeads = []string{"struct", "define a struct"}

// declared is the declaration an answer about a task or a struct belongs to: the
// one that is being written, or else the last one.
func (s *spot) declared(words ...string) int {
	if n := s.among(words...); n > 0 {
		return n
	}
	for n := len(s.f.rows); n > 0; n-- {
		if s.f.declares(n, words) {
			return n
		}
	}
	return 0
}

// among is the declaration that the spot is in.
func (s *spot) among(words ...string) int {
	for n := s.header; n > 0; n-- {
		if s.f.declares(n, words) {
			if s.f.end(n) < s.header {
				return 0
			}
			return n
		}
	}
	return 0
}
func (f *source) declares(n int, words []string) bool {
	return indentation(f.rows[n-1]) == "" && slices.ContainsFunc(words, func(w string) bool { return hasPrefixWord(strings.TrimSpace(f.rows[n-1]), w) })
}
func (s *spot) task() int { return s.declared("task", "given") }

// beforeSteps reports whether a task has no steps yet.
func (s *spot) beforeSteps() bool { return (&spot{f: s.f, header: s.task()}).empty() }

// open starts a part, or goes on with it when it is there already.
func (s *spot) open(p *area, rest string) error {
	t, f := s.t, s.f
	header, rank, rows, err := s.home(p)
	if err != nil {
		return err
	}
	at, same := f.place(header, rank)
	e := t.edit(f)
	e.blocks = slices.DeleteFunc(e.blocks, func(b block) bool { return b.path == f.path && (header == 0 || b.row > header) })
	if same > 0 {
		t.history = append(t.history, moment{path: f.path, before: f.old, after: f.old, blocks: t.blocks})
		if t.blocks = e.blocks; p.title != "# Instructions" {
			t.blocks = append(t.blocks, block{f.path, same})
		}
		if rest == "" || p.level != ofFile {
			return errAgain
		}
		return s.begin(p, same, rest)
	}
	rows = f.spaced(at, header, rows)
	e.insert(at, indent(f.lead(header), rows))
	for n := e.from; n <= e.to; n++ {
		if areaCalled(strings.TrimSpace(e.rows[n-1])) == p && p.title != "# Instructions" {
			if at = n; t.blank {
				e.opens = n
			}
		}
	}
	if err := t.accept(e, p.title); err != nil || rest == "" {
		return err
	}
	if s.f, err = open(f.path); err != nil {
		return err
	}
	return s.begin(p, at, rest)
}

// begin writes the first row of a part that has just been opened. The two were
// one answer, so /back takes both away.
func (s *spot) begin(p *area, at int, rest string) error {
	t := s.t
	err := s.write(p, at, rest)
	if err == nil {
		t.history[len(t.history)-1].follows = true
		return nil
	}
	var bad unreadable
	if errors.As(err, &bad) {
		t.picked = false
		t.back()
	}
	return err
}

// home finds the header that a part belongs under, or 0 for the file itself.
// The rows start the part, and rank says where among the others it goes.
func (s *spot) home(p *area) (header, rank int, rows []string, err error) {
	f := s.f
	switch p.level {
	case ofTask:
		if header = s.task(); header == 0 {
			belong := "belong"
			if !strings.HasSuffix(p.title, "s") {
				belong = "belongs"
			}
			return 0, 0, nil, unreadable(fmt.Sprintf("%s %s to a task, and there is no task yet.", p.title, belong))
		}
		if hasPrefixWord(f.rows[header-1], "given") {
			return header, p.rank, []string{"## " + p.title}, nil
		}
		return header, p.rank, []string{p.title + ":"}, nil
	case ofConstraints, ofType:
		words := []string{"task", "given"}
		if p.level == ofType {
			words = structHeads
		}
		owner := s.declared(words...)
		if owner == 0 {
			return 0, 0, nil, unreadable("There is nothing yet that I could check.")
		}
		if _, header = f.place(owner, 1); header > 0 {
			return header, p.rank, []string{p.title + ":"}, nil
		}
		if hasPrefixWord(f.rows[owner-1], "given") {
			return owner, 1, []string{"## Constraints", p.title + ":"}, nil
		}
		return owner, 1, []string{"Constraints:", "    " + p.title + ":"}, nil
	}
	return 0, p.rank, []string{p.title}, nil
}

// spaced adds the empty rows around a heading, and # Instructions where the
// rows after it need that.
func (f *source) spaced(at, header int, rows []string) []string {
	if !strings.HasPrefix(rows[0], "#") {
		return rows
	}
	if at > 1 {
		rows = append([]string{""}, rows...)
	}
	next := ""
	if at <= len(f.rows) {
		next = f.after(at)
	}
	switch {
	case next == "":
	case header == 0 && !strings.HasPrefix(next, "#"):
		rows = append(rows, "", "# Instructions")
	case strings.TrimSpace(f.rows[at-1]) != "":
		rows = append(rows, "")
	}
	return rows
}

// after is the next row that says something.
func (f *source) after(at int) string {
	for _, row := range f.rows[at-1:] {
		if row = strings.TrimSpace(row); row != "" {
			return row
		}
	}
	return ""
}

func (s *spot) write(p *area, header int, answer string) error {
	at := &spot{t: s.t, r: s.r, f: s.f, header: header}
	rows, err := p.write(at, answer)
	if err != nil {
		return err
	}
	e := s.t.edit(s.f)
	at.add(e, rows)
	return s.t.accept(e, answer)
}

// inputs adds to what a task takes.
func (s *spot) inputs(header int, list string) error {
	if header == 0 {
		return unreadable("Inputs belong to a task, and there is no task yet.")
	}
	names, ok := parameters(listed(list))
	if !ok {
		return unreadable(fmt.Sprintf("I can't use \"%s\" as names for inputs.", list))
	}
	e := s.t.edit(s.f)
	if hasPrefixWord(s.f.rows[header-1], "given") {
		row := s.f.rows[header-1] // What it returns can be on the same row.
		e.replace(header, header, []string{given(append(s.takes(), strings.Split(strings.ReplaceAll(names, "`", ""), ", ")...)) + row[len(givenNames().FindString(row)):]})
	} else if first := s.f.first(header); first > 0 && hasPrefixWord(strings.TrimSpace(s.f.rows[first-1]), "inputs") {
		row := strings.TrimRight(s.f.rows[first-1], " .\r")
		e.replace(first, first, []string{row + ", " + names})
	} else {
		e.insert(header+1, []string{s.f.lead(header) + "Inputs: " + names})
	}
	return s.t.accept(e, list)
}

// listed turns "a, b and c" into "a, b, c".
func listed(s string) string {
	return outside(s, func(part string) string {
		return strings.ReplaceAll(strings.ReplaceAll(part, ", and ", ", "), " and ", ", ")
	})
}

// declaration reads an answer that declares something for the whole file.
func (r *answers) declaration(a string) ([]string, error) {
	a = strings.TrimRight(a, " .")
	if m := taskHead().FindStringSubmatch(a); m != nil {
		return r.taskRows(m[1], m[2])
	}
	if name, rest, ok := strings.Cut(a, " with "); ok && hasPrefixWord(a, "task") {
		if name, ok := cutWord(name, "task"); ok && identifier(name) {
			return r.taskRows(name, strings.TrimPrefix(rest, "inputs "))
		}
	}
	for _, k := range []struct {
		word  string
		forms []*sentence
	}{{"task", tasks}, {"given", givens}, {"struct", structs}, {"enum", enums}, {"error", errorForms}, {"define", slices.Concat(structs, enums, errorForms)}} {
		rest, ok := cutWord(a, k.word)
		if !ok {
			continue
		}
		s := a
		switch k.word {
		case "define":
		case "given":
			if s = "Given " + rest; !strings.Contains(rest, "`") || strings.Contains(rest, "` `") {
				if s, ok = r.givenRow(rest); !ok {
					return nil, nil
				}
			}
		default:
			s = finish(k.word) + ": " + rest
			s = strings.Replace(s, ".: ", ": ", 1)
			if words := strings.Fields(rest); len(words) > 1 {
				s = finish(k.word)
				s = strings.TrimSuffix(s, ".") + ": " + strings.Join(words, "_")
			}
		}
		code, err := r.fix(s, k.forms, r.piece, unreadable(""))
		if err != nil {
			if k.word == "define" {
				return nil, nil
			}
			return nil, isNot(a, &Hole{Want: Instruction})
		}
		if (k.word == "define" || k.word == "given" && !strings.HasSuffix(code, "`")) && !strings.HasSuffix(code, ":") {
			code = finish(strings.TrimRight(code, "."))
		}
		return []string{code}, nil
	}
	return nil, nil
}

// givenRow reads what comes after "Given": the names, and a step if there is one.
func (r *answers) givenRow(rest string) (string, bool) {
	for i := range rest {
		body, begins := strings.CutPrefix(rest[i:], " ")
		please := ""
		if step, ok := strings.CutPrefix(body, "please "); ok {
			please, body = "please ", step
		}
		if !begins || !startsStep(body) {
			continue
		}
		names, ok := parameters(listed(strings.TrimRight(rest[:i], ", ")))
		if !ok {
			continue
		}
		inside := *r
		inside.names = append(slices.Clone(r.names), strings.Split(strings.ReplaceAll(names, "`", ""), ", ")...)
		rows, err := inside.statement(body)
		if err != nil || len(rows) > 1 || strings.HasSuffix(rows[0], ":") {
			continue
		}
		return given(strings.Split(strings.ReplaceAll(names, "`", ""), ", ")) + ", " + please + strings.ToLower(rows[0][:1]) + rows[0][1:], true
	}
	names, ok := parameters(listed(strings.TrimRight(rest, ": ")))
	return given(strings.Split(strings.ReplaceAll(names, "`", ""), ", ")), ok
}

// given writes the first row of a file that is a task itself.
func given(names []string) string {
	last := len(names) - 1
	if last == 0 {
		return "Given `" + names[0] + "`"
	}
	return "Given `" + strings.Join(names[:last], "`, `") + "` and `" + names[last] + "`"
}

func (r *answers) taskRows(name, list string) ([]string, error) {
	rows := []string{"Task: " + name}
	if strings.TrimSpace(list) != "" {
		names, ok := parameters(listed(list))
		if !ok {
			return nil, unreadable(fmt.Sprintf("I can't use \"%s\" as names for inputs.", list))
		}
		return r.under(rows[0], []string{"Inputs: " + names}), nil
	}
	return rows, nil
}

// What an answer becomes in each area.

func writeStep(s *spot, a string) ([]string, error) { return s.r.statement(a) }

func writeReference(s *spot, a string) ([]string, error) {
	if m := importing().FindStringSubmatch(a); m != nil {
		a = m[1]
	}
	var rows []string
	for _, item := range strings.Split(listed(a), ",") {
		item = strings.Trim(strings.TrimSpace(item), "`\"")
		path, alias, named := strings.Cut(item, " as ")
		if m := link.FindStringSubmatch(item); m != nil {
			path, alias, named = m[2], strings.Trim(m[1], "`"), true
		}
		path = strings.ReplaceAll(strings.TrimRight(path, " ."), "\\", "/")
		switch {
		case standard(strings.ToLower(path)):
			path = strings.ToLower(path)
		case !strings.HasSuffix(path, ".astr") && !strings.Contains(path, " "):
			path += ".astr"
		}
		found := standard(path) || strings.HasSuffix(path, ".astr") && bc.RelativePath(path)
		if found && s.t != nil && !standard(path) {
			_, err := os.Stat(filepath.Join(filepath.Dir(s.f.path), filepath.FromSlash(path)))
			found = err == nil
		}
		if !found {
			return nil, unreadable(fmt.Sprintf("I can't find anything called \"%s\".", a))
		}
		if alias = strings.TrimSpace(alias); named && identifier(alias) {
			if reserved(alias) {
				alias = "`" + alias + "`"
			}
			path = "[" + alias + "](" + path + ")"
		}
		rows = append(rows, "- "+path)
	}
	return rows, nil
}

func writeContext(s *spot, a string) ([]string, error) {
	name := strings.Trim(strings.TrimLeft(a, "# "), "`.: ")
	first, _, more := strings.Cut(strings.ToLower(name), " ")
	if slices.Contains(commandWords, first) {
		if more {
			return s.r.statement(a)
		}
		return nil, unreadable(fmt.Sprintf("I can't use \"%s\" as a name, because it is an instruction.", a))
	}
	if name = joined(name); !identifier(name) {
		return nil, unreadable(fmt.Sprintf("I can't use \"%s\" as a name.", a))
	}
	rows := []string{"## `" + name + "`"}
	if !s.r.file && (!s.empty() || strings.TrimSpace(s.f.rows[s.f.end(s.header)-1]) != "") {
		rows = append([]string{""}, rows...)
	}
	return rows, nil
}

func writeQuote(_ *spot, a string) ([]string, error) {
	var rows []string
	for _, row := range strings.Split(strings.TrimSpace(strings.TrimPrefix(a, ">")), "\n") {
		rows = append(rows, strings.TrimRight("> "+strings.TrimRight(row, "\r"), " "))
	}
	return rows, nil
}

func writeConstraints(s *spot, a string) ([]string, error) {
	for _, p := range areas {
		if p.level == ofConstraints && (oneOf(a, p.says) || strings.EqualFold(strings.TrimRight(a, ":."), p.title)) {
			return []string{p.title + ":"}, nil
		}
	}
	return nil, unreadable("I can only check at one of these two times.")
}

// writeBan is writeGuard for the whole file.
func writeBan(s *spot, a string) ([]string, error) {
	rows, err := writeGuard(s, a)
	if err == nil && strings.HasPrefix(rows[0], "- Do not change ") {
		return nil, unreadable("Only a task can keep a variable from changing.")
	}
	return rows, err
}

func writeGuard(_ *spot, a string) ([]string, error) {
	a = strings.TrimRight(a, ". ")
	for _, w := range []string{"do not", "don't", "dont", "never", "no"} {
		if rest, ok := cutWord(a, w); ok {
			a = rest
		}
	}
	if name, ok := cutWord(a, "change"); ok && identifier(strings.Trim(name, "`")) {
		return []string{"- Do not change `" + strings.Trim(name, "`") + "`."}, nil
	}
	a = strings.ToLower(a)
	var like []string
	for g := range bc.Guards {
		if g == "do not "+a {
			like = []string{g}
			break
		}
		if hasPrefixWord(strings.TrimPrefix(g, "do not "), a) || strings.HasSuffix(g, " "+a) {
			like = append(like, g)
		}
	}
	if len(like) != 1 {
		return nil, unreadable(fmt.Sprintf("I can't promise not to \"%s\".", a))
	}
	return []string{"- " + finish(like[0])}, nil
}

var obligation = strings.NewReplacer(" must not be ", " is not ", " must be ", " is ", " must not equal ", " is not equal to ", " must equal ", " is equal to ",
	" must not contain ", " does not contain ", " must contain ", " contains ", " must start with ", " starts with ", " must end with ", " ends with ")

// must is the other way round.
var must = strings.NewReplacer(" is not ", " must not be ", " is ", " must be ", " does not contain ", " must not contain ", " contains ", " must contain ",
	" starts with ", " must start with ", " ends with ", " must end with ")

func writeCheck(s *spot, a string) ([]string, error) {
	h, r := &Hole{Want: Condition}, s.r
	a = strings.TrimRight(a, " .")
	if strings.HasPrefix(strings.ToLower(s.head()), "before returning") && !slices.Contains(r.names, "result") {
		// There are two more names there, and they are only names in a formula.
		more := *r
		r, more.names = &more, append(slices.Clone(r.names), "result", "original")
	}
	code, err := r.fix(a, checks, r.piece, isNot(a, h))
	if err != nil { // "must" says the same as "is" there.
		said := outside(a, func(part string) string { return obligation.Replace(part) })
		if code, err = r.condition(said, h); err == nil && said != a {
			if again := outside(code, func(part string) string { return must.Replace(part) }); again != code {
				if _, err := r.fix(again, checks, r.piece, unreadable("")); err == nil {
					code = again
				}
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if r != s.r {
		code = strings.ReplaceAll(code, "`result`", "$result$")
	}
	return []string{"- " + code + "."}, nil
}

func writeJob(s *spot, a string) ([]string, error) {
	a = strings.TrimRight(a, " .")
	if !hasPrefixWord(a, "run") && !hasPrefixWord(a, "perform") {
		a = "run " + a
	}
	code, err := s.r.fix(a, jobs, s.r.piece, isNot(a, &Hole{Kind: "CALL"}))
	if err != nil {
		return nil, err
	}
	return []string{"- " + finish(code)}, nil
}

// each reads "a, b and c" as one row for each name, and anything else as one row.
func (s *spot) each(a string, forms []*sentence, h *Hole) ([]string, error) {
	list := strings.Split(listed(strings.TrimRight(a, " .")), ",")
	if slices.ContainsFunc(list, func(n string) bool { return !identifier(strings.Trim(strings.TrimSpace(n), "`")) }) {
		list = []string{strings.TrimRight(a, " .")}
	}
	var rows []string
	for _, item := range list {
		if name, _, _ := strings.Cut(item, ", defaulting "); s.r.file && !strings.Contains(name, ":") && len(strings.Fields(name)) > 1 {
			return nil, unreadable("") // It can be a name and a type.
		}
		code, err := s.r.fix(strings.TrimSpace(item), forms, s.r.piece, isNot(a, h))
		if err != nil {
			return nil, err
		}
		rows = append(rows, "- "+code)
	}
	return rows, nil
}

func writeField(s *spot, a string) ([]string, error) { return s.each(a, fields, &Hole{Want: Name}) }

func writeItem(s *spot, a string) ([]string, error) {
	var rows []string
	for _, item := range strings.Split(listed(strings.TrimRight(a, " .")), ",") {
		name, value, given := strings.Cut(strings.Replace(item, "=", ":", 1), ":")
		name = joined(strings.TrimSpace(name))
		if !identifier(name) {
			return nil, isNot(a, &Hole{Want: Name})
		}
		if given {
			code, err := s.r.value(strings.TrimSpace(value), &Hole{Want: Value})
			if err != nil {
				return nil, err
			}
			name += ": " + code
		}
		rows = append(rows, "- "+name)
	}
	return rows, nil
}

// message asks what an error says. Its parent does not answer that.
func (s *spot) message() string {
	for n := s.header + 1; n <= s.f.end(s.header); n++ {
		if hasPrefixWord(heading(s.f, n), "message") {
			return ""
		}
	}
	return areaOf(s.f, s.header).first
}

func writeMessage(s *spot, a string) ([]string, error) {
	if rest, ok := cutWord(a, "parent"); ok {
		name, err := s.r.errorName(rest, &Hole{Kind: "ERROR"})
		return []string{"Parent: " + name}, err
	}
	if rest, ok := cutWord(a, "message"); ok && rest != "" {
		a = rest
	} else if s.r.file {
		return nil, unreadable("")
	}
	if !strings.HasPrefix(a, `"`) {
		a = quote(a)
	}
	return []string{"Message: " + strings.TrimRight(a, ".")}, nil
}

// until asks for the rest of an answer. A row in a file has nobody to ask yet.
func (s *spot) until(question, help string, use func(string) error) error {
	if s.t == nil {
		return unreadable("")
	}
	s.t.unsure = true
	return s.t.until(question, help, use)
}

func (s *spot) doc() bool { return strings.HasPrefix(strings.TrimSpace(s.f.rows[s.header-1]), "## ") }

// result asks what a task gives back. A type by itself says it all.
func (s *spot) result() string {
	if s.empty() {
		return "What is in the result?"
	}
	if first := strings.TrimSpace(s.f.rows[s.f.first(s.header)-1]); hasPrefixWord(first, "return") && !strings.HasSuffix(first, ":") {
		return ""
	}
	return "What else is in the result?"
}

func writeOutput(s *spot, a string) ([]string, error) {
	a = strings.TrimRight(a, " .")
	if strings.HasPrefix(a, "|") {
		return s.table(a, "| Field | Type |")
	}
	if hasPrefixWord(a, "return") {
		bad := isNot(a, &Hole{Want: Instruction})
		code, err := s.r.fix(a, results, s.r.piece, bad)
		if err != nil {
			return nil, err
		}
		return []string{finish(code)}, nil
	}
	kind := determined().ReplaceAllString(a, "")
	if n := englishType(strings.ToLower(kind)); s.empty() && (n != strings.ToLower(kind) || slices.Contains(s.r.made.of("struct", "enum"), kind)) {
		if n == strings.ToLower(kind) {
			n = kind
		}
		article := "a "
		if strings.ContainsRune("AEIOU", rune(n[0])) {
			article = "an "
		}
		return []string{"Return " + article + n + "."}, nil
	}
	if s.r.file && !strings.Contains(a, ":") { // Nobody was asked for the name of a field.
		return nil, unreadable("")
	}
	var rows []string
	for _, item := range strings.Split(a, ", ") {
		code, err := s.r.fix(item, outputs, s.r.piece, isNot(item, &Hole{Want: Name}))
		if err != nil {
			return nil, err
		}
		if !s.doc() {
			rows = append(rows, "- "+code)
			continue
		}
		name, typ, _ := strings.Cut(code, ":")
		if strings.TrimSpace(typ) == "" {
			h := &Hole{Want: Type, Kind: "TYPE"}
			if err := s.until("What type should "+marked(bare(name))+" be?", help(h, nil), func(a string) (err error) {
				typ, err = s.r.typeName(a, h)
				return err
			}); err != nil {
				return nil, err
			}
		}
		row := "| " + name + " | " + strings.TrimSpace(typ) + " |"
		if rows == nil {
			var err error
			if rows, err = s.table(row, "| Field | Type |"); err != nil {
				return nil, err
			}
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// table puts what is missing above a row of a table: its header, and the line
// under that. Somebody who types those as well has not said anything new.
func (s *spot) table(row, head string) ([]string, error) {
	line := strings.Repeat("|---", strings.Count(head, "|")-1) + "|"
	plainly := strings.NewReplacer(" ", "", "`", "")
	above := 0
	for n := s.header + 1; n <= s.f.end(s.header); n++ {
		if strings.HasPrefix(strings.TrimSpace(s.f.rows[n-1]), "|") {
			above++
		}
	}
	switch ruled := strings.Trim(row, "|-: ") == ""; {
	case above != 1 && ruled, above == 0 && strings.EqualFold(plainly.Replace(row), plainly.Replace(head)):
		return nil, errAgain
	case ruled:
		return []string{row}, nil
	}
	rows, err := s.fields(splitCells(row), strings.HasSuffix(head, " Output |"))
	switch {
	case err != nil:
		return nil, err
	case above == 0:
		rows = append([]string{"", head, line}, rows...)
	case above == 1:
		rows = append([]string{line}, rows...)
	}
	return rows, nil
}

// takes lists the inputs of the task that the header is a part of.
func (s *spot) takes() (names []string) {
	if s.task() == 0 {
		return nil
	}
	task := s.task()
	row := s.f.rows[task-1]
	if hasPrefixWord(row, "given") {
		row = givenNames().FindString(row)
	} else if first := s.f.first(task); first > 0 {
		if row = strings.TrimSpace(s.f.rows[first-1]); !hasPrefixWord(row, "inputs") {
			return nil
		}
	}
	for _, m := range ticked().FindAllStringSubmatch(row, -1) {
		names = append(names, m[1])
	}
	return names
}

// required counts the inputs that an example cannot leave out.
func (s *spot) required() (n int) {
	task := s.task()
	row := s.f.rows[task-1]
	if hasPrefixWord(row, "given") {
		row = givenNames().FindString(row)
	} else if first := s.f.first(task); first > 0 {
		row = s.f.rows[first-1]
	}
	for _, input := range strings.Split(outside(row, func(s string) string { return strings.ReplaceAll(s, ",", "\n") }), "\n") {
		if !strings.Contains(input, " defaulting to ") && !strings.Contains(input, "any number of ") {
			n++
		}
	}
	return min(n, len(s.takes()))
}

func (s *spot) example() string {
	which := "an"
	if !s.empty() {
		which = "another"
	}
	if names := s.takes(); len(names) > 0 {
		return fmt.Sprintf("What is %s in %s example?", marked(names[0]), which)
	}
	return fmt.Sprintf("What should come out in %s example?", which)
}

// unlabeled takes the label off a row of an example. The place says which row
// it is, so the label can be misspelled, but it cannot be the one of the other row.
func unlabeled(a, label, other string) (string, error) {
	a = marker().ReplaceAllString(strings.TrimSpace(a), "")
	head, rest, colon := cutColon(a)
	switch {
	case !colon:
		if rest, ok := cutWord(a, label); ok {
			return rest, nil
		}
	case asciiEqual(head, other):
		return "", unreadable(fmt.Sprintf("I need the %s of the example first.", label))
	case head == "", asciiEqual(head, label), identifier(head) && slip(head, label):
		return rest, nil
	}
	return a, nil
}

// writeOutcome writes the second row of an example in a task.
func writeOutcome(s *spot, a string) ([]string, error) {
	a, err := unlabeled(a, "output", "input")
	if err != nil {
		return nil, err
	}
	code, err := s.r.value(a, &Hole{Want: Value, Kind: "VALUE"})
	return []string{"Output: " + code}, err
}

// tableHead is the first row of a table of examples.
func tableHead(names []string) string {
	head := "|"
	for _, name := range names {
		head += " `" + name + "` |"
	}
	return head + " Output |"
}

// exampleTable is what a table of examples looks like.
func (s *spot) exampleTable() (head, row string) {
	names := s.takes()
	row = "|"
	for i := range len(names) + 1 {
		row += fmt.Sprintf(" %d |", i+1)
	}
	return tableHead(names), row
}

var outputLabel = pattern(`,?\s+(?i:output)\s*:`)

func writeExample(s *spot, a string) ([]string, error) {
	names := s.takes()
	head := tableHead(names)
	if strings.HasPrefix(a, "|") {
		if !s.doc() {
			return []string{a}, nil
		}
		return s.table(a, head)
	}
	h := &Hole{Want: Value, Kind: "VALUE"}
	first, _, labeled := cutColon(marker().ReplaceAllString(strings.TrimSpace(a), ""))
	labeled = labeled && asciiEqual(first, "input") // The whole row is there then, and not only the first value.
	label, other := "input", "output"
	if len(names) == 0 && !labeled && !s.half {
		label, other = other, label
	}
	a, err := unlabeled(a, label, other)
	if err != nil {
		return nil, err
	}
	if label == "input" { // Both rows can be on one.
		a = outside(a, func(s string) string { return outputLabel().ReplaceAllString(s, " -> ") })
	}
	in, out, whole := strings.Cut(a, "->")
	if label == "output" && !whole { // Nothing goes in, so this is what comes out.
		in, out, whole = "", a, true
	}
	var values []string
	if len(names) > 0 || strings.TrimSpace(in) != "" {
		values = arguments(in)
	}
	if s.r.file && strings.Contains(in, ",") && strings.Contains(quotedText().ReplaceAllString(in, ""), `"`) {
		return nil, unreadable("") // Nobody can tell where a text without its end stops.
	}
	if whole {
		values = append(values, out)
	} else if len(values) != len(names) && !s.half && !labeled {
		values = []string{in}
	}
	for i := range values {
		code, err := s.r.value(strings.TrimSpace(values[i]), h)
		if err != nil {
			return nil, err
		}
		values[i] = code
	}
	if s.half && !whole && !s.doc() {
		return []string{strings.TrimRight("- Input: "+strings.Join(values, ", "), " ")}, nil
	}
	given := len(values)
	for more := !whole; more; {
		question, last := "And what should come out?", labeled && len(values) >= s.required() || len(values) >= len(names)
		if more = !last; more {
			question = "And what is " + marked(names[len(values)]) + "?"
		}
		if err := s.until(question, anyValue, func(a string) error {
			label, other := "output", "input"
			if !last {
				label, other = names[len(values)], "output"
			}
			if a, err = unlabeled(a, label, other); err != nil {
				return err
			}
			code, err := s.r.value(a, h)
			if err == nil {
				values = append(values, code)
			}
			return err
		}); err == errTaken && len(values) > given {
			values, more = values[:len(values)-1], true
		} else if err != nil {
			return nil, err
		}
	}
	if s.doc() {
		for i := range values {
			values[i] = strings.ReplaceAll(values[i], "|", `\|`)
		}
		return s.table("| "+strings.Join(values, " | ")+" |", head)
	}
	last := len(values) - 1
	return []string{strings.TrimRight("- Input: "+strings.Join(values[:last], ", "), " "), "  Output: " + values[last]}, nil
}

func (s *spot) nextCase() string {
	if s.empty() {
		return "Which value is the first case for?"
	}
	lead := s.f.lead(s.header)
	for n := s.header + 1; n <= s.f.end(s.header); n++ {
		if row := s.f.rows[n-1]; indentation(row) == lead && hasPrefixWord(heading(s.f, n), "otherwise") {
			return "" // It stands for all the rest.
		}
	}
	return "Which value is the next case for? Type otherwise for all the rest."
}

func writeCase(s *spot, a string) ([]string, error) {
	head, body, _ := cutColon(strings.TrimRight(a, " ."))
	var code string
	var err error
	if asciiEqual(head, "otherwise") || asciiEqual(head, "else") || asciiEqual(head, "default") {
		code = "Otherwise"
	} else if s.r.file {
		if code, _ = s.r.plain(head, false); code == "" {
			return nil, unreadable("")
		}
	} else if code, err = s.r.value(head, &Hole{Want: Value, Kind: "VALUE"}); err != nil {
		return nil, err
	}
	if body == "" {
		return []string{code + ":"}, nil
	}
	rows, err := s.r.statement(body)
	return s.r.under(code+":", rows), err
}

// cutColon splits at the first colon that is not in quotes, brackets or a formula.
func cutColon(s string) (left, right string, ok bool) {
	at := -1
	outsideAt(s, func(i int) {
		if at < 0 && s[i] == ':' {
			at = i
		}
	})
	if at < 0 {
		return s, "", false
	}
	return strings.TrimSpace(s[:at]), strings.TrimSpace(s[at+1:]), true
}

func outsideAt(s string, see func(int)) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '`':
			i = skipQuoted(s, i) - 1
			if i < 0 {
				return
			}
		case '[', '(', '{':
			depth++
		case ']', ')', '}':
			depth--
		default:
			if depth == 0 {
				see(i)
			}
		}
	}
}

// field is the next field of a new struct that has no value yet.
func (s *spot) field() (name string) {
	if s.t == nil {
		return ""
	}
	head := s.head()
	written := map[string]bool{}
	for n := s.header + 1; n <= s.f.end(s.header); n++ {
		if name, _, ok := cutColon(heading(s.f, n)); ok {
			written[strings.Trim(name, "`")] = true
		}
	}
	for _, u := range s.t.draft.units {
		for typ, d := range u.types {
			if d.items != nil || !slices.ContainsFunc(strings.FieldsFunc(head, func(r rune) bool { return !identPart(r) }), func(w string) bool { return w == typ }) {
				continue
			}
			for i, field := range d.fields { // Those without a default come first.
				if !written[field.Name] && (name == "" || d.defaults[i] == nil) {
					if name = field.Name; d.defaults[i] == nil {
						return name
					}
				}
			}
		}
	}
	return name
}

func (s *spot) assignment() string {
	if name := s.field(); name != "" {
		return "What is " + marked(name) + "?"
	}
	if s.empty() {
		return "Which field do you want to set?"
	}
	return ""
}

func writeAssignment(s *spot, a string) ([]string, error) {
	h := &Hole{Want: Value, Kind: "VALUE"}
	name, value := s.field(), a
	if left, right, ok := cutColon(strings.Replace(a, " = ", ": ", 1)); ok && identifier(strings.Trim(left, "`")) {
		name, value = strings.Trim(left, "`"), right
	} else if name == "" {
		return nil, isNot(a, &Hole{Want: Name})
	}
	code, err := s.r.value(value, h)
	if err != nil {
		return nil, err
	}
	return []string{"- `" + name + "`: " + code}, nil
}
