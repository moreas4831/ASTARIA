package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestClash talks about steps that never work with the kind of value they get.
func TestClash(t *testing.T) {
	const half = "Task: Half\n    Inputs: `x`\n    Return $x / 2$.\n"
	const point = "Struct: Point\n    - `x`: Integer\n    - `y`: Integer\n"
	for name, c := range map[string]struct{ src, answers, want, said string }{
		"number":               {"Let `age` be \"20\".\nPrint $age + 1$.\n", "1", "Let `age` be 20.\nPrint $age + 1$.\n", "Line#2  Print $age + 1$.\nThis adds 1 to `age`, but `age` is the text \"20\".\n`age` comes from Line#1  Let `age` be \"20\".\nWhat did you mean?\n  1  `age` is the number 20\n  2  "},
		"typed in":             {"Ask \"Age?\" and call it `age`.\nPrint $age + 1$.\n", "1", "Ask \"Age?\" and call it `age`.\nSet `age` to $Integer(age)$.\nPrint $age + 1$.\n", "`age` is what gets typed in, and that is always text."},
		"item":                 {"Let `p` be {\"age\": \"20\"}.\nPrint $p[\"age\"] * 2$.\n", "2", "Let `p` be {\"age\": \"20\"}.\nPrint $Float(p[\"age\"]) * 2$.\n", "1  p[\"age\"] is a whole number, like 3\n  2  p[\"age\"] is a number with decimals, like 3.5"},
		"join":                 {"Let `n` be 5.\nPrint $\"Total: \" + n$.\n", "1", "Let `n` be 5.\nPrint $\"Total: \" + String(n)$.\n", "1  join them as text\n  2  keep it"},
		"text":                 {"Let `name`: String be 3.\n", "1", "Let `name`: String be \"3\".\n", "`name` has to be a String.\nWhat did you mean?\n  1  3 is the text \"3\"\n"},
		"number 2nd":           {"Print $5 + \"5\"$.\n", "1", "Print $5 + 5$.\n", "  1  \"5\" is the number 5\n"},
		"list":                 {"Let `xs` be [1].\nAdd 2 to `xs`.\n", "1", "Let `xs` be [1].\nAppend 2 to `xs`.\n", "  1  put it at the end of the list\n"},
		"no result":            {"Task: Hi\n    Print 1.\nPrint $Hi()$.\n", "1", "Task: Hi\n    Print 1.\nPerform $Hi()$.\n", "Hi doesn't give anything back."},
		"input":                {half + "Print $Half(\"10\")$.\n", "1", half + "Print $Half(10)$.\n", "This gives `x` the text \"10\", but Line#3 divides `x` by 2."},
		"no guess":             {half + "Print $Half(\"ten\")$.\n", "2|Print $Half(10)$.", half + "Print $Half(10)$.\n", "What should I do?\n  1  keep it as it is, and stop there with an error\n  2  write"},
		"field":                {point + "Let `p` be $Point(x=1, y=\"2\")$.\n", "1", point + "Let `p` be $Point(x=1, y=2)$.\n", "`y` has to be an Integer."},
		"default":              {"Struct: Box\n    - `a`, defaulting to 0\n    - `b`: Integer, defaulting to \"2\"\nPrint $Box().b$.\n", "1", "Struct: Box\n    - `a`, defaulting to 0\n    - `b`: Integer, defaulting to 2\nPrint $Box().b$.\n", "Line#3  - `b`: Integer, defaulting to \"2\"\nThis uses \"2\", but b has to be an Integer."},
		"no field":             {point + "Let `p` be $Point(x=1, y=2)$.\nPrint $p.z$.\n", "3|Print $p.y$.", point + "Let `p` be $Point(x=1, y=2)$.\nPrint $p.y$.\n", "This looks for `z` in `p`, but `p` is a Point."},
		"condition":            {"Let `n` be 3.\nIf `n`, print 1.\n", "1|n is not 0", "Let `n` be 3.\nIf `n` is not equal to 0, print 1.\n", "This uses `n` as a condition, but `n` is the number 3.\n`n` comes from Line#1  Let `n` be 3.\nWhat should I do?\n  1  say what to check about `n`\n"},
		"formula":              {"Let `n` be 3.\nIf $n + 1$, print 1.\n", "1|n is not 0", "Let `n` be 3.\nIf `n` is not equal to 0, print 1.\n", "This uses n + 1 as a condition"},
		"first":                {"", "let age be \"20\"|print age + 1|1|done", "Let `age` be 20.\nPrint $age + 1$.\n", "\nThat adds 1 to `age`, but `age` is the text \"20\"."},
		"no return":            {"Task: Double\n    Inputs: `n`\n    Let `r` be $n * 2$.\n    Return.\nPrint $Double(4)$.\n", "1|return r", "Task: Double\n    Inputs: `n`\n    Let `r` be $n * 2$.\n    Return `r`.\nPrint $Double(4)$.\n", "  1  make Double give something back\n  2  run it, and print nothing more\n"},
		"wrong return":         {"Task: Double\n    Inputs: `n`\n    Return \"x\".\nPrint $Double(4) + 1$.\n", "2|return n * 2", "Task: Double\n    Inputs: `n`\n    Return $n * 2$.\nPrint $Double(4) + 1$.\n", "Double(4) comes from Line#3  Return \"x\".\nWhat did you mean?\n  1  join them as text\n  2  write Line#3 again\n"},
		"wrong from the start": {"Let `xs` be 5.\nFor each `x` in `xs`:\n    Print `x`.\n", "1|let xs be [5]", "Let `xs` be [5].\nFor each `x` in `xs`:\n    Print `x`.\n", "`xs` comes from Line#1  Let `xs` be 5.\n"},
		"caught":               {"Try:\n    Print $\"a\" - 1$.\nCatch TypeError:\n    Print 1.\n", "", "Try:\n    Print $\"a\" - 1$.\nCatch TypeError:\n    Print 1.\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			var answers []string
			if c.answers != "" {
				answers = strings.Split(c.answers, "|")
			}
			after, s, err := talk(t, c.src, answers...)
			if err != nil || after != c.want || !strings.Contains(s.log.String(), c.said) || c.said == "" && s.log.Len() > 0 {
				t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
			}
		})
	}

	// A line can stay the way it is. It is not brought up again, even when lines
	// are added above it, and /back brings the question back.
	const twice = "Let `bonus` be \"5\".\nPrint $bonus * 2$.\n"
	for answers, want := range map[string]string{
		"2":                                twice,
		"no|print the text twice|2":        twice,
		"3|print the text twice|2|/back|2": twice,
		"3|print the text twice|1":         "Let `bonus` be \"5\".\nPrint \"the text twice\".\n",
		"3|/back|2":                        twice,
		"3|print \"the text\"":             "Let `bonus` be \"5\".\nPrint \"the text\".\n",
		"4":                                "Let `bonus` be \"5\".\n",
		"keep it as it is, and stop there with an error": twice,
	} {
		after, s, err := talk(t, twice, strings.Split(answers, "|")...)
		if err != nil || after != want || len(s.answers) > 0 {
			t.Errorf("%s: %v\n%s\n%s", answers, err, s.log.String(), after)
		}
	}
	const branch = "Let `bonus` be \"5\".\nAsk \"Age?\" and call it `age`.\nIf `age` is equal to \"1\":\n    Print $bonus * 2$.\nPrint $age + 1$.\n"
	after, s, err := talk(t, branch, "2", "1")
	if want := strings.Replace(branch, "If", "Set `age` to $Integer(age)$.\nIf", 1); err != nil || after != want || strings.Count(s.log.String(), "multiplies") != 1 {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
	}
	after, s, err = talk(t, branch, "2", "/back", "1", "1")
	if want := strings.Replace(strings.Replace(branch, "If", "Set `age` to $Integer(age)$.\nIf", 1), "\"5\"", "5", 1); err != nil || after != want || strings.Count(s.log.String(), "multiplies") != 2 {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
	}

	// Without anybody to ask, and when the user leaves, the error is the machine's.
	src := "Print 1.\nLet `c` be null.\nPrint $c + 1$.\n"
	if _, err := Compile("Main.astr", &Options{Source: &src}); err == nil || err.Error() != "Main.astr:3:8: TypeError: Expected a number, got Null." {
		t.Error(err)
	}
	src = "Enum: Color\n    - Red\nPrint $Color.Red.bill$.\n"
	if _, err := Compile("Main.astr", &Options{Source: &src}); err == nil || !strings.Contains(err.Error(), "Cannot access field bill on Color.") {
		t.Error(err)
	}
	if after, _, err := talk(t, src); err == nil || after != src {
		t.Error(err, after)
	}
}

// meddler saves the file from an editor while the first question is waiting.
type meddler struct {
	script
	path, text string
}

func (m *meddler) Ask(q string) (string, bool) {
	if m.count == 0 {
		os.WriteFile(m.path, []byte(m.text), 0o600)
	}
	return m.script.Ask(q)
}

// TestFileChangedElsewhere keeps what somebody wrote during the conversation.
func TestFileChangedElsewhere(t *testing.T) {
	for _, c := range []struct{ src, other, answers, want string }{
		{"Print .\nPrint 2.\n", "Print .\nPrint 2.\nPrint 3.\n", "5|6", "Print 6.\nPrint 2.\nPrint 3.\n"},
		{"Print .\nPrint 2.\n", "Print 100.\n", "5", "Print 100.\n"},
		{"Let `a` be \"1\".\nPrint $a + 1$.\n", "Let `a` be 1.\nPrint $a + 1$.\nPrint 3.\n", "1", "Let `a` be 1.\nPrint $a + 1$.\nPrint 3.\n"},
		{"", "Print 1.\n", "print 2|print 3|done", "Print 1.\nPrint 3.\n"},
	} {
		m := &meddler{script{answers: strings.Split(c.answers, "|")}, filepath.Join(t.TempDir(), "Main.astr"), c.other}
		if err := os.WriteFile(m.path, []byte(c.src), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Compile(m.path, &Options{Ask: m})
		after, _ := os.ReadFile(m.path)
		if err != nil || string(after) != c.want || strings.Count(m.log.String(), "The file was changed somewhere else, so I read it again.") != 1 {
			t.Errorf("%v\n%s\n%s", err, m.log.String(), after)
		}
	}
}

// TestReadOnlyFile says why it stops when an answer cannot be saved.
func TestReadOnlyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Main.astr")
	if err := os.WriteFile(path, []byte("Print .\n"), 0o400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0o600)
	if f, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
		f.Close()
		t.Skip("this user can write to everything")
	}
	s := &script{answers: []string{"5"}}
	if _, err := Compile(path, &Options{Ask: s}); err != ErrStuck || !strings.Contains(s.log.String(), "I can't save Main.astr, so I have to stop here.") {
		t.Errorf("%v\n%s", err, s.log.String())
	}
}

// TestDeepFormulas gives an error where the stack used to run out.
func TestDeepFormulas(t *testing.T) {
	for _, pair := range [][2]string{{"(", ")"}, {"[", "]"}, {"not ", ""}, {"-", ""}, {"2 ^ ", ""}} {
		for n, fine := range map[int]bool{500: true, 300000: false} {
			src := "Print $" + strings.Repeat(pair[0], n) + "1" + strings.Repeat(pair[1], n) + "$.\n"
			_, err := Compile("Main.astr", &Options{Source: &src})
			if deep := err != nil && strings.Contains(err.Error(), "too many values inside each other"); deep == fine {
				t.Errorf("%d of %q: %.200v", n, pair[0], err)
			}
		}
	}
	for _, src := range []string{"Print $" + strings.Repeat("1 + ", 400000) + "1$.\n", "Print \"" + strings.Repeat("${1}", 400000) + "\".\n"} {
		if _, err := Compile("Main.astr", &Options{Source: &src}); err == nil || !strings.Contains(err.Error(), "too many values in one formula") {
			t.Errorf("%.200v", err)
		}
	}
}
