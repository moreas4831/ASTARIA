package compiler

import (
	"fmt"
	"slices"
	"strings"
)

// dated matches a date or a phone number.
var dated = pattern(`\$(\d+(?:-\d+){2,}|\d+(?:/\d+){2,}|0\d+[-/]\d+)\$`)

// exactly lists what a step says word for word, each as the rows ASTARIA would
// write for it. One meaning is simply written down, and two are asked about. A date without quotes is a
// calculation as well, and a call in dollars can be printed or only made.
func (r *answers) exactly(s string) ([][]string, error) {
	if formula, ok := strings.CutPrefix(strings.TrimRight(s, "."), "$"); r.file && ok && calling().MatchString(strings.TrimSuffix(formula, "$")) {
		if rows, err := r.statement("print $" + formula); err == nil { // It lost its first word.
			list := [][]string{rows, {"Run " + strings.TrimPrefix(rows[0], "Print ")}}
			if name, _, _ := strings.Cut(formula, "("); slices.Contains(r.made["task"], name) && !slices.Contains(r.made["giving"], name) {
				list = list[1:] // There is nothing to print.
			}
			return list, nil
		}
	}
	rows, err := r.statement(s)
	if err != nil {
		return nil, err
	}
	list := [][]string{rows}
	if !strings.Contains(s, "$") && dated().MatchString(strings.Join(rows, "\n")) {
		text := slices.Clone(rows)
		for i := range text {
			text[i] = dated().ReplaceAllString(text[i], `"$1"`)
		}
		list = [][]string{text, rows}
	}
	return list, nil
}

// meaning is what rows say, no matter how. Two ways to say the same thing have
// the same meaning. Rows that cannot be read have none.
func (r *answers) meaning(rows []string) (string, bool) {
	b := &book{structs: r.made["struct"], checked: true}
	p := parser{book: b, lines: prepareSource(strings.Join(rows, "\n")).lines("answer", b)}
	var list []*statement
	for p.more() {
		p.attempt(func() { list = append(list, p.statement(false)) })
	}
	if slices.ContainsFunc(b.holes, func(h *Hole) bool { return h.Want != Body }) {
		return "", false
	}
	var out strings.Builder
	say(&out, list)
	return out.String(), true
}

func say(out *strings.Builder, list []*statement) {
	for _, s := range list {
		if s == nil {
			continue
		}
		fmt.Fprintf(out, "(%s %q %q %q %v", s.kind, s.name, s.other, s.kinds, s.spec)
		for _, xs := range [][]*expr{s.targets, s.args} {
			out.WriteByte('|')
			for _, x := range xs {
				x.say(out)
			}
		}
		for _, inner := range [][]*statement{s.body, s.alt, s.success, s.cleanup} {
			out.WriteByte('|')
			say(out, inner)
		}
		out.WriteByte(')')
	}
}

func (x *expr) say(out *strings.Builder) {
	if x == nil {
		out.WriteByte('_')
		return
	}
	fmt.Fprintf(out, "[%s %q %T %v %q %v", x.op, x.name, x.val, x.val, x.keys, x.spread)
	x.target.say(out)
	for _, a := range x.args {
		a.say(out)
	}
	out.WriteByte(']')
}
