package compiler

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A question says which line it is about and what was read so far, and the
// hint after a bad answer fits the question.
func TestQuestions(t *testing.T) {
	const before = "Let `a` be 1.\nLet `xs` be [1].\n"
	for src, want := range map[string][2]string{
		"For each `x` in :\n  Print 1.":              {"\nFor each `x` in what?", ""},
		"Append to `xs`.":                            {"\nAppend what to `xs`?", ""},
		"Append 3 to .":                              {"\nAppend 3 to what?", "Type 1, or another variable."},
		"Repeat until `a` greater:\n  Print 1.":      {"\nWhat should it say?\nType the whole line, like: Repeat until total is greater than 3:", ""},
		"Repeat times:\n  Print 1.":                  {"\nHow many times should I repeat it?", "Type a number like 3, or a variable like a."},
		"Raise .":                                    {"\nWhat should it say?\nType the whole line, like: Raise ValueError", ""},
		"Perform .":                                  {"\nPerform what?", "Type a task with its inputs, like time.sleep(1)."},
		"Struct:\n  - `x`":                           {"\nWhat should it say?\nType the whole line, like: Struct: Point", ""},
		"Split the bill.":                            {"\nI can't read this line.\nWhat should it say?\nType the whole line.", ""},
		"Otherwise:\n  Print 1.":                     {"\nThis says otherwise, but there is no If above it that it goes with.", ""},
		"Return 1.":                                  {"\nThis returns something, but it isn't inside a task.", ""},
		"Task: A\n  Return 1.\nTask: A\n  Return 2.": {"Line#5  Task: A\nLine#3 and Line#5 both define the task A.\nWhat should it say?", ""},
		"Task: T\n  Inputs: `x`, `x`\n  Return 1.":   {"\nThis lists the input `x` twice.", ""},
		"Print 1. Print $Nope(1)$.":                  {"\nThis calls Nope, but I don't know a task called Nope.\nWhat should it say?\nType the whole line, like: Print \"Hello\"\nType skip to leave this line out.\n", ""},
	} {
		_, s, _ := talk(t, before+src+"\n", "%%")
		first, rest, _ := strings.Cut(s.log.String(), "> %%\n")
		if !strings.HasPrefix(first, "Line#") || !strings.Contains(first, want[0]) || !strings.Contains(rest, want[1]) {
			t.Errorf("%s\n%s", src, s.log.String())
		}
	}
	// A line can hold several steps, and all of them are said again.
	after, s, err := talk(t, "Print 1. Print $Nope(1)$.\n", "%%", "print 1. print 2")
	if after != "Print 1. Print 2.\n" || err != nil {
		t.Errorf("%v %q\n%s", err, after, s.log.String())
	}
}

// What went wrong in a real conversation: a name nobody knows was accepted, the
// hint was about something else, and a question came without its line.
func TestHelpFitsTheQuestion(t *testing.T) {
	const src = "Let `xs` be [3, 1, 2].\nraise\nfor each k in\n    print k\ntry:\n    print xs 1\n"
	after, s, err := talk(t, src, "anything", "?", "I don't knwo", "raise ValueError", "kk", "ys", "1", "print \"Hello\"", "text", "\"text\"")
	if want := "Let `xs` be [3, 1, 2].\nRaise ValueError.\nLet `text` be \"text\".\nLet `kk` be `text`.\nFor each `k` in `kk`:\n    Print `k`.\ntry:\n    print \"xs 1\"\nIf an error occurs:\n    Print \"Hello\".\n"; err != nil || after != want || len(s.answers) > 0 {
		t.Errorf("%v, unused %q\n%s\n got %q\nwant %q", err, s.answers, s.log.String(), after, want)
	}
	log := s.log.String()
	for _, want := range []string{
		"I'm not sure what \"anything\" means here.\nType the whole line, like: Raise ValueError",
		"I added Line#7 to Line#8:\n    If an error occurs:", "This uses `kk`, but nothing says what it is.\nWhat is `kk`?", "And what is `text`?", "I added Line#3:\n    Let `kk` be `text`.",
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("missing %q in\n%s", want, log)
		}
	}
	if strings.Contains(log, "Any step works") || strings.Contains(log, "I can only take a yes") {
		t.Errorf("a hint that does not fit:\n%s", log)
	}

	// Any line that nothing depends on can be left out, and an old answer is not
	// brought up again.
	after, s, err = talk(t, "Print 1.\nraise\nPrint .\n", "anything", "?", "?", "skip", "skip")
	if after != "Print 1.\n" || err != nil || strings.Count(s.log.String(), "\"anything\"") != 1 || strings.Contains(s.log.String(), "\"skip\"") {
		t.Errorf("%v %q\n%s", err, after, s.log.String())
	}

	// The same for a line that names something unknown, but is a sentence.
	after, s, err = talk(t, "Raise nothing.\nLet `a`: Foo be 1.\nPrint `a`.\n", "2", "Bar", "an integer", "nobody", "4", "nobody", "KeyError")
	if want := "Raise KeyError.\nLet `a`: Integer be 1.\nPrint `a`.\n"; err != nil || after != want {
		t.Errorf("%v\n%s\n got %q\nwant %q", err, s.log.String(), after, want)
	}
	if log := s.log.String(); !strings.Contains(log, "Line#1  Raise nothing.\nThis mentions an error called nothing, but I don't know that one.\nWhich error did you mean?\n  1  ValueError\n  2  KeyError\n  3  TypeError\n  4  type the name of another error\n") ||
		!strings.HasPrefix(log, "Line#2  Let `a`: Foo be 1.\nThis mentions a type called Foo, but I don't know that one.\nWhich type did you mean?\n  1  Integer\n") || !strings.Contains(log, "I don't know a type called \"Bar\".") {
		t.Errorf("%s", log)
	}
}

// Everything the compiler can complain about in plain words is still a
// complaint of the compiler.
func TestReasonsAreRules(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var code strings.Builder
	for _, name := range files {
		if name != "wording.go" && !strings.HasSuffix(name, "_test.go") {
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			code.Write(data)
		}
	}
	for _, list := range []map[string]string{reasons, conflicts} {
		for rule := range list {
			if !strings.Contains(code.String(), strconv.Quote(rule)) {
				t.Errorf("nothing says %q", rule)
			}
		}
	}
}
