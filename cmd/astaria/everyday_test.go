package main

import (
	"fmt"
	"path/filepath"
	"testing"
)

const everyday = "# References\n- text\n- math\n- collections\n# Instructions\n"

func TestArithmeticCommands(t *testing.T) {
	runText(t, `Let ~x~ be 1.
Add 2 to ~x~.
Subtract 0.5 from ~x~.
If true, please add $x$ to ~x~.
Print ~x~.
Let ~d~ be {"a": [1, 2]}.
Add 5 to $d["a"][-1]$.
Print ~d~.`).want(t, 0, "5\n{\"a\": [1, 7]}\n")
	// An index with a side effect is evaluated once.
	runText(t, `Let ~n~ be 0.
Task: Next
  Set ~n~ to $n + 1$.
  Return 0.
Let ~xs~ be [10].
Add 1 to $xs[Next()]$.
Print ~n~, ~xs~.`).want(t, 0, "1[11]\n")
	for _, tc := range []struct{ body, kind string }{
		{"Let ~x~ be [1]. Add 2 to ~x~.", "TypeError"},
		{"Let ~x~ be \"a\". Add \"b\" to ~x~.", "TypeError"},
		{"Let ~x~ be 1. Subtract null from ~x~.", "TypeError"},
		{"Let ~x~: Integer be 1. Add 0.5 to ~x~.", "TypeError"},
		{"Let ~x~ be 9223372036854775807. Add 1 to ~x~.", "OverflowError"},
		{"Let ~d~ be {}. Add 1 to $d[\"a\"]$.", "KeyError"},
	} {
		runText(t, tc.body).fails(t, tc.kind)
	}
	reject(t, "Define ~x~ as a constant 1. Add 1 to ~x~.", "Add 1 to 2.", "Let ~x~ be 1. Add 1 from ~x~.", "Let ~x~ be 1. Subtract 1 to ~x~.")
	runText(t, `Struct: Range
  - ~low~: Integer
  - ~high~: Integer
  Constraints:
    At all times:
      - $low <= high$.
Let ~r~ be $Range(low=1, high=2)$.
Try:
  Add 5 to $r.low$.
Catch InvariantError:
  Print $r.low$.`).want(t, 0, "1\n")
	runText(t, "Let ~x~ be 1.\nAdd 1 to ~x~.\nSubtract 1 from ~x~.").want(t, 0, "")
}

func TestSortCommand(t *testing.T) {
	runText(t, `Let ~x~ be [3, 1.5, 2].
Let ~old~ be ~x~.
Sort ~x~.
Print ~x~, ~old~.
Sort ~x~ in descending order.
Print ~x~.
Define ~w~ as a constant ["b", "", "A"].
Sort ~w~ in ascending order.
Print ~w~.
Let ~d~ be {"a": []}.
Sort $d["a"]$.
Print ~d~.`).want(t, 0, "[1.5, 2, 3][3, 1.5, 2]\n[3, 2, 1.5]\n[\"\", \"A\", \"b\"]\n{\"a\": []}\n")
	for _, bad := range []string{`[1, "a"]`, `["a", 1]`, "[null]", "[[1]]", "(2, 1)", "3"} {
		runText(t, "Let ~x~ be "+bad+". Sort ~x~.").fails(t, "TypeError")
	}
	reject(t, "Let ~x~ be []. Sort ~x~ descending.", "Sort [2, 1].")
}

func TestAsk(t *testing.T) {
	file := source(t, astaria(`Ask "Name?" and call it ~a~.
Ask "Again: " and call it ~b~.
Ask "" and call it ~c~.
Print ~a~, ~b~, ~c~ separated by "/".`))
	invoke("Mina\n\n", "run", file).want(t, 0, "Name? Again: Mina//null\n")
	guard := "Task: T\n  Guardrails:\n    - %s\n  Ask \"Q\" and call it ~a~.\nPerform $T()$."
	for _, rule := range []string{"Do not print anything.", "Do not ask for user input."} {
		want := "Q "
		if rule == "Do not print anything." {
			want = ""
		}
		runText(t, fmt.Sprintf(guard, rule)).want(t, 1, want, "RuntimeError")
	}
	reject(t, `Ask "Q" and call ~a~.`, `Ask "Q".`)
}

func TestPrefixConditions(t *testing.T) {
	runText(t, `Let ~s~ be "abc".
If ~s~ starts with "a" and ~s~ ends with "bc", print 1.
If ~s~ does not start with "b", print 2.
If ~s~ must not end with "b", print 3.
If ~s~ must start with "", print 4.
Print $s starts with "b" or s ends with "c"$, $s does not start with "a"$, $s does not end with "a"$.`).want(t, 0, "1\n2\n3\n4\ntruefalsetrue\n")
	runText(t, "If 1 starts with \"1\", print 1.").fails(t, "TypeError")
	reject(t, "If \"a\" starts \"a\", print 1.", "If \"a\" does start with \"a\", print 1.", "Print $\"a\" must start with \"a\"$.")
}

func TestEverydayFunctions(t *testing.T) {
	for _, tc := range []struct{ expr, want string }{
		{`text.join([1, "b", null], ", ")`, "1, b, null"}, {`text.join((), "x")`, ""},
		{`text.split("a,,b,", ",")`, `["a", "", "b", ""]`}, {`text.split("", ",")`, `[""]`}, {`text.split(" a  b ")`, `["a", "b"]`},
		{`text.trim("  a b ") + "."`, "a b."}, {`text.lower("ÀB")`, "àb"}, {`text.upper("àb한")`, "ÀB한"},
		{"math.max(1, 2.5, 2)", "2.5"}, {"math.min([3, 2])", "2"}, {"math.max(...(1, 4))", "4"}, {"math.max(7)", "7"},
		{"math.abs(-3)", "3"}, {"math.abs(-1.5)", "1.5"},
		{"math.round(2.5)", "3"}, {"math.round(-2.5)", "-3"}, {"math.round(2.4)", "2"}, {"math.round(7)", "7"},
		{"math.round(2.675, 2)", "2.68"}, {"math.round(1.5, 0)", "2"}, {"math.round(-0.04, 1)", "0"}, {"math.round(1e300, 2)", "1e+300"},
		{`collections.keys({"b": 1, 2: 3})`, `["b", 2]`}, {"collections.keys({})", "[]"}, {`length({"a": 1, "b": 2})`, "2"},
	} {
		runText(t, everyday+"Print $"+tc.expr+"$.").want(t, 0, tc.want+"\n")
	}
	for _, tc := range []struct{ expr, kind string }{
		{`text.split("a", "")`, "ValueError"}, {`text.join("ab", ",")`, "TypeError"}, {`text.trim(1)`, "TypeError"},
		{"math.max([])", "ValueError"}, {`math.max(1, "a")`, "TypeError"}, {`math.min(["a"])`, "TypeError"},
		{"math.abs(-9223372036854775807 - 1)", "OverflowError"}, {"math.round(1e300)", "OverflowError"},
		{"math.round(1.5, 16)", "ValueError"}, {`math.round("1")`, "TypeError"}, {"collections.keys([1])", "TypeError"},
	} {
		runText(t, everyday+"Print $"+tc.expr+"$.").fails(t, tc.kind)
	}
}

func TestComparisonHints(t *testing.T) {
	for cond, hint := range map[string]string{
		"~x~ is 5": `Write "is equal to"`, "~x~ is not \"a\"": `Write "is not equal to"`, "~x~ is ~x~": `Write "is equal to"`,
		"~x~ must be 5": `Write "must be equal to"`, "~x~ must not be 5": `Write "must not be equal to"`, "~x~ is the same as 5": `Write "is equal to"`,
		"$x = 5$": "with ==", "$x is 5$": "with ==", "$x equals 5$": "with ==", "~x~ == 5": "only works inside", "~x~ = 5": "does not compare", "~x~ is big": `unknown condition "big"`,
	} {
		runText(t, "Let ~x~ be 5.\nIf "+cond+", print 1.").want(t, 2, "", hint)
	}
}

// Every new operation keeps its result when compiled to bytecode.
func TestEverydayBytecode(t *testing.T) {
	file := source(t, astaria(everyday+`Ask "Q" and call it ~a~.
Let ~x~ be [2, 1].
Sort ~x~. Add 1 to $x[0]$.
Print ~x~, $a starts with "h"$, $math.round(1.5)$, $text.split("a,b", ",")$.`))
	path := filepath.Join(t.TempDir(), "out.slbc")
	command("build", file, "-o", path).want(t, 0, "")
	for _, f := range []string{file, path} {
		invoke("hi\n", "run", f).want(t, 0, "Q [2, 2]true2[\"a\", \"b\"]\n")
	}
}
