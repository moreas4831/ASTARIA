package compiler

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// script answers from a list and writes down the conversation.
type script struct {
	answers []string
	log     strings.Builder
	count   int
}

func (s *script) Ask(q string) (string, bool) {
	s.count++
	s.log.WriteString(q + "\n> ")
	if len(s.answers) == 0 {
		s.log.WriteString("(left)\n")
		return "", false
	}
	a := s.answers[0]
	s.answers = s.answers[1:]
	s.log.WriteString(a + "\n")
	return a, true
}
func (s *script) Say(t string) { s.log.WriteString(t + "\n") }

// talk runs a conversation and returns what is left in the file.
func talk(t *testing.T, src string, answers ...string) (after string, s *script, err error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Main.astr")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	s = &script{answers: answers}
	_, err = Compile(path, &Options{Ask: s})
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return string(data), s, err
}

func TestConversation(t *testing.T) {
	for name, c := range map[string]struct {
		src     string
		answers []string
		want    string
		log     []string // must appear in this order
	}{
		"FizzBuzz": {"", []string{"for each number from 1 to 15", "if number is divisible by 15", `print "FizzBuzz"`,
			"otherwise, if number is divisible by 3", `print "Fizz"`, "otherwise if number % 5 == 0", `print "Buzz"`, "otherwise", "print number", "done", "done", "done"},
			"For each `number` from 1 to 15:\n    If `number` is divisible by 15:\n        Print \"FizzBuzz\".\n    Otherwise, if `number` is divisible by 3:\n        Print \"Fizz\".\n    Otherwise, if $number % 5$ is equal to 0:\n        Print \"Buzz\".\n    Otherwise:\n        Print `number`.\n",
			[]string{"This file is empty. What should I do first?", "What should I do each time?", "What should I do then?", "What else should I do then?", "What should I do next?"}},
		"one word at a time": {"", []string{"let", "a", "9.11", "let", "b", "9.9", "if", "a > b", "print", "a", "otherwise", "print", "b", "done", "done"},
			"Let `a` be 9.11.\nLet `b` be 9.9.\nIf `a` is greater than `b`:\n    Print `a`.\nOtherwise:\n    Print `b`.\n",
			[]string{"Which variable should I set?", "What is `a`?", "If what?", "What should I do then?", "What should I print?"}},
		"all at once": {"", []string{"if 9.11 is bigger than 9.9 then print 9.11 is bigger", "1", "else print 9.9 is bigger", "1", "done"},
			"If 9.11 is greater than 9.9:\n    Print \"9.11 is bigger\".\nOtherwise:\n    Print \"9.9 is bigger\".\n", nil},
		"numbers": {"", []string{"repeat", "a lot", "three times", "print 9.9 - 9.11", "print 9.11 > 9.9", "print 52,000", "print 12/26", "done", "done"},
			"Repeat 3 times:\n    Print $9.9 - 9.11$.\n    Print $9.11 > 9.9$.\n    Print 52000.\n    Print $12/26$.\n",
			[]string{"How many times should I repeat it?", `can't read "a lot" as one`, "What should I repeat?", "What else should I repeat?"}},
		"text": {"", []string{"print", "Hello, world!", "print Hello!", "2", "Hello", "print", "'hi'", "print it's fine now", "1", "done"},
			"Print \"Hello, world!\".\nLet `Hello` be \"Hello\".\nPrint `Hello`.\nPrint \"hi\".\nPrint \"it's fine now\".\n", nil},
		"a phrase for a value": {"", []string{"let basket be milk, eggs", "2", "add milk to bag", "an empty list", "some milk", "1", "1", "done"},
			"Let `basket` be [\"milk\", \"eggs\"].\nLet `bag` be [].\nLet `milk` be \"some milk\".\nAppend `milk` to `bag`.\n",
			[]string{"  2  the list \"milk\", \"eggs\"", "What is `bag`?", "I can't tell what \"some milk\" means."}},
		"names": {"", []string{"let total price = 52,000", "set total price = 5", "print the type of total price", "print total price * 2", "print total_price*2", "if total price = 5, print total price", "done"},
			"Let `total_price` be 52000.\nSet `total_price` to 5.\nPrint the type of `total_price`.\nPrint $total_price * 2$.\nPrint $total_price*2$.\nIf `total_price` is equal to 5:\n    Print `total_price`.\n", nil},
		"a name nobody defined": {"Repeat 2 times:\n    Print `total`.\n", []string{"total is 5"},
			"Let `total` be 5.\nRepeat 2 times:\n    Print `total`.\n", []string{"What is `total`?"}},
		"ranges": {"", []string{"for each", "i", "1 to 3", "print i", "done", "done"}, "For each `i` from 1 to 3:\n    Print `i`.\n", []string{"What should I call each item?", "For each `i` in what?"}},
		"ask":    {"", []string{"ask What is your name? and call it name", "ask How old are you?", "it's age", "done"}, "Ask \"What is your name?\" and call it `name`.\nAsk \"How old are you?\" and call it `age`.\n", []string{"What should I call what gets typed in?"}},
		"an unknown sentence": {"# Bill\n\nSplit the bill.\n", []string{`just divide it`, `let total be 52000`},
			"# Bill\n\nLet `total` be 52000.\n", []string{"Line#3  Split the bill.\nI can't read this line.\nWhat should it say?\nType the whole line.", "I'm not sure what \"just divide it\" means here."}},
		"a broken row under a heading": {"# References\n-board](text)\n\n# Instructions\n\nPrint 1.\n", []string{"1", "- [board](text)"},
			"# References\n- [board](text)\n\n# Instructions\n\nPrint 1.\n", []string{"Line#2  -board](text)"}},
		"a heading that lost its name": {"# Context\n\n##\n> Hello\n\n# Instructions\n\nPrint $text.upper(post)$.\n\n# Skills\n- text\n", []string{`## post`},
			"# Context\n\n## `post`\n> Hello\n\n# Instructions\n\nPrint $text.upper(post)$.\n\n# Skills\n- text\n", []string{"Line#3  ##\nI can't read this line.\nWhat should it say?\nType the whole line, like: ## `review`"}},
		"a row that fell out of its block": {"Repeat 2 times:\n  Let `n` be 1.\nPrint `n`.\n", []string{"1"},
			"Repeat 2 times:\n  Let `n` be 1.\n  Print `n`.\n", []string{"Line#3  Print `n`.\nThis uses `n`, but nothing says what it is.\nWhat did you mean?\n  1  move this line into the block above it\n  2  give `n` a value"}},
		"back out of a change": {"Print `b`.\n", []string{"/change", "/back", "1"},
			"Let `b` be 1.\nPrint `b`.\n", []string{"Which line should change?", "What is `b`?"}},
		"back to the first place": {"Repeat 2 times:\n    Print 1.\n  Print 2.\nPrint 3.\n", []string{`3`, `/back`, `1`},
			"Repeat 2 times:\n    Print 1.\n    Print 2.\nPrint 3.\n", []string{"  3  write this line again"}},
		"a variable to show": {"Let `b` be 2.\nTask: Twice\n    Inputs: `n`\n    Return $n * 2$.\nPrint $Twice(x)$.\n", []string{"3"},
			"Let `b` be 2.\nTask: Twice\n    Inputs: `n`\n    Return $n * 2$.\nLet `x` be 3.\nPrint $Twice(x)$.\n", []string{"or a variable like b."}},
		"a value read from text": {"Ask \"Who?\" and call it `x`.\nPrint $x.value$.\n", []string{"3"},
			"Ask \"Who?\" and call it `x`.\n", []string{"`x` is what gets typed in"}},
		"a field the struct lacks": {"Struct: Point\n    - `x`: Integer\nLet `p` be a Point:\n    - `x`: 1\n    - `y`: 2\nPrint $p.x$.\n", []string{`skip`},
			"Struct: Point\n    - `x`: Integer\nLet `p` be a Point:\n    - `x`: 1\nPrint $p.x$.\n", []string{"Line#5"}},
		"fields left out": {"Struct: Size\n    - `x`: Integer\n    - `y`: Integer, defaulting to 0\n    - `z`: Integer\n    - `w`: Integer\nLet `a` be a Size:\n    - `x`: 1\nPrint $a.z$.\n", []string{"2", "3"},
			"Struct: Size\n    - `x`: Integer\n    - `y`: Integer, defaulting to 0\n    - `z`: Integer\n    - `w`: Integer\nLet `a` be a Size:\n    - `x`: 1\n    - `z`: 2\n    - `w`: 3\nPrint $a.z$.\n", []string{"This leaves out the field `z`.\nWhat is `z`?", "This leaves out the field `w`.\nWhat is `w`?"}},
		"a header with its lines": {"Print 1.\nFor each `x`:\n    Print `x`.\n    Print 2.\n", []string{"2", "skip"},
			"Print 1.\n", []string{"Type skip to leave out this line and the 2 lines under it."}},
		"an example without inputs": {"Task: Three\n    Return 3.\n    Examples:\nPrint $Three()$.\n", []string{"3"},
			"Task: Three\n    Return 3.\n    Examples:\n        - Input:\n          Output: 3\nPrint $Three()$.\n", nil},
		"only what is missing": {"Given `a`, please return $a * 2$.\n\n## Constraints\n", []string{"before you start", "a must be positive"},
			"Given `a`, please return $a * 2$.\n\n## Constraints\nBefore you start:\n- `a` must be positive.\n", []string{"What must be true before I start?\nType a comparison, like: a is greater than 5\nType skip"}},
		"a row that was meant to stay out": {"Repeat 2 times:\n  Let `n` be 1.\nPrint `n`.\n", []string{"no", "2", "5"},
			"Repeat 2 times:\n  Let `n` be 1.\nLet `n` be 5.\nPrint `n`.\n", []string{"I can only take one of those numbers here.", "What is `n`?"}},
		"a whole row for an answer": {"1. Let `a` be 1.\n2. If `a` is than 2, print `a`.\n", []string{`does`, `4`, "2. If `a` is less than 2, print `a`."},
			"1. Let `a` be 1.\n2. If `a` is less than 2, print `a`.\n", []string{"I can't see what to compare in \"`a` is than 2\".\nIf what?"}},
		"a comparison with a word missing": {"1. Let `a` be 1.\n2. If `a` does equal 2, print `a`.\n", []string{`2. If a does not equal 2, print a.`},
			"1. Let `a` be 1.\n2. If `a` does not equal 2:\n    Print `a`.\n", []string{"Type the whole line, like: If total is greater than 3"}},
		"a quote that never ends": {"Let `a` be [\"x, \"y\"].\nPrint \"b\".\nPrint \"c.\n", []string{"1", "Let `a` be [\"x\", \"y\"]."},
			"Let `a` be [\"x\", \"y\"].\nPrint \"b\".\nPrint \"c\".\n", nil},
		"part of a row":  {"Print 1. Pritn 2. Print 3.", []string{"1", "print 2"}, "Print 1. Print 2. Print 3.", nil},
		"part of a line": {"Repeat times: <!-- why -->\n\tPrint .   \n\n", []string{"2", "it's 7."}, "Repeat 2 times: <!-- why -->\n\tPrint 7.   \n\n", nil},
		"lost":           {"Print .", []string{"", "idk", "go back", "/help", "1"}, "Print 1.", []string{"You can also type /back", "Type a number like 3, or text", "To go back, type /back.", "You can also type /back"}},
		"back":           {"", []string{"/back", "print 1", "print 2", "/back", "print 3", "done"}, "Print 1.\nPrint 3.\n", []string{"This is the first question."}},
		"back into a block": {"", []string{"repeat 2 times", "print 1", "done", "/back", "print 2", "done", "done"},
			"Repeat 2 times:\n    Print 1.\n    Print 2.\n", nil},
		"a date":                      {"", []string{"d = 2024-12-25", "1", "done"}, "Let `d` be \"2024-12-25\".\n", []string{"Which one did you mean?", "What should I do next?"}},
		"a question that is one word": {"", []string{"ask name", "name", "print name", "done"}, "Ask \"name\" and call it `name`.\nPrint `name`.\n", nil},
		"a section for nothing":       {"", []string{"# Skills", "done", "print 1", "done"}, "Print 1.\n", nil},
		"change": {"", []string{"let people be 4", "print people", "/change", "9", "line 1", "let person be 5", "4", "done"},
			"Let `person` be 5.\nLet `people` be 4.\nPrint `people`.\n", []string{"Which line should change?", "  1  Let `people` be 4.", `There is no line "9"`, "Line#1  Let `people` be 4.\nWhat should it say?", "What is `people`?"}},
		"change a header": {"", []string{"repeat 2 times", "print 1", "/change", "1", "print 5", "repeat 3 times", "done", "done"},
			"Repeat 3 times:\n    Print 1.\n", []string{"the lines under it belong to what is there now"}},
		"a word that means nothing here": {"Print $Nope(1)$.\nReturn 1.\n", []string{`1`, `print 1`, `skip`},
			"Print 1.\n", []string{"Line#1  Print $Nope(1)$.\nThis calls Nope, but I don't know a task called Nope.\nWhat should it say?\nType the whole line, like: Print \"Hello\"", "Line#2  Return 1.\nThis returns something, but it isn't inside a task.\nWhat should it say?\nType the whole line."}},
		"a whole case for its value": {"Let `a` be 1.\nDepending on `a`:\n  : Print 1.\n", []string{`"x": Print 1.`}, "Let `a` be 1.\nDepending on `a`:\n  \"x\": Print 1.\n", []string{"Which value is this case for?"}},
		"inside a document":          {"Given `x`:\nReturn the.\n\n## Examples\n| `x` | Output |\n|---|---|\n| 1 | 1 |\n", []string{"2", "return x"}, "Given `x`:\nReturn `x`.\n\n## Examples\n| `x` | Output |\n|---|---|\n| 1 | 1 |\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			after, s, err := talk(t, c.src, c.answers...)
			if err != nil || after != c.want || len(s.answers) > 0 {
				t.Errorf("%v, unused %q\n%s\n got %q\nwant %q", err, s.answers, s.log.String(), after, c.want)
			}
			rest := s.log.String()
			for _, l := range c.log {
				_, tail, ok := strings.Cut(rest, l)
				if !ok {
					t.Errorf("missing %q in\n%s", l, s.log.String())
				}
				rest = tail
			}
		})
	}
}

// The rest of the file keeps its byte order mark and line endings.
func TestConversationKeepsBytes(t *testing.T) {
	after, _, err := talk(t, "\uFEFF# 제목\r\nPrint .\r\nRepeat 2 times:\r\n  \r\n", `"한글"`, "print 1")
	if want := "\uFEFF# 제목\r\nPrint \"한글\".\r\nRepeat 2 times:\r\n    Print 1.\r\n  \r\n"; err != nil || after != want {
		t.Errorf("%v\n got %q\nwant %q", err, after, want)
	}
}

func TestCompleteProgramsAskNothing(t *testing.T) {
	for _, src := range []string{"Print 1.", "# Context\n## `a`\n> x\n", "Task: A\n  Return 1.", "# Clock\n\n# Skills\n- time\n", "<!-- later -->"} {
		after, s, err := talk(t, src)
		if err != nil || s.count > 0 || after != src {
			t.Errorf("%q: %v, %d questions, %q", src, err, s.count, after)
		}
	}
}

func TestLeaving(t *testing.T) {
	after, _, err := talk(t, "Print .\nPrint .", "1")
	if after != "Print 1.\nPrint ." || err == nil || !strings.Contains(err.Error(), "Main.astr:2:1: expected a value") {
		t.Errorf("%q %v", after, err)
	}
	if after, _, err = talk(t, "", "print 1"); after != "Print 1.\n" || err != ErrLeft {
		t.Errorf("%q %v", after, err)
	}
}

func TestQuestionsInOtherFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("Main.astr", "# References\n- Hlep.astr\n# Instructions\nPrint 1.\n")
	write("Help.astr", "Task: Help\n    Return .\n    Print .\n")
	s := &script{answers: []string{"help.txt", "Help.astr", "2", "done"}}
	_, err := Compile(filepath.Join(dir, "Main.astr"), &Options{Ask: s})
	data, _ := os.ReadFile(filepath.Join(dir, "Help.astr"))
	if err != nil || string(data) != "Task: Help\n    Return .\n    Print 2.\n" {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), data)
	}
}

// What cannot be worked out always ends the same way, whatever the question was.
func TestWayOut(t *testing.T) {
	for src, answers := range map[string][]string{
		"Print 1.\nSplit the bill.\nPrint 2.\n":                               {"a b", "c d", "e f"},    // a whole row
		"Let `a` be 1.\nIf `a` is than 2:\n    Print 1.\n":                    {"x y", "purple", "why"}, // a part of one
		"Repeat 2 times:\n  Let `n` be 1.\nPrint `n`.\n":                      {"a", "b", "c"},          // one of a few
		"Let `a` be [1].\nLet `b` be [2].\nFor each `k` in :\n  Print `k`.\n": {"7", "8", "9"},          // a number from a list
	} {
		after, s, err := talk(t, src, answers...)
		if log := s.log.String(); err != ErrStuck || after != src || !strings.Contains(log, "I can't work out this part") || strings.Contains(log, "I kept") {
			t.Errorf("%v\n%s\n%s", err, log, after)
		}
	}
	// What was answered before stays, and an answer that helps starts the count again.
	after, s, err := talk(t, "Print .\nSplit the bill.\n", "1", "a b", "c d", "e f")
	if err != ErrStuck || after != "Print 1.\nSplit the bill.\n" || !strings.Contains(s.log.String(), "I kept everything else you told me.") {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
	}
	// It is the same for the next step of a file that is written by answering.
	after, s, err = talk(t, "", "print 1", "a b", "c d", "e f")
	if err != ErrStuck || after != "Print 1.\n" || !strings.Contains(s.log.String(), "Could you write it in Main.astr and run it again? I kept everything else you told me.") {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
	}
}

// Whatever is answered, the conversation goes on, nothing the person wrote is
// lost, and /back leads all the way to the first question.
var anyWords = []string{"print 1", "print", "if", "x", "\"", "`", "$", "$a", "-->", "<!--", "# hi", "## Examples", "```", "repeat 3 times", "repeat", "1 to 3", "for each x in", "otherwise", "otherwise if", "done", "yes", "no", "text", "name", "3", "a lot", "",
	"let a = \"b", "if a, b, c", "if x then", "/back", "/change", "1", "2", "try", "task: B", "Given `x`:", "a\"b", "${x}", "return", "é가", "[1, 2", "- x", "print x and y and", "9.11 > 9.9", "x is", "is", "and or", "call it", "it's", "...", "!", "Integer", "A.astr", "struct: S", "let x be 1. print 2", "\t", "print \"${\""}

func TestAnyAnswers(t *testing.T) {
	sources := []string{"", "Split the bill.\n", "Print the bill. Print .\nRepeat times:\n  Print `x`.\nOtherwise:\n  Stop.\n", "Task: A\n  Inputs: x\n  Return `y`.\nTask: A\n  Return.\n",
		"Print \"a\nb\". Print `q`.\n<!-- c --> If :\n", "Given `x`, return `z`.\n", "Let `a`: Foo be .\nTry:\n  Print .\n", "# Skills\n- nope\n", "Print <!-- never closed\nPrint 1.", "- Print .\n1. Prnt `가`.\n", "Print \"${zz}\".\r\nPrint \"open.\r\n"}
	words := anyWords
	for i, src := range sources {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(9, uint64(i)))
			path := filepath.Join(t.TempDir(), "Main.astr")
			for range 60 {
				if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
					t.Fatal(err)
				}
				var given []string
				s := &chooser{random: random, words: words, left: 25, given: &given, path: path}
				if _, err := Compile(path, &Options{Ask: s, patient: true}); err == nil {
					continue // finished
				}
				if data, _ := os.ReadFile(path); string(data) != s.start {
					t.Fatalf("%q after %q did not go back:\n%q\n%q", src, given, s.start, data)
				}
			}
		})
	}
}

// chooser gives random answers and then goes back until there is nothing left to undo.
type chooser struct {
	random *rand.Rand
	words  []string
	left   int
	backs  int
	stop   bool
	given  *[]string
	path   string
	start  string // the file at the first question, already tidied
}

func (c *chooser) Ask(q string) (string, bool) {
	if len(*c.given) == 0 {
		data, _ := os.ReadFile(c.path)
		c.start = string(data)
	}
	c.stop = c.stop || c.left == 0 && strings.HasPrefix(q, "This is the first question.")
	if c.left > 0 {
		c.left--
		a := c.words[c.random.IntN(len(c.words))]
		*c.given = append(*c.given, a)
		return a, true
	}
	c.backs++
	return "/back", !c.stop && c.backs < 100
}
func (c *chooser) Say(string) {}
