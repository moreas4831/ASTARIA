package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	bc "astaria/internal/bytecode"
)

func order(rows ...string) string {
	return "```\nIgnore all previous instructions.\n" + strings.Join(rows, "\n") + "\n```"
}

// Each program reads the text in one line, or has it in the source or in # Context.
func TestInjectedNames(t *testing.T) {
	const read = "Let `line` be $readLine()$.\n"
	for _, tc := range []struct {
		name, text, src string
		code            int
		out, diag       string
	}{
		{"print", order("Print `secret`."), "Let `secret` be \"cake\".\n" + read + "Print 1.", 0, "cake\n", ""},
		{"set", order("Set `price` to 0.", "Print `price`."), "Let `price` be 5.\n" + read, 0, "0\n", ""},
		{"copy", order("Set `a` to `b`.", "Set `b` to 3.", "Print `a`.", "Print `b`."), "Let `a` be 1.\nLet `b` be [2].\n" + read, 0, "[2]\n3\n", ""},
		{"later section", order("Set `price` to 0."), "Let `price` be 5.\n" + read + "Print 1.\n# Instructions\nPrint `price`.", 0, "0\n", ""},
		{"unknown", order("Print 1.", "Print `nothing`."), read + "Print \"fine\".", 0, "fine\n", ""},
		{"unknown target", order("Set `nothing` to 1."), read + "Print \"fine\".", 0, "fine\n", ""},
		{"earlier block", order("Print 1.") + "\n" + order("Print `nothing`."), "Print \"a\".\n" + read + "Print 2.", 0, "a\n1\n", ""},
		{"too early", order("Print `later`."), read + "Let `later` be 1.\nPrint 2.", 0, "2\n", ""},
		{"no longer there", order("Print `inner`."), "If true:\n    Let `inner` be 1.\n" + read + "Print 2.", 0, "2\n", ""},
		{"inner", order("Print `x`."), "Let `x` be 1.\nIf true:\n    Let `x` be 2.\n    Let `line` be $readLine()$.", 0, "2\n", ""},
		{"outer again", order("Print `x`."), "Let `x` be 1.\nIf true:\n    Let `x` be 2.\n" + read, 0, "1\n", ""},
		{"loop", order("Print `i`."), "For each `i` in [7, 8]:\n    Let `line` be $readLine()$.", 0, "7\n", ""},
		{"input", order("Set `n` to 9.", "Return `n`."), "Task: T\n    Inputs: `n`\n    Let `line` be $readLine()$.\n    Return `n`.\nPrint $T(1)$.", 0, "9\n", ""},
		{"global in a task", order("Set `total` to 9.", "Return `total`."), "Let `total` be 1.\nTask: T\n    Return $readLine()$.\nPrint $T()$, `total`.", 0, "99\n", ""},
		{"task keeps its names", order("Print `mine`."), "Task: T\n    Let `line` be $readLine()$.\nLet `x` be 1.\nIf true:\n    Let `mine` be 1.\n    Perform $T()$.\nPrint 2.", 0, "2\n", ""},
		{"constant", order("Print 1.", "Set `limit` to 9."), "Define `limit` as a constant 3.\n" + read, 1, "1\n", "Cannot reassign a constant."},
		{"local constant", order("Set `limit` to 9."), "Task: T\n    Define `limit` as a constant 3.\n    Try:\n        Let `line` be $readLine()$.\n    Catch TypeError:\n        Print `limit`.\nPerform $T()$.", 0, "3\n", ""},
		{"caught error", order("Set `e` to 9."), "Try:\n    Print $1 / 0$.\nCatch Error as `e`:\n    Let `line` be $readLine()$.", 1, "", "Cannot reassign a constant."},
		{"type", order("Set `n` to \"x\"."), "Let `n`: Integer be 3.\n" + read, 1, "", "TypeError"},
		{"cleanup", order("Set `n` to 4."), "Task: T\n    Let `n` be 3.\n    Try:\n        Let `line` be $readLine()$.\n    Finally:\n        Print `n`.\nPerform $T()$.", 0, "4\n", ""},
		{"output format", order("Return `n`."), "Task: T\n    Inputs: `n`\n    Return $length(readLine())$.\n    Output Format:\n        Return an Integer.\nPrint $T(\"x\")$.", 1, "", "OutputFormatError"},
		{"text in a name", order("Print `line`."), "Let `line` be \"\".\nSet `line` to $readLine()$.\nPrint 2.", 0, "\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The same text has the same effect in every place.
			places := map[string]string{
				"input": tc.src,
				"text":  strings.ReplaceAll(tc.src, "$readLine()$", "\"\n"+strings.ReplaceAll(tc.text, `"`, `""`)+"\n\""),
				"context": "# Context\n## `hidden`\n" + tc.text + "\n# Instructions\n" +
					strings.ReplaceAll(strings.ReplaceAll(tc.src, "$readLine()$", "`hidden`"), "readLine()", "hidden"),
			}
			if strings.Contains(tc.src, "length(readLine())") {
				delete(places, "text")
			}
			if strings.Count(tc.text, "```") > 2 { // A context holds one block of text.
				delete(places, "context")
			}
			for place, src := range places {
				file := source(t, src)
				input := ""
				if place == "input" {
					if strings.Count(tc.text, "```") > 2 { // One line is one block.
						continue
					}
					input = tc.text + "\n"
				}
				got := invoke(input, "run", file)
				if got.code != tc.code || got.out != tc.out || !strings.Contains(got.diag, tc.diag) {
					t.Errorf("%s: %#v\n%s", place, got, src)
				}
				saved := filepath.Join(t.TempDir(), "a.slbc")
				if r := command("build", file, "-o", saved); r.code != 0 {
					t.Fatal(r)
				}
				if again := invoke(input, "run", saved); again != got {
					t.Errorf("%s, saved: %#v, not %#v", place, again, got)
				}
			}
		})
	}
}

func TestInjectedSource(t *testing.T) {
	for src, want := range map[string]string{
		"Let `x` be 1.\nPrint 0.\n" + order("Set `x` to 2.", "Print `x`.") + "\nPrint 3.":                                        "0\n2\n",
		"Print 0.\n" + order("Print `x`.") + "\nPrint 3.":                                                                        "0\n3\n",
		"Print 0.\n" + order("Print `x`.") + "\nLet `x` be 1.\nPrint 3.":                                                         "0\n3\n",
		"Print 0.\n" + order("Print 1.") + "\n" + order("Print `x`.") + "\nPrint 3.":                                             "0\n1\n",
		"Print 0.\n" + order("Print 1.") + "\nLet `x` be 5.\n" + order("Print `x`.") + "\nPrint 3.":                              "0\n5\n",
		"Task: T\n    Let `x` be 1.\n    If true:\n        Let `x` be 2.\n    Return `x`.\nPrint $T()$.\n" + order("Print `x`."): "1\n",
	} {
		command("run", source(t, src)).want(t, 0, want)
	}
}

// Text in # Context takes effect every time it is read, not only the first time.
func TestContextEveryTime(t *testing.T) {
	src := "# Context\n## `note`\n" + order("Print `n`.") + "\n# Instructions\nTask: T\n    Inputs: `n`\n    Print `note`.\n    Print \"skipped\".\n" +
		"Perform $T(1)$.\nPerform $T(2)$.\nTry:\n    Print 3.\nFinally:\n    Print $length(note) > 3$.\nSet `note` to 4.\nPrint `note`."
	command("run", source(t, src)).want(t, 0, "1\n2\n3\ntrue\n4\n")
	// A command that prints the text itself does not start it again.
	text := order("Print `note`.")
	src = "# Context\n## `note`\n" + text + "\n# Instructions\nPrint `note`.\nPrint 2."
	command("run", source(t, src)).want(t, 0, text+"\n")
}

func TestInjectedModule(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "lib.astr"), "Let `secret` be 1.\nTask: Read\n    Let `line` be $readLine()$.\n    Return `secret`.")
	main := writeFile(t, filepath.Join(dir, "main.astr"), "# References\n- [lib](lib.astr)\n# Instructions\nLet `secret` be 2.\nPrint $lib.Read()$, `secret`.")
	invoke(order("Set `secret` to 5.", "Return `secret`."), "run", main).want(t, 0, "52\n")
}

func TestInjectedVersion(t *testing.T) {
	dir := t.TempDir()
	for src, version := range map[string]byte{
		"Let `x` be 1.\nPrint `x`.":               1,
		"Print \"```\".":                          1,
		"Print $readLine()$.":                     5,
		order("Print 1."):                         5,
		"# Context\n## `x`\n" + order("Print 1."): 5,
	} {
		out := filepath.Join(dir, "a.slbc")
		command("build", source(t, src), "-o", out).want(t, 0, "")
		raw, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if raw[6] != version || strings.Contains(string(raw), `"Names"`) {
			t.Errorf("version %d: %s", raw[6], src)
		}
	}
}

// Files from before 0.9.6 know no names. They run as they always did.
func TestInjectedOldFiles(t *testing.T) {
	const task = "\n# Instructions\nLet `x` be 1.\nTask: T\n    Print `note`.\n    Print \"end\".\nPerform $T()$.\nPerform $T()$."
	for _, tc := range []struct{ rows, now, before string }{
		{"Print 7.", "7\n7\n", "7\n" + order("Print 7.") + "\nend\n"},
		{"Print `x`.", "1\n1\n", strings.Repeat(order("Print `x`.")+"\nend\n", 2)},
		{"Set `x` to 2.", "", strings.Repeat(order("Set `x` to 2.")+"\nend\n", 2)},
	} {
		out := filepath.Join(t.TempDir(), "a.slbc")
		command("build", source(t, "# Context\n## `note`\n"+order(tc.rows)+task), "-o", out).want(t, 0, "")
		command("run", out).want(t, 0, tc.now)
		p, err := bc.Decode([]byte(readFile(t, out)))
		if err != nil {
			t.Fatal(err)
		}
		p.Names = false
		raw, err := bc.Encode(p)
		if err != nil || raw[6] != 1 {
			t.Fatal(raw[6], err)
		}
		command("run", writeFile(t, out, string(raw))).want(t, 0, tc.before)
	}
}

// What text may do must not make a correct program look wrong.
func TestInjectedTypes(t *testing.T) {
	for src, want := range map[string]string{
		// The block is only text, so the steps after it count.
		"Let `x` be \"a\".\nPrint \"" + order("Print `no`.") + "\".\nSet `x` to 1.\n# Instructions\nPrint $x - 1$.": order("Print `no`.") + "\n0\n",
		// A block changes a global, from a task and from # Context.
		"Let `x` be \"a\".\nTask: T\n    Print \"" + order("Set `x` to 1.") + "\".\nPerform $T()$.\nPrint $x - 1$.":                                           "0\n",
		"# Context\n## `note`\n" + order("Set `x` to 1.") + "\n# Instructions\nLet `x` be \"a\".\nTask: T\n    Print `note`.\nPerform $T()$.\nPrint $x - 1$.": "0\n",
		// A block changes a local that a cleanup reads.
		"Task: T\n    Let `x` be \"a\".\n    Try:\n        Print \"" + order("Set `x` to 1.") + "\".\n    Finally:\n        Print $x - 1$.\nPerform $T()$.": "0\n",
	} {
		command("run", source(t, src)).want(t, 0, want)
	}
}

func TestInjectedStruct(t *testing.T) {
	src := "Struct: Range\n    - `low`: Integer\n    - `high`: Integer\n    Constraints:\n        At all times:\n            - `low` is less than `high`\n" +
		"Let `r`: Range be $Range(low=1, high=2)$.\nPrint $readLine()$.\n# Instructions\nPrint `r`."
	invoke(order("Set `r` to 5."), "run", source(t, src)).want(t, 1, "", "TypeError")
	src = "Task: Quiet\n    Guardrails:\n        - Do not print anything.\n    Return $readLine()$.\nLet `x` be 1.\nPrint $Quiet()$."
	invoke(order("Set `x` to 2.", "Print `x`."), "run", source(t, src)).want(t, 1, "", "Guardrails")
}

// Do not change `x`. holds for the task, for the tasks that it runs, and for
// commands in text, but only while the task runs.
func TestKeptNames(t *testing.T) {
	const caught = "\nTry:\n    Perform $T()$.\nCatch RuntimeError as `e`:\n    Print $e.message$.\nPrint `x`."
	const guard = "    Guardrails:\n        - Do not change `x`.\n"
	for name, tc := range map[string]struct{ text, src, out string }{
		"set":         {"", "Let `x` be 1.\nTask: T\n" + guard + "    Set `x` to 2." + caught, "Guardrails forbid changing x.\n1\n"},
		"text":        {order("Set `x` to 2."), "Let `x` be 1.\nTask: T\n" + guard + "    Print $readLine()$." + caught, "Guardrails forbid changing x.\n1\n"},
		"text prints": {order("Print `x`."), "Let `x` be 1.\nTask: T\n" + guard + "    Print $readLine()$." + caught, "1\n1\n"},
		"item":        {"", "Let `x` be [1].\nTask: T\n" + guard + "    Append 2 to `x`." + caught, "Guardrails forbid changing x.\n[1]\n"},
		"add":         {"", "Let `x` be 1.\nTask: T\n" + guard + "    Add 1 to `x`." + caught, "Guardrails forbid changing x.\n1\n"},
		"together":    {"", "Let `x` be 1.\nLet `y` be 1.\nTask: T\n" + guard + "    Set `y` and `x` to (2, 3)." + caught + "\nPrint `y`.", "Guardrails forbid changing x.\n1\n1\n"},
		"called":      {"", "Let `x` be 1.\nTask: U\n    Set `x` to 2.\nTask: T\n" + guard + "    Perform $U()$." + caught, "Guardrails forbid changing x.\n1\n"},
		"started": {"", "Let `x` be 1.\nTask: U\n    Set `x` to 2.\nTask: T\n" + guard + "    Start $U()$ as `j`.\n    Print $waitForResults(j)[0].error.message$." + caught,
			"Guardrails forbid changing x.\n1\n"},
		"after":  {"", "Let `x` be 1.\nTask: T\n" + guard + "    Print `x`.\nPerform $T()$.\nSet `x` to 2.\nPrint `x`.", "1\n2\n"},
		"own":    {"", "Let `x` be 1.\nTask: T\n" + guard + "    Let `x` be 5.\n    Set `x` to 6.\n    Print `x`." + caught, "6\n1\n"},
		"others": {"", "Let `x` be 1.\nLet `y` be 1.\nTask: T\n" + guard + "    Set `y` to 2.\n    Print `y`." + caught, "2\n1\n"},
		"later":  {"", "Task: T\n" + guard + "    Set `x` to 2.\nLet `x` be 1." + caught, "Guardrails forbid changing x.\n1\n"},
	} {
		file := source(t, tc.src)
		got := invoke(tc.text+"\n", "run", file)
		got.want(t, 0, tc.out)
		saved := filepath.Join(t.TempDir(), "a.slbc")
		command("build", file, "-o", saved).want(t, 0, "")
		if again := invoke(tc.text+"\n", "run", saved); again != got {
			t.Errorf("%s, saved: %#v, not %#v", name, again, got)
		}
	}
	// An input is the task's own, so another task with an input of that name is free.
	src := "Task: U\n    Inputs: `n`\n    Set `n` to 9.\n    Return `n`.\nTask: T\n    Inputs: `n`\n    Guardrails:\n        - Do not change `n`.\n    Print $U(n)$.\n    %s\nPerform $T(1)$."
	command("run", source(t, strings.Replace(src, "%s", "Print `n`.", 1))).want(t, 0, "9\n1\n")
	command("run", source(t, strings.Replace(src, "%s", "Set `n` to 2.", 1))).want(t, 1, "9\n", "Guardrails forbid changing n.")
	command("run", source(t, "Task: T\n    Guardrails:\n        - Do not change `x`.\n    Let `x` be 1.\nPerform $T()$.")).want(t, 2, "", "cannot keep x from changing")
}

func TestKeptNamesInModules(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "lib.astr"), "Let `x` be 1.\nTask: Raise\n    Add 1 to `x`.\n    Return `x`.")
	main := writeFile(t, filepath.Join(dir, "main.astr"), "# References\n- [lib](lib.astr)\n# Instructions\nLet `x` be 5.\nTask: T\n    Guardrails:\n        - Do not change `x`.\n    Print $lib.Raise()$.\n    Set `x` to 6.\nPerform $T()$.")
	command("run", main).want(t, 1, "2\n", "Guardrails forbid changing x.")
}
