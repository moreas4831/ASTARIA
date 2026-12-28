package compiler

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"astaria/internal/types"
	"astaria/internal/vm"
)

// Two things can be asked. What is missing has to come from the person, so that
// question is open. What is written already can only be decided on: every way to
// go on is listed once, and one of them is picked. Whatever is picked settles
// the matter, so nothing is asked about it a second time.

// way is one way to go on with something that is written already.
type way struct {
	label string
	do    func(lead string) error // lead begins the next question, if there is one
	again bool                    // it leads back to a question that was there before
}

// lead shows the line that a question is about. The line that was just answered
// needs no introduction.
func (t *conversation) lead(f *source, n int) string {
	if strings.TrimSpace(strings.Join(f.rows[n:], "")) == "" && t.fresh(f, n) {
		return ""
	}
	return t.row(f, n)
}

// row shows a line with its number.
func (t *conversation) row(f *source, n int) string {
	row := strings.ReplaceAll(strings.TrimSpace(f.rows[n-1]), "\t", " ")
	if utf8.RuneCountInString(row) > widest {
		row = string([]rune(row)[:widest]) + "..."
	}
	return t.line(f.path, n) + "  " + row + "\n"
}

const widest = 100 // characters of a line that are worth showing

// decide goes on in the way that the person picks. A way that turns out not to
// fit is not offered again.
func (t *conversation) decide(lead, question string, list []way) error {
	remark := ""
	for {
		n, err := t.pick(remark+lead, lead, question, list)
		var bad unreadable
		if len(list) < 2 || !errors.As(err, &bad) {
			return err
		}
		if err := t.missed(); err != nil {
			return err
		}
		remark, list = string(bad)+"\n", slices.Delete(slices.Clone(list), n, n+1)
		if len(list) == 1 {
			question = "" // Only one way is left.
		}
	}
}

// pick lets the person pick one of the ways. A single way is no choice.
func (t *conversation) pick(prompt, lead, question string, list []way) (picked int, err error) {
	if len(list) == 1 {
		question = strings.TrimSuffix(question, "\nWhat should I do?")
		if list[0].again {
			t.who.Say(prompt + question)
		}
		return 0, list[0].do(strings.TrimRight(prompt+question, "\n") + "\n")
	}
	menu := ""
	for i, w := range list {
		menu += fmt.Sprintf("\n%3d  %s", i+1, strings.ReplaceAll(w.label, "\n", "\n     "))
	}
	err = t.until(prompt+question+menu, "Type "+numbers(len(list))+".", func(a string) error {
		picked = slices.IndexFunc(list, func(w way) bool {
			return strings.EqualFold(strings.ReplaceAll(a, "`", ""), strings.ReplaceAll(w.label, "`", ""))
		})
		if n, err := strconv.Atoi(strings.Trim(a, " .!)#")); err == nil {
			picked = n - 1
		}
		if picked < 0 || picked >= len(list) {
			return unreadable("I can only take one of those numbers here.")
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	defer func(before bool) { t.picked = before }(t.picked)
	t.picked = true // Then /back leads here again.
	return picked, list[picked].do(lead)
}

// numbers says which numbers can be typed.
func numbers(n int) string {
	if n > 3 {
		return fmt.Sprintf("a number from 1 to %d", n)
	}
	return []string{"1", "1 or 2", "1, 2 or 3"}[n-1]
}

// edits is a way that is already worked out.
func (t *conversation) edits(label string, e *edit) way {
	return way{label: label, do: func(string) error { return t.accept(e, label) }}
}

// anyway is what can be done with every line, whatever is wrong with it.
func (t *conversation) anyway(f *source, h *Hole) []way {
	if t.fresh(f, h.Start.Line) {
		return []way{{label: "write it again", do: func(string) error {
			t.picked = false
			return t.back()
		}, again: true}}
	}
	what := "line"
	if h.Want == Instruction && !whole(f, h) {
		what = "step"
	}
	list := []way{{label: "write this " + what + " again", do: func(lead string) error { return t.retype(f, h, lead) }}}
	first := h.Start.Line
	last, under := f.block(first)
	last = max(last, h.End.Line)
	if !f.alone(first) && (f.first(first) == 0 || f.titled(first)) && (whole(f, h) || first == h.End.Line) {
		list = append(list, way{label: "remove this line" + andUnder(under), do: func(string) error {
			e := t.edit(f)
			e.replace(first, last, nil)
			return t.accept(e, "remove")
		}})
	}
	return list
}

// settle asks which of a few ways is right. Without any, there is nothing to
// decide, and the line is asked for at once.
func (t *conversation) settle(f *source, h *Hole, question, ask string, list []way) error {
	lead := t.lead(f, h.Start.Line)
	if len(list) == 0 && !t.fresh(f, h.Start.Line) {
		return t.retype(f, h, lead+question+"\n")
	} else if len(list) > 0 {
		question += "\n" + ask
	}
	return t.decide(lead, question, append(list, t.anyway(f, h)...))
}

// fresh reports whether a line was just added by an answer. Then there is
// nothing to mend: the answer can simply be given again.
func (t *conversation) fresh(f *source, line int) bool {
	i := len(t.history) - 1
	for i > 0 && t.history[i].follows {
		i--
	}
	if !t.blank || i < 0 || t.history[i].path != f.path {
		return false
	}
	before := strings.Split(strings.TrimRight(t.history[i].before, "\n"), "\n")
	after := strings.Split(strings.TrimRight(strings.Join(f.rows, "\n"), "\n"), "\n")
	at := 0
	for at < len(before) && at < len(after) && before[at] == after[at] {
		at++
	}
	if len(before) == 1 && before[0] == "" {
		return true
	}
	return line > at && line <= at+len(after)-len(before)
}

// retype asks for a line, or for one step of it.
func (t *conversation) retype(f *source, h *Hole, lead string) error {
	line := h.Start.Line
	if h.Want != Instruction {
		h = h.row(f, line)
	}
	header := f.holder(line)
	question, way := "What should it say?", "Type the whole line."+t.quotes(f, h)
	now := strings.Trim(marker().ReplaceAllString(strings.ReplaceAll(strings.TrimSpace(f.rows[line-1]), "`", ""), ""), " .")
	if like := t.sample(f, h); like != "" && like != now { // The row can be its own example.
		way = "Type the whole line, like: " + like
	} else if a := areaOf(f, header); a.help != "" && a.like == "" && !f.titled(line) && f.first(line) == 0 {
		way = t.at(f, header).unused(a.help) // It tells what a whole row looks like.
		if strings.HasSuffix(way, "like: "+now) {
			way = "Type the whole line."
		}
	}
	if h.Want == Instruction && !whole(f, h) {
		question, way = fmt.Sprintf("What should it say instead of \"%s\"?", h.Have), "Type one step."+inQuotes
	}
	last, under := f.block(line)
	spare := under > 0 || removable(f, h)
	if spare && areaOf(f, header).steps() && f.repeats(line) {
		way += "\n" + strings.Replace(leftOut(under), "skip", skips[1], 1) // A plain "skip" is a step there.
	} else if spare {
		way += "\n" + leftOut(under)
	}
	return t.until(lead+question, way, func(a string) error {
		if oneOf(a, finished) {
			return unreadable("I still need this line.")
		}
		if hasPrefixWord(strings.TrimSpace(f.rows[line-1]), "output") && hasPrefixWord(a, "output") {
			if e := t.inPlace(a); e != nil { // Its input has a row of its own.
				return t.accept(e, a)
			}
		}
		h := h
		if !whole(f, h) && (marker().MatchString(a) || sentencesOn(a) > 1) {
			h = h.row(f, line) // It is the whole line after all.
		}
		at := t.at(f, header)
		if spare && oneOf(a, skips) && !(oneOf(a, skips[:1]) && areaOf(f, header).steps() && f.repeats(line)) {
			e := t.edit(f)
			e.replace(line, max(h.End.Line, last), nil)
			return t.accept(e, a)
		}
		at.half = f.first(line) > 0 || f.next(line) > 0 && hasPrefixWord(strings.TrimSpace(f.rows[f.next(line)-1]), "output")
		rows, err := at.steps(a)
		if err != nil {
			return err
		}
		return t.rewrite(f, h, rows, a)
	})
}

// leftOut says how to leave out a row with the ones under it.
func leftOut(under int) string {
	if under == 0 {
		return "Type skip to leave this line out."
	}
	return "Type skip to leave out this line" + andUnder(under) + "."
}

func andUnder(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return " and the one under it"
	}
	return fmt.Sprintf(" and the %d lines under it", n)
}

// titled reports whether row n is a heading.
func (f *source) titled(n int) bool { return strings.HasPrefix(strings.TrimSpace(f.rows[n-1]), "#") }

// sample is a row that can be typed for the one with the hole as it is, or "".
func (t *conversation) sample(f *source, h *Hole) string {
	n, best, fewest := h.Start.Line, "", 0
	if f.stray(n) != "" || h.Err != nil && h.Err.rule == noTask {
		return "" // No other words help it here.
	}
	for _, like := range t.at(f, f.over(n)).samples(n) {
		at := t.at(f, f.over(n))
		at.half = true // An example never asks for the rest of itself.
		rows, err := at.steps(like)
		if err != nil || like == "" {
			continue
		}
		if more, ok := t.instead(f, h, rows); ok && (more <= 0 || areaOf(f, f.over(n)).steps()) && (best == "" || more < fewest) {
			best, fewest = like, more
		}
	}
	return best
}

// instead tries another row in place of the one with the hole, and tells whether
// it can be read there and how many more of the others cannot be read then.
func (t *conversation) instead(f *source, h *Hole, like []string) (more int, ok bool) {
	n := h.Start.Line
	e := t.edit(f)
	e.replace(n, h.End.Line, indent(f.lead(f.over(n)), like))
	d, _, _, err := t.check(e, like[0])
	if err != nil {
		return 0, false
	}
	others := slices.DeleteFunc(t.lost(f, t.draft), func(row int) bool { return row >= n && row <= h.End.Line })
	return len(t.lost(&e.source, d)) - len(others), !t.stumbles(&e.source, d)[n]
}

// samples lists what row n can look like if it is a header, or neither a step nor
// explained in words.
func (s *spot) samples(n int) (list []string) {
	f, row := s.f, strings.TrimSpace(s.f.rows[n-1])
	a := areaOf(f, s.header)
	switch {
	case strings.Trim(row, "# ") == "" && areaOf(f, f.section(n)).title == "# Context":
		return []string{"## `review`"}
	case strings.HasPrefix(row, "#"):
		for _, b := range slices.Backward(areas) { // The most common ones come last in a file.
			switch title := "## " + b.title; {
			case !strings.HasPrefix(row, "##") && b.level == ofFile:
				list = append(list, b.title)
			case strings.HasPrefix(row, "##") && slices.Contains(b.heads, strings.ToLower(title)):
				list = append(list, title)
			}
		}
		return list
	case a.table != nil && s.doc():
		head, cells := a.table(s)
		if f.first(s.header) == n {
			return []string{head}
		}
		return []string{cells}
	case f.first(n) > 0 && a.like == "":
		if lone(row) == "\"" { // What is under it can be the rest of a text.
			return nil
		}
		if part := areaCalled(row); part != program && part.head != "" {
			return []string{part.head}
		}
		return []string{example(row, true)}
	case a.steps():
		return []string{example(row, strings.HasSuffix(row, ":"))}
	}
	return []string{a.like}
}

// block is where the lines end that cannot stay without row n, and how many there
// are. Steps under a heading can, but a table or a condition cannot.
func (f *source) block(n int) (last, under int) {
	first := f.first(n)
	if first == 0 || f.titled(n) && areaCalled(heading(f, n)).steps() && !strings.HasPrefix(strings.TrimSpace(f.rows[first-1]), "|") {
		return n, 0
	}
	last = f.end(n)
	for _, row := range f.rows[n:last] {
		if strings.TrimSpace(row) != "" {
			under++
		}
	}
	return last, under
}

// repeats reports whether row n is in a loop, where skip is a step.
func (f *source) repeats(n int) bool {
	for n = f.over(n); n > 0; n = f.over(n) {
		if f.loops(n) {
			return true
		}
	}
	return false
}

func (f *source) loops(n int) bool {
	row := strings.TrimSpace(f.rows[n-1])
	return hasPrefixWord(row, "for") || hasPrefixWord(row, "while") || hasPrefixWord(row, "repeat")
}

const inQuotes = " Put text in quotes, like: print \"Hello\""

// steps reads a row that can hold several steps.
func (s *spot) steps(a string) ([]string, error) {
	if !areaOf(s.f, s.header).steps() || sentencesOn(a) < 2 {
		return s.read(a)
	}
	var list []string
	for _, step := range split(line{text: marker().ReplaceAllString(a, "")}) {
		rows, err := s.read(step.text)
		if err != nil {
			return nil, err
		}
		if len(rows) > 1 || strings.HasSuffix(rows[0], ":") {
			return s.read(a)
		}
		list = append(list, rows[0])
	}
	return []string{strings.Join(list, " ")}, nil
}

// quotes reminds of them where the line can be a step.
func (t *conversation) quotes(f *source, h *Hole) string {
	if n := h.Start.Line; f.first(n) == 0 && areaOf(f, f.over(n)).steps() {
		if more, ok := t.instead(f, h, []string{`Print "Hello".`}); ok && more <= 0 {
			return inQuotes
		}
	}
	return ""
}

var ownQuotes = pattern("[\"“”]|(?:^|[ (,])['‘]")

// which asks what an answer means. Both /back and the last way lead to the
// question that it was typed for.
func (t *conversation) which(question string, list []way) error {
	t.unsure = true
	_, err := t.pick("", "", question, append(list, way{label: "write it again", do: func(string) error {
		t.misses = 0
		return errTaken
	}}))
	return err
}

var separators = pattern(`,? and |, *`)

// certain uses a step that was typed. Words without quotes could be text or a
// thing I don't know, and that is not for me to decide.
func (t *conversation) certain(a *area, e *edit, answer string, rows []string) error {
	use := func(string) error { return t.accept(e, answer) }
	if hasPrefixWord(rows[0], "ask") || !a.steps() || ownQuotes().MatchString(answer) { // What to ask is always text.
		return use("")
	}
	_, text, ok := strings.Cut(strings.Join(rows, "\n"), "\"")
	if !ok {
		return use("")
	}
	text, _, _ = strings.Cut(text, "\"")
	list := []way{{label: "the text \"" + text + "\"", do: use}}
	if items := separators().Split(text, -1); len(items) > 1 && hasPrefixWord(rows[0], "let") {
		for i := range items {
			items[i] = quote(items[i])
		}
		code := strings.Join(items, ", ")
		list = append(list, way{label: "the list " + code, do: func(string) error {
			e.swap(quote(text), "["+code+"]")
			return use("")
		}})
	}
	return t.which(fmt.Sprintf("I can't tell what \"%s\" means.\nWhat did you mean?", text), list)
}

// subject matches what stands in front of the thing that a loop or a condition is
// about. Nobody asks that about a word, or goes through it letter by letter.
var subject = pattern(`\b(?i:if|while|until|in) $`)

// unquoted puts quotes around a word that may only have lacked them, in the row
// itself and in the block under it. It has to make sense there as text.
func (t *conversation) unquoted(f *source, h *Hole) *edit {
	first := h.Start.Line
	name := "`" + h.Have + "`"
	before, _, there := strings.Cut(f.rows[first-1], name)
	if t.sure[h.Have] || !there || subject().MatchString(before) {
		return nil
	}
	last := max(first, f.end(first))
	rows := slices.Clone(f.rows[first-1 : last])
	for i, row := range rows {
		rows[i] = strings.ReplaceAll(strings.TrimRight(row, "\r"), name, quote(h.Have))
	}
	e := t.edit(f)
	e.replace(first, last, rows)
	d, err := Read(t.path, &Options{files: map[string]string{e.path: e.text()}})
	if err != nil || slices.ContainsFunc(d.Holes, func(o *Hole) bool {
		return t.place(o) == e.path && e.touches(o) && (o.Have == h.Have || !slices.ContainsFunc(t.draft.Holes, func(was *Hole) bool { return was.Have == o.Have && was.Want == o.Want }))
	}) {
		return nil
	}
	if d.Program == nil {
		return e
	}
	for _, c := range types.Check(d.Program) {
		has := func(k vm.Kinds) bool {
			return slices.ContainsFunc(c.Given, func(v types.Value) bool { return v.Kinds&k != 0 })
		}
		if t.place(&Hole{Start: c.At.Pos}) == e.path && c.At.Pos.Line >= first && c.At.Pos.Line <= last && has(vm.OfString) && !has(vm.OfList) { // It can still be put into a list.
			return nil
		}
	}
	return e
}
