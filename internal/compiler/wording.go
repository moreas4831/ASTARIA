package compiler

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// Every question says which line it is about and what was read so far, so that
// it can be answered without looking anything up.

// line names a row, and its file when that is not the one being run.
func (t *conversation) line(path string, n int) string {
	if path == t.path {
		return fmt.Sprintf("Line#%d", n)
	}
	return fmt.Sprintf("Line#%d of %s", n, relative(t.path, path))
}

// on puts the place in front of a question. In a file that is being written by
// answering, the question is always about the last answer.
func (t *conversation) on(f *source, n int, question string) string {
	if t.blank {
		return question
	}
	return t.lead(f, n) + question
}

// subject stands for the line that has just been shown, or just been answered.
func (t *conversation) subject(f *source, n int) string {
	if t.lead(f, n) == "" {
		return "That"
	}
	return "This"
}

func upper(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// marked is how a sentence mentions a variable or a field. Many of them are
// called name or text, and without the marks they would read as English.
func marked(name string) string { return "`" + name + "`" }

func unmarked(code string) string { return strings.ReplaceAll(code, "$", "") }

// wording completes a question like "In what?" with the words around the hole.
func wording(f *source, h *Hole) string {
	if h.Have != "" && strings.HasSuffix(h.Ask, "in the empty cell?") {
		return "What should the cell say?"
	}
	if !strings.HasSuffix(h.Ask, " what?") || strings.HasPrefix(h.Ask, "What") || strings.TrimSpace(h.before) == "" {
		return cmp.Or(h.Ask, "What should it be?")
	}
	before := strings.Join(strings.Fields(unmarked(h.before)), " ")
	before = strings.ReplaceAll(before, " :", ":")
	after := ""
	if r := []rune(strings.TrimRight(f.rows[h.End.Line-1], "\r")); h.End.Column-1 <= len(r) {
		after = string(r[h.End.Column-1:])
	}
	if strings.HasPrefix(after, " ") || h.Have == "" {
		after = strings.TrimSpace(after)
		if i := strings.IndexAny(after, ":,<"); i >= 0 {
			after = after[:i]
		}
		if i := strings.Index(after+" ", ". "); i >= 0 {
			after = after[:i]
		}
	}
	after = strings.TrimSpace(unmarked(after))
	if after != "" && (!word(strings.Trim(strings.Fields(after)[0], "`")) || strings.Contains(after, "\"")) {
		after = ""
	}
	return upper(strings.TrimSpace(before+" what "+after)) + "?"
}

// typing lists what can be typed. A variable is only one of the ways if there is one.
func typing(names []string, forms ...string) string {
	if len(names) > 0 {
		forms = append(forms, "a variable like "+names[0])
	}
	if last := len(forms) - 1; last > 0 {
		forms = append(slices.Clone(forms[:last]), "or "+forms[last])
	}
	return "Type " + strings.Join(forms, ", ") + "."
}

// help says what an answer can look like. It goes by what the grammar calls the
// place, so a hint cannot be about something else.
func help(h *Hole, names []string) string {
	switch {
	case h.Want != Value:
	case strings.HasPrefix(h.Have, "{"):
		return typing(names, "a dictionary like {\"Kim\": 3, \"Lee\": 5}")
	case strings.HasPrefix(h.Have, "["):
		return typing(names, "a list like [1, 2, 3]")
	}
	switch h.Kind {
	case "CALL":
		return "Type a task with its inputs, like Double(2)."
	case "FORMULA":
		return "Type what opens it, like files.openText(\"notes.txt\", \"read\")."
	case "ERROR", "ERRORS":
		return "Type the name of an error, like ValueError."
	case "TYPE":
		return "Type the name of a type, like Integer or String."
	case "STRUCT":
		return "Type the name of a struct in this prompt."
	case "TASK":
		return "Type the name of a task in this prompt."
	case "MEMBER":
		return "Type one word, like Red."
	case "ITEM":
		return "Type which item, like xs[0]."
	case "ITEMS":
		return typing(names, "a list like [1, 2, 3]", "a range like 1 to 10")
	case "TARGET", "TARGETS", "LIST", "TALLY", "JOB", "JOBS", "ALL", "KEPT":
		if len(names) == 0 {
			names = []string{"total"}
		}
		return typing(names)
	case "NUMBER":
		return typing(names, "a number like 3")
	}
	switch h.Want {
	case Name:
		return "Type one word, like total."
	case Condition:
		return "Type a comparison, like: a is greater than 5"
	}
	switch cmp.Or(h.suits, suits[h.Ask]) {
	case "Integer":
		return typing(names, "a number like 3")
	case "Float":
		return typing(names, "a number like 1.5")
	case "String":
		return typing(names, "text in quotes like \"Hello\"")
	case "Boolean":
		return typing(names, "true or false")
	case "List":
		return typing(names, "a list like [1, 2, 3]")
	case "Dictionary":
		return typing(names, "a dictionary like {\"Kim\": 3, \"Lee\": 5}")
	}
	return typing(names, "a number like 3", "text in quotes like \"Hello\"")
}

// suits is the type that makes sense for a question, where the grammar takes any
// value.
var suits = map[string]string{"Add what?": "Integer", "Subtract what?": "Integer", "What should I ask?": "String", "What should the message be?": "String", "Separated by what?": "String"}

// lone names a mark in a row that has no partner, which is hard to see in a long
// row, or "" when every mark has one.
func lone(row string) string {
	if strings.Count(row, "\"")%2 != 0 {
		return "\""
	}
	row = quotedText().ReplaceAllString(row, "")
	for _, mark := range []string{"`", "$"} {
		if strings.Count(row, mark)%2 != 0 {
			return mark
		}
	}
	var open []rune
	for _, c := range row {
		if i := strings.IndexRune(")]}", c); i >= 0 {
			if len(open) == 0 || open[len(open)-1] != rune("([{"[i]) {
				return string(c)
			}
			open = open[:len(open)-1]
		} else if strings.ContainsRune("([{", c) {
			open = append(open, c)
		}
	}
	if len(open) > 0 {
		return string(open[len(open)-1])
	}
	return ""
}

// reasons says in plain words what is wrong when a rule is broken. The words
// follow "Line 3".
var reasons = map[string]string{
	"unknown or unsupported function %q":                  "calls %[1]s, but I don't know a task called %[1]s",
	noModule:                                              "uses a module called %[1]s, but this file doesn't load one",
	"unknown module variable %s":                          "uses `%[1]s`, but that module doesn't have it",
	"unknown module variable %q":                          "uses `%[1]s`, but that module doesn't have it",
	"unknown error type %s":                               "mentions an error called %[1]s, but I don't know that one",
	"unknown type %s":                                     "mentions a type called %[1]s, but I don't know that one",
	noValue:                                               "uses `%[1]s` like a value, but `%[1]s` is %[2]s",
	noKept:                                                "keeps `%[1]s` from changing, but there is no `%[1]s` that the task can use",
	onlyInTask:                                            "keeps a variable from changing, and that only works in a task (Define makes one that never changes)",
	"unknown struct %s":                                   "mentions a struct called %[1]s, but I can't find it",
	"unknown task %s":                                     "mentions a task called %[1]s, but I can't find it",
	"unknown enum item %s":                                "uses %[1]s, but that enum doesn't have it",
	"cyclic error inheritance":                            "makes an error a type of itself",
	"duplicate iteration variable":                        "uses the same variable twice",
	"duplicate input %s":                                  "lists the input `%[1]s` twice",
	"duplicate field or item %s":                          "lists `%[1]s`, which is already there",
	"duplicate field %s":                                  "lists `%[1]s`, which is already there",
	"duplicate output field":                              "lists a field that is already there",
	"required input after default":                        "has an input without a default after one that has a default",
	"variadic input must be last":                         "has another input after the one that takes any number of values",
	"wrong argument count for %s: got %d, takes %s":       "gives %[1]s %[2]s, but it takes %[3]s",
	"examples in a task cannot be a table":                "is a table, but in a task every example has a row for Input and a row for Output",
	"wrong number of cells: got %s, takes %s":             "has %[1]s cells, but the first row of its table has %[2]s",
	"wrong number of example arguments: got %d, takes %s": "gives the task %[1]s, but it takes %[2]s",
	"cannot reassign a constant":                          "changes a constant, and a constant has to stay the same",
	"immutable target":                                    "changes a part of something that can't be changed",
	"invalid assignment target":                           "changes something that isn't a variable or an item",
	"invalid module variable":                             "changes a variable in a module, and the module doesn't have it",
	"Remove requires an indexed item":                     "removes something, but it doesn't say which item",
	"cannot exit a cleanup":                               "leaves a Finally block, and that block always has to finish",
	"invalid loop control":                                "only works inside a loop, and there is no loop around it",
	noTask:                                                "returns something, but it isn't inside a task",
	"Reraise outside a handler":                           "raises an error again, but it isn't inside a block that catches one",
	"missing field %s":                                    "leaves out the field `%[1]s`",
	"unknown field %s":                                    "gives a value for `%[1]s`, but the struct has no such field",
	"expected named fields for %s":                        "creates %[1]s without saying which field each value is for",
	"expected a struct constructor":                       "needs a struct, but it creates something else",
	"unreachable handler for %s":                          "catches %[1]s, but an earlier block already does",
	"built-in error %s":                                   "defines %[1]s, but there is already an error with that name",
	"cannot call a function in a default argument":        "calls a task to get a default, and I can't do that",
	"a default argument may only refer to earlier inputs": "has a default that uses something other than the inputs before it",
	"default arguments cannot access globals":             "has a default that uses something other than the inputs before it",
	"default arguments cannot access modules":             "has a default that uses something other than the inputs before it",
	apart:   "needs its Output right under it, and that row is not lined up with it",
	tooDeep: "is indented, but there is no block above it that it belongs to",
}

// conflicts is the same for two lines. The words follow "Lines 3 and 5 both".
var conflicts = map[string]string{
	"duplicate task %s":                   "define the task %[1]s",
	"duplicate error %s":                  "define the error %[1]s",
	"duplicate type %s":                   "define the type %[1]s",
	"duplicate module alias %q":           "load a module called %[1]s",
	"task conflicts with module alias %q": "use the name %[1]s, once for a module and once for a task",
	"conflicting global name %s":          "define `%[1]s`",
	"conflicting type name %s":            "define %[1]s",
}

// plainly puts an error in the words of a list, if it has any for it.
func (e *Error) plainly(list map[string]string) string {
	if e.said != "" {
		return e.said
	}
	words := list[e.rule]
	if words == "" || len(e.args) == 0 {
		return words
	}
	args := slices.Clone(e.args)
	for i, a := range args {
		switch a {
		case 0:
			args[i] = "no values"
		case 1:
			args[i] = "one value"
		default:
			if n, ok := a.(int); ok {
				args[i] = fmt.Sprintf("%d values", n)
			}
		}
	}
	return fmt.Sprintf(words, args...)
}

func (t *conversation) conflict(f *source, h *Hole) string {
	what := "both " + h.Err.plainly(conflicts)
	if h.Other.File != h.Start.File {
		return fmt.Sprintf("Line#%d of %s and %s %s.", h.Other.Line, h.Other.File, t.line(f.path, h.Start.Line), what)
	}
	return fmt.Sprintf("Line#%d and Line#%d %s.", h.Other.Line, h.Start.Line, what)
}

func relative(main, path string) string {
	rel, err := filepath.Rel(filepath.Dir(main), path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}
