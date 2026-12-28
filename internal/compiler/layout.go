package compiler

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Where a row stands. Marks that a heading needs are put right, because they can
// only mean one thing. A row that stands in no block is never moved without
// asking: every place that is open there is offered once.

// insideText finds the rows that go on with a text: what is in a code block, and
// what a string has after its first row. The row that opens it is not one of them.
// A string that was never closed takes the rows after it as well, up to the next
// quote, so the compiler only stumbles further down. Those are the unclosed rows.
// Without a list of broken rows, only the texts themselves tell.
func insideText(rows []string, broken map[int]bool) (in map[int]bool, unclosed []int) {
	in = map[int]bool{}
	rest := strings.Join(rows, "\n") + "\n"
	next := func(i int) string {
		here := rest
		rest = rest[len(rows[i])+1:]
		return here
	}
	for i := 0; i < len(rows); i++ {
		row, here := rows[i], next(i)
		extra := 0
		if mark := fenceOf(strings.TrimSpace(row)); mark != "" {
			// A mark without another half does not open anything.
			extra = slices.IndexFunc(rows[i+1:], func(s string) bool { return closes(s, mark) }) + 1
		} else if strings.Contains(row, `"`) && !strings.HasPrefix(row, ">") {
			extra = stringLines(here)
			stumbles := broken == nil
			for k := i; k < min(len(rows), i+extra+2); k++ {
				stumbles = stumbles || broken[k+1]
			}
			if extra > 0 && stumbles && !opensText(row) && !paired1(here) {
				unclosed, extra = append(unclosed, i+1), 0
			}
		}
		for ; extra > 0; extra-- {
			i++
			next(i)
			in[i+1] = true
		}
	}
	return in, unclosed
}

// unclosed is the row with the string that takes the row of a hole as well, or 0.
func (t *conversation) unclosed(f *source, h *Hole) (n int) {
	_, list := insideText(prepareSource(strings.Join(f.rows, "\n")).rows, t.stumbles(f, t.draft))
	for _, at := range list {
		if at <= h.Start.Line {
			n = at
		}
	}
	return n
}

// opensText reports whether a string begins at the end of a row.
func opensText(row string) bool { return strings.HasSuffix(strings.TrimSpace(row), `"`) }

// paired1 reports whether every string after the first one ends where it should.
func paired1(text string) bool {
	for first := true; text != ""; first = false {
		end := 0
		for range stringLines(text) + 1 {
			end += strings.IndexByte(text[end:], '\n') + 1
		}
		row, others, more := strings.Cut(text[:end-1], "\n")
		if at := strings.LastIndexByte(others, '\n'); first && at >= 0 && strings.Contains(strings.ReplaceAll(others[:at], `""`, ""), `"`) {
			return false // One string ends and another one begins between them.
		}
		if more && !first && !opensText(row) || strings.Count(text[:end], `"`)%2 != 0 {
			return false
		}
		text = text[end:]
	}
	return true
}

// given1 lists the names a row gives.
func given1(row string) (names []string) {
	s := marker().ReplaceAllString(strings.TrimSpace(row), "")
	for _, m := range slices.Concat(defining().FindAllStringSubmatch(s, 1), binding1().FindAllStringSubmatch(s, -1)) {
		names = append(names, m[1])
	}
	if hasPrefixWord(s, "for") || hasPrefixWord(s, "given") || hasPrefixWord(s, "inputs") || strings.HasPrefix(s, "## `") {
		for _, m := range ticked().FindAllStringSubmatch(s, -1) {
			names = append(names, m[1])
		}
	}
	return names
}

// parent is the header that a row stands under, or 0.
func parent(rows []string, n int) int {
	for i := n - 1; i > 0; i-- {
		if s := strings.TrimSpace(rows[i-1]); s != "" && depth(rows[i-1]) < depth(rows[n-1]) {
			return i
		}
	}
	return 0
}

// owner is the header above a row that a sentence can go on with, or 0.
func owner(f *source, n int, kind string) int {
	begins := func(s string) bool {
		s = strings.ToLower(marker().ReplaceAllString(s, ""))
		handler := strings.HasPrefix(s, "if an error occurs") || hasPrefixWord(s, "if") && strings.Contains(s, " occurs")
		if kind == "try" {
			return hasPrefixWord(s, "try") || hasPrefixWord(s, "catch") || handler || hasPrefixWord(s, "else") || strings.HasPrefix(s, "if successful")
		}
		return hasPrefixWord(s, "if") && !handler || strings.HasPrefix(s, "otherwise, if")
	}
	rows := f.layout()
	at := depth(rows[n-1])
	for i := n - 1; i > 0; i-- {
		s := strings.TrimSpace(rows[i-1])
		if s == "" || depth(rows[i-1]) > at {
			continue
		}
		inCase := kind == "if" && hasPrefixWord(marker().ReplaceAllString(rowAt(f, parent(rows, i)), ""), "depending")
		if depth(rows[i-1]) == at && !begins(s) && !hasPrefixWord(s, "otherwise") && !inCase {
			continue
		}
		if begins(s) || inCase {
			return i
		}
		if at = depth(rows[i-1]); at == 0 {
			break
		}
	}
	return 0
}

func rowAt(f *source, n int) string {
	if n < 1 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(f.rows[n-1]))
}

// item reads the mark of a list item: its number, -1 for a dash, or 0.
func item(text string) int {
	m := strings.TrimSpace(marker().FindString(text))
	if n, err := strconv.Atoi(strings.TrimSuffix(m, ".")); err == nil {
		return n
	} else if m != "" {
		return -1
	}
	return 0
}

// names1 reports whether a row can be the name of a text. Without any mark, only
// one word can that is nothing else.
func names1(row string, broken bool) bool {
	return strings.HasPrefix(row, "#") || broken && continues(row) == "" && strings.Trim(row, "`~") != "" && !strings.Contains(row, " ") && areaCalled(row).heads[0] == ""
}

// sectionEnd is where a row goes on after the heading of a section, or 0.
func sectionEnd(text string) int {
	for _, a := range areas {
		for _, head := range a.heads {
			if n := len(head) + 1; a.level == ofFile && len(text) > n && asciiEqual(text[:n], head+" ") {
				return n
			}
		}
	}
	return 0
}

// stumbles lists the rows of a file that the compiler could not read.
func (t *conversation) stumbles(f *source, d *Draft) map[int]bool {
	rows := map[int]bool{}
	for _, h := range d.Holes {
		switch {
		case t.place(h) != f.path || h.naming:
		case h.Want != Body:
			rows[h.Start.Line] = true
		case f.unread(h) > 0: // It is not empty: what is there cannot be read.
			rows[f.unread(h)] = true
		}
	}
	return rows
}

// lost lists the rows of a file with words that cannot be read.
func (t *conversation) lost(f *source, d *Draft) (rows []int) {
	for _, h := range d.Holes {
		if t.place(h) != f.path {
			continue
		} else if h.unread() {
			rows = append(rows, h.Start.Line)
		} else if n := f.unread(h); n > 0 {
			rows = append(rows, n)
		}
	}
	return rows
}

// holds reports whether a titled part can stand right under a header.
func (f *source) holds(header int, a *area) bool {
	over := areaOf(f, header)
	head := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return slices.Contains(over.heads, w) })
	}
	switch a.level {
	case ofFile:
		return over == program
	case ofTask:
		return head("task", "given") || a.title == "Constraints" && head(structHeads...)
	case ofConstraints, ofType:
		return over.title == "Constraints"
	}
	return false
}

// parts lists what the parts under a header are called.
func (f *source) parts(header int) (names []string) {
	for _, a := range areas {
		if a.level != ofFile && a.title != "" && f.holds(header, a) {
			names = append(names, a.title)
		}
	}
	return names
}

// title is the header of the part that a text names under a header, with the
// marks it needs there, or "". Every word has to be right.
func (f *source) title(header int, text string) string {
	words := strings.TrimRight(strings.TrimLeft(text, "# "), " .:")
	for _, a := range areas {
		if a.title == "" || !f.holds(header, a) {
			continue
		}
		name := strings.TrimPrefix(a.title, "# ")
		for _, head := range a.heads { // A section can have two names, and both are right.
			if head = strings.TrimPrefix(head, "# "); a.level == ofFile && asciiEqual(words, head) {
				name = upper(head)
			}
		}
		switch {
		case !asciiEqual(words, name):
		case a.level == ofFile:
			return "# " + name
		case a.level == ofTask && f.doc(header):
			return "## " + name
		default:
			return name + ":"
		}
	}
	return ""
}

// doc reports whether the parts under a header are headings: the whole file is
// one task then.
func (f *source) doc(header int) bool {
	return header > 0 && hasPrefixWord(strings.TrimSpace(f.rows[header-1]), "given")
}

// names finds the part that a text names under a header, or under one that this
// header stands under itself.
func (f *source) names(header int, text string) string {
	for ; ; header = f.over(header) {
		if title := f.title(header, text); title != "" || header == 0 {
			return title
		}
	}
}

// headingOf finds the part of a file that a row with "#" names. One wrong letter
// does not make a comment of it.
func headingOf(text string) *area {
	words := strings.TrimRight(strings.TrimLeft(text, "# "), " .:")
	if !strings.HasPrefix(text, "#") || words == "" {
		return nil
	}
	for _, same := range []func(a, b string) bool{asciiEqual, slip} {
		for _, a := range areas {
			if (a.level == ofFile || a.level == ofTask) && slices.ContainsFunc(a.heads, func(head string) bool { return same(words, strings.TrimLeft(head, "# ")) }) {
				return a
			}
		}
	}
	return nil
}

// sectionOf reports whether a row is the heading of a section, right or not.
func sectionOf(text string) bool {
	a := headingOf(text)
	return a != nil && a.level == ofFile
}

// headings puts the marks of titles right. A row that says exactly the name of a
// part is its title, and the first row of a file with sections is the title of
// the file.
func (w *tidying) headings(broken map[int]bool) (changed bool) {
	inside, first := w.texts(), true
	for n := 1; n <= len(w.rows); n++ {
		f, s := &source{rows: w.rows}, strings.TrimSpace(w.rows[n-1])
		if s == "" || inside[n] || strings.HasPrefix(s, "<!--") {
			continue
		}
		top := first
		if first = false; !broken[n] && !strings.HasPrefix(s, "#") {
			continue
		}
		now, lead := f.names(f.over(n), s), indentation(w.rows[n-1])
		if m := ticked().FindString(s); now == "" && m != "" && strings.TrimLeft(s, "# ") == m && areaOf(f, f.section(n)).title == "# Context" {
			now = "## " + m // Under that heading, it is the name of a text.
		}
		if now == "" && top && !strings.ContainsAny(s, "#`$\":.") && f.sectioned() {
			now = "# " + s
		}
		if at := sectionEnd(s); now == "" && at > 0 && f.names(0, s[:at]) != "" {
			if rest := strings.TrimSpace(s[at:]); marker().MatchString(rest) || (&answers{made: w.made, file: true}).right(rest) {
				w.put(n, f.names(0, s[:at]), rest) // They only lack the new line between them.
				return true
			}
		}
		if strings.HasPrefix(now, "#") {
			lead = ""
		}
		if now != "" && lead+now != strings.TrimRight(w.rows[n-1], " \t") {
			w.put(n, lead+now)
			changed = true
		}
	}
	return changed
}

// section is the last heading of a section above row n, or 0.
func (f *source) section(n int) int {
	for n--; n > 0 && !(strings.HasPrefix(f.rows[n-1], "#") && sectionOf(f.rows[n-1])); n-- {
	}
	return n
}

// quotations marks the rows of a text that somebody pasted under its name. What
// stands there above the instructions can be nothing else.
func (w *tidying) quotations(broken map[int]bool) (changed bool) {
	inside, f := w.texts(), &source{rows: w.rows}
	r := &answers{made: w.made, file: true, unit: w.unit}
	for n := 1; n <= len(w.rows); n++ {
		if !strings.HasPrefix(w.rows[n-1], "## `") || inside[n] || areaOf(f, f.section(n)).title != "# Context" {
			continue
		}
		end := n + 1
		for end <= len(w.rows) && headingOf(w.rows[end-1]) == nil && !strings.HasPrefix(w.rows[end-1], "## `") {
			end++
		}
		first, last, marked, wrong, plain := 0, 0, false, false, true
		for i := n + 1; i < end; i++ {
			row := w.rows[i-1]
			mark := strings.HasPrefix(row, ">")
			if strings.TrimSpace(row) == "" || marked && !mark {
				wrong = wrong || broken[i]
				continue
			} else if mark && !marked {
				first, marked = 0, true
			}
			if last = i; first == 0 {
				first = i
			}
			wrong = wrong || broken[i]
			plain = plain && !inside[i] && fenceOf(strings.TrimSpace(row)) == "" && !strings.Contains(row, "<!--")
		}
		above := end <= len(w.rows)
		if !wrong || !plain || !marked && !above {
			continue
		}
		for i := first; i <= last; i++ {
			row := w.rows[i-1]
			if strings.HasPrefix(row, ">") || !above && strings.TrimSpace(row) != "" && r.right(row) {
				continue
			}
			w.put(i, strings.TrimRight("> "+row, " "))
			changed = true
		}
	}
	return changed
}

// startsStep reports whether a text begins like a step.
func startsStep(s string) bool {
	first, _, _ := strings.Cut(strings.ToLower(s), " ")
	return vocabulary().openers[strings.Trim(first, ":,.")]
}

// stray is what row n goes on with, "if" or "try", when there is none that it
// lines up with.
func (f *source) stray(n int) string {
	kind := continues(marker().ReplaceAllString(strings.TrimSpace(f.rows[n-1]), ""))
	if kind == "" {
		return ""
	}
	rows := f.layout()
	if at := owner(f, n, kind); at > 0 && (depth(rows[at-1]) == depth(rows[n-1]) || areaOf(f, at).head == "Depending on total:") {
		return ""
	}
	return kind
}

// aligned reports whether row n lines up with the other rows under its header.
func (f *source) aligned(n int) bool {
	over := f.over(n)
	return over == f.holder(n) && !f.between(n)
}

// move gives some rows another indentation, or is nil if the first of them cannot
// stand there either. It fits if nothing is wrong with that row then. One that
// lines up already has to be better off there.
func (t *conversation) move(f *source, n, last int, lead string) (e *edit, fits bool) {
	own, rows := indentation(f.rows[n-1]), slices.Clone(f.rows[n-1:last])
	for i, row := range rows {
		if row = strings.TrimSuffix(row, "\r"); strings.HasPrefix(row, own) && strings.TrimSpace(row) != "" {
			row = lead + row[len(own):]
		}
		rows[i] = row
	}
	e = t.edit(f)
	e.replace(n, last, rows)
	e.sure = true
	d, err := Read(t.path, &Options{files: map[string]string{e.path: e.text()}})
	if err != nil || e.stray(n) != "" || !e.aligned(n) || slices.ContainsFunc(d.Holes, func(h *Hole) bool {
		return t.place(h) == e.path && h.Start.Line == n && (h.Err.rule == tooDeep || h.Err.rule == noTask)
	}) {
		return nil, false
	}
	return e, !t.stumbles(&e.source, d)[n] && (!f.aligned(n) || len(d.Holes) < len(t.draft.Holes))
}

// homeless reports whether row n stands in no block, or in one where it cannot be.
func (f *source) homeless(n int, h *Hole) bool {
	row := strings.TrimSpace(f.rows[n-1])
	return !f.aligned(n) || f.stray(n) != "" || h.Err.rule == noTask || isTitle(row) && f.title(f.over(n), row) == ""
}

// misplaced asks where a row belongs that is not in its place. When the rows
// above it left the block that it is in, the first of those is the one that is off.
func (t *conversation) misplaced(f *source, h *Hole) (done bool, err error) {
	n := h.Start.Line
	if !f.homeless(n, h) && !(h.Want == Instruction && whole(f, h) && h.Err.plainly(reasons) == "") || h.Want == Body && f.stray(n) == "" {
		return false, nil
	}
	rows, out := f.layout(), 0
	for i := n - 1; i > 0 && f.stray(n) == ""; i-- {
		row := strings.TrimSpace(rows[i-1])
		if row == "" {
			continue
		} else if depth(rows[i-1]) == depth(rows[n-1]) && out > 0 {
			return t.realign(f, h.row(f, out), f.above(n), way{label: "leave it there, because " + t.line(f.path, n) + " is the one that is off", do: func(string) error {
				_, err := t.realign(f, h, f.together(h))
				return err
			}})
		} else if out > 0 && depth(rows[i-1]) > depth(rows[n-1]) {
			continue
		} else if depth(rows[i-1]) >= depth(rows[n-1]) || strings.HasSuffix(row, ":") || strings.HasPrefix(row, "#") {
			break
		}
		out = i
	}
	return t.realign(f, h, f.together(h))
}

// together is the last row that moves along with the one of a hole: what is under
// it, and what is off in the same way.
func (f *source) together(h *Hole) (last int) {
	rows, n := f.layout(), h.Start.Line
	last = n
	for i := n + 1; i <= len(rows); i++ {
		if strings.TrimSpace(rows[i-1]) == "" {
			continue
		} else if more := depth(rows[i-1]) - depth(rows[n-1]); more < 0 || more == 0 && (f.stray(n) != "" || h.Err.rule == noTask || !f.homeless(n, h)) {
			break
		}
		last = i
	}
	return last
}

// realign offers the open blocks above some rows as their place. Only the ones
// where the compiler can use the first row are offered.
func (t *conversation) realign(f *source, h *Hole, last int, others ...way) (done bool, err error) {
	n, rows := h.Start.Line, f.layout()
	stray := f.stray(n)
	var list, fitting []way
	tried := []string{indentation(f.rows[n-1])}
	for at := f.above(n); at > 0 && len(list) < offered; at = parent(rows, at) {
		lead := indentation(f.rows[at-1])
		if slices.Contains(tried, lead) || strings.HasPrefix(f.rows[at-1], "#") {
			continue
		}
		tried = append(tried, lead)
		if e, fits := t.move(f, n, last, lead); e != nil {
			list = append(list, t.edits("line it up with "+strings.TrimSpace(t.row(f, at)), e))
			if fits {
				fitting = append(fitting, list[len(list)-1])
			}
		}
	}
	if len(fitting) > 0 || !f.homeless(n, h) { // A row that lines up only moves to where it can be read.
		list = fitting
	}
	if len(list) == 0 {
		return false, nil
	}
	question := "This line doesn't line up with the lines around it."
	switch {
	case stray == "if":
		question = "This says otherwise, but there is no If above it that it lines up with."
	case stray == "try":
		question = "This goes on with a Try, but there is none above it that it lines up with."
	case h.Err.rule == noTask:
		question = t.subject(f, n) + " " + h.Err.plainly(reasons) + "."
	}
	if n < last {
		question += "\nThe lines that belong to it move along."
	}
	t.hole = h.row(f, n)
	return true, t.settle(f, t.hole, question, "What should I do?", append(list, others...))
}

// above is the last row before row n that says something, or 0.
func (f *source) above(n int) int {
	for n--; n > 0 && strings.TrimSpace(f.rows[n-1]) == ""; n-- {
	}
	return n
}

// loose lists the rows after an empty header that can belong under it: those that
// line up with it, or that left the block around it for a moment.
func (s *spot) loose() (rows []int) {
	f, a := s.f, areaOf(s.f, s.header)
	if s.header == 0 || f.flat(s.header) || f.first(s.header) > 0 || f.next(s.header) == 0 {
		return nil
	}
	head, layout := strings.TrimSpace(f.rows[s.header-1]), f.layout()
	level, own, back := depth(layout[f.next(s.header)-1]), depth(layout[s.header-1]), false
	for n := s.header + 1; n <= len(f.rows); n++ {
		row := strings.TrimSpace(f.rows[n-1])
		if row == "" {
			continue
		}
		if more := depth(layout[n-1]) - level; more > 0 && (level == own || depth(layout[n-1]) > own) {
			rows, back = append(rows, n), back || depth(layout[n-1]) > own // It goes with the row above it.
			continue
		} else if more != 0 || strings.HasPrefix(row, "#") || strings.HasPrefix(row, "|") || declares(row) || f.names(f.over(s.header), row) != "" || continues(row) != "" && continues(row) == leadsTo(head) {
			back = back || more > 0
			break
		}
		if !a.steps() && a.write != nil {
			if _, err := a.write(s, marker().ReplaceAllString(row, "")); err != nil {
				break
			}
		}
		rows = append(rows, n)
	}
	if level < own && !back {
		return nil // The block around it ends there.
	}
	return rows
}

// leadsTo is what a header can go on with: "if", "try" or nothing.
func leadsTo(head string) string {
	head = marker().ReplaceAllString(head, "")
	if hasPrefixWord(head, "if") || strings.HasPrefix(strings.ToLower(head), "otherwise, if") {
		return "if"
	} else if hasPrefixWord(head, "try") {
		return "try"
	}
	return continues(head)
}

// gather puts the rows after an empty header under it, up to one of them.
func (s *spot) gather(to int) *edit {
	first := s.f.next(s.header)
	own, layout := indentation(s.f.rows[first-1]), s.f.layout()
	for depth(layout[to-1]) > depth(own) {
		to = parent(layout, to) // A block is not cut in the middle.
	}
	last := to
	if s.f.carries(to) { // Otherwise the rows after it were right before.
		last = s.f.end(to)
	}
	rows := slices.Clone(s.f.rows[first-1 : last])
	lead := indentation(s.f.rows[s.header-1]) + newTidying(s.f).unit
	inside, _ := insideText(s.f.rows, nil)
	for i, row := range rows {
		if row = strings.TrimSuffix(row, "\r"); strings.TrimSpace(row) != "" && !inside[first+i] {
			row = lead + strings.TrimPrefix(row, own)
		}
		rows[i] = row
	}
	e := s.t.edit(s.f)
	e.replace(first, last, rows)
	e.sure = true
	return e
}

// list shows some rows with their numbers.
func (f *source) list(rows []int) string {
	text, own := "", indentation(f.rows[rows[0]-1])
	for i, n := range rows {
		if i == most {
			return text + "    ...\n"
		}
		text += fmt.Sprintf("    %2d  %s\n", n, strings.TrimRight(strings.TrimPrefix(f.rows[n-1], own), " \t\r"))
	}
	return text
}
