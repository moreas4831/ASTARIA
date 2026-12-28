package compiler

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// An explorer talks to ASTARIA and tries everything that can be typed at a
// question: every number, every example, every command and nonsense. After each
// try it goes back. Whatever is typed, these rules have to hold:
//
//  1. Nothing crashes or hangs.
//  2. What a question offers can be typed.
//  3. /back restores the file and leads to the same question.
//  4. Only the row of the question changes, or it says which other one does.
//  5. Nonsense is never turned into something else. In the end it leads to the way out.
//  6. No question comes back forever, and simple answers lead to a program.
//
// It also looks for questions that read badly, as far as a program can tell.
type explorer struct {
	found   *findings
	random  *rand.Rand
	path    string
	src     string
	files   map[string]string // the other files of the program
	words   []string          // what somebody could type
	trail   []been            // the questions on the way
	last    string            // the last question
	given   []string          // the answers that lead to where it is now
	asks    chan string
	replies chan string
	ended   chan error
	said    strings.Builder // since the last answer
	talk    strings.Builder
	live    bool
	patient bool
}

// findings are shared by all explorers. A kind of question is tried a few times.
type findings struct {
	sync.Mutex
	kinds map[string]int
	rules map[string]int
	list  []string
	taken []string // what nonsense was turned into
	shown []string // one question of every kind, to be read by a person
	tries int
}

func (f *findings) add(rule, kind, text string) {
	f.Lock()
	defer f.Unlock()
	key := rule + "\n" + kind
	if f.rules[key]++; f.rules[key] == 1 {
		f.list = append(f.list, "#### "+rule+"\n"+text)
	}
}

func (x *explorer) Say(s string) { x.said.WriteString(s + "\n") }
func (x *explorer) Ask(q string) (string, bool) {
	x.asks <- q
	a, ok := <-x.replies
	return a, ok
}

var errHangs = errors.New("it hangs")

// start begins the conversation anew and says again what was said before.
func (x *explorer) start(patient bool) (q string, err error) {
	x.stop()
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(x.path), "*"))
	for _, path := range old {
		os.Remove(path)
	}
	for name, text := range x.files {
		os.WriteFile(filepath.Join(filepath.Dir(x.path), name), []byte(text), 0o600)
	}
	if err := os.WriteFile(x.path, []byte(x.src), 0o600); err != nil {
		return "", err
	}
	x.asks, x.replies, x.ended = make(chan string), make(chan string), make(chan error, 1)
	x.said.Reset()
	x.talk.Reset()
	x.live, x.patient = true, patient
	ended := x.ended
	go func() {
		defer func() {
			if e := recover(); e != nil {
				ended <- fmt.Errorf("crash: %v\n%s", e, debug.Stack())
			}
		}()
		_, err := Compile(x.path, &Options{Ask: x, patient: patient})
		ended <- err
	}()
	q, over, err := x.wait()
	for _, a := range x.given {
		if over {
			return "", err
		}
		q, over, err = x.say(a)
	}
	if over {
		return "", err
	}
	return q, nil
}

func (x *explorer) stop() {
	if x.live {
		close(x.replies)
		<-x.ended
		x.live = false
	}
}

func (x *explorer) wait() (q string, over bool, err error) {
	select {
	case q = <-x.asks:
		x.talk.WriteString(x.said.String() + q + "\n")
		x.last = q
		return q, false, nil
	case err = <-x.ended:
		x.live = false
		x.talk.WriteString(x.said.String())
		fmt.Fprintf(&x.talk, "[end: %v]\n", err)
		return "", true, err
	case <-time.After(20 * time.Second):
		x.live = false
		return "", true, errHangs
	}
}

func (x *explorer) say(a string) (q string, over bool, err error) {
	x.said.Reset()
	x.talk.WriteString("> " + a + "\n")
	x.replies <- a
	return x.wait()
}

// file is the text of the main file and, after it, of the others.
func (x *explorer) file() string {
	data, _ := os.ReadFile(x.path)
	text := string(data)
	for _, name := range slices.Sorted(maps.Keys(x.files)) {
		if other, _ := os.ReadFile(filepath.Join(filepath.Dir(x.path), name)); string(other) != x.files[name] {
			text += "\n==== " + name + "\n" + string(other)
		}
	}
	return text
}

func (x *explorer) report(rule, q, press string) {
	x.found.add(rule, kindOfQuestion(q), fmt.Sprintf("pressed %q\n at %q\n-- before\n%s\n-- talk\n%s\n-- after\n%s", press, q, x.src, x.talk.String(), x.file()))
}

var (
	shownRow   = regexp.MustCompile(`(?m)^Line#\d+(?: of \S+)?  .*$`)
	differs    = regexp.MustCompile("`[^`]*`|\"[^\"]*\"|\\d+")
	nextSample = regexp.MustCompile(`, (?:text in quotes|a list|a range|a dictionary|or |a variable)`)
)

// tail is the part of a question that comes back when an answer does not help.
func tail(q string) string {
	lines := strings.Split(strings.TrimSpace(q), "\n")
	i := len(lines) - 1
	for i > 0 && strings.HasPrefix(lines[i], "Type ") {
		i--
	}
	return strings.Join(lines[i+1:], "\n")
}

// kindOfQuestion leaves out what is different in every program.
func kindOfQuestion(q string) string {
	var rows []string
	for _, row := range strings.Split(shownRow.ReplaceAllString(q, "Line"), "\n") {
		if m := menuRow.FindStringSubmatch(row); m != nil {
			row = "  " + strings.Join(strings.Fields(m[2])[:1], " ")
		} else if strings.HasPrefix(row, "    ") {
			continue
		}
		rows = append(rows, differs.ReplaceAllString(row, "~"))
	}
	return strings.Join(rows, "\n")
}

// samples lists everything that a question gives as an example.
func samplesIn(q string) (list []string) {
	for _, row := range strings.Split(tail(q), "\n") {
		if strings.HasPrefix(row, "Type skip") || strings.HasPrefix(row, "Type done") {
			continue
		}
		if m := regexp.MustCompile(`like: (.+)$`).FindStringSubmatch(row); m != nil {
			list = append(list, m[1])
			continue
		}
		for _, part := range strings.Split(row, "like ")[1:] {
			if at := nextSample.FindStringIndex(part); at != nil {
				part = part[:at[0]]
			}
			list = append(list, strings.Split(strings.TrimSuffix(strings.TrimSpace(part), "."), " or ")...)
		}
	}
	return list
}

func (x *explorer) presses(q string) (offered, others []string) {
	for _, m := range menuRow.FindAllStringSubmatch(q, -1) {
		offered = append(offered, m[1])
	}
	offered = append(offered, samplesIn(q)...)
	if strings.Contains(q, "Type skip to leave") {
		offered = append(offered, "skip")
	}
	if strings.Contains(q, "Type done when") || strings.Contains(q, "or done when") {
		offered = append(offered, "done")
	}
	others = []string{"/change", "skip", "done", "zz qq ~~", "", "?", "3", "\"", "x", "if x is", "- a: 1", "{\"a\": 1}"}
	for range 3 {
		if w := x.words[x.random.IntN(len(x.words))]; !strings.HasPrefix(w, "/") {
			others = append(others, w)
		}
	}
	return offered, slices.DeleteFunc(others, func(s string) bool { return slices.Contains(offered, s) })
}

// sameAsk reports whether two texts put the same question. The row it is about is
// only shown when it was not just shown.
func sameAsk(q, next string) bool {
	a, b := onLine.FindStringSubmatch(q), onLine.FindStringSubmatch(next)
	q, next = strings.ReplaceAll(q, "And what is", "What is"), strings.ReplaceAll(next, "And what is", "What is")
	was, is := asking.FindAllString(q, -1), asking.FindAllString(next, -1)
	if m := strings.Index(q, "Should I move it"); m >= 0 && strings.Contains(next, "Should I move it") {
		return strings.HasSuffix(next, q[m:]) // Where it goes is only shown.
	}
	return tail(q) == tail(next) && (a == nil || b == nil || a[0] == b[0]) &&
		(len(is) == 0 || len(was) == 0 || is[len(is)-1] == was[len(was)-1]) &&
		(len(is) == 0 || strings.Join(menuRow.FindAllString(q, -1), "") == strings.Join(menuRow.FindAllString(next, -1), ""))
}

// been is where the conversation has been. A menu and what is typed after a
// choice from it are one step for /back.
type been struct{ file, question string }

func (x *explorer) returned(before, q string) bool {
	about := func(q string) string { // What the question is about, however many ways there are to go on.
		return strings.Join(aboutName.FindStringSubmatch(q), "")
	}
	if x.file() == before && about(q) != "" && strings.HasSuffix(about(q), "`") && lastTicked(about(q)) == lastTicked(about(x.last)) {
		return true
	}
	return x.file() == before && slices.ContainsFunc(append(x.trail, been{before, q}), func(p been) bool { return p.file == before && sameAsk(p.question, x.last) })
}

var aboutName = regexp.MustCompile("(?m)^(?:This uses|(?:And w|W)hat is) `[^`]*`")

func lastTicked(s string) string { return s[strings.Index(s, "`")+1:] }

var asking = regexp.MustCompile(`(?m)^.*\?$`)

// refused reports whether an answer only led to the same question.
func refused(q, press, next string, changed bool) bool {
	q, next = strings.ReplaceAll(q, "And what is", "What is"), strings.ReplaceAll(next, "And what is", "What is")
	if press == "done" && onLine.MatchString(next) && !onLine.MatchString(q) { // It goes on with the block around it.
		return false
	}
	was, is := asking.FindAllString(q, -1), asking.FindAllString(next, -1)
	if len(is) > 0 && (len(was) == 0 || is[len(is)-1] != was[len(was)-1]) {
		return false // It asks something else.
	}
	return !changed && sameAsk(q, next)
}

// changes lists the rows that are not the ones the question or the answer was about.
// Those that are never shown come with a mark.
func (x *explorer) changes(q, next, press, before, after string) (list []string) {
	for _, p := range x.trail[max(0, len(x.trail)-3):] {
		q += "\n" + p.question
	}
	seen := q + "\n" + x.said.String() + "\n" + next
	pending := map[string]bool{} // Rows that still miss something are shown when they are complete.
	if d, err := Read(x.path, nil); err == nil {
		rows := strings.Split(after, "\n")
		for _, h := range d.Holes {
			if n := h.Start.Line; n > 0 && n <= len(rows) {
				pending[strings.TrimSpace(rows[n-1])] = true
			}
		}
	}
	label := ""
	for _, m := range menuRow.FindAllStringSubmatch(q, -1) {
		if m[1] == press {
			label = m[2]
		}
	}
	// A new line is also a choice there, and it can take the place of an unfinished one.
	whole := strings.Contains(press, " ") && (strings.Contains(q, "again\nType") || x.src == "") || (label != "" || strings.Contains(press, " ")) && strings.Contains(x.said.String(), "now says") ||
		strings.Contains(q, "should it be?") // It is a part of the row that was there.
	if press == "/back" || label == "write it again" {
		return nil // It is checked elsewhere that this leads back.
	}
	rows := differences(before, after)
	// grown is the row that a row with something missing has become.
	grown := func(text string) bool {
		return slices.ContainsFunc(rows, func(row string) bool {
			parts := wordOf.FindAllString(row[strings.Index(row, " ")+1:], -1)
			if row[0] != '+' || !strings.Contains(seen, row[3:]) && !strings.Contains(row, press) {
				return false
			}
			for _, w := range wordOf.FindAllString(text, -1) {
				i := slices.Index(parts, w)
				if i < 0 && w != "in" {
					return false
				}
				parts = parts[i+1:]
			}
			return true
		})
	}
	became := func(row string) bool { // the answer took its place
		was, is := strings.Split(before, "\n"), strings.Split(after, "\n")
		for i := range min(len(was), len(is)) {
			if strings.TrimSpace(was[i]) == row && strings.TrimSpace(is[i]) == press {
				return true
			}
		}
		return false
	}
	for _, row := range rows {
		text := row[strings.Index(row, " ")+1:]
		switch {
		case row[0] == '-' && became(text) && strings.Contains(next, press): // The whole row again, and it is shown.
		case row[0] == '-' && (grown(text) || whole), strings.Contains(label, "Line#"):
		case row[0] == '-' && press == "done" && areaCalled(text).title != "": // Nothing came under it.
		case row[0] == '+' && areaCalled(press).title+areaCalled("# "+press).title != "" && areaCalled(text).title != "":
		case row[0] == '+' && (strings.HasPrefix(press, "#") && areaCalled(text).title != "" || text == "# Instructions"): // Steps need it there.
		case strings.Contains(x.said.String(), "added the") && (areaCalled(text).title != "" || strings.HasPrefix(text, "- ")):
		case label != "" && row[0] == '-' && slices.ContainsFunc(rows, func(r string) bool { return r[0] == '+' && strings.Contains(r, label) }):
		case strings.Contains(q, text), pending[text], strings.Contains(seen, text):
		case len(press) > 0 && strings.Contains(same(text), same(press)): // It is what was typed.
		case slices.ContainsFunc(strings.Split(press, "\n"), func(p string) bool { return same(p) == same(text) }):
		default:
			list = append(list, row)
		}
	}
	return list
}

func differences(before, after string) (list []string) {
	count := map[string]int{}
	for _, row := range strings.Split(before, "\n") {
		count[strings.TrimSpace(row)]--
	}
	for _, row := range strings.Split(after, "\n") {
		count[strings.TrimSpace(row)]++
	}
	for row, n := range count {
		if row != "" && n != 0 {
			list = append(list, fmt.Sprintf("%+d %s", n, row))
		}
	}
	slices.Sort(list)
	return list
}

// look tries everything at one question. It returns false when the way there is lost.
func (x *explorer) look(q string) bool {
	offered, others := x.presses(q)
	before := x.file()
	for i, press := range slices.Concat(offered, others) {
		x.found.Lock()
		x.found.tries++
		x.found.Unlock()
		next, over, err := x.say(press)
		after := x.file()
		switch {
		case err == errHangs:
			x.report("it hangs", q, press)
			return false
		case over && err != nil && strings.HasPrefix(err.Error(), "crash"):
			x.report("it crashes", q+err.Error()[:min(80, len(err.Error()))], press)
		case !over && i < len(offered) && !strings.Contains(x.talk.String(), "leave it where it is") && refused(q, press, next, after != before):
			x.report("it does not take what it offers", q, press)
		}
		if lost := x.changes(q, next, press, before, after); len(lost) > 0 && !strings.Contains(x.said.String(), "more like these") {
			leaves := press == "skip" || chosen(q, press, "let the task take") || chosen(q, press, "remove") || press == "done" && strings.Contains(q, "leave out")
			lost = slices.DeleteFunc(lost, func(s string) bool {
				return s[0] == '+' && same(s[strings.Index(s, " "):]) == same(strings.Trim(press, ": "))
			})
			if len(lost) > 0 && !leaves || slices.ContainsFunc(lost, func(s string) bool { return s[0] == '+' }) {
				x.report("another row changes without a word", q, press+"\"  "+strings.Join(lost, " / "))
			}
		}
		if over {
			if again, err := x.start(true); err != nil || !sameAsk(q, again) {
				x.report("the same answers lead to another question", q, press)
				return false
			}
			continue
		}
		if press == "?" || press == "" || refused(q, press, next, after != before) || after == before && x.said.Len() > 0 && x.returned(before, q) { // Or it was taken back.
			x.found.keep("(refused) " + strings.TrimSpace(strings.TrimSuffix(next, tail(q))) + "\n> " + press)
			continue
		}
		if i < len(offered) && len(press) > 1 && press != "skip" && press != "done" && sameLine(q, next) && strings.Count(next, press) > strings.Count(q, press) && !strings.Contains(q, "name of a task") && !strings.Contains(next, "nothing says what it is") && cell(q) == cell(next) && !strings.Contains(next, "This tries something") && !strings.Contains(next, "What type should") && !strings.Contains(next, "line up with") {
			x.report("an example of the question leads to trouble", q, press)
		}
		// A new line of another kind can leave the ones under it without a place, and it asks about them then.
		if broken := x.breaks(before, after); i < len(offered) && len(broken) > 0 && press != "skip" && !strings.Contains(next, ", but it takes ") && !chosen(q, press, "remove") && !chosen(q, press, "move ") && !strings.Contains(x.talk.String(), "leave it where it is") {
			x.report("a line that was fine cannot be read any more", q, press+"\"  "+broken[0])
		}
		if chosen(q, press, "write it again") {
			if again, err := x.start(true); err != nil || !sameAsk(q, again) { // It has gone back already.
				return false
			}
			continue
		}
		again, over, err := x.say("/back")
		if over || !x.returned(before, q) && !strings.Contains(q, "next line of the text") {
			x.report("/back does not lead back", q, press)
		}
		if over || x.file() != before || !sameAsk(q, again) {
			if again, err = x.start(true); err != nil || !sameAsk(q, again) {
				return false
			}
		}
	}
	return true
}

// breaks finds rows that could be read before an answer and cannot be read after it.
func (x *explorer) breaks(before, after string) (rows []string) {
	unread := func(text string) (list []string) {
		d, err := Read(x.path, &Options{files: map[string]string{x.path: text}})
		if err != nil {
			return nil
		}
		for _, h := range d.Holes {
			// A Try still needs its handler, and a new input needs a value in every example.
			if row := strings.Split(text, "\n"); !h.naming && h.Want == Instruction && h.Err.rule != noHandler && h.Start.File == filepath.Base(x.path) && h.Start.Line <= len(row) {
				list = append(list, same(row[h.Start.Line-1]))
			}
		}
		return list
	}
	if before == after {
		return nil
	}
	old := unread(before)
	for _, row := range unread(after) {
		if !slices.Contains(old, row) && !strings.HasPrefix(row, "|") && strings.Contains(same(before), row) {
			rows = append(rows, row)
		}
	}
	return rows
}

// cell is the part of a row that a question is about, if it names one.
func cell(q string) string {
	_, rest, _ := strings.Cut(q, "I'm not sure what ")
	part, _, _ := strings.Cut(rest, " means")
	return part
}

// nonsense checks the way out.
func (x *explorer) nonsense(q string) {
	if _, err := x.start(false); err != nil {
		return
	}
	before := x.file()
	for range patience + 1 {
		next, over, err := x.say("zz qq ~~")
		if over {
			if errors.Is(err, ErrStuck) && x.file() != before {
				x.report("the way out changes something", q, "nonsense")
			}
			return
		}
		if !refused(q, "", next, x.file() != before) {
			return // It can be a text here.
		}
	}
	if !strings.Contains(q, "the next line of the") {
		x.report("nonsense does not lead to the way out", q, "nonsense")
	}
}

var nonsense = []string{"zz qq ~~", "asdf", "blah blah blah", "@@@", "((", "ㅁㄴㅇㄹ", "maybe later", "5 5 5", "print print", "make it nice", "the thing over there", "print the good ones", "x y", "???!", "a and", "if", "not", "12abc", "/nope"}

var wordOf = regexp.MustCompile(`[\pL\pN_]+`)

// invented lists the words of the changed rows that neither the person nor the file said.
func invented(q, press, before, after, said string) (list []string) {
	known := map[string]bool{}
	for _, w := range wordOf.FindAllString(strings.ToLower(q+" "+press+" "+before+" "+said), -1) {
		known[w] = true
	}
	for _, row := range differences(before, after) {
		for _, w := range wordOf.FindAllString(strings.ReplaceAll(strings.ToLower(row[strings.Index(row, " ")+1:]), "_", " "), -1) {
			if row[0] == '+' && !known[w] && !slices.Contains(grammarWords, w) {
				list = append(list, w)
			}
		}
	}
	return list
}

var grammarWords = strings.Fields("field type let be set to for each in print if is input inputs output return task append while otherwise the a an of result error occurs skills instructions than greater")

// babble says things that mean nothing. They can become a text or a name where one
// is asked for, but only as they are.
func (x *explorer) babble(q string) bool {
	before := x.file()
	for _, press := range nonsense {
		next, over, err := x.say(press)
		after := x.file()
		if over && err != nil && strings.HasPrefix(err.Error(), "crash") {
			x.report("it crashes", q+err.Error()[:min(80, len(err.Error()))], press)
			return false
		}
		if after != before {
			if words := invented(q, press, before, after, strings.Join(x.given, " ")); len(words) > 0 {
				x.report("nonsense becomes something else", q, press+"\"  "+strings.Join(words, " "))
			}
			x.found.Lock()
			for _, row := range differences(before, after) {
				if row[0] == '+' {
					x.found.taken = append(x.found.taken, fmt.Sprintf("%s\t%s\t%s", strings.Join(asking.FindAllString(q, -1), " "), press, row[strings.Index(row, " ")+1:]))
				}
			}
			x.found.Unlock()
		}
		if !over && refused(q, press, next, after != before) {
			continue
		}
		if !over {
			next, over, _ = x.say("/back")
		}
		if over || x.file() != before || !sameAsk(q, next) {
			if next, err = x.start(true); err != nil || !sameAsk(q, next) {
				return false
			}
		}
	}
	return true
}

func chosen(q, press, label string) bool {
	return slices.ContainsFunc(menuRow.FindAllStringSubmatch(q, -1), func(m []string) bool { return m[1] == press && strings.HasPrefix(m[2], label) })
}

func sameLine(q, next string) bool {
	a, b := onLine.FindStringSubmatch(q), onLine.FindStringSubmatch(next)
	return a != nil && b != nil && a[1] == b[1]
}

var badly = regexp.MustCompile("[^`]``[^`]|\"\" (?:means|as)|\\ba [AEIOU]|\\ban [BCDFGHJKLMNPQRSTVWXYZ]|%!|  \\S.*  \\S| ,|\\.\\.$|\\?\\?|<nil>")

// reads looks for what is wrong with the words of a question itself.
func (x *explorer) reads(q string) {
	words := shownRow.ReplaceAllString(q, "")
	seen := map[string]bool{}
	for _, row := range strings.Split(words, "\n") {
		if strings.HasPrefix(row, "  ") || row == "" || strings.HasPrefix(row, "Type ``` ") {
			continue
		}
		if m := badly.FindString(quotes.ReplaceAllStringFunc(row, func(s string) string { return s[:1] + "x" + s[len(s)-1:] })); m != "" {
			x.report("a question reads badly: "+m, q, "")
		}
		if seen[row] {
			x.report("a question says the same twice", q, "")
		}
		seen[row] = true
	}
	switch help := tail(q); {
	case help == "":
		x.report("a question does not say what to type", q, "")
	case strings.HasPrefix(help, "Type the whole line.") && !onLine.MatchString(q):
		x.report("a question has no example", q, "")
	}
	if n := strings.Count(q, "\n"); n > 16 && !strings.HasPrefix(q, "Which line") {
		x.report("a question is very long", q, "")
	}
	x.found.keep(q)
}

// keep collects one text of every kind, to be read by a person.
func (f *findings) keep(text string) {
	f.Lock()
	defer f.Unlock()
	kind := "shown " + kindOfQuestion(text)
	if strings.HasPrefix(text, "(refused)") {
		kind, _, _ = strings.Cut(kind, "\n> ")
	}
	if f.kinds[kind]++; f.kinds[kind] == 1 {
		f.shown = append(f.shown, text)
	}
}

// finish gives the simplest answers until the program is complete.
func (x *explorer) finish(q string) {
	p := &presser{editor: &editor{}}
	first, again := q, false
	for range 60 {
		p.n++
		a, before := p.simple(q), x.file()
		if again {
			a = "/back"
		}
		next, over, err := x.say(a)
		again = !over && !again && refused(q, a, next, before != x.file())
		if over {
			if err != nil {
				x.report("simple answers do not lead to a program: "+strings.SplitN(err.Error(), "\n", 2)[0], q, "")
			} else if _, err := Compile(x.path, nil); err != nil && !strings.Contains(x.talk.String(), "The prompt stops with an error when it gets there") {
				x.report("the finished program cannot be read", q, "")
			}
			return
		}
		q = next
	}
	x.report("simple answers never end", first+q, "")
}

func (x *explorer) walk(steps, often int) {
	x.given = nil
	q, err := x.start(true)
	defer x.stop()
	if err != nil || q == "" {
		if err != nil && strings.HasPrefix(err.Error(), "crash") {
			x.report("it crashes", err.Error()[:min(80, len(err.Error()))], "")
		}
		return
	}
	x.trail = nil
	for range steps {
		x.trail = append(x.trail, been{x.file(), q})
		kind := kindOfQuestion(q)
		x.found.Lock()
		x.found.kinds[kind]++
		fresh := x.found.kinds[kind] <= often
		x.found.Unlock()
		if fresh {
			x.reads(q)
			if !x.look(q) || !x.babble(q) {
				return
			}
			x.nonsense(q)
			if q, err = x.start(true); err != nil {
				return
			}
		}
		offered, others := x.presses(q)
		list := offered
		if len(offered) == 0 || x.random.IntN(3) == 0 {
			list = others
		}
		if x.src == "" && x.random.IntN(3) > 0 && !menuRow.MatchString(q) {
			list = x.words
		}
		a := list[x.random.IntN(len(list))]
		next, over, err := x.say(a)
		if over {
			if err != nil && strings.HasPrefix(err.Error(), "crash") {
				x.report("it crashes", err.Error()[:min(80, len(err.Error()))], a)
			}
			return
		}
		x.given = append(x.given, a)
		if !refused(q, a, next, x.file() != x.trail[len(x.trail)-1].file) {
			q = next
		}
	}
	x.finish(q)
}

// beginning is a program to begin with, and the files it comes with.
type beginning struct {
	text  string
	files map[string]string
}

// TestExplore walks through conversations about damaged files and through ones
// that begin with nothing.
// TestExplore takes the same walks every time. EXPLORE="seconds seed" goes on new ones.
func TestExplore(t *testing.T) {
	seconds, seed, often := 6.0, uint64(1), 1
	fmt.Sscan(os.Getenv("EXPLORE"), &seconds, &seed, &often)
	walks := make([]int, 4)
	found, each := &findings{kinds: map[string]int{}, rules: map[string]int{}}, make([]*findings, len(walks))
	searching := os.Getenv("EXPLORE") != "" // Otherwise it is the same walks every time.
	for part := range each {
		if each[part] = found; !searching {
			each[part] = &findings{kinds: map[string]int{}, rules: map[string]int{}}
		}
	}
	var words []string
	var sources []beginning
	for _, l := range lessons(t) {
		files := maps.Clone(l.files)
		delete(files, l.name)
		for _, name := range []string{"prices.astr", "Tools.astr"} { // The questions mention them.
			if files[name] == "" {
				files[name] = "Task: Double\n    Inputs: `n`\n    Return $n * 2$.\n"
			}
		}
		for _, d := range damages(l.source()) {
			sources = append(sources, beginning{d.text, files})
			if d.now != "" {
				words = append(words, strings.TrimSpace(d.now))
			}
		}
		for _, row := range strings.Split(l.source(), "\n") {
			if row = strings.TrimSpace(row); row != "" {
				for range 8 { // As often as the damaged ones.
					words = append(words, row)
				}
			}
		}
	}
	for range 40 {
		words = append(words, anyWords...)
	}
	until := time.Now().Add(time.Duration(seconds * float64(time.Second)))
	t.Run("all", func(t *testing.T) {
		for part := range walks {
			t.Run(fmt.Sprint(part), func(t *testing.T) {
				t.Parallel()
				x := &explorer{found: each[part], random: rand.New(rand.NewPCG(seed, uint64(part))), path: filepath.Join(t.TempDir(), "Main.astr"), words: words}
				for searching && time.Now().Before(until) || !searching && walks[part] < 5 {
					from := beginning{files: sources[0].files}
					if walks[part]%3 > 0 {
						from = sources[x.random.IntN(len(sources))]
					}
					x.src, x.files = from.text, from.files
					x.walk(3+x.random.IntN(12), often)
					walks[part]++
				}
			})
		}
	})
	if !searching {
		for _, one := range each {
			found.list = append(found.list, one.list...)
			found.tries += one.tries
		}
	}
	t.Logf("walks %v, kinds of questions %d, tries %d, broken rules %d", walks, len(found.kinds), found.tries, len(found.list))
	if path := os.Getenv("EXPLORED"); path != "" {
		os.WriteFile(filepath.FromSlash(path), []byte(strings.Join(found.list, "\n\n")), 0o600)
		os.WriteFile(filepath.FromSlash(path)+".shown", []byte(strings.Join(found.shown, "\n\f\n")), 0o600)
		os.WriteFile(filepath.FromSlash(path)+".taken", []byte(strings.Join(found.taken, "\n")), 0o600)
	} else if len(found.list) > 0 {
		t.Error(strings.Join(found.list, "\n\n"))
	}
}
