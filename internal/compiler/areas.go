package compiler

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	bc "astaria/internal/bytecode"
)

const (
	anyValue = "Type a number like 3, or text in quotes like \"Hello\"."
	aField   = "Type a field like count: Integer, or only a type like List."
)

var guardList = func() string {
	var list []string
	for g := range bc.Guards {
		list = append(list, strings.TrimPrefix(g, "do not "))
	}
	slices.Sort(list)
	return strings.Join(list, ", ")
}()

// An area is what stands under one kind of header. Everything the conversation
// has to know about it is in one table: what to ask, what an answer becomes,
// which sentences a broken row can be, and where the area goes in the file.
type area struct {
	heads []string                         // how the header begins, or how it ends after "…"
	first string                           // the question while nothing is there; ~ is the name in the header
	more  string                           // the question after that, or "" when one answer is all
	ask   func(s *spot) string             // instead of these two; "" when nothing is left to ask
	help  string                           // what an answer can look like, when it is not a step
	like  string                           // a whole row, where the help is only about a part of it
	head  string                           // the header itself
	table func(s *spot) (head, row string) // what the rows look like under a heading with ##
	write func(s *spot, a string) ([]string, error)

	// An area that can be asked for by name.
	title string
	says  []string // other names for it
	level level
	rank  int // its place among the others of that level
}

// level is what an area is a part of.
type level int

const (
	nested level = iota // only what the header above it says
	ofFile
	ofTask
	ofType
	ofConstraints
)

const stepRank = 4 // steps come after what has to be known first, in a file and in a task

// spot is where an answer goes.
type spot struct {
	t      *conversation
	r      *answers
	f      *source
	header int  // 0 is the file itself
	half   bool // an example has its output on a row that is there already
}

func (s *spot) head() string { return heading(s.f, s.header) }

// empty reports whether there are no rows yet, or no steps where there are other
// rows as well.
func (s *spot) empty() bool {
	if hasParts(s.head()) {
		_, same := s.f.place(s.header, stepRank)
		return same == 0
	}
	return s.f.first(s.header) == 0 || s.f.bare(s.header) > 0
}

// bare is the last row of a table that has only its head so far, or 0.
func (f *source) bare(header int) (last int) {
	if header == 0 {
		return 0
	}
	count := 0
	for n := header + 1; n <= f.end(header); n++ {
		row := strings.TrimSpace(f.rows[n-1])
		if row == "" {
			continue
		}
		if count++; count > 2 || !strings.HasPrefix(row, "|") || count == 2 && strings.Trim(row, "|-: ") != "" {
			return 0
		}
		last = n
	}
	return last
}

func heading(f *source, n int) string {
	if n < 1 {
		return ""
	}
	return marker().ReplaceAllString(strings.TrimSpace(f.rows[n-1]), "")
}

var (
	areas   []*area
	program *area // the file as a whole
)

// The answers refer to other areas, so the table is filled in when the program starts.
func init() {
	program = &area{first: "What should I do first?", more: "What should I do next?", write: writeStep}
	areas = []*area{
		// Sections of a file
		{heads: []string{"# references", "# skills"}, title: "# References", says: []string{"references", "reference", "skills", "skill", "modules", "imports"}, level: ofFile, rank: 1,
			first: "What do you want to use?", more: "What else do you want to use?", help: "Type the name of a module, like text, or of a file, like Tools.astr.", write: writeReference},
		{heads: []string{"# guardrails"}, title: "# Guardrails", says: []string{"guardrails", "guardrail"}, level: ofFile, rank: 2,
			first: "What should this prompt never do?", more: "What else should it never do?", help: "Type one of these: " + guardList + ".", write: writeBan},
		{heads: []string{"# context"}, title: "# Context", says: []string{"context"}, level: ofFile, rank: 3,
			first: "What should I call the first text?", more: "What should I call the next text?", help: "Type one word, like review.", write: writeContext},
		{heads: []string{"# instructions"}, title: "# Instructions", says: []string{"instructions"}, level: ofFile, rank: stepRank,
			first: "What should I do first?", more: "What should I do next?", write: writeStep},
		{heads: []string{"## `"}, first: "What does `~` say?", more: "What else does `~` say?", help: "Type the text as it is, one line at a time.", write: writeQuote},

		// Parts of a task
		{heads: []string{"constraints", "## constraints"}, title: "Constraints", says: []string{"constraints", "constraint", "conditions"}, level: ofTask, rank: 1,
			like: "Before you start:", first: "Should I check before I start, or before I return the result?", help: "Type start or result.", write: writeConstraints},
		{heads: []string{"guardrails", "## guardrails"}, title: "Guardrails", says: []string{"guardrails", "guardrail"}, level: ofTask, rank: 2,
			first: "What should the task never do?", more: "What else should it never do?", help: "Type one of these: " + guardList + ". To keep a variable the same, type change and its name, like change price.", write: writeGuard},
		{heads: []string{"instructions"}, title: "Instructions", level: ofTask, rank: stepRank,
			first: "What should the task do?", more: "What else should the task do?", write: writeStep},
		{heads: []string{"output format", "## output format"}, title: "Output Format", says: []string{"output format", "output"}, level: ofTask, rank: 5,
			first: "What is in the result?", ask: (*spot).result, help: aField, write: writeOutput,
			table: func(*spot) (string, string) { return "| Field | Type |", "| count | Integer |" }},
		{heads: []string{"return a", "return an"}, head: "Return a Dictionary with the following fields:", first: "What is in the result?", more: "What else is in the result?", help: aField, write: writeOutput},
		{heads: []string{"examples", "## examples"}, title: "Examples", says: []string{"examples", "example", "tests", "test"}, level: ofTask, rank: 6, ask: (*spot).example, help: anyValue, like: "Input: 3", table: (*spot).exampleTable, write: writeExample},
		{heads: []string{"input"}, head: "Input: 3", first: "What should come out?", help: anyValue, like: "Output: 3", write: writeOutcome},
		{heads: []string{"before you start"}, title: "Before you start", says: []string{"before you start", "before i start", "before it starts", "before starting", "start", "at the start"}, level: ofConstraints, rank: 1,
			first: "What must be true before I start?", more: "What else must be true before I start?", help: "Type a comparison, like: a is greater than 5", write: writeCheck},
		{heads: []string{"before returning the result"}, title: "Before returning the result", says: []string{"before returning the result", "before i return the result", "before returning", "before it returns", "result", "the result", "return", "at the end"}, level: ofConstraints, rank: 2,
			first: "What must be true before I return the result?", more: "What else must be true about the result?", help: "Type a comparison, like: a is greater than 5", write: writeCheck},
		{heads: []string{"at all times"}, title: "At all times", says: []string{"at all times", "always"}, level: ofType, rank: 1,
			first: "What must always be true?", more: "What else must always be true?", help: "Type a comparison, like: a is greater than 5", write: writeCheck},

		// Declarations
		{heads: []string{"task"}, head: "Task: Double", first: "What should the task do?", more: "What else should the task do?", write: writeStep},
		{heads: []string{"given"}, head: "Given `price`:", first: "What should I do with it?", more: "What else should I do with it?", write: writeStep},
		{heads: []string{"struct", "define a struct"}, head: "Struct: Point", first: "Which fields does ~ have?", more: "Which other fields does ~ have?", help: "Type a field like x, or a field with a type like x: Integer", write: writeField},
		{heads: []string{"enum", "define an enum"}, head: "Enum: Color", first: "Which values can ~ have?", more: "Which other values can ~ have?", help: "Type one word, like Red.", write: writeItem},
		{heads: []string{"error"}, head: `Error: PriceError`, like: `Message: "The price is wrong."`, first: "What should the message say?", ask: (*spot).message, help: "Type the text as it is.", write: writeMessage},

		// Blocks of steps
		{heads: []string{"…concurrently", "…concurrent tasks"}, first: "Which task should I run first?", more: "Which task should I run at the same time?", help: "Type a task with its inputs, like Double(2).", write: writeJob},
		{heads: []string{"let", "set"}, head: "Let point be a Point:", first: "Which field do you want to set?", ask: (*spot).assignment, help: anyValue, like: "x: 3", write: writeAssignment},
		{heads: []string{"depending"}, head: "Depending on total:", first: "Which value is the first case for?", ask: (*spot).nextCase, help: anyValue, like: "\"a\":", write: writeCase},
		{heads: []string{"otherwise,"}, head: "Otherwise, if total is greater than 3:", first: "What should I do then?", more: "What else should I do then?", write: writeStep},
		{heads: []string{"if"}, head: "If total is greater than 3:", first: "What should I do then?", more: "What else should I do then?", write: writeStep},
		{heads: []string{"otherwise"}, head: "Otherwise:", first: "What should I do otherwise?", more: "What else should I do otherwise?", write: writeStep},
		{heads: []string{"while"}, head: "While total is less than 3:", first: "What should I do each time?", more: "What else should I do each time?", write: writeStep},
		{heads: []string{"repeat until"}, head: "Repeat until total is greater than 3:", first: "What should I do each time?", more: "What else should I do each time?", write: writeStep},
		{heads: []string{"for"}, head: `For each name in ["Kim", "Lee"]:`, first: "What should I do each time?", more: "What else should I do each time?", write: writeStep},
		{heads: []string{"repeat"}, head: "Repeat 3 times:", first: "What should I repeat?", more: "What else should I repeat?", write: writeStep},
		{heads: []string{"try"}, head: "Try:", first: "What should I try?", more: "What else should I try?", write: writeStep},
		{heads: []string{"with"}, head: `With files.openText("notes.txt", "read") as file:`, first: "What should I do with it?", more: "What else should I do with it?", write: writeStep},
		{heads: []string{""}, first: "What should I do then?", more: "What else should I do then?", write: writeStep},
	}
}

// quotes reports whether the rows of an area are plain text.
func (a *area) quotes() bool { return a.heads != nil && a.heads[0] == "## `" }

// steps reports whether the rows are ordinary steps.
func (a *area) steps() bool { return a.help == "" && a.ask == nil }

func areaOf(f *source, header int) *area {
	if header < 1 {
		return program
	}
	return areaCalled(heading(f, header))
}

func areaCalled(head string) *area {
	head = strings.ToLower(strings.TrimRight(strings.Join(strings.Fields(head), " "), ":"))
	for _, a := range areas {
		for _, h := range a.heads {
			if end, ok := strings.CutPrefix(h, "…"); ok && strings.HasSuffix(head, end) || !ok && (h == "" || h == "## `" && strings.HasPrefix(head, h) || hasPrefixWord(head, h)) {
				return a
			}
		}
	}
	return program
}

// question is what to ask under a header, or "" when nothing is left to ask.
func (s *spot) question() string {
	a := areaOf(s.f, s.header)
	if a.ask != nil {
		return a.ask(s)
	}
	if s.empty() {
		return strings.Replace(a.first, "~", s.title(), 1)
	}
	return strings.Replace(a.more, "~", s.title(), 1)
}

// title is the name that a header gives.
func (s *spot) title() string {
	head := s.head()
	if m := ticked().FindStringSubmatch(head); m != nil {
		return m[1]
	}
	if _, rest, ok := strings.Cut(head, " named "); ok {
		return strings.Fields(rest)[0]
	}
	_, rest, _ := strings.Cut(head, ":")
	return strings.TrimSpace(rest)
}

// under asks for one more row of an area. Where a row has to be there, it
// cannot be left empty.
func (s *spot) under(hole bool) (done bool, err error) {
	t, a := s.t, areaOf(s.f, s.header)
	var loose []int // rows after it that only lack their indentation
	question := s.question()
	switch {
	case question == "" && hole:
		question = a.first
	case question == "":
		t.close(s.f)
		t.history[len(t.history)-1].follows = true
		return false, errAgain
	}
	if last := s.f.end(s.header); !hole && s.header > 0 && (last > s.header && s.f.over(last) != s.header || a.level != ofFile && s.f.next(last) > 0) {
		question = t.lead(s.f, s.header) + question // Another block has just ended.
	}
	if t.draft.empty && s.header == 0 && t.nothing() {
		question = "This file is empty. What should I do first?"
	}
	if hole && !t.blank {
		why := "Nothing is written under this line. "
		if t.hole.Err.rule == noField {
			why = "This " + t.hole.Err.plainly(reasons) + ".\n"
		}
		question = t.lead(s.f, s.header) + why + question
	}
	way := s.unused(a.typing(hole && !(t.blank && a.title != ""))) // A part can turn out not to be needed.
	if s.header == 0 && t.blank && s.complete() {
		question, way = "The steps of this task are complete.\nWhat else should I add?", "Type a part like examples, or done when that's all."
	}
	if hole && !t.blank {
		loose = s.loose()
	}
	if len(loose) > 0 {
		which, that := "Which of these lines belong to it?", "Type the number of the last one, like %d. If none of them does, t%s"
		if len(loose) == 1 {
			which, that = "Does this line belong to it?", "Type %d if it does. If not, t%s"
		}
		question = t.lead(s.f, s.header) + "Nothing is indented under this line. " + which + "\n" + strings.TrimRight(s.f.list(loose), "\n")
		way = fmt.Sprintf(that, loose[0], way[1:])
	}
	spare := hole && !t.blank && s.spare(a)
	last, under := s.header, 0
	if spare {
		last, under = s.f.block(s.header)
		way += "\n" + leftOut(under)
	}
	err = t.until(question, way, func(answer string) error {
		if spare && oneOf(answer, skips) {
			if a.title != "" && under == 0 {
				return s.drop()
			}
			e := t.edit(s.f)
			e.replace(s.header, last, nil)
			return t.accept(e, answer)
		}
		if n, e := strconv.Atoi(strings.Trim(answer, " .#")); e == nil && len(loose) > 0 {
			if !slices.Contains(loose, n) {
				return unreadable(fmt.Sprintf("Line#%d can't go there.", n))
			}
			return t.accept(s.gather(n), answer)
		}
		if oneOf(answer, finished) {
			done = !hole && s.header == 0
			return s.finish(a, hole)
		}
		rows, err := s.text(answer)
		switch {
		case err != nil:
			return err
		case rows != nil:
			return t.put(s, a, hole, rows[0], rows)
		}
		if ok, err := s.part(answer); ok || err != nil {
			return err
		}
		if !s.quoting() {
			answer = marker().ReplaceAllString(answer, "")
		}
		if a.steps() {
			return t.said(s, a, hole, answer)
		}
		if rows, err = a.write(s, answer); err != nil {
			return err
		}
		return t.put(s, a, hole, answer, rows)
	})
	return done, err
}

// complete reports whether the file is one task that cannot take another step.
func (s *spot) complete() bool {
	e := s.t.edit(s.f)
	s.add(e, []string{`Print "Hello".`})
	_, _, _, err := s.t.check(e, "")
	return err != nil && s.among("given")+s.declared("given") > 0
}

// likes are the examples of what can be added again and again.
var likes = []string{"Red", "Green", "Blue", "Yellow", "Black", "White"}

// unused changes the example in a help text when the block has it already.
func (s *spot) unused(help string) string {
	help = s.t.runs(help)
	if s.header > 0 && areaOf(s.f, s.header).like == "x: 3" && s.field() == "" { // Nobody knows the fields, so a value alone says too little.
		help = strings.Replace(help, anyValue, "Type a field with its value, like x: 3.", 1)
	}
	rows := ""
	if s.header > 0 {
		rows = strings.Join(s.f.rows[s.header:s.f.end(s.header)], "\n")
	}
	if strings.TrimSpace(rows) != "" { // A type or a file is only the first one.
		help = strings.Replace(help, ", or only a type like List", "", 1)
	}
	if strings.Contains(rows, "Tools.astr") {
		help = strings.Replace(help, ", or of a file, like Tools.astr", "", 1)
	}
	if strings.Contains(help, "name of a module") {
		for _, call := range called().FindAllString(strings.Join(s.f.rows, "\n"), -1) { // One that the file needs says the most.
			if module, _, _ := strings.Cut(call, "."); standard(module) && !mentioning(module).MatchString(rows) {
				return strings.Replace(help, "like text", "like "+module, 1)
			}
		}
	}
	for _, list := range [][]string{likes, {"x", "y", "z", "width", "height"}, {"count", "name", "price", "total"}, {"text", "math", "time", "json"}} {
		i := slices.IndexFunc(list, func(w string) bool { return !mentioning(w).MatchString(rows) })
		if mentioning("like "+list[0]).MatchString(help) && i > 0 {
			return strings.ReplaceAll(help, "like "+list[0], "like "+list[i])
		}
	}
	return help
}

// runs changes the example of a task to one that can be run.
func (t *conversation) runs(help string) string {
	const like = "Double(2)"
	if !strings.Contains(help, like) {
		return help
	}
	if u := t.unit(&Hole{Start: bc.Pos{File: filepath.Base(t.path)}}); u != nil {
		for _, name := range slices.Sorted(maps.Keys(u.tasks)) {
			task := u.tasks[name]
			return strings.Replace(help, like, name+"("+strings.Join(slices.Repeat([]string{"2"}, len(task.fn.Params)), ", ")+")", 1)
		}
	}
	return strings.Replace(help, like, "time.sleep(1)", 1)
}

// spare reports whether a header with nothing under it can be left out by saying
// skip. In a text that is just a word, and in a loop it is a step.
func (s *spot) spare(a *area) bool {
	if s.header == 0 || s.quoting() || strings.HasPrefix(a.help, "Type the text") {
		return false
	}
	return !a.steps() || !s.f.loops(s.header) && !s.f.repeats(s.header)
}

// text reads the rest of an answer that begins a text of several rows: a string,
// a comment or, in the context, a code block. They are taken as they are typed.
func (s *spot) text(answer string) (rows []string, err error) {
	fence := fenceOf(answer)
	mark, ends := "", func(string) bool { return false }
	switch {
	case s.quoting():
		if mark = fence; mark != "" {
			ends = func(row string) bool { return closes(strings.TrimSpace(row), fence) }
		}
	case strings.HasPrefix(answer, "<!--") && !strings.Contains(answer, "-->"):
		mark, ends = "-->", func(row string) bool { return strings.Contains(row, "-->") }
	case len(answer) > 1 && opensText(answer) && strings.Count(answer, `"`)%2 != 0:
		mark, ends = `"`, func(row string) bool { return strings.Count(row, `"`)%2 != 0 }
		// The row it starts on is a step like any other.
		first, err := s.r.statement(answer + `"`)
		if err != nil {
			return nil, err
		}
		if len(first) > 1 || !strings.HasSuffix(first[0], `"".`) {
			return nil, isNot(answer, &Hole{Want: Instruction})
		}
		answer = strings.TrimSuffix(first[0], `".`)
	}
	if mark == "" {
		return nil, nil
	}
	question := "What is the next line of the text?\nType " + mark + " when that's all."
	for rows = []string{answer}; ; {
		row, ok := s.t.who.Ask(question)
		if !ok {
			return nil, ErrLeft
		}
		if strings.EqualFold(strings.TrimSpace(row), "/back") {
			return nil, errAgain // The text was a mistake, so it is asked again what to do.
		}
		rows = append(rows, strings.TrimRight(row, " \t\r"))
		if ends(row) {
			break
		}
	}
	switch last := len(rows) - 1; {
	case fence != "" && s.quoting(): // With a mark on every row, it needs no others.
		rows = rows[1:last]
		for i, row := range rows {
			rows[i] = strings.TrimRight("> "+row, " ")
		}
	case mark == `"` && strings.HasSuffix(rows[last], mark):
		rows[last] += "."
	}
	return rows, nil
}

// said takes a step that was typed. When it can mean several things, the person
// picks one.
func (t *conversation) said(s *spot, a *area, hole bool, answer string) error {
	list, err := s.r.exactly(answer)
	switch {
	case len(list) == 0 || len(list) > offered:
		return err
	case len(list) == 1:
		return t.put(s, a, hole, answer, list[0])
	}
	var ways []way
	for _, rows := range list {
		ways = append(ways, way{label: strings.Join(rows, "\n     "), do: func(string) error { return t.put(s, a, hole, strings.Join(rows, "\n"), rows) }})
	}
	return t.which("This could mean more than one thing.\nWhich one did you mean?", ways)
}

// put adds the rows of an answer where they belong.
func (t *conversation) put(s *spot, a *area, hole bool, answer string, rows []string) error {
	if kind := continues(rows[0]); kind != "" {
		if e := s.goOn(kind, rows); e != nil {
			return t.certain(a, e, answer, rows)
		}
	}
	e := t.edit(s.f)
	s.add(e, rows)
	if hole && t.blank && (a.more != "" || a.ask != nil) {
		e.opens = s.header
	}
	return t.certain(a, e, answer, rows)
}

// typing is what can be typed for a row of an area. Where a row has to be there,
// nobody can say done.
func (a *area) typing(hole bool) string {
	way := a.help
	switch {
	case way == "" && hole:
		return aStep
	case way == "":
		return "Type a step like print \"Hello\", or done when that's all."
	case !hole:
		way += "\nType done when that's all."
	}
	return way
}

// finish ends an area when somebody says that it is done.
func (s *spot) finish(a *area, hole bool) error {
	switch {
	case (hole || s.empty()) && a.title != "":
		return s.drop()
	case hole && a.steps():
		return unreadable("There has to be at least one step under it.")
	case hole:
		return unreadable("There has to be something under it.")
	case s.header == 0:
		return nil
	}
	s.t.close(s.f)
	return errAgain
}

// drop takes away a part that turned out not to be needed, with the header
// around it if nothing else is there.
func (s *spot) drop() error {
	e := s.t.edit(s.f)
	first := s.header
	for n := first - 1; n > 0; n-- {
		if row := heading(s.f, n); row == "" || areaCalled(row).title != "" && s.f.first(n) == first && s.f.end(n) == s.header {
			first = n
			continue
		}
		break
	}
	if first > 1 && s.header < len(s.f.rows) {
		for first < s.header && heading(s.f, first) == "" {
			first++
		}
	}
	e.blocks = slices.DeleteFunc(e.blocks, func(b block) bool { return b.path == s.f.path && b.row >= first })
	e.replace(first, max(s.header, s.f.bare(s.header)), nil)
	return s.t.accept(e, "done")
}

// close ends the innermost block. /back opens it again.
func (t *conversation) close(f *source) {
	t.history = append(t.history, moment{path: f.path, before: f.old, after: f.old, blocks: t.blocks})
	t.blocks = slices.Clone(t.blocks[:max(0, len(t.blocks)-1)])
}

// add puts rows at the end of what is under the header.
func (s *spot) add(e *edit, rows []string) {
	if s.header == 0 {
		e.append(rows)
		return
	}
	at, header := s.f.end(s.header)+1, s.header
	if hasParts(s.head()) || s.f.declares(s.header, structHeads) { // Its constraints come last.
		same := 0
		if at, same = s.f.place(s.header, stepRank); same > 0 && areaOf(s.f, same).title == "Instructions" {
			at, header = s.f.end(same)+1, same // The steps have a part of their own.
		}
	}
	e.insert(at, indent(s.f.lead(header), rows))
}

// continues tells which kind of block a row goes on with, if it does.
func continues(row string) string {
	if !(line{tokens: tokenizeQuietly(row)}).continues() {
		return ""
	}
	if hasPrefixWord(row, "otherwise") {
		return "if"
	}
	return "try"
}

// goOn puts a row like "Otherwise:" after the nearest block it can belong to.
func (s *spot) goOn(kind string, rows []string) *edit {
	for n := len(s.t.blocks); n >= 0; n-- {
		at := &spot{t: s.t, r: s.r, f: s.f}
		if n > 0 {
			at.header = s.t.blocks[n-1].row
		}
		e := s.t.edit(s.f)
		at.add(e, rows)
		row := e.to - len(rows) + 1
		if o := owner(&e.source, row, kind); o > 0 && depth(e.rows[o-1]) == depth(e.rows[row-1]) {
			e.blocks = e.blocks[:n]
			return e
		}
	}
	return nil
}

// Where things go in a file.

// ends reports how far the rows of a header reach. Headings take everything up
// to the next one, and Given has headings of its own. Other headers take what is
// indented.
func (f *source) ends(header int) func(row string) bool {
	if header < 1 {
		return func(string) bool { return false }
	}
	head := strings.TrimSpace(f.rows[header-1])
	switch {
	case strings.HasPrefix(head, "# "), hasPrefixWord(head, "given"):
		return func(row string) bool { return strings.HasPrefix(row, "# ") }
	case strings.HasPrefix(head, "## "):
		return func(row string) bool { return strings.HasPrefix(row, "#") }
	case f.flat(header):
		return func(row string) bool {
			return strings.HasPrefix(row, "#") || areaCalled(strings.TrimSpace(row)).level == ofConstraints
		}
	}
	at := depth(f.rows[header-1])
	return func(row string) bool { return depth(row) <= at }
}

// flat reports whether the rows under a header are not indented.
func (f *source) flat(header int) bool {
	head := strings.TrimSpace(f.rows[header-1])
	if strings.HasPrefix(head, "#") || hasPrefixWord(head, "given") {
		return true
	}
	if a := areaCalled(head); a.level != ofConstraints || indentation(f.rows[header-1]) != "" {
		return false
	}
	return true
}

// first and end are the first and last row under a header.
func (f *source) first(header int) int {
	rows := f.layout()
	ends := f.ends(header)
	for n := header + 1; n <= len(rows); n++ {
		if strings.TrimSpace(rows[n-1]) != "" {
			if ends(rows[n-1]) {
				break
			}
			return n
		}
	}
	return 0
}
func (f *source) end(header int) int {
	rows := f.layout()
	end, ends := header, f.ends(header)
	for n := header + 1; n <= len(rows); n++ {
		if strings.TrimSpace(rows[n-1]) == "" {
			continue
		}
		if ends(rows[n-1]) {
			break
		}
		end = n
	}
	return end
}

// lead is the indentation of the rows under a header.
func (f *source) lead(header int) string {
	if header < 1 || f.flat(header) {
		return ""
	}
	if first := f.first(header); first > 0 {
		return indentation(f.rows[first-1])
	}
	return indentation(f.rows[header-1]) + "    "
}

func hasParts(head string) bool {
	return hasPrefixWord(head, "task") || hasPrefixWord(head, "given")
}

// place finds where a part of a certain rank goes under a header, and the row
// of that part if it is there already.
func (f *source) place(header, rank int) (at, same int) {
	rows := f.layout()
	// The headings of a Given come after its steps, and the constraints of a
	// struct after its fields.
	given := header > 0 && hasPrefixWord(heading(f, header), "given")
	fields := header > 0 && f.declares(header, structHeads)
	order := func(rank int) int {
		switch {
		case given && rank == stepRank:
			return 0
		case fields && rank == 1:
			return stepRank + 1
		}
		return rank
	}
	rank = order(rank)
	last, end, lead := header, f.end(header), f.lead(header)
	checks := header > 0 && areaOf(f, header).title == "Constraints"
	in := false // under a heading that has rows of its own
	for n := header + 1; n <= end; n++ {
		row := strings.TrimSpace(rows[n-1])
		if row == "" {
			continue
		}
		at := -1
		if indentation(rows[n-1]) == lead {
			switch a := areaCalled(row); {
			case !checks && (a.level == ofConstraints || a.level == ofType):
				in = true // It is a part of the constraints, and not of what is around them.
			case a.title != "" && a.level != nested && (header > 0 || a.level == ofFile):
				at, in = order(a.rank), strings.HasPrefix(row, "#") || a.level == ofConstraints
			case hasPrefixWord(row, "inputs") || header == 0 && strings.HasPrefix(row, "# "):
				at = 0
			case !in:
				at = order(stepRank)
			}
		}
		if at == rank {
			same = n
		} else if at > rank {
			return last + 1, same
		}
		last = n
	}
	return last + 1, same
}
