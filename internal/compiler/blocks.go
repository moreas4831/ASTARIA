package compiler

import (
	"fmt"
	"slices"
	"strings"
)

// Other languages give their blocks another shape. One row does not show that,
// so it is changed for the whole file at once, before the rows are read.

var (
	closer    = pattern(`^\}\s*(.*)$`)
	opener    = pattern(`^(?i:if|else|elif|otherwise|for|while|repeat|loop|until|def|function|func|fn|task|try|catch|finally|switch|case|default)\b.*\{$`)
	choosing  = pattern(`^(switch|match)\b *(.+?) *:$`)
	leaving   = pattern(`^(?:break|continue|return|throw|raise|exit|quit)\b`)
	repeating = pattern(`^(?i:for|while|repeat|loop|until|do)\b`)
	dotted    = pattern(`^[A-Za-z_]\w*(?:\.[A-Za-z_]\w*)+$`)
)

// braces turns blocks in braces into indented ones.
func (w *tidying) braces() bool {
	next := &tidying{unit: w.unit, lines: w.lines, made: w.made}
	inside := w.texts()
	var open []bool // the blocks around a row, and whether each one is a switch
	found := false
	for i := 0; i < len(w.rows); i++ {
		row, origin, was := strings.TrimSpace(w.rows[i]), w.origin[i], w.was[i]
		if inside[i+1] {
			next.rows, next.origin, next.was = append(next.rows, w.rows[i]), append(next.origin, origin), append(next.was, was)
			continue
		}
		s := row
		if m := closer().FindStringSubmatch(s); m != nil {
			if len(open) == 0 {
				return false
			}
			open = open[:len(open)-1]
			if s = m[1]; s == "" || s == ";" {
				continue
			}
			if origin = row; !opener().MatchString(s) && !opener().MatchString(s+" {") {
				return false
			}
		}
		if i+1 < len(w.rows) && strings.TrimSpace(w.rows[i+1]) == "{" && !strings.HasSuffix(s, "{") {
			s += " {" // It had a row of its own.
			i++
		}
		level := len(open)
		for j, choice := range open {
			// The steps of a case are one deeper than its label.
			if choice && (j < len(open)-1 || !hasPrefixWord(s, "case") && !hasPrefixWord(s, "default")) {
				level++
			}
		}
		if opener().MatchString(s) {
			open, found = append(open, hasPrefixWord(s, "switch")), true
			if origin == "" {
				origin = row
			}
			s = strings.TrimRight(s, "{: ") + ":"
		}
		if s != "" {
			s = strings.Repeat(w.unit, level) + s
		}
		next.rows, next.origin, next.was = append(next.rows, s), append(next.origin, origin), append(next.was, was)
	}
	if !found || len(open) > 0 {
		return false
	}
	next.id = make([]int, len(next.rows))
	*w = *next
	return true
}

// texts lists the rows that go on with a text, where nothing is code.
func (w *tidying) texts() map[int]bool {
	in, _ := insideText(prepareSource(strings.Join(w.rows, "\n")).rows, nil)
	return in
}

// arm is one case of a switch.
type arm struct {
	label  int // its row
	values []string
	other  bool     // it is for everything else
	body   []string // indented from its first row on
	ends   bool     // the next case does not follow
}

// How the cases of a switch end.
type ending int

const (
	atNext   ending = iota // where the next one begins; a break is for a loop
	byItself               // the same, but a break is fine
	atBreak                // languages do not agree on what happens without a break
)

// doubt is a case that may go on into the next one.
type doubt struct{ from, next int } // rows of the file

// switches turns every switch into the sentence for it, from the inside out.
// What it has no sentence for stays as it was. Without a break, falls says
// whether the next case follows; nil if nobody knows yet.
func (w *tidying) switches(falls *bool) (changed, left bool, ask *doubt) {
	inside := w.texts()
	for n := len(w.rows); n > 0; n-- {
		m := choosing().FindStringSubmatch(strings.TrimSpace(w.rows[n-1]))
		if m == nil || inside[n] {
			continue
		}
		ends := byItself
		if m[1] == "match" {
			ends = atNext
		} else if w.origin[n-1] != "" { // It had braces.
			ends = atBreak
		}
		end := (&source{rows: w.rows}).end(n)
		arms := w.arms(n, end, ends)
		subject, ok := caseValue(m[2])
		if arms == nil || !ok {
			left = true
			continue
		}
		if ask = w.join(arms, falls); ask != nil {
			return changed, left, ask
		}
		arms, idle := settled(arms)
		if left = left || len(arms) == 0 || arms[0].other && len(idle) == 0; !left {
			w.choose(n, end, subject, arms, idle)
			changed = true
		}
	}
	return changed, left, nil
}

// arms reads the cases under a switch, or nothing if one of them is unusual.
func (w *tidying) arms(n, end int, ends ending) (arms []arm) {
	at := -1
	var base string // the indentation of the steps in a case
	for i := n + 1; i <= end; i++ {
		row := w.rows[i-1]
		s := strings.TrimSpace(row)
		if s == "" {
			continue
		}
		if at < 0 {
			at = depth(row)
		}
		if depth(row) == at && (hasPrefixWord(s, "case") || hasPrefixWord(s, "default")) {
			a, ok := caseLabel(s, ends == atNext)
			if !ok {
				return nil
			}
			a.label, base = i, ""
			arms = append(arms, a)
			continue
		}
		if len(arms) == 0 {
			return nil
		}
		a := &arms[len(arms)-1]
		if len(a.body) == 0 {
			base = indentation(row)
		}
		a.body = append(a.body, strings.TrimPrefix(indentation(row), base)+s)
	}
	for i := range arms {
		if !arms[i].finish(ends) {
			return nil
		}
	}
	return arms
}

// caseLabel reads "case 1, 2:" and the steps that can follow on the same row.
func caseLabel(s string, python bool) (a arm, ok bool) {
	head, body, inline := oneLine(written(s), "case", "default")
	if !inline {
		if head, ok = strings.CutSuffix(written(s), ":"); !ok {
			return a, false
		}
	}
	for _, step := range splitAt(body, ';') {
		if step != "" {
			a.body = append(a.body, step)
		}
	}
	if hasPrefixWord(head, "default") {
		a.other = true
		return a, strings.TrimSpace(head[len("default"):]) == ""
	}
	list := strings.TrimSpace(head[len("case"):])
	if python && list == "_" {
		a.other = true
		return a, true
	}
	values := splitAt(list, ',')
	if python {
		values = splitAt(list, '|')
	}
	for _, v := range values {
		// A plain name in a Python pattern is a new name and not a value.
		code, fine := caseValue(v)
		if !fine || python && (strings.HasPrefix(code, "`") || strings.ContainsAny(unquoted(code), "([,")) {
			return a, false
		}
		a.values = append(a.values, code)
	}
	return a, true
}

func caseValue(s string) (string, bool) {
	s = unwrapped(written(s))
	switch {
	case s == "true" || s == "false" || s == "null":
		return s, true
	case identifier(s):
		return "`" + s + "`", true
	case dotted().MatchString(s):
		return "$" + s + "$", true
	}
	return (&answers{file: true}).plain(s, false)
}

// finish takes the break off the end of a case. A break in the middle has no
// sentence, unless it is about a loop.
func (a *arm) finish(ends ending) bool {
	last := len(a.body) - 1
	for last >= 0 && strings.HasPrefix(a.body[last], "//") {
		last--
	}
	if a.ends = ends != atBreak; ends == atNext {
		return true
	}
	if last >= 0 && leaving().MatchString(a.body[last]) {
		a.ends = true
		if stops(a.body[last]) {
			a.body = slices.Delete(a.body, last, last+1)
		}
	}
	for i, row := range a.body {
		if !stops(row) {
			continue
		}
		at, inside := depth(row), false
		for _, head := range slices.Backward(a.body[:i]) {
			if depth(head) < at {
				at, inside = depth(head), inside || repeating().MatchString(strings.TrimSpace(head))
			}
		}
		if !inside {
			return false
		}
	}
	return true
}

func stops(row string) bool { return strings.TrimRight(strings.TrimSpace(row), "; ") == "break" }

// join gives a case the steps of the next one where it goes on into it. Labels
// without steps always do.
func (w *tidying) join(arms []arm, falls *bool) *doubt {
	for i := range arms[:len(arms)-1] {
		if a := &arms[i]; len(a.body) > 0 && !a.ends {
			if falls == nil {
				return &doubt{w.was[a.label-1], w.was[arms[i+1].label-1]}
			}
			a.ends = !*falls
		}
	}
	for i := len(arms) - 2; i >= 0; i-- {
		if a, next := &arms[i], &arms[i+1]; len(a.body) > 0 && !a.ends {
			a.body, a.ends = slices.Concat(a.body, next.body), true
		}
	}
	return nil
}

// settled puts labels with the same steps together and the one for the rest at
// the end. idle are the values for which nothing happens.
func settled(arms []arm) (list []arm, idle []string) {
	var values []string
	first, other := 0, false
	for i, a := range arms {
		if len(values) == 0 && !other {
			first = a.label
		}
		values, other = append(values, a.values...), other || a.other
		if len(a.body) == 0 && !a.ends && i < len(arms)-1 {
			continue
		}
		switch {
		case len(a.body) > 0 && other:
			defer func() { list = append(list, arm{label: first, other: true, body: a.body}) }()
		case len(a.body) > 0:
			list = append(list, arm{label: first, values: values, body: a.body})
		case !other:
			idle = append(idle, values...)
		}
		values, other = nil, false
	}
	return list, idle
}

// choose writes the sentence. A case has one value, so more of them need an If.
func (w *tidying) choose(n, end int, subject string, arms []arm, idle []string) {
	next := &tidying{}
	add := func(row string, from int) {
		origin, was := "", 0
		if from > 0 {
			if origin, was = w.origin[from-1], w.was[from-1]; origin == "" {
				origin = strings.TrimSpace(w.rows[from-1])
			}
		}
		next.rows, next.origin, next.was = append(next.rows, row), append(next.origin, origin), append(next.was, was)
	}
	is := func(not string, values []string) string {
		if len(values) == 1 {
			return subject + " is " + not + "equal to " + values[0] + ":"
		}
		return subject + " is " + not + "one of [" + strings.Join(values, ", ") + "]:"
	}
	lead, last := indentation(w.rows[n-1]), arms[len(arms)-1]
	if !last.other {
		idle = nil // Without one for the rest, nothing happens anyway.
	}
	several := len(idle) > 0 || slices.ContainsFunc(arms, func(a arm) bool { return len(a.values) > 1 })
	if !several {
		add(lead+"Depending on "+subject+":", n)
		lead += w.unit
	} else if strings.Contains(subject, "(") {
		add(lead+"Let `choice` be "+subject+".", n) // It is worked out only once.
		subject = "`choice`"
	}
	for i, a := range arms {
		head, start := "Otherwise:", "Otherwise, if "
		if i == 0 {
			start = "If "
		}
		switch {
		case a.other && len(idle) > 0:
			head = start + is("not ", idle)
		case a.other:
		case several:
			head = start + is("", a.values)
		default:
			head = a.values[0] + ":"
		}
		add(lead+head, a.label)
		for _, row := range a.body {
			add(lead+w.unit+row, 0)
		}
	}
	w.rows = slices.Replace(w.rows, n-1, end, next.rows...)
	w.origin = slices.Replace(w.origin, n-1, end, next.origin...)
	w.was = slices.Replace(w.was, n-1, end, next.was...)
	w.id = make([]int, len(w.rows))
}

// reshape gives the blocks of a file the shape they have here. Without a
// sentence for one of its switches, a file in braces is better left alone.
func (w *tidying) reshape(falls *bool) (changed bool, ask *doubt) {
	next := w.clone()
	braces := next.braces()
	switched, left, ask := next.switches(falls)
	if ask != nil || left && braces || !braces && !switched {
		return false, ask
	}
	*w = *next
	return true, nil
}

var switchHead = pattern(`^(?:switch|match)\b.*[:{]$`)

// runsOn asks about a case without a break. For a switch that has no sentence,
// other words would not help.
func (t *conversation) runsOn(f *source, h *Hole) (done bool, err error) {
	_, d := newTidying(f).reshape(t.falls)
	if d == nil {
		if switchHead().MatchString(strings.TrimSpace(f.rows[h.Start.Line-1])) {
			t.misses = patience
			return false, t.missed()
		}
		return false, nil
	}
	settle := func(falls bool) func(string) error {
		return func(string) error {
			t.falls = &falls // One program is written in one language.
			return errAgain
		}
	}
	return true, t.decide(t.lead(f, d.from), fmt.Sprintf("This case has no break.\nWhat should happen after it?"), []way{
		{label: fmt.Sprintf("the case on %s runs too", t.line(f.path, d.next)), do: settle(true)},
		{label: "only this case runs", do: settle(false)},
	})
}
