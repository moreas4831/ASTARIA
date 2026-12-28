package compiler

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	bc "astaria/internal/bytecode"
)

// Asker is whoever fills the holes.
type Asker interface {
	Ask(question string) (answer string, ok bool) // ok is false when nobody answers any more
	Say(text string)
}

// ErrLeft means that the conversation ended before the program did.
var ErrLeft = errors.New("the program is not finished")

// ErrStuck means that asking again would not help. What is left to do has been
// said already.
var ErrStuck = errors.New("the code could not be worked out")

// patience is how many answers in a row can be of no use before I give up.
const patience = 3

var errAgain = errors.New("look at the source again") // a command has changed something
var errTaken = errors.New("the answer was taken back")

// The source does not end where the file ends: what is missing there, the
// compiler reads from the person. It tidies the sentences it understands, says
// what it changed and asks for the rest. Everything is saved as ordinary
// source, so the file is the only state that matters.
type conversation struct {
	path    string // the main file
	who     Asker
	blank   bool // the file was empty, so only the person knows when it ends
	asked   bool
	value   bool            // the last question was what a name is
	spoken  map[string]bool // names that came from an answer
	sure    map[string]bool // names that had backticks or a value, so they cannot be text
	seen    map[string]bool // files that were looked at for those
	falls   *bool           // whether a case without a break goes on into the next one
	kept    map[string]bool // steps that cannot work and stay the way they are
	told    string          // the line that was just shown, as a question would show it
	guided  bool            // it was shown what a step can look like
	picked  bool            // the question follows from a choice
	unsure  bool            // the next question is about the last answer, and not a step of its own
	inner   bool            // the same for the question that is being asked
	blocks  []block
	history []moment
	draft   *Draft
	hole    *Hole // what the questions are about, if it is a place in the code
	misses  int   // answers in a row that did not help with it
	patient bool  // never gives up, for tests
}

// block is a header whose lines are being added one by one.
type block struct {
	path string
	row  int // of the header
}

// moment is what /back returns to.
type moment struct {
	path, before, after string
	blocks              []block
	follows             bool   // the compiler did this because of the answer before it
	undo                func() // for a decision that is not in the file
}

func converse(path string, options *Options) (*bc.Program, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	t := &conversation{path: absolute, who: options.Ask, patient: options.patient, spoken: map[string]bool{}, sure: map[string]bool{}, seen: map[string]bool{}, kept: map[string]bool{}}
	for first := true; ; first = false {
		d, err := Read(path, nil)
		if err != nil {
			return nil, err
		}
		if first {
			t.blank = d.empty && len(d.Holes) == 0 && t.nothing()
		}
		t.draft = d
		for _, n := range d.names {
			t.sure[n] = true
		}
		if len(d.Holes) > 0 && !d.Holes[0].fatal {
			// Tidying a row can make sense of another one. What is left when it
			// ends stays, so /back leads to the same question again.
			var changes []string
			for range rounds {
				var next *Draft
				var more []string
				if next, more, err = t.tidy(d); next == nil {
					break
				}
				d, changes = next, append(changes, more...)
				if t.draft = d; len(d.Holes) == 0 || d.Holes[0].fatal {
					break
				}
			}
			if t.draft != nil && len(t.draft.units) == 1 { // Some rows can only be read after others, but they are shown in order.
				slices.SortStableFunc(changes, func(a, b string) int { return cmp.Compare(rowOf(a), rowOf(b)) })
			}
			t.report(first, changes)
			if err == errAgain {
				continue
			} else if err != nil {
				return nil, err
			}
		}
		t.draft = d
		var clash *clash
		if len(d.Holes) == 0 && len(t.blocks) == 0 { // The end of an open block can still make it right.
			clash = d.clash(t.kept)
		}
		switch {
		case len(d.Holes) > 0:
			if d.Holes[0].fatal {
				return nil, d.Holes[0].Err
			}
			var h *Hole
			if h, err = t.due(d.Holes); err != nil {
				return nil, err
			}
			if t.hole = h; h == nil {
				_, err = t.next()
				break
			}
			if h.Want != Meaning {
				t.value = false
			}
			err = t.fill(h)
		case clash != nil:
			if err = t.resolve(clash); err == ErrLeft {
				return nil, clash.Err()
			}
		case t.blank || len(t.blocks) > 0: // What was opened stays open until it is said to be done.
			t.hole = nil
			var done bool
			if done, err = t.next(); done {
				return d.Program, nil
			}
		default:
			return d.Program, nil
		}
		if err == ErrLeft && len(d.Holes) > 0 {
			return nil, d.Holes[0].Err
		}
		if err != nil && err != errAgain {
			return nil, err
		}
	}
}

// due is the first hole to ask about. What is missing after a block, or around
// it, can wait while the block is still being written.
func (t *conversation) due(holes []*Hole) (*Hole, error) {
	if len(t.blocks) == 0 {
		return t.handler(holes)
	}
	b := t.blocks[len(t.blocks)-1]
	for _, h := range holes {
		if t.place(h) != b.path || h.Want != Body && h.Err.rule != noHandler || h.Start.Line > b.row {
			return h, nil
		}
		f, err := open(b.path)
		if err != nil {
			return nil, err
		}
		if f.end(h.Start.Line) < b.row {
			return h, nil
		}
	}
	return nil, nil
}

// handler is the first hole, or the row after a Try that has nothing to go on
// with. If that row cannot be read, it can be what is missing.
func (t *conversation) handler(holes []*Hole) (*Hole, error) {
	h := holes[0]
	if h.Err.rule != noHandler {
		return h, nil
	}
	f, err := t.file(h)
	if err != nil {
		return nil, err
	}
	n := f.leaves(f.first(h.Start.Line))
	if n == 0 || t.answers().right(f.rows[n-1]) {
		return h, nil
	}
	for _, o := range holes {
		if o.Start.Line == n && t.place(o) == f.path {
			return o, nil
		}
	}
	row := h.row(f, n)
	row.Err = &Error{Pos: row.Start}
	return row, nil
}

// nothing reports whether the main file has no text at all. A file with only
// comments or sections is somebody's work.
func (t *conversation) nothing() bool {
	data, err := os.ReadFile(t.path)
	return err == nil && strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF")) == ""
}

// rowOf is the number that a change begins with. What has none comes last.
func rowOf(change string) int {
	var n int
	if _, err := fmt.Sscan(change, &n); err != nil {
		return math.MaxInt
	}
	return n
}

const most = 12  // changes worth reading at once
const rounds = 4 // in case two spellings should ever lead to each other

func (t *conversation) report(first bool, changes []string) {
	if len(changes) == 0 {
		return
	}
	left := len(changes) - most
	if left > 0 {
		changes = changes[:most]
	}
	start := "I also tidied these lines."
	if first {
		start = "I read your prompt and tidied up a few things."
	}
	text := start + "\n" + strings.Join(changes, "\n")
	if row := strings.TrimSpace(changes[0]); len(changes) == 1 && row[0] >= '0' && row[0] <= '9' {
		n, change, _ := strings.Cut(row, "  ")
		also := "also "
		if first {
			also = ""
		}
		text = "I " + also + "tidied Line#" + n + ".\n    " + change
	}
	if row := strings.TrimSpace(changes[0]); len(changes) == 1 && strings.HasPrefix(row, "I added") {
		text = row // Nothing was tidied for it.
	}
	if left > 0 {
		text += fmt.Sprintf("\nand %d more like these.", left)
	}
	t.who.Say(text)
}

func (t *conversation) answers() *answers {
	return &answers{names: t.draft.names, made: t.made()}
}

// made lists what the program declares.
func (t *conversation) made() made {
	m := made{}
	// A task can give something back in a row that nobody can read yet.
	open := func(at bc.Pos) bool {
		if f, err := t.file(&Hole{Start: at}); err == nil && f.returns() {
			return true
		}
		return slices.ContainsFunc(t.draft.Holes, func(h *Hole) bool {
			if h.Want != Instruction || h.naming || !strings.HasPrefix(h.Have, "$") {
				return h.Want == Instruction && !h.naming
			}
			if h.Start.File != at.File || h.Start.Line <= at.Line { // A task alone on a row says nothing about others.
				return false
			}
			f, err := t.file(h)
			return err == nil && h.Start.Line <= f.end(at.Line)
		})
	}
	for _, u := range t.draft.units {
		m["task"] = append(m["task"], slices.Sorted(maps.Keys(u.tasks))...)
		for _, name := range m["task"] {
			if task := u.tasks[name]; task != nil {
				if _, given := returns(task.body); len(given) > 0 || open(task.line.Pos) {
					m["giving"] = append(m["giving"], name)
				}
			}
		}
		m["error"] = append(m["error"], slices.Sorted(maps.Keys(u.errors))...)
		m["module"] = append(m["module"], slices.Sorted(maps.Keys(u.imports))...)
		for _, name := range slices.Sorted(maps.Keys(u.types)) {
			kind := "struct"
			if u.types[name].items != nil {
				kind = "enum"
				m["member"] = append(m["member"], slices.Sorted(maps.Keys(u.types[name].items))...)
			}
			m[kind] = append(m[kind], name)
		}
	}
	return m
}

var lost = []string{"", "?", "help", "idk", "i don't know", "i dont know", "dunno", "not sure"}
var finished = []string{"done", "that's all", "thats all", "that's it", "thats it", "nothing", "nothing else", "finish", "finished"}

func oneOf(s string, list []string) bool {
	s = strings.TrimRight(strings.TrimSpace(s), ".!")
	return slices.ContainsFunc(list, func(v string) bool { return strings.EqualFold(v, s) })
}

// guide shows what can be said. Nobody can guess that from one example.
const guide = `A step can look like one of these:
  print "Hello"
  let total be 5
  let names be ["Kim", "Lee"]
  ask "How old are you?" and call it age
  if total is greater than 3, print "Big"
  repeat 3 times: print "Hi"
  task: Double
`

// takesStep reports whether a question is answered with a whole step.
func takesStep(way string) bool {
	return strings.HasPrefix(way, "Type a step") || strings.HasSuffix(way, inQuotes)
}

const commands = "You can also type /back for the previous question, or /change to rewrite a line."

// ask waits until there is something to read. The prompt can be a remark on the
// last answer; what comes after a command is the question itself.
func (t *conversation) ask(prompt, question, help string) (string, error) {
	for {
		t.asked = true
		a, ok := t.who.Ask(prompt)
		if !ok {
			return "", ErrLeft
		}
		a = strings.TrimSpace(a)
		switch {
		case strings.EqualFold(a, "/back"):
			if t.inner {
				return "", errTaken
			}
			if err := t.back(); err != nil {
				return "", err
			}
			prompt = "This is the first question.\n" + question
			if len(t.history) > 0 {
				prompt = "The file was changed somewhere else, so I can't go back.\n" + question
			}
		case strings.EqualFold(a, "/change"):
			changed, err := t.change()
			if changed || err != nil {
				return "", err
			}
			prompt = question
			if f, err := open(t.path); err == nil && len(f.written()) == 0 {
				prompt = "There is nothing to change yet.\n" + question
			}
		case strings.HasPrefix(a, "/") && word(a[1:]):
			prompt = commands + "\n" + question
		case oneOf(a, []string{"go back", "undo"}):
			prompt = "To go back, type /back.\n" + question
		case oneOf(a, lost) || slices.ContainsFunc(lost, func(v string) bool { return slip(strings.TrimRight(a, ".!"), v) }):
			if takesStep(help) && !strings.Contains(prompt, guide) {
				t.guided, prompt = true, guide+help
				continue
			}
			next := commands + "\n" + help
			if next == prompt {
				next = commands + "\n" + question
			}
			prompt = next
		default:
			t.names(a)
			return a, nil
		}
	}
}

// missed counts an answer that did not help. When there are too many of them,
// the way out is always the same: show the place and leave it to the person.
func (t *conversation) missed() error {
	if t.misses++; t.misses < patience || t.patient {
		return nil
	}
	if t.hole == nil { // It was the next step, so there is no place yet.
		text := "I can't work out this step, and asking again won't help.\nCould you write it in " + filepath.Base(t.path) + " and run it again?"
		if len(t.history) > 0 {
			text += " I kept everything else you told me."
		}
		t.who.Say(text)
		return ErrStuck
	}
	f, err := t.file(t.hole)
	if err != nil {
		return err
	}
	line := t.hole.Start.Line
	if n := f.unread(t.hole); n > 0 {
		line = n
	}
	text := "I can't work out this part, and asking again won't help."
	for i := max(1, line-1); i <= min(line+1, len(f.rows)); i++ {
		if row := strings.TrimRight(f.rows[i-1], " \t\r"); row != "" {
			text += fmt.Sprintf("\n    %2d  %s", i, row)
		}
	}
	text += fmt.Sprintf("\nCould you fix %s in the file and run it again?", t.line(f.path, line))
	if len(t.history) > 0 {
		text += " I kept everything else you told me."
	}
	t.who.Say(text)
	return ErrStuck
}

// aStep is for a question that takes a whole step.
const aStep = "Type a step, like: print \"Hello\""

// until asks one question until its answer can be used. The last thing it says
// is always what can be typed.
func (t *conversation) until(question, way string, use func(a string) error) error {
	question += "\n" + way
	prompt := strings.TrimPrefix(question, t.told)
	inner := t.unsure
	t.unsure = false
	for {
		t.told, t.inner = "", inner
		a, err := t.ask(prompt, question, way)
		if t.inner = false; err != nil {
			return err
		}
		if err = use(a); err == errTaken {
			prompt = question // The answer was taken back, so the question starts over.
			continue
		}
		var bad unreadable
		if !errors.As(err, &bad) {
			return err
		}
		if e := t.inPlace(a); e != nil && t.accept(e, a) == nil {
			return errAgain
		}
		if err := t.missed(); err != nil {
			return err
		}
		next := strings.TrimSpace(string(bad) + "\n" + way)
		if like := example(a, false); bad != "" && takesStep(way) && like != "" {
			next = string(bad) + "\nA step that starts like that looks like: " + like + "\n" + way
		} else if bad != "" && takesStep(way) && !t.guided {
			t.guided, next = true, string(bad)+"\n"+guide+way
		}
		if next == prompt { // Never the same words twice in a row.
			next = commands + "\n" + next
		}
		prompt = next
	}
}

// inPlace puts an answer in the place of the row that the question is about, just
// as it was typed. Whatever the question was, a row that is right there is a good
// answer, and the compiler knows that better than the code that reads answers.
func (t *conversation) inPlace(a string) *edit {
	h := t.hole
	if h == nil {
		return nil
	}
	f, err := t.file(h)
	if err != nil {
		return nil
	}
	n := h.Start.Line
	if h.Want == Body {
		if n = f.unread(h); n == 0 {
			return nil
		}
	}
	row := strings.TrimSpace(f.rows[n-1])
	if word(a) && strings.HasSuffix(row, ":") && startsStep(a) {
		a += ":" // "Otherwise" is a whole row there.
	}
	if word(a) || !strings.ContainsAny(a, " :.#") || strings.HasPrefix(a, "#") && !strings.HasPrefix(row, "#") && headingOf(a) == nil && f.written()[0] != n {
		return nil
	}
	mark := marker().FindString(row)
	first := func(s string) string {
		words := append(strings.Fields(strings.ToLower(marker().ReplaceAllString(s, ""))), "", "")
		if words[0] == "let" || words[0] == "set" {
			return words[1] // Another variable makes it another step.
		}
		return words[0]
	}
	switch {
	case h.Want == Meaning && (t.blank || first(a) != first(row)): // It can be another step.
		return nil
	case !whole(f, h) && h.Want != Body && sentencesOn(row) > 1:
		return nil
	}
	// Right words can still stand in a wrong place, and that is the next question.
	between, right := f.between(n), t.answers().right(a)
	var tries [][]string
	tidy, err := []string(nil), error(nil)
	if startsStep(a) || marker().MatchString(a) { // A whole row can lack its marks.
		at := t.at(f, f.over(n))
		at.half = f.first(n) > 0
		at.r = fileReader(f.rows, n, visible(f.layout(), n), t.made(), newTidying(f).unit)
		if tidy, err = at.steps(a); err != nil {
			tidy = nil
		} else if mark != "" && !marker().MatchString(tidy[0]) {
			tidy[0] = mark + tidy[0]
		}
	}
	for i, lead := range []string{indentation(f.rows[n-1]), f.lead(f.over(n))} {
		if i == 0 && between && !right {
			continue // The compiler does not even look at it there.
		}
		if tries = append(tries, []string{lead + a}); mark != "" && !strings.HasPrefix(a, mark) {
			tries = append(tries, []string{lead + mark + a})
		}
		if tidy != nil {
			tries = append(tries, indent(lead, tidy))
		}
	}
	header := strings.HasSuffix(row, ":") && strings.HasSuffix(a, ":") || f.first(n) > 0 // What is under it can be wrong as well.
	adrift := right && (between || t.adrift(f, n))
	for _, try := range tries {
		e := t.edit(f)
		if e.replace(n, n, try); e.text() == f.old {
			continue // That does not answer the question.
		}
		d, err := Read(t.path, &Options{files: map[string]string{e.path: e.text()}})
		if err == nil && !slices.ContainsFunc(d.Holes, func(o *Hole) bool {
			switch {
			case t.place(o) != e.path || o.naming || o.Start.Line == n && (adrift || header && o.below()):
				return false
			}
			return o.Start.Line == n || e.unread(o) == n || t.strands(e, o)
		}) {
			e.sure = true
			return e
		}
	}
	return nil
}

// again is for an answer that says the whole line, and not only the part that
// comes after some words of it.
func (t *conversation) again(a, before string) *edit {
	if before = strings.TrimSpace(before); before == "" || !hasPrefixWord(marker().ReplaceAllString(a, ""), before) {
		return nil
	}
	return t.inPlace(a)
}

// between reports whether row n is deeper than a header, but not as deep as the
// rows under it. It can belong to them or come after them.
func (f *source) between(n int) bool {
	over := f.over(n)
	return over > 0 && f.first(over) != n && depth(f.rows[n-1]) < depth(f.rows[f.first(over)-1])
}

// adrift reports whether what row n stands under cannot be read yet. Then the
// compiler cannot tell what the row is, no matter how right it is.
func (t *conversation) adrift(f *source, n int) bool {
	wrong := t.stumbles(f, t.draft)
	row := marker().ReplaceAllString(strings.TrimSpace(f.rows[n-1]), "")
	if hasPrefixWord(row, "input") || hasPrefixWord(row, "output") {
		for i := n - 1; i > 0 && !declares(f.rows[i-1]); i-- { // An example needs the inputs of its task.
			if wrong[i] {
				return true
			}
		}
	}
	if hasPrefixWord(row, "output") && n > 1 && (wrong[n-1] || !t.answers().right(strings.TrimSpace(f.rows[n-2]))) {
		return true
	}
	for i := f.over(n); i > 0; i = f.over(i) {
		if wrong[i] {
			return true
		}
	}
	for i := n - 1; i > 0; i-- {
		if headingOf(strings.TrimSpace(f.rows[i-1])) != nil {
			return wrong[i]
		}
	}
	return false
}

// right reports whether a row can be read as it is, wherever it stands.
func (r *answers) right(row string) bool {
	row = marker().ReplaceAllString(row, "")
	if opensText(row) && strings.Count(row, `"`)%2 != 0 {
		row += `"` // The string goes on below.
	}
	if head, rest, ok := cutColon(row); ok && oneOf(head, []string{"input", "output"}) {
		row = "Print " + rest + "." // Its values are like any others.
	}
	holes, bad := r.glance(row, nil, nil)
	return !bad && len(holes) == 0
}

func (t *conversation) back() error {
	if t.picked {
		t.picked = false
		return errAgain
	}
	if len(t.history) == 0 {
		return nil
	}
	for {
		m := t.history[len(t.history)-1]
		data, err := os.ReadFile(m.path)
		if err != nil {
			return err
		}
		if string(data) != m.after {
			return nil
		}
		if err := t.write(m.path, m.after, m.before); err != nil {
			return err
		}
		t.history = t.history[:len(t.history)-1]
		t.blocks = m.blocks
		if m.undo != nil {
			m.undo()
		}
		if !m.follows {
			break
		}
	}
	t.value, t.misses = false, 0
	return errAgain
}

// written lists the rows that say something, without headings and comments.
func (f *source) written() (rows []int) {
	for i, row := range f.rows {
		if s := strings.TrimSpace(row); s != "" && !strings.HasPrefix(s, "#") && !(strings.HasPrefix(s, "<!--") && strings.HasSuffix(s, "-->")) {
			rows = append(rows, i+1)
		}
	}
	return rows
}

// change replaces one line and leaves the rest alone. Going back from it leads to
// the question where it was typed.
func (t *conversation) change() (changed bool, err error) {
	defer func(h *Hole, picked bool) { t.hole, t.picked = h, picked }(t.hole, t.picked)
	t.hole, t.picked = nil, true // It is about another line now.
	before := len(t.history)
	f, err := open(t.path)
	if err != nil {
		return false, err
	}
	numbers := f.written()
	if len(numbers) == 0 {
		return false, nil
	}
	var list []string
	for _, n := range numbers {
		list = append(list, fmt.Sprintf("    %2d  %s", n, strings.TrimRight(f.rows[n-1], "\r")))
	}
	line := 0
	err = t.until("Which line should change?\n"+strings.Join(list, "\n"), "Type the number in front of the line.", func(a string) error {
		n, e := strconv.Atoi(strings.Trim(strings.TrimPrefix(strings.ToLower(unfill(a)), "line"), " .#"))
		if e != nil || !slices.Contains(numbers, n) {
			return unreadable(fmt.Sprintf("There is no line \"%s\" in that list.", a))
		}
		line = n
		return nil
	})
	if err == nil {
		t.hole = (&Hole{Start: bc.Pos{File: relative(t.path, f.path)}}).row(f, line)
		err = t.retype(f, t.hole, t.row(f, line))
	}
	switch {
	case err != nil && err != errAgain:
		return false, err
	case len(t.history) == before:
		return false, nil
	}
	return true, errAgain
}

func (t *conversation) file(h *Hole) (*source, error) {
	return open(filepath.Join(filepath.Dir(t.path), filepath.FromSlash(h.Start.File)))
}

// row is a hole that takes a whole row instead.
func (h *Hole) row(f *source, n int) *Hole {
	first := *h
	first.Want, first.Have = Instruction, strings.TrimSpace(f.rows[n-1])
	first.Start.Line, first.Start.Column = n, 1
	first.End = first.Start
	first.End.Column = utf8.RuneCountInString(f.rows[n-1]) + 1
	return &first
}

// unread is the first row under a header that counts as empty, when that row is
// what cannot be read, or 0.
func (f *source) unread(h *Hole) int {
	header := h.Start.Line
	n := f.first(header)
	if n == 0 || h.Want != Body || h.Err.rule == noField || h.Err.rule == noRows || areaOf(f, header).steps() || f.title(header, f.rows[n-1]) != "" {
		return 0
	}
	return n
}

// leaves is the first row that no longer stands with row n, or 0.
func (f *source) leaves(n int) int {
	for i := n + 1; n > 0 && i <= len(f.rows); i++ {
		if row := f.rows[i-1]; strings.TrimSpace(row) != "" && depth(row) < depth(f.rows[n-1]) {
			return i
		}
	}
	return 0
}

// fill asks about one hole.
func (t *conversation) fill(h *Hole) error {
	f, err := t.file(h)
	if err != nil {
		return err
	}
	if !t.blank {
		if done, err := t.runsOn(f, h); done || err != nil {
			return err
		}
		if n := t.unclosed(f, h); n > 0 {
			return t.instruction(f, h.row(f, n))
		}
		if done, err := t.misplaced(f, h); done || err != nil {
			return err
		}
		for n := h.Start.Line + 1; h.Want == Body && n <= f.end(h.Start.Line); n++ { // It may only look empty.
			if strings.TrimSpace(f.rows[n-1]) != "" && !f.aligned(n) {
				if done, err := t.misplaced(f, h.row(f, n)); done || err != nil {
					return err
				}
			}
		}
	}
	if h.Err.rule == noHandler && !hasPrefixWord(strings.TrimSpace(f.rows[h.Start.Line-1]), "-") {
		return t.rescue(f, h)
	}
	if done, err := t.ambiguous(f, h); done || err != nil {
		return err
	}
	if h.End.Line > h.Start.Line && h.Want != Choice {
		// A quote that never ends swallows the rows after it. An answer must not
		// take their place, so only the first of them is asked for.
		return t.instruction(f, h.row(f, h.Start.Line))
	}
	switch h.Want {
	case Body:
		if n := f.unread(h); n > 0 {
			return t.instruction(f, h.row(f, n))
		}
		_, err := t.at(f, h.Start.Line).under(true)
		return err
	case Meaning:
		if h.value {
			return t.meaning(f, h)
		}
		if h.Kind != "" {
			return t.unknown(f, h)
		}
	case Value, Name, Condition, Type:
		return t.part(f, h)
	case File:
		return t.module(f, h)
	}
	if h.Err.rule == noModule && len(h.Err.args) > 0 {
		name := fmt.Sprint(h.Err.args[0])
		if other := similar(name, t.answers().made.of("module")); other != "" && !t.blank {
			return t.instruction(f, h, t.mistaken(f, h, name, other)...)
		}
	}
	return t.instruction(f, h)
}

// part asks for a part of a line that is missing or cannot be read.
func (t *conversation) part(f *source, h *Hole) error {
	n := h.Start.Line
	if h.Have != "" && strings.HasSuffix(h.Have, ":") {
		return t.instruction(f, h.row(f, n))
	}
	if h.Want == Value && h.Have != "" && h.Kind != "NUMBER" && !strings.ContainsAny(h.Have, "\"`$") && strings.ContainsFunc(h.Have, unicode.IsLetter) {
		text := quote(h.Have)
		return t.settle(f, h, fmt.Sprintf("I can't tell what %s means here.", text), "What did you mean?", []way{{label: "the text " + text, do: func(string) error {
			return t.complete(f, h, text, false)
		}}})
	}
	if _, err := t.answers().piece(h.Have, h); err == nil && h.Have != "" && h.Want == Name {
		return t.instruction(f, h.row(f, n)) // This part is fine, so it is something else.
	}
	question := wording(f, h)
	if h.Have != "" {
		question = isNot(h.Have, h).Error() + "\n" + question
	} else if h.Kind == "OUTPUT" && !t.blank {
		question = "What should I print" + t.when(f, n) + "?"
	}
	list := t.choices(f, n, h)
	return t.offer(f, h, h, list, t.on(f, n, question), func(a string) error {
		return t.complete(f, h, a, len(list) == 0)
	})
}

// complete puts an answer in the place it was asked for. It can bring more with
// it than that place had.
func (t *conversation) complete(f *source, h *Hole, a string, quiet bool) error {
	if n := f.over(h.Start.Line); n > 0 { // The two were one row in the file they know.
		if rest := strings.TrimSpace(strings.TrimPrefix(a, strings.TrimSpace(f.rows[n-1]))); rest != "" {
			a = rest
		}
	}
	if e := t.again(a, h.before); e != nil {
		return t.accept(e, a)
	}
	r := t.answers()
	if row := []rune(f.rows[h.End.Line-1]); h.End.Column <= len(row) && row[h.End.Column-1] == ':' {
		a = strings.TrimSuffix(a, ":") // It is there already.
	}
	// The other half of "for each x" can be a range.
	if from, to, ok := cut(" "+strings.TrimPrefix(strings.ToLower(a), "from "), "to"); ok && h.Kind == "ITEMS" {
		x, good := r.plain(from, true)
		y, fine := r.plain(to, true)
		if good && fine {
			e := t.edit(f)
			in := h.Start // The range replaces the word "in" as well.
			row := []rune(f.rows[in.Line-1])[:in.Column-1]
			in.Column = len([]rune(strings.TrimRight(string(row), " \t"))) - len("in") + 1
			e.span(in, h.End, "from "+x+" to "+y)
			return t.accept(e, a)
		}
	}
	if name, ok := r.among(r.made["struct"], determined().ReplaceAllString(strings.TrimRight(a, " ."), "")); ok && h.Kind == "VALUE" && h.Have == "" {
		// A new struct goes on with its fields.
		row := []rune(f.rows[h.Start.Line-1])
		if rows, err := r.statement(strings.TrimRight(string(row[:h.Start.Column-1]), " ") + " a " + name); err == nil && strings.HasSuffix(rows[0], ":") {
			return t.rewrite(f, h, rows, a)
		}
	}
	code, err := r.piece(a, h)
	if err != nil {
		return err
	}
	e := t.edit(f)
	e.span(h.Start, h.End, code)
	e.quiet = quiet && !t.blank && (code == strings.TrimSpace(a) || strings.Trim(code, "`") == strings.TrimSpace(a))
	if h.Want == Value && strings.HasPrefix(code, "`") {
		t.spoken[strings.Trim(code, "`")] = true
	}
	return t.accept(e, a)
}

// module asks for another file or module in place of one that cannot be loaded.
func (t *conversation) module(f *source, h *Hole) error {
	missing := strings.TrimPrefix(h.Have, "- ")
	file := strings.Contains(missing, ".")
	question := fmt.Sprintf("This needs a module called %s, and I don't have one.\nWhich one did you mean?", missing)
	way := "Type the name of a module, like time, or of a file, like prices.astr."
	if file {
		question = fmt.Sprintf("This needs %s, but I can't load it.\nWhich file did you mean?", missing)
		way = "Type the path from the folder this file is in, like prices.astr."
	}
	return t.about(f, h, t.lead(f, h.Start.Line)+question, way, func(a string) error {
		a = filepath.ToSlash(strings.TrimPrefix(strings.Trim(a, "\"'`"), "- "))
		if file && !bc.RelativePath(a) {
			return unreadable(fmt.Sprintf("The path has to start from the folder this file is in, so I can't use \"%s\".", a))
		}
		e := t.edit(f)
		e.span(h.Start, h.End, "- "+a)
		return t.accept(e, a)
	})
}

// instruction is for a line that cannot be used the way it is.
func (t *conversation) instruction(f *source, h *Hole, first ...way) error {
	line := h.Start.Line
	if h.Want == Instruction && !whole(f, h) && !t.alone(f, h) {
		h = h.row(f, line)
	}
	t.hole = h // It can be another row than the one that led here.
	text := strings.TrimSpace(f.rows[line-1])
	why := h.Err.plainly(reasons)
	question := "I can't read this line."
	if mark := lone(text); mark != "" {
		question = "I can't read this line. A " + mark + " in it has no partner."
	}
	switch {
	case h.Other != nil:
		question = t.conflict(f, h)
	case hasPrefixWord(text, "otherwise") && owner(f, line, "if") == 0:
		question = "This says otherwise, but there is no If above it that it goes with."
	case h.Err.rule == tooDeep && f.holder(line) == f.over(line) && f.over(line) > 0: // The block is there, but this is not a row of it.
	case why != "":
		question = t.subject(f, line) + " " + why + "."
	case h.naming:
		question = fmt.Sprintf("I can't use this as it is (%s).", h.Err.Message)
	case h.Want == Instruction:
		if m := importing().FindStringSubmatch(h.Have); m != nil {
			question = fmt.Sprintf("This needs a module called %s, and I don't have one.", m[1])
		} else if !whole(f, h) {
			question = fmt.Sprintf("I can't read \"%s\".", h.Have)
		}
	}
	return t.settle(f, h, question, "What did you mean?", first)
}

var skips = []string{"skip", "remove it", "skip it", "leave it out", "delete it"}

// orLine lets a whole new line answer a question about a part of it.
func (t *conversation) orLine(f *source, h *Hole, use func(a string) error) func(a string) error {
	return func(a string) error {
		err := use(a)
		var bad unreadable
		if !errors.As(err, &bad) {
			return err
		}
		rows, ok := t.answers().sentence(a)
		if !ok {
			return err
		}
		return t.rewrite(f, h, rows, a)
	}
}

// about asks for a part of a line. The line can also be left out, if nothing
// depends on it.
func (t *conversation) about(f *source, h *Hole, question, way string, use func(a string) error) error {
	use = t.orLine(f, h, use)
	last, under := f.block(h.Start.Line)
	if under == 0 && !removable(f, h) {
		return t.until(question, way, use)
	}
	if !t.blank {
		way += "\n" + leftOut(under)
	}
	return t.until(question, way, func(a string) error {
		if !oneOf(a, skips) || slices.Contains(t.draft.names, a) {
			return use(a)
		}
		e := t.edit(f)
		e.replace(h.Start.Line, max(h.End.Line, last), nil)
		return t.accept(e, a)
	})
}

// alone reports whether the hole is the only step of its row that cannot be read.
// Then the others stay, and only this one is asked for.
func (t *conversation) alone(f *source, h *Hole) bool {
	if h.Start.Line != h.End.Line || !areaOf(f, f.over(h.Start.Line)).steps() || sentencesOn(f.rows[h.Start.Line-1]) < 2 {
		return false
	}
	for _, step := range split(line{text: marker().ReplaceAllString(strings.TrimSpace(f.rows[h.Start.Line-1]), "")}) {
		if s := strings.TrimSpace(step.text); strings.Trim(s, ". ") != strings.Trim(h.Have, ". ") && !t.answers().right(s) {
			return false
		}
	}
	return true
}

// madeFor is what a program can define for a kind of place.
var madeFor = map[string][]string{"TASK": {"task", "struct"}, "ERROR": {"error"}, "ERRORS": {"error"}, "TYPE": {"struct", "enum"}, "STRUCT": {"struct"}, "MEMBER": {"member"}}

// unknown asks for another name in place of one that nothing defines. The rest
// of the line is fine.
func (t *conversation) unknown(f *source, h *Hole) error {
	line := h.Start.Line
	at := *h
	at.before = string([]rune(f.rows[line-1])[:h.Start.Column-1])
	what := strings.ToLower(h.Kind)
	switch h.Kind {
	case "KEPT":
		what = "variable"
	case "MEMBER":
		what = "value"
	}
	if at.Want = Name; h.Kind == "TYPE" {
		at.Want = Type
	}
	use := func(a string) error {
		code, err := t.answers().piece(a, &at)
		if err != nil {
			return err
		}
		end := h.End
		if strings.Contains(code, "(") { // The answer has its own inputs.
			end.Column += inputsWidth(string([]rune(f.rows[line-1])[end.Column-1:]))
		}
		e := t.edit(f)
		e.span(h.Start, end, code)
		return t.accept(e, a)
	}
	var list []way
	for _, c := range t.choices(f, line, &at) {
		list = append(list, way{label: c.shown(), do: func(string) error { return use(c.label) }})
	}
	if e, n := t.renamed(f, h, h.Have, similar(h.Have, t.answers().made.of(madeFor[h.Kind]...))); e != nil {
		list = slices.Insert(list, min(1, len(list)), t.edits(fmt.Sprintf("%s, and %s should say %s too", h.Have, t.line(f.path, n), h.Have), e))
	}
	list = list[:min(len(list), offered)]
	if h.Kind == "MEMBER" {
		list = append(list, t.lacking(f, h, lastPart(strings.TrimSuffix(strings.TrimRight(at.before, " `"), ".")))...)
	}
	question, ask := "This "+h.Err.plainly(reasons)+".", "What should I do?"
	if len(list) > 0 {
		ask = fmt.Sprintf("Which %s did you mean?", what)
	}
	help := help(&at, t.others(f, line, &at))
	known, made := t.answers().made.of(madeFor[h.Kind]...), slices.Contains([]string{"TASK", "STRUCT", "MEMBER"}, h.Kind)
	if u := t.unit(h); u != nil && h.Kind != "MEMBER" { // What another file has goes by the name of the file.
		known = slices.DeleteFunc(known, func(name string) bool { return u.tasks[name] == nil && u.types[name] == nil })
	}
	if made && len(list) > 0 && h.Kind == "MEMBER" {
		known = []string{t.choices(f, line, &at)[0].label}
	}
	if len(known) > 0 && made {
		help = fmt.Sprintf("Type the name of a %s, like %s.", what, known[0])
	}
	if len(known) > 0 || !made && (h.Kind != "KEPT" || len(list) > 0) {
		list = append(list, way{label: "type the name of another " + what, do: func(lead string) error {
			return t.about(f, h, lead+fmt.Sprintf("Which %s should it be?", what), help, use)
		}})
	}
	return t.settle(f, h, question, ask, list)
}

// inputsWidth is how many characters the inputs of a call take up, with their
// parentheses.
func inputsWidth(s string) int {
	open := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			i = skipQuoted(s, i) - 1
		case '(':
			open++
		case ')':
			open--
		}
		if open == 0 {
			if s[i] != ')' {
				return 0
			}
			return utf8.RuneCountInString(s[:i+1])
		}
	}
	return 0
}

// removable reports whether leaving the line out leaves out nothing else.
func removable(f *source, h *Hole) bool {
	return !f.alone(h.Start.Line) && (f.first(h.Start.Line) == 0 || f.titled(h.Start.Line)) && (whole(f, h) || h.Want != Instruction && h.Want != Choice && h.Start.Line == h.End.Line && sentencesOn(f.rows[h.Start.Line-1]) == 1)
}

// alone reports whether a row is the only one that can stand where it is, so that
// it cannot be left out.
func (f *source) alone(n int) bool {
	a := areaOf(f, f.over(n))
	return a.first != "" && a.more == "" && a.ask == nil && a.title == ""
}

// whole reports whether the hole is all there is on its rows.
func whole(f *source, h *Hole) bool {
	text := strings.TrimSpace(strings.Join(f.rows[h.Start.Line-1:h.End.Line], "\n"))
	if !marker().MatchString(h.Have) {
		text = marker().ReplaceAllString(text, "")
	}
	return strings.TrimRight(text, ".!?") == strings.TrimRight(h.Have, ".!?")
}

func (t *conversation) rewrite(f *source, h *Hole, rows []string, a string) error {
	e := t.edit(f)
	first, last := h.Start.Line, h.End.Line
	for len(rows) > 1 && rows[0] == "" { // There is one above the old row already.
		rows = rows[1:]
	}
	if under := f.first(first); len(rows) > 1 && strings.HasSuffix(rows[0], ":") && under > 0 && slices.EqualFunc(rows[1:], f.rows[under-1:min(len(f.rows), under+len(rows)-2)], func(a, b string) bool {
		return strings.TrimSpace(a) == strings.TrimSpace(b)
	}) {
		rows = rows[:1] // The answer says what is under it as well.
	}
	area, plain := areaOf(f, f.holder(first)), slices.Clone(rows)
	// An answer can also be a whole new line when only a part was asked for.
	if h.Want != Instruction && h.Want != Choice || whole(f, h) {
		if first == last && !whole(f, h) && sentencesOn(f.rows[first-1]) > 1 {
			return unreadable(fmt.Sprintf("%s has other steps on it too. To rewrite the whole line, type /change.", t.line(f.path, first)))
		}
		// It stays the same item of its list.
		mark := marker().FindString(strings.TrimSpace(f.rows[first-1]))
		if mark == "" && (area.more != "" || area.ask != nil) { // One row alone is no list.
			mark = marker().FindString(strings.TrimSpace(a))
		}
		if !marker().MatchString(rows[0]) && !strings.HasPrefix(rows[0], "#") && !isTitle(rows[0]) {
			rows[0] = mark + rows[0]
		}
		// It lines up with its block. If it did not before, its place is the next
		// question, because it can belong to the block or come after it.
		lead, was := f.lead(f.holder(first)), indentation(f.rows[first-1])
		next := f.next(last)
		level := was != "" && next > 0 && indentation(f.rows[next-1]) == was // Then the row above can be the one that is off.
		if t.stumbles(f, t.draft)[f.over(first)] || (level || f.between(first)) && t.answers().right(rows[0]) {
			lead, e.sure = was, true
		}
		e.sure = e.sure || isTitle(rows[0]) // What is under it is the next question.
		if e.replace(first, last, indent(lead, rows)); e.text() == f.old {
			return unreadable("That is what the line says already.")
		}
		return t.certain(area, e, a, plain)
	}
	if len(rows) > 1 || strings.HasSuffix(rows[0], ":") {
		return unreadable(fmt.Sprintf("There is only room for one short step there, because %s says other things too.", t.line(f.path, first)))
	}
	e.span(h.Start, h.End, strings.TrimSuffix(rows[0], "."))
	return t.certain(area, e, a, plain)
}

// sentence reads an answer that is a complete statement of its own.
func (r *answers) sentence(a string) ([]string, bool) {
	a = marker().ReplaceAllString(a, "")
	first, _, _ := strings.Cut(strings.ToLower(a), " ")
	if !strings.Contains(a, " ") || !slices.Contains(commandWords, first) {
		return nil, false
	}
	code, ok := r.quiet(strings.TrimRight(a, " .!"))
	if !ok {
		return nil, false
	}
	var added []string
	holes, broken := r.glance(code, nil, &added)
	return []string{finish(code)}, !broken && len(holes)+len(added) == 0
}

// names remembers what a text calls a name with backticks.
func (t *conversation) names(text string) {
	for i, s := range strings.Split(text, "`") {
		if i%2 == 1 && word(s) {
			t.sure[s] = true
		}
	}
}

// original looks at a file as the person left it, before anything is changed.
func (t *conversation) original(path, text string) {
	if !t.seen[path] {
		t.seen[path] = true
		t.names(text)
	}
}

// others lists the names that could go into a place on row n. What is missing there
// can hardly be a name that the row already mentions.
func (t *conversation) others(f *source, n int, at *Hole) []string {
	kinds, facts, sure, kind := fits[at.Kind], []fact(nil), false, t.kindAt(f, n, at)
	switch {
	case at.Kind == "NUMBER" || kind == "Integer" || kind == "Float":
		kinds = fits["TALLY"]
	case kind != "":
		kinds = []string{kind}
	case strings.HasPrefix(at.Have, "{"):
		kinds, sure = []string{"Dictionary"}, true
	case strings.HasPrefix(at.Have, "["):
		kinds, sure = []string{"List"}, true
	}
	if u := t.unit(at); u != nil && len(kinds) > 0 {
		facts = u.census().facts
	}
	there := strings.FieldsFunc(f.rows[n-1], func(r rune) bool { return !identPart(r) })
	for row := n; row > 0; row = f.over(row) {
		if areaOf(f, row).title == "Examples" {
			return nil // An example has only plain values.
		}
	}
	return slices.DeleteFunc(visible(f.layout(), n), func(name string) bool {
		kind := ""
		for _, x := range facts {
			if x.name == name && x.line < n {
				kind = x.kind
			}
		}
		return slices.Contains(there, name) || (sure || kind != "") && !slices.Contains(kinds, kind)
	})
}

// meaning defines a value that is used but never given.
func (t *conversation) meaning(f *source, h *Hole) error {
	at := &Hole{Want: Value, Ask: "What is " + marked(h.Have) + "?", before: h.Have + " is"}
	names := slices.DeleteFunc(visible(f.layout(), h.Start.Line), func(n string) bool { return n == h.Have })
	s := t.at(f, h.Start.Line)
	task := s.among("task", "given")
	label := "give " + marked(h.Have) + " a value"
	if task > 0 {
		label += ", or let the task take it"
	}
	value := way{label: label, do: func(lead string) error { return t.given(f, h, at, s, task, names, lead) }}
	_, _, _, err := t.check(t.defining(f, h, "0"), "0") // A condition of a task cannot see every line.
	if err == nil && t.value {
		return value.do("")
	}
	var list []way
	if e := t.strayed(f, h); e != nil {
		list = append(list, t.edits("move this line into the block above it", e))
	}
	if other := similar(h.Have, names); other != "" && !t.blank {
		list = append(list, t.mistaken(f, h, h.Have, other)...)
	}
	t.original(f.path, f.old)
	if e := t.unquoted(f, h); e != nil {
		list = append(list, t.edits("the text "+quote(h.Have), e))
	}
	if err == nil {
		list = append(list, value)
	} else if task > 0 {
		list = append(list, way{label: "let the task take " + marked(h.Have), do: func(string) error { return s.inputs(task, h.Have) }})
	}
	question := fmt.Sprintf("This uses %s, but nothing says what it is.", marked(h.Have))
	if ways := t.having(f, h); len(ways) > 0 {
		return t.settle(f, h, question, "Which one did you mean?", ways)
	}
	if err != nil && len(list) < 2 {
		return t.settle(f, h, question, "What should I do?", list)
	}
	if len(list) > 1 {
		return t.settle(f, h, question, "What did you mean?", list)
	}
	if t.blank {
		return value.do("")
	}
	return value.do(t.on(f, h.Start.Line, question+"\n"))
}

// having is for a name that is used like an enum. The enums that have the value
// after it can be the one that was meant.
func (t *conversation) having(f *source, h *Hole) (list []way) {
	row, u := []rune(f.rows[h.Start.Line-1]), t.unit(h)
	m := memberOf().FindStringSubmatch(string(row[min(len(row), h.End.Column-1):]))
	if m == nil || u == nil {
		return nil
	}
	enums := slices.DeleteFunc(slices.Sorted(maps.Keys(u.types)), func(name string) bool { return u.types[name].items == nil })
	with := slices.DeleteFunc(slices.Clone(enums), func(name string) bool {
		_, has := u.types[name].items[m[1]]
		return !has
	})
	if len(with) == 0 { // The value can be missing as well. Then it is one that nothing else uses.
		with = slices.DeleteFunc(enums, func(name string) bool {
			e, _ := t.renamed(f, h, h.Have, name)
			return e == nil
		})
	}
	for _, name := range with {
		e := t.edit(f)
		e.span(h.Start, h.End, name)
		list = append(list, t.edits(name, e))
		if e, n := t.renamed(f, h, h.Have, name); e != nil {
			list = append(list, t.edits(fmt.Sprintf("%s, and %s should say %s too", h.Have, t.line(f.path, n), h.Have), e))
		}
	}
	return list[:min(len(list), offered)]
}

var memberOf = pattern(`^\.([A-Za-z_][A-Za-z0-9_]*)`)

// lacking adds the value that an enum does not have yet.
func (t *conversation) lacking(f *source, h *Hole, enum string) []way {
	u := t.unit(h)
	if u == nil || u.types[enum] == nil || len(u.types[enum].items) == 0 || !word(h.Have) {
		return nil
	}
	head := u.types[enum].pos.Line
	last := f.end(head)
	mark := marker().FindString(strings.TrimSpace(f.rows[last-1]))
	e := t.edit(f)
	e.insert(last+1, []string{indentation(f.rows[last-1]) + mark + h.Have})
	return []way{t.edits(fmt.Sprintf("%s, and %s should have it too", h.Have, enum), e)}
}

// given asks for the value of a name. The others are the ones it could be the same as.
func (t *conversation) given(f *source, h, at *Hole, s *spot, task int, others []string, lead string) error {
	question := lead + at.Ask
	if t.value {
		question = "And what is " + marked(h.Have) + "?"
	}
	text := "Hello"
	if t.blank || t.spoken[h.Have] {
		text = h.Have
	}
	help := typing(others, "a number like 3", "text in quotes like "+quote(text), "a list like [1, 2]")
	if task > 0 {
		help += "\nType input if the task takes it."
	}
	return t.until(question, help, func(a string) error {
		if task > 0 && oneOf(a, []string{"input", "an input", "it's an input", "the input"}) {
			return s.inputs(task, h.Have)
		}
		r := t.answers()
		text := a
		for _, w := range []string{" is ", " = ", " equals ", " be "} {
			if n := len(h.Have) + len(w); len(a) > n && strings.EqualFold(a[:n], h.Have+w) {
				text = a[n:]
			}
		}
		code, err := r.value(text, at)
		if err != nil {
			return err
		}
		if code == "`"+h.Have+"`" {
			code = quote(h.Have) // "Seoul is Seoul" can only be text.
		} else if strings.HasPrefix(code, "`") && word(strings.Trim(code, "`")) {
			t.spoken[strings.Trim(code, "`")] = true
		}
		e := t.defining(f, h, code)
		e.quiet = !t.blank && code == strings.TrimSpace(a)
		use := func(string) error { return t.accept(e, a) }
		if phrase, text := strings.CutPrefix(code, "\""); text && strings.Contains(phrase, " ") && !ownQuotes().MatchString(a) {
			err = t.which(fmt.Sprintf("I can't tell what %s means.\nWhat did you mean?", code), []way{{label: "the text " + code, do: use}})
		} else {
			err = use("")
		}
		t.value = err == nil
		var bad unreadable
		if errors.As(err, &bad) {
			return t.instruction(f, h)
		}
		return err
	})
}

// defining gives a name its value above the outermost statement that uses it, so
// a loop does not start it over.
func (t *conversation) defining(f *source, h *Hole, code string) *edit {
	row := h.Start.Line
	for row > 1 && inside(f.rows[row-1]) {
		row--
	}
	e := t.edit(f)
	e.insert(row, []string{indentation(f.rows[row-1]) + "Let `" + h.Have + "` be " + code + "."})
	e.defines = h.Have
	return e
}

// strayed is for a row that uses a name of the block right above it. Then the
// row has probably fallen out of that block.
func (t *conversation) strayed(f *source, h *Hole) *edit {
	n := h.Start.Line
	to, ok := f.reach(n, h.Have)
	if !ok || t.blank {
		return nil
	}
	e, _ := t.move(f, n, f.end(n), to)
	return e
}

// mistaken is for a name that is nearly one that is there. Either of the two can
// be the misspelled one.
func (t *conversation) mistaken(f *source, h *Hole, name, other string) (list []way) {
	e := t.edit(f)
	row := f.rows[h.Start.Line-1]
	e.replace(h.Start.Line, h.End.Line, []string{strings.TrimSuffix(respell(row, name, other), "\r")})
	mark := func(s string) string { return s }
	if h.value {
		mark = marked
	}
	list = append(list, t.edits(mark(other), e))
	if e, n := t.renamed(f, h, name, other); e != nil {
		list = append(list, t.edits(fmt.Sprintf("%s, and %s should say %s too", mark(name), t.line(f.path, n), mark(name)), e))
	}
	return list
}

func mentioning(name string) *regexp.Regexp {
	return regexp.MustCompile(`(^|[^\pL\pN_])` + regexp.QuoteMeta(name) + `($|[^\pL\pN_])`)
}

// respell writes another name wherever a row mentions one. What a text says stays,
// except for the values in it.
func respell(row, old, name string) string {
	mention := mentioning(old)
	change := func(s string) string { return mention.ReplaceAllString(s, "${1}"+name+"${2}") }
	var b strings.Builder
	start := 0
	for _, at := range quotedText().FindAllStringIndex(row, -1) {
		b.WriteString(change(row[start:at[0]]))
		b.WriteString(valueIn().ReplaceAllStringFunc(row[at[0]:at[1]], change))
		start = at[1]
	}
	b.WriteString(change(row[start:]))
	return b.String()
}

var valueIn = pattern(`\$\{[^}]*\}`)

// renamed is for a name that is right where it is used. Then the mistake can be
// in the one line that gives it, if nothing else uses what that line says.
func (t *conversation) renamed(f *source, h *Hole, name, other string) (e *edit, line int) {
	if other == "" {
		return nil, 0
	}
	for i, row := range f.rows {
		if respell(row, other, name) == row {
			continue
		}
		if line > 0 {
			return nil, 0
		}
		line = i + 1
	}
	if line == 0 || line == h.Start.Line {
		return nil, 0
	}
	e = t.edit(f)
	e.replace(line, line, []string{strings.TrimSuffix(respell(f.rows[line-1], other, name), "\r")})
	return e, line
}

func inside(row string) bool {
	s := strings.TrimSpace(row)
	return s == "" || indentation(row) != "" || (line{tokens: tokenizeQuietly(s)}).continues()
}
func tokenizeQuietly(s string) (tokens []token) {
	defer func() {
		if caught(recover()) != nil {
			tokens = nil
		}
	}()
	return tokenize(line{text: s})
}

func (t *conversation) at(f *source, header int) *spot {
	r, end := t.answers(), f.end(header)
	r.names = visible(append(slices.Clone(f.layout()[:end]), f.lead(header)+"."), end+1)
	r.texts = texts(f.rows[:end])
	return &spot{t: t, r: r, f: f, header: header}
}

// next asks what to add. The person decides when a block or the program ends.
func (t *conversation) next() (done bool, err error) {
	path, header := t.path, 0
	if n := len(t.blocks); n > 0 {
		path, header = t.blocks[n-1].path, t.blocks[n-1].row
	}
	f, err := open(path)
	if err != nil {
		return false, err
	}
	return t.at(f, header).under(false)
}

func (t *conversation) edit(f *source) *edit {
	return &edit{source: source{path: f.path, old: f.old, mark: f.mark, rows: slices.Clone(f.rows)}, blocks: slices.Clone(t.blocks)}
}

// write saves a file, unless somebody else has changed it since it was read.
// An editor can be open next to the conversation, and that work must not be lost.
func (t *conversation) write(path, old, text string) error {
	t.original(path, old)
	data, err := os.ReadFile(path)
	if err == nil && string(data) != old {
		t.blocks = nil
		t.who.Say("The file was changed somewhere else, so I read it again.")
		return errAgain
	}
	if err == nil {
		err = save(path, text)
	}
	if err != nil {
		t.who.Say(fmt.Sprintf("I can't save %s, so I have to stop here. (%v)", relative(t.path, path), cause(err)))
		return ErrStuck
	}
	return nil
}

// check reads the new text of an edit, and tells why it does not fit where it was put.
func (t *conversation) check(e *edit, a string) (d *Draft, text, rel string, err error) {
	for i, b := range e.blocks {
		if b.path == e.path && b.row >= e.at {
			e.blocks[i].row += e.size
		} else if b.path == e.path && b.row >= e.from && e.to < e.from { // Its header is gone, and all that was in it.
			e.blocks = e.blocks[:i]
			break
		}
	}
	text = e.text()
	if d, err = Read(t.path, &Options{files: map[string]string{e.path: text}}); err != nil {
		return
	}
	rel, _ = filepath.Rel(filepath.Dir(t.path), e.path)
	rel = filepath.ToSlash(rel)
	for _, h := range d.Holes {
		if h.value && e.defines != "" && h.Have == e.defines {
			return nil, "", "", unreadable(fmt.Sprintf("%s can't use a value from there.", t.line(rel, h.Start.Line)))
		}
		if h.Start.File != rel {
			continue
		}
		if h.Want == Meaning && h.Kind != "" && e.right > 0 && e.touches(h) && (h.Kind != "TASK" || t.blank || similar(h.Have, t.answers().made.of("task")) == "") {
			return nil, "", "", isNot(a, h)
		}
		if h.naming {
			continue
		}
		if e.defines != "" { // The shape was fine until the value was put there.
			return nil, "", "", unreadable(fmt.Sprintf("I can't give %s a value there.", marked(e.defines)))
		}
		if e.touches(h) && !h.below() && h.Have != "" && !e.sure {
			return nil, "", "", unreadable(fmt.Sprintf("I can't make \"%s\" fit on %s.", a, t.line(e.path, h.Start.Line)))
		}
		if n := h.Start.Line; h.Want == Body && !e.sure {
			if n = e.unread(h); n > 0 && n >= e.from && n <= e.to { // It is still no row of that block.
				return nil, "", "", unreadable(fmt.Sprintf("I can't make \"%s\" fit on %s.", a, t.line(e.path, n)))
			}
		}
		if !e.sure && h.Err.rule == apart && t.strands(e, h) {
			return nil, "", "", unreadable(fmt.Sprintf("I can't make \"%s\" fit on %s.", a, t.line(e.path, e.from)))
		}
		if !e.sure && t.strands(e, h) {
			return nil, "", "", unreadable(fmt.Sprintf("I can't put \"%s\" there, because the lines under it belong to what is there now.", a))
		}
	}
	if t.unsettled(e, d, rel) {
		return nil, "", "", unreadable(fmt.Sprintf("I can't make \"%s\" fit there.", a))
	}
	return d, text, rel, nil
}

// strands reports whether the hole is about rows that an edit has cut off from
// what they were under, or about an example that has lost its output.
func (t *conversation) strands(e *edit, h *Hole) bool {
	alone := h.Err.rule == apart && h.Start.Line < e.from || h.Err.rule == tooDeep && h.Start.Line == e.next(e.to) &&
		depth(e.rows[h.Start.Line-1]) > depth(e.rows[e.to-1])
	return alone && !slices.ContainsFunc(t.draft.Holes, func(old *Hole) bool { return old.Err.rule == h.Err.rule })
}

// accept saves an edit if the new text can be read where it was put.
func (t *conversation) accept(e *edit, a string) error {
	d, text, rel, err := t.check(e, a)
	if err != nil {
		return err
	}
	if err := t.write(e.path, e.old, text); err != nil {
		return err
	}
	t.history = append(t.history, moment{path: e.path, before: e.old, after: text, blocks: t.blocks})
	t.blocks, t.misses = e.blocks, 0
	if opened := (block{e.path, e.opens}); e.opens > 0 && !slices.Contains(t.blocks, opened) {
		t.blocks = append(slices.Clone(t.blocks), opened)
	}
	t.echo(e, a, d, rel)
	return nil
}

// unsettled reports whether an edit adds something under a header that still counts
// as empty after it. Otherwise the same question would come up forever.
func (t *conversation) unsettled(e *edit, d *Draft, rel string) bool {
	h := t.hole
	if h == nil || h.Err == nil || h.Start.File != rel || h.Want != Body && h.Err.rule != noHandler || !e.added || e.from <= h.Start.Line || e.opens > 0 {
		return false
	}
	return slices.ContainsFunc(d.Holes, func(o *Hole) bool {
		return o.Start.File == rel && o.Start.Line == h.Start.Line && o.Want == h.Want && o.Err.Message == h.Err.Message
	})
}

// echo shows the lines as they were understood, once nothing in them is missing.
func (t *conversation) echo(e *edit, a string, d *Draft, rel string) {
	if e.quiet {
		return
	}
	var shown []string
	first, last := 0, 0
	for n := e.from; n <= e.to; n++ {
		if s := strings.TrimSpace(e.rows[n-1]); s == "" || strings.HasPrefix(s, "#") && (e.added || s == strings.TrimSpace(a)) || strings.HasPrefix(s, "<!--") && strings.HasSuffix(s, "-->") {
			continue
		}
		if slices.ContainsFunc(d.Holes, func(h *Hole) bool {
			return h.Start.File == rel && h.Start.Line == n && h.Want != Body && !h.value && h.Err.rule != noTime && !h.loads()
		}) {
			continue
		}
		shown = append(shown, "    "+strings.TrimRight(e.rows[n-1], "\r"))
		if last = n; first == 0 {
			first = n
		}
	}
	if len(shown) > 0 {
		place, says := t.line(e.path, first), "says"
		if last > first {
			place, says = strings.Replace(place, fmt.Sprintf("Line#%d", first), fmt.Sprintf("Line#%d to Line#%d", first, last), 1), "say"
		}
		start := place + " now " + says + ":"
		if t.blank {
			start = "I wrote:"
		} else if e.added {
			start = "I added " + place + ":"
		}
		t.who.Say(start + "\n" + strings.Join(shown, "\n"))
		if first == last {
			t.told = t.lead(&e.source, first)
		}
	}
}

// rescue helps a Try that nothing goes on with.
func (t *conversation) rescue(f *source, h *Hole) error {
	n := h.Start.Line
	at, end, least := depth(f.rows[n-1]), n, 0
	for i := n + 1; i <= len(f.rows); i++ {
		s := strings.TrimSpace(f.rows[i-1])
		if s == "" {
			continue
		}
		if d := depth(f.rows[i-1]); d > at {
			if end == n {
				least = d
			} else if d < least {
				break // It does not line up with what is tried.
			}
			end = i
			continue
		}
		break
	}
	question := t.lead(f, n) + "This tries something, but nothing says what to do if it fails.\nWhat should I do then?"
	return t.until(question, aStep, func(a string) error {
		rows, err := t.answers().statement(a)
		if err != nil {
			return err
		}
		if continues(rows[0]) != "try" {
			rows = append([]string{"If an error occurs:"}, indent(newTidying(f).unit, rows)...)
		}
		e := t.edit(f)
		e.insert(end+1, indent(indentation(f.rows[n-1]), rows))
		return t.certain(program, e, a, rows)
	})
}

// ambiguous asks about a step that says two things word for word, like a date
// that is a calculation as well.
func (t *conversation) ambiguous(f *source, h *Hole) (done bool, err error) {
	n := h.Start.Line
	if h.Want != Instruction || h.naming || h.Other != nil || n != h.End.Line || !whole(f, h) || !areaOf(f, f.over(n)).steps() {
		return false, nil
	}
	lead := indentation(f.rows[n-1])
	s := strings.TrimSpace(f.rows[n-1])
	mark := marker().FindString(s)
	r := fileReader(f.rows, n, visible(f.layout(), n), t.made(), newTidying(f).unit)
	list, err := r.exactly(s[len(mark):])
	if err != nil || len(list) < 2 {
		return false, nil
	}
	var ways []way
	for _, rows := range list {
		rows = indent(lead, rows)
		rows[0] = lead + mark + rows[0][len(lead):]
		e := t.edit(f)
		e.replace(n, n, rows)
		e.quiet = true // It has just been shown.
		if _, _, _, err := t.check(e, ""); err == nil {
			ways = append(ways, t.edits(shown(rows), e))
		}
	}
	if len(ways) < 2 {
		return false, nil
	}
	return true, t.settle(f, h, "This could mean more than one thing.", "Which one did you mean?", ways)
}

// unread reports whether the hole is about words that cannot be read.
func (h *Hole) unread() bool {
	return !h.naming && h.Want != Body && h.Want != Meaning && h.Have != ""
}
