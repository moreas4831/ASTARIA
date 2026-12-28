package compiler

import (
	"strings"
	"testing"
)

// Only what fits is offered, nearest first, and only where a number cannot be
// the answer itself.
func TestChoices(t *testing.T) {
	for src, want := range map[string]string{
		// Lists for a loop. What changes later is not shown as if it stayed.
		"Let `a` be 1.\nLet `xs` be [3, 1, 2].\nLet `ys` be [\"a\"].\nSort `xs` in ascending order.\nFor each `k` in :\n  Print 1.": "For each `k` in what?\n  1  `ys`, which is [\"a\"]\n  2  `xs`, which starts as [3, 1, 2]",
		"Let `m` be {\"a\": 1}.\nFor each `k` in :\n  Print 1.":                                                                     "For each `k` in what?\n  1  `m`, which is {\"a\": 1}",
		"Let `xs` be [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13].\nFor each `k` in :\n  Print 1.":                                   "For each `k` in what?\n  1  `xs`, which is a list of 13",
		"Task: T\n  Inputs: `n`, `xs`\n  Let `ys` be [1].\n  For each `k` in :\n    Print 1.":                                       "For each `k` in what?\n  1  `ys`, which is [1]\n  2  `n`, which is an input\n  3  `xs`, which is an input",
		"Given `xs`:\nFor each `k` in :\n  Print 1.":                                                                                "For each `k` in what?\n  1  `xs`, which is an input",
		"Let `a` be [1].\nLet `b` be [2].\nLet `c` be [3].\nLet `d` be [4].\nFor each `k` in :\n  Print 1.":                         "For each `k` in what?\n  1  `d`, which is [4]\n  2  `c`, which is [3]\n  3  `b`, which is [2]",
		// A name says what it stands for, unless that may have changed. Other tasks and ended blocks have names of their own.
		"Let `v` be [1].\nLet `w` be `v`.\nFor each `k` in :\n  Print 1.":                                          "For each `k` in what?\n  1  `w`, which is [1]\n  2  `v`, which is [1]",
		"Let `v` be [1].\nTask: T\n  Let `v` be 1.\nTask: U\n  Let `w` be `v`.\n  For each `k` in :\n    Print 1.": "For each `k` in what?\n  1  `w`, which is [1]\n  2  `v`, which is [1]",
		"Let `v` be 1.\nIf true:\n  Let `v` be [1].\nLet `w` be `v`.\nAdd 1 to .":                                  "Add 1 to what?\n  1  `w`, which is 1\n  2  `v`, which is 1",
		"Let `s` be \"`\".\nLet `xs` be [`s`, \"`\"].\nFor each `k` in :\n  Print 1.":                              "For each `k` in what?\n  1  `xs`, which is [`s`, \"`\"]",
		"Ask \"What is your full name, and where do you live?\" and call it `who`.\nSet to 3.":                     "Set what to 3?\n  1  `who`, which is the answer to a question",
		"For each `i` from $1000000000 + 2000000000 + 3000000000$ to 5:\n  Set to 3.":                              "Set what to 3?\n  1  `i`",
		"Task: Total\n  Return 1.\nPrint $total()$.":                                                               "Which task did you mean?\n  1  Total\n  2  total, and Line#1 should say total too\n  3  type the name of another task\n  4  write this line again\n  5  remove this line",
		// Names in a block that has ended are gone.
		"If true:\n  Let `xs` be [1].\nFor each `k` in :\n  Print 1.": "For each `k` in what?",
		// Places to change something, by what they hold.
		"Let `n` be 1.\nLet `xs` be [1].\nAppend 3 to .":                         "Append 3 to what?\n  1  `xs`, which is [1]",
		"Let `n` be 1.\nLet `xs` be [1].\nAdd 3 to .":                            "Add 3 to what?\n  1  `n`, which is 1",
		"Define `n` as a constant 1.\nLet `s` be \"a\".\nSet to 3.":              "Set what to 3?\n  1  `s`, which is \"a\"",
		"Task: Job\n  Print 1.\nStart $Job()$ as `j`.\nLet `n` be 1.\nCancel .":  "Cancel what?\n  1  `j`",
		"Task: Job\n  Print 1.\nTask: Two\n  Inputs: `x`\n  Print 1.\nPerform .": "Perform what?\n  1  Job()",
		"Let `ok` be true.\nLet `n` be 1.\nIf :\n  Print 1.":                     "If what?\n  1  `ok`, which is true",
		// Errors and structs of the program come first.
		"Error: Empty\n  Message: \"no\"\nRaise .":           "What should it say?\nType the whole line, like: Raise ValueError",
		"Raise IndexErrro.":                                  "Which error did you mean?\n  1  IndexError\n  2  ValueError\n  3  KeyError",
		"Struct: Point\n  - `x`\nLet `p` be a :\n  - `x`: 1": "What should it say?\nType the whole line, like: Let point be a Point:",
		// A number is an answer of its own here.
		"For each `k` in :\n  Print 1.": "For each `k` in what?",
		"Let `n` be 1.\nPrint .":        "What should I print?",
		"Let `n` be 1.\nLet `m` be 2.\nRepeat until `n` greater:\n  Print 1.": "What should it say?\nType the whole line, like: Repeat until total is greater than 3:",
		"Let `n` be 1.\nRepeat times:\n  Print 1.":                            "How many times should I repeat it?",
		"Let `xs` be [1].\nLet `n` be 1.\nAppend to `xs`.":                    "Append what to `xs`?",
	} {
		_, s, _ := talk(t, src+"\n", "%%")
		if !strings.Contains(s.log.String(), "\n"+want+"\n") {
			t.Errorf("%s\n\n%s\nwant %s", src, s.log.String(), want)
		}
	}

	for _, c := range []struct{ answers, want string }{
		{"2", "For each `k` in `xs`:"},
		{"4|0|1", "For each `k` in `ys`:"},
		{"1 to 3", "For each `k` from 1 to 3:"},
		{"xs", "For each `k` in `xs`:"},
	} {
		after, s, err := talk(t, "Let `xs` be [1].\nLet `ys` be [2].\nFor each `k` in :\n  Print `k`.\n", strings.Split(c.answers, "|")...)
		if err != nil || !strings.Contains(after, c.want) || strings.Contains(c.answers, "4") != strings.Contains(s.log.String(), "There is no 4 in that list.") {
			t.Errorf("%s: %v\n%s\n%s", c.answers, err, s.log.String(), after)
		}
	}
	after, s, err := talk(t, "Let `xs` be [1, 2].\nRemove `xs`.\n", "1", "remove xs[0]")
	if err != nil {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
	}
	after, s, err = talk(t, "Let `xs` be [1, 2].\nRemove .\n", "?", "xs[0]")
	if err != nil || !strings.Contains(after, "Remove $xs[0]$.") || !strings.Contains(s.log.String(), "Type which item, like xs[0].") {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
	}

	for _, c := range []struct{ src, answers, want, said string }{
		{"Let `xs` be [1].\nFor each `k` in :\n  Print `k`.\n", "the second one|1", "in `xs`:", "I'm not sure what \"the second one\" means here."},
		{"Let `n` be 1.\nSet to 3.\n", "the first one|1", "Set `n` to 3.", "I need a variable here, and I can't read \"the first one\" as one."},
		{"Let `names` be [1].\nFor each `k` in :\n  Print `k`.\n", "nams|1", "in `names`:", "This uses `nams`, but nothing says what it is.\nWhat did you mean?\n  1  `names`\n"},
		{"Task: Total\n  Inputs: `x`\n  Return `x`.\nPrint $total([1])$.\n", "1", "Print $Total([1])$.", ""},
		{"Task: Total\n  Inputs: `x`\n  Return `x`.\nPrint $total([1])$.\n", "3|Total([1])", "Print $Total([1])$.", ""},
		{"Task: Total\n  Inputs: `x`\n  Return `x`.\nPrint $total(\")\")$ and 2.\n", "3|Total((1 + 2))", "Print $Total((1 + 2))$ and 2.", ""},
		{"Struct: Point\n  - `x`\nLet `p` be a :\n  - `x`: 1\n", "point|let p be a Point:", "be a Point:", ""},
		{"Error: Empty\n  Message: \"no\"\nRaise .\n", "raise Empty", "Raise Empty.", ""},
		{"Struct: Point\n  - `x`\nLet `p`: Piont be $Point(x=1)$.\n", "1", "`p`: Point be $Point(x=1)$", ""},
		{"Task: Total\n  Inputs: `x`\n  Return `x`.\nPrint $total(1)$.\n", "3|nobody|print 5", "\nPrint 5.", "I don't know a task called \"nobody\"."},
	} {
		after, s, err := talk(t, c.src, strings.Split(c.answers, "|")...)
		if err != nil || !strings.Contains(after, c.want) || !strings.Contains(s.log.String(), c.said) {
			t.Errorf("%s: %v\n%s\n%s", c.answers, err, s.log.String(), after)
		}
	}
}
