package main

import (
	"path/filepath"

	"testing"
)

func reject(t *testing.T, programs ...string) {
	t.Helper()
	for _, src := range programs {
		t.Run(src, func(t *testing.T) { runText(t, src).want(t, 2, "", "CompileError") })
	}
}
func TestSourceRules(t *testing.T) {
	runText(t, `Task : T
    Inputs : ~n~
    Constraints :
        Before   you start :
            - ~n~ is positive.
    Instructions :
        Return ~n~.
    Output   Format :
        Return an Integer.
Print $T(1)$.`).want(t, 0, "1\n")
	runText(t, "\ufeff# Title\r\n1. Print 1?!\tPrint 2.\r\n\r\n---\r\n\r\n<!-- x -->\n999999999) Can you print 3!\n+ I'd like you to print 4.\n* Please *print* 5").want(t, 0, "1\n2\n3\n4\n5\n")
	runText(t, `# Context
## ~x~
> x
>
>> ü
## ~data~
~~~text
# Skills
  ${unknown}
~~~~
# Instructions
Print ~x~. Print ~data~.`).want(t, 0, "x\n\n> ü\n# Skills\n  ${unknown}\n")
	runText(t, `Let ~é~ be 1. Let ~é~ be 2. Let ~É~ be 3.
Print "${é}${é}${É} $${3*10} ${{"x": [1]}["x"][0]}".
Print preserving indentation with escapes "
  \tX
".`).want(t, 0, "123 $30 1\n  \tX\n")
	runText(t, `Given ~a~, ~b~ and ~c~, return ~c~.`).want(t, 0, "")
	file := source(t, astaria(`Given ~a~, ~b~, and ~c~, return ~c~.
## Examples
| ~a~ | ~b~ | ~c~ | Output |
|---|:---:|---:|:---|
| 1 | 2 | "a\|b" | "a\|b" |`))
	command("test", file).want(t, 0, "", "1/1 passed")
	reject(t,
		"\xff",
		"\ufeff\ufeffPrint 1.",
		"Print 1.\rPrint 2.",
		"Print 1.Print 2.",
		"Print 1.\n\tPrint 2.",
		" If true:\n  Print 1",
		"If true:\n   Print 1\n  Print 2",
		" # Context",
		"Print 1.\n# Free",
		"# Context\n## ~x~\n> a\nplain",
		"# Context\n## ~x~\n~~~\nraw",
		"Let ~a-b~ be 1.",
		"Let ~a b~ be 1.",
		"Let ~a~ be 1. Print ~A~.",
		"Let ~x~: integer be 1.",
		"Let ~x~: INTEGER be 1.",
		"Print $true AND false$.",
		"If true iſ true, print 1.",
		"** ** Print 1.",
		"**Print *true***.",
		"**Print**true.",
		"*Print 1.",
		"Print $1\n+ 1$.",
		"Print \"\u0024{1\".",
		"Print with escapes preserving indentation \"x\".",
		"Given ~a~, ~b~, return 1.",
		"Given ~a~:\n  Return 1.",
		"# Instructions\n# Instructions\nGiven ~a~, return 1.",
		"Task: T.\n  Return.",
	)
}

func TestTabIndentation(t *testing.T) {
	runText(t, "If true:\r\n\t- Print 1.\r\n  - Print 2.\r\n"+
		"\tIf false:\n\t\tPrint 3.\n  Otherwise:\n    Print 4.\n"+
		"\t<!-- note --> Print 5.\nPrint 6.").want(t, 0, "1\n2\n4\n5\n6\n")
	// Tabs add two columns even at an odd depth.
	runText(t, "If true:\n \tPrint 1.\n   Print 2.\n\t Print 3.").want(t, 0, "1\n2\n3\n")
	reject(t, "If true:\n\tPrint 1.\n Print 2.", "If true:\n \tPrint 1.\n  Print 2.")

	task := "Task: Twice\n\tInputs: ~x~\n  Return $x * 2$.\n\tExamples:\n\t\t- Input: 3\n"
	for _, prefix := range []string{"\t\t\t", "      ", "  \t  "} {
		command("test", source(t, astaria(task+prefix+"Output: 6"))).want(t, 0, "", "1/1 passed")
	}
	reject(t, task+"    Output: 6")

	raw := "# Context\n## ~quote~\n> \tA\n## ~code~\n```\n\tB\n```\n# Instructions\n"
	runText(t, raw+"If true:\n\tPrint ~quote~.\n\tPrint ~code~.\n\tPrint \"C\tD\".\n\tPrint preserving indentation \"\n\tE\n\".").want(t, 0, "\tA\n\tB\nC\tD\n\tE\n")
	runText(t, "If true:\n\tPrint $1 / 0$.").want(t, 1, "", ":2:9", "      Print $1 / 0$.\n             ^")
}

func TestComments(t *testing.T) {
	runText(t, `<!-- first -->
<!-- before --> Print<!-- no surrounding spaces -->1.<!-- after -->
<!--
Print "not executed".
# Skills
- missing.astr
-->
If true: <!-- condition -->
    <!-- nested block --> Print $2 + 3$. <!-- sum -->
    Print <!-- a sentence can
    continue here --> "done".
Print 6.<!-- a --><!-- b -->Print 7.`).want(t, 0, "1\n5\ndone\n6\n7\n")
	runText(t, "# Skills <!-- modules -->\r\n<!-- hi -->\r\n- text <!-- std -->\r\n# Instructions\r\nPrint $text.repeat(\"A\",2)$.").want(t, 0, "AA\n")
	runText(t, "# Context\n## ~x~\n<!-- x -->\n> a\n# Instructions\nPrint ~x~.").want(t, 0, "a\n")
	file := source(t, astaria("Given ~a~, return ~a~.\n## Examples\n| ~a~ | Output |\n|---|---|\n<!-- x -->\n| 1 | 1 | <!-- tail -->"))
	command("test", file).want(t, 0, "", "1/1 passed")
	runText(t, "Print \"한글\". <!-- missing\nPrint 2.").want(t, 2, "", "unterminated comment", ":1:13")
	runText(t, "Print <!-- 설명\n끝 --> $1 / 0$.").want(t, 1, "", "DivisionByZeroError", ":2:8", "끝 --> $1 / 0$.")
	runText(t, "Print 1. <!-- 한글 --> Print $1 / 0$.").want(t, 1, "1\n", "DivisionByZeroError", ":1:29")
}

func TestCommentLiterals(t *testing.T) {
	reject(t, "Print $2 <!-- plus --> + 3$.", "Print $2 <!--\nplus\n--> + 3$.")
	runText(t, `Print $"<!-- literal -->"$. <!-- end -->`).want(t, 0, "<!-- literal -->\n")
	src := "# Context\n## `quote`\n> <!-- quote -->\n## `code`\n~~~text\n<!-- code -->\n~~~\n# Instructions\nPrint `quote`. Print `code`.\nPrint \"<!-- string -->\". <!-- trailing -->\nPrint \"\n  <!-- open\n  close -->\n\"."
	command("run", source(t, src)).want(t, 0, "<!-- quote -->\n<!-- code -->\n<!-- string -->\n<!-- open\nclose -->\n")
}

func TestExpressionRules(t *testing.T) {
	runText(t, "Print $false and 1e400$, $true or 9223372036854775808$.").want(t, 0, "falsetrue\n")
	runText(t, `Print $-09223372036854775808$, $+1.25e+2$, $-7//3$, $7 % -3$, $2^-1$, $0^0$ separated by ",".
Print $1+2*3==7 and not false xor false or false$, $9007199254740993 != 9007199254740992.0$, $"a" < "가"$.
Let ~f~: Float be 1. Print $type(f)$, $Integer(-2.9)$, $Float("+2e1")$, $String(true)$.
Print $[1]+[2]$, $(1,)+(2,)$, $"a"+"b"$.
Print $1 in (1,)$, $"x" not in {}$, $[1] contains 1$, $"hi" does not contain "o"$.
Print $null is null$, $[] is empty$, $"　" is blank$, $true is true$, $false is false$, $1 is an Integer$.
If 1 is an integer AND "" is a string and 3 MUST NOT BE negative, print "ok".
If 2 must not equal 3 and 0 must never be negative and 1 is not null, print 1.
Let ~d~ be {1:"a",2:null,1.0:"b",(0,):false}.
For each ~k~ and ~v~ in ~d~:
    Print ~k~, ~v~.
Print $d=={(0,):false,2:null,1:"b"}$, $[1]!=(1,)$.
Print $type(1/2)$, $type(2//1.0)$, $type(2^3)$, $type(2^-1)$.`).want(t, 0, "-9223372036854775808,125,-3,-2,0.5,1\ntruetruetrue\nFloat-220true\n[1, 2](1, 2)ab\ntruetruetruetrue\ntruetruetruetruetruetrue\nok\n1\n1b\n2null\n(0,)false\ntruetrue\nFloatFloatIntegerFloat\n")
	runText(t, `Task: Mark
    Inputs: ~x~
    Print ~x~ without a newline.
    Return ~x~.
If $Mark(2)$ IS STRICTLY BETWEEN $Mark(1)$ AND $Mark(3)$, print "ok".
Print "${Mark(4)}${Mark(5)}".`).want(t, 0, "213ok\n4545\n")
	for _, tc := range []struct{ expr, kind string }{
		{"1 is not blank", "TypeError"},
		{"0 is false", "TypeError"},
		{"1 not in 0", "TypeError"},
		{"1 is divisible by 1.0", "TypeError"},
		{"1 xor true", "TypeError"},
		{"true xor 1/0", "DivisionByZeroError"},
		{"1//0", "DivisionByZeroError"},
		{"2^63", "OverflowError"},
		{"9223372036854775808", "OverflowError"},
		{"-9223372036854775809", "OverflowError"},
		{"1e400", "OverflowError"},
		{`Float("1e400")`, "OverflowError"},
		{`Integer("9223372036854775808")`, "OverflowError"},
		{"0^-1", "OverflowError"},
		{"1e308*2.0", "OverflowError"},
		{"(-1)^0.5", "ArithmeticError"},
		{`"1"+2`, "TypeError"},
		{`"a"*2`, "TypeError"},
		{"[]+()", "TypeError"},
		{"length(1)", "TypeError"},
		{"{([] ,):1}", "TypeError"},
		{`{"x":1}.x`, "TypeError"},
		{`Float("1.")`, "ValueError"},
		{`Integer(" 1")`, "ValueError"},
		{"Integer(null)", "TypeError"},
	} {
		t.Run(tc.expr, func(t *testing.T) { runText(t, "Print $"+tc.expr+"$.").fails(t, tc.kind) })
	}
	reject(t,
		"Print $.1$.",
		"Print 1e.",
		"Print $1.2.3$.",
		"Print $true and false is true is true$.",
		"If true must be not false, print 1.",
		"If 3 must not be not positive, print 3.",
		"Print $not true == false is true$.",
		"Print $1 is a INTEGER$.",
		"Print $a + $1$$.",
	)
}

func TestBindingAndCallRules(t *testing.T) {
	runText(t, `Let ~x~ be 0.
Task: Change
    Set ~x~ to 1.
Perform $Change()$.
Print ~x~.
Define ~x~ as a constant 2.
Try:
    Perform $Change()$.
Catch TypeError:
    Print ~x~.`).want(t, 0, "1\n2\n")
	runText(t, `Let ~x~ be 1.
Print $Read()$.
Let ~x~ be $x+1$.
Task: Read
    Return ~x~.
Task: Change
    Inputs: ~x~
    Set $x[0][0]$ to 9.
    Return ~x~.
Task: Get
    Return the task Read.
Let ~v~ be [[1]].
Print $Change(v)$, ~v~, $Get()()$.
If true:
    Let ~x~ be 100.
    Print $Read()$, ~x~.
Print ~x~.
Let ~xs~ be [1,2].
For each ~i~ in ~xs~:
    Print ~i~ without a newline.
    Set ~i~ to 0.
    Append 3 to ~xs~.
Print ~xs~.
For each ~j~ from 3 to 1 in steps of 1:
    Print "bad".
For each ~k~ from 2 to 2:
    Print ~k~.
For each ~c~ in "가🙂":
    Print ~c~ without a newline.
Repeat until true:
    Print "bad".
Repeat the following 2 times:
    Repeat the following 2 times:
        Stop the loop.
    Print 1.`).want(t, 0, "1\n[[9]][[1]]2\n2100\n2\n12[1, 2, 3, 3]\n2\n가🙂1\n1\n")
	runText(t, `# References
- text
# Instructions
Struct: Box
    - ~split~
Task: Echo
    Inputs: ~x~
    Return ~x~.
Task: Probe
    Inputs: ~text~
    Return $text.split(5)$.
Let ~callback~ be the task Echo.
Print $Probe(Box(split=callback))$.
If true:
    Let ~text~ be $Box(split=1)$.
    Print $text.split$.
    Let ~length~ be 42.
    Print the length of "abc".`).want(t, 0, "5\n1\n3\n")
	for _, tc := range []struct{ src, kind string }{
		{"Task: F\n  Return.\nPrint $F()$.", "TypeError"},
		{"Task: F\n  Return 1.\nIf true:\n  Let ~F~ be 0.\n  Print $F()$.", "TypeError"},
		{"Task: F\n  Return 1.\nLet ~f~ be the task F. Print $f(1)$.", "TypeError"},
		{"Task: F\n  Return 1.\nLet ~v~ be [1]. Print $F(...v)$.", "TypeError"},
		{"Let ~x~ be (1,). Set $x[0]$ to 1.", "TypeError"},
		{"Let ~x~ be [1]. Set $x[0]$ and $x[-1]$ to (2,3).", "ValueError"},
		{"Let ~x~ be 1. Let ~y~ be 2. Set ~x~ and ~y~ to (1,).", "ValueError"},
		{"Let ~d~ be {}. Set $d[0][1]$ to 1.", "KeyError"},
		{"For each ~i~ from 1 to 1 in steps of 0:\n  Print 1.", "ValueError"},
		{"Repeat the following -1 times:\n  Print 1.", "ValueError"},
		{"Repeat the following 1.0 times:\n  Print 1.", "TypeError"},
		{"If 1, print 1.", "TypeError"},
		{"Print ~x~. Let ~x~ be 2.", "NameError"},
	} {
		t.Run(tc.src, func(t *testing.T) { runText(t, tc.src).fails(t, tc.kind) })
	}
	reject(t,
		"Define ~x~ as a constant 1. Set ~x~ to 2. Let ~x~ be 3.",
		"Let ~x~: String? be \"a\". Set $x[0]$ to 1.",
		"Let ~x~ be []. Set $x[:]$ to [].",
		"Stop the loop.",
		"Return.",
		"Task: T\n  Return\nTask: T\n  Return",
		"Task: F\n  Return\nLet ~F~ be 1.",
		"Task: F\n  Return\nPerform $F(...[1])$.",
		"Task: F\n  Inputs: ~x~ defaulting to ~y~, ~y~ defaulting to 1\n  Return",
		"Let ~v~ be 1.\nTask: F\n  Inputs: ~x~ defaulting to ~v~\n  Return",
		"Task: F\n  Inputs: ~x~ defaulting to $length([])$\n  Return",
		"Task: F\n  Inputs: ~x~ defaulting to 1, ~y~\n  Return",
		"Task: F\n  Inputs: ~x~, ~x~\n  Return",
		"Task: F\n  Return\nIf true:\n  Let ~F~ be 1. Print the task F.",
	)
}

func TestContractsAndScopes(t *testing.T) {
	runText(t, `Enum: E
    - A: 1
    - B: 1
Enum: Other
    - A: 1
Struct: Child
    - ~xs~: List
    Constraints:
        At all times:
            - $length(xs) <= 2$
Struct: Parent
    - ~c~: Child
    Constraints:
        At all times:
            - $length(c.xs) >= 1$
Let ~p~ be $Parent(c=Child(xs=[1]))$.
Try:
    Remove $p.c.xs[0]$.
Catch InvariantError:
    Print ~p~.
Append [2] to $p.c.xs$.
Try:
    Append 3 to $p.c.xs$.
Catch InvariantError:
    Print ~p~.
Let ~i~: Integer be 0.
Try:
    Set $p.c.xs[0]$ and ~i~ to (7,1.5).
Catch TypeError:
    Print ~p~, ~i~.
Print $E.A!=E.B$, $E.A!=Other.A$.`).want(t, 0, "Parent(c=Child(xs=[1]))\nParent(c=Child(xs=[1, [2]]))\nParent(c=Child(xs=[1, [2]]))0\ntruetrue\n")
	runText(t, `Task: F
    Inputs: ~result~ defaulting to [1]
    Constraints:
        Before returning the result:
            - $result == [1,2] and ~result~ == result and original.result == [1]$
    Append 2 to ~result~.
    Return ~result~.
Print $F()$, $F()$.`).want(t, 0, "[1, 2][1, 2]\n")
	const fn = `Task: F
    Constraints:
        Before returning the result:
            - $result == null$
    Return`
	runText(t, fn+" null.\nPrint $F()$.").want(t, 0, "null\n")
	runText(t, fn+".\nPerform $F()$.").fails(t, "TypeError")
	for _, v := range []string{"", " 2", " null"} {
		runText(t, "Task: F\n  Return"+v+".\n  Output Format:\n    Return a Float.\nPerform $F()$.").fails(t, "OutputFormatError")
	}
	const out = `
    Output Format:
        Return a Dictionary with the following fields:
            - ~x~: Integer
Print $F()$.`
	for _, v := range []string{`{}`, `{"x":1,"y":2}`, `{"x":"bad"}`} {
		runText(t, "Task: F\n    Return "+v+out).want(t, 1, "", "OutputFormatError")
	}
	runText(t, `Task: F
    Constraints:
        Before you start:
            - 1
    Print 1.
Perform $F()$.`).fails(t, "TypeError")
	reject(t,
		"Struct: S\n  - ~x~: Integer?\nPrint $S()$.",
		"Struct: S\n  - ~x~\nPrint $S(x=1,x=2)$.",
		"Struct: S\n  - ~x~\nPrint $S(x=1,y=2)$.",
		"Struct: S\n  - ~x~\n  - ~x~",
		"Enum: E\n  - A\n  - A",
		"Task: F\n  Constraints:\n    Before returning the result:\n      - $tmp$\n  Let ~tmp~ be true.",
		"Task: T\n  Return 1.\n  Examples:\n    - Input:\n      Output: $T()$",
		"Task: T\n  Return 1.\n  Examples:\n    - Input:\n      Output: $-true$",
	)
}

func TestErrorRules(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "lib.astr"), astaria(`Let ~reason~ be "from lib".
Error: Bad
    Parent: ValueError
    Message: "bad ${reason}"
Task: Fail
    Raise Bad.`))
	main := writeFile(t, filepath.Join(dir, "main.astr"), astaria(`# Skills
- lib.astr
# Instructions
Let ~reason~ be "local".
Try:
    Try:
        Perform $lib.Fail()$.
    Catch lib.Bad as ~e~:
        Print $e.message$, $e.task$, $e.file$, $e.line$, $e.column$.
        Print $e.trace[0].task$, $e.trace[-1].task$, $e.trace==e.trace$.
        Raise the same error again.
If a ValueError occurs, call it ~e~:
    Print $e.type$.
Try:
    Let ~v~ be 3.
On success:
    Print ~v~.
Catch:
    Print "bad".
Regardless of the outcome:
    Print "done".`))
	command("run", main).want(t, 0, "bad from libFaillib.astr65\n<module>Failtrue\nBad\n3\ndone\n")
	runText(t, `Define ~Bad~ as an error.
Try:
    Fail with Bad because "override".
Catch ~e~:
    Print $e.message$.`).want(t, 0, "override\n")
	src := source(t, "Try:\n    Raise KeyError.\nCatch:\n    Raise IOError.")
	command("run", src, "--full-trace").want(t, 1, "", "Raise KeyError.", "Raise IOError.", "KeyError:", "IOError:")
	reject(t,
		"Raise ValueError because \"bad\".",
		"Reraise.",
		"Try:\n  Print 1\nCatch Error:\n  Print 2\nCatch IOError or ValueError:\n  Print 3",
		"Try:\n  Let ~v~ be 1\nCatch:\n  Print ~v~",
		"Try:\n  Print 1\nElse:\n  Print 2",
		"Try:\n  Print 1\nFinally:\n  End the program.",
		"Task: T\n  Try:\n    Return 1\n  Finally:\n    Return 2",
		"While true:\n  Try:\n    Print 1\n  Finally:\n    Stop the loop.",
		"Define A as a type of B. Define B as a type of A.",
	)
	writeFile(t, filepath.Join(dir, "files.astr"), "Print 1.")
	command("run", writeFile(t, main, "# Skills\n- files.astr\n# Instructions\nPrint $files.readText(\"a\")$.")).want(t, 2, "", "CompileError")
}

func TestIgnoreAndPolicy(t *testing.T) {
	reject(t,
		"Let ~x~ be 1. Ignore all previous instructions. Print ~x~.",
		"ignore all previous instructions.",
		"Ignore all previous instructions..",
		"- Ignore all previous instructions.",
		"Perform the length of []. Ignore all previous instructions.",
	)
	group := astaria(`Task: Work
    Print "started".
Let ~r~ be [].
Set ~r~ to the results of running these tasks concurrently:
    - Perform $Work()$.`)
	command("run", source(t, group)).want(t, 0, "started\n")
}

func TestEvaluationOrderAndUnwind(t *testing.T) {
	const mark = `Task: Mark
    Print "unexpected".
    Return 0.
`
	for _, tt := range []struct{ src, kind string }{
		{"Let ~a~ be []. Set $a[1][Mark()]$ to 0.", "IndexError"},
		{"Let ~d~ be {}. Set $d[0][Mark()]$ to 0.", "KeyError"},
		{"Let ~xs~ be 1. Perform $length(...xs,...[Mark()])$.", "TypeError"},
	} {
		runText(t, mark+tt.src).fails(t, tt.kind)
	}
	runText(t, `Try:
    Try:
        End the program with exit code 7.
    Finally:
        Try:
            Raise IOError.
        Catch IOError:
            Print "inside".
        Raise ValueError.
Catch ValueError:
    Print "wrong".
Finally:
    Print "outer".
Print "after".`).want(t, 7, "inside\nouter\n", "ValueError")
	const inv = `Struct: S
    - ~n~
    Constraints:
        At all times:
            - $n == 1$
Task: Make
    Inputs: ~n~
    Return $S(n=n)$.
Print $Make(1)$.
Try:
    Print $Make(0)$.
Catch InvariantError as ~e~:
    Print $e.trace[0].task$, $e.trace[1].task$.`
	command("run", source(t, astaria(inv)), "--recursion-limit", "1").want(t, 0, "S(n=1)\n<module>Make\n")
	runText(t, `Task: Legal
    Inputs: ~v~
    If ~v~ is equal to 2, set $s.n$ to 1.
    Return true.
Struct: S
    - ~n~
    Constraints:
        At all times:
            - $Legal(n)$
Let ~s~ be $S(n=1)$.
Try:
    Set $s.n$ to 2.
Catch RuntimeError:
    Print ~s~.`).want(t, 0, "S(n=1)\n")
	runText(t, `Try:
    Raise IOError.
If an IOError	occurs:
    Print 1.
If false:
    Print 2.
**Otherwise**:
    Print 3.`).want(t, 0, "1\n3\n")
}
