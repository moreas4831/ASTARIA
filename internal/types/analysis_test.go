package types_test

import (
	"bufio"
	"io"
	"strings"
	"testing"

	"astaria/internal/compiler"
	"astaria/internal/types"
	"astaria/internal/vm"
)

// look checks a program and runs it, without anything in between.
func look(t *testing.T, src string) ([]*types.Failure, *vm.Fault) {
	t.Helper()
	src = strings.ReplaceAll(src, "~", "`")
	d, err := compiler.Read("Example.astr", &compiler.Options{Source: &src})
	if err != nil || d.Program == nil {
		t.Fatalf("%v\n%s", err, src)
	}
	_, fault := vm.Run(d.Program, vm.Options{In: bufio.NewReader(strings.NewReader("5\n")), Out: io.Discard, Err: io.Discard, Limit: 100})
	return types.Check(d.Program), fault
}

// TestCertain has steps that never work. The machine has to agree on the error
// and on the line.
func TestCertain(t *testing.T) {
	for _, src := range []string{
		"Let ~a~ be \"20\".\nPrint $a + 1$.",
		"Ask \"?\" and call it ~a~.\nPrint $a + 1$.",
		"Let ~a~ be 1.\nIf $a > 0$:\n  Set ~a~ to \"x\".\nOtherwise:\n  Set ~a~ to [].\nPrint $a * 2$.",
		"Let ~a~ be [\"1\", \"2\"].\nFor each ~x~ in ~a~:\n  Print $x * 2$.",
		"Let ~a~ be [].\nAppend \"1\" to ~a~.\nPrint $a[0] - 1$.",
		"Let ~a~ be {\"x\": \"1\"}.\nPrint $a[\"x\"] - 1$.",
		"Let ~a~: Integer be \"3\".",
		"Let ~a~: Integer be 3.\nSet ~a~ to 1.5.",
		"Task: Half\n  Inputs: ~x~\n  Return $x / 2$.\nPrint $Half(4)$.\nPrint $Half(\"4\")$.",
		"Task: Outer\n  Inputs: ~x~\n  Return $Inner(x)$.\nTask: Inner\n  Inputs: ~y~\n  Return $-y$.\nPrint $Outer(\"4\")$.",
		"Task: Name\n  Return \"x\".\nPrint $Name() * 2$.",
		"Task: Say\n  Print 1.\nPrint $Say()$.",
		"Struct: Point\n  - ~x~: Integer\nLet ~p~ be $Point(x=1)$.\nPrint $p.y$.",
		"Struct: Point\n  - ~x~: Integer\nLet ~p~ be $Point(x=\"1\")$.",
		"Struct: Point\n  - ~x~: Integer\nLet ~p~ be $Point(x=1)$.\nSet $p.x$ to \"a\".",
		"Struct: Point\n  - ~x~: String\nLet ~p~ be $Point(x=\"1\")$.\nPrint $p.x * 2$.",
		"Define ~rate~ as a constant \"0.1\".\nTask: Tax\n  Return $rate * 2$.\nPrint $Tax()$.",
		"Try:\n  Print $\"a\" - 1$.\nCatch ValueError:\n  Print 1.",
		"Try:\n  Print 1.\nFinally:\n  Print 2.\nPrint $\"a\" - 1$.",
		"If 1, print 1.",
		"Repeat \"3\" times:\n  Print 1.",
		"Let ~a~ be 3.\nSort ~a~.",
		"Let ~a~ be null.\nPrint $a + 1$.",
		"Print 1, 2 separated by 3.",
		"Task: F\n  Return \"a\".\n  Output Format:\n    Return an Integer.\nPrint $F()$.",
		"Task: F\n  Return \"a\".\n  Output Format:\n    - ~x~: Integer\nPrint $F()$.",
	} {
		list, fault := look(t, src)
		if len(list) == 0 || fault == nil {
			t.Errorf("found %d, ran into %v\n%s", len(list), fault, src)
			continue
		}
		if at := fault.Trace[len(fault.Trace)-1]; list[0].Fault.Kind != fault.Kind || !strings.HasPrefix(fault.Kind, "Type") && fault.Kind != "OutputFormatError" || list[0].At.Pos.Line != fault.Trace[0].Line && list[0].At.Pos.Line != at.Line {
			t.Errorf("found %v on line %d, ran into %v at %v\n%s", list[0].Fault, list[0].At.Pos.Line, fault, fault.Trace, src)
		}
	}
}

// TestPossible has programs that work, or that only fail for some values.
func TestPossible(t *testing.T) {
	const tries = "Task: Bad\n  Return $\"a\" - 1$.\n"
	for _, src := range []string{
		"Let ~a~ be 1.\nIf $a > 5$:\n  Set ~a~ to \"x\".\nPrint $a + 1$.",
		"Let ~a~ be \"1\".\nIf ~a~ is an Integer:\n  Print $a + 1$.",
		"Let ~a~ be \"1\".\nIf $type(a) == type(1) and a > 1$, print 1.",
		"Let ~best~ be null.\nFor each ~x~ in [3, 5]:\n  If ~best~ is null or $x > best$:\n    Set ~best~ to ~x~.\nPrint $best + 1$.",
		"Let ~a~ be null.\nIf ~a~ is not null, print $a + 1$.",
		"Let ~a~ be \"1\".\nRepeat 2 times:\n  If ~a~ is equal to 1, print $a + 1$.\n  Set ~a~ to 1.",
		"Try:\n  Print $\"a\" - 1$.\nCatch TypeError:\n  Print 1.",
		"Try:\n  Print $\"a\" - 1$.\nCatch Error:\n  Print 1.",
		tries + "Try:\n  Print $Bad()$.\nCatch TypeError:\n  Print 1.",
		tries + "Task: Middle\n  Return $Bad()$.\nTry:\n  Print $Middle()$.\nCatch TypeError:\n  Print 1.",
		tries + "Let ~f~ be the task Bad.\nTry:\n  Print $f()$.\nCatch TypeError:\n  Print 1.",
		tries + "Start $Bad()$ as ~job~.\nWait for ~job~.",
		"Let ~a~ be \"1\".\nTask: Fix\n  Set ~a~ to 1.\nPerform $Fix()$.\nPrint $a + 1$.",
		"Let ~a~ be \"1\".\nTask: Use\n  Return $a + 1$.\nLet ~a~ be 1.\nPrint $Use()$.",
		"Task: Show\n  Inputs: ~kind~, ~x~\n  If ~kind~ is equal to \"n\", return $x + 1$.\n  Return ~x~.\nPrint $Show(\"t\", \"a\")$.",
		"Task: Twice\n  Inputs: ~x~\n  If ~x~ is a String, return ~x~.\n  Return $x * 2$.\nPrint $Twice(\"a\")$, $Twice(2)$.",
		"Task: Down\n  Inputs: ~n~\n  If $n == 0$, return \"end\".\n  Return $Down(n - 1)$.\nPrint $Down(3)$.",
		"Task: Stop\n  Inputs: ~x~\n  Raise ValueError with \"no\".\n  Return $x + 1$.\nTry:\n  Print $Stop(\"a\")$.\nCatch ValueError:\n  Print 1.",
		"Let ~xs~ be [1, \"a\"].\nPrint $xs[0] + 1$.",
		"Let ~d~ be {\"a\": 1, \"b\": \"c\"}.\nPrint $d[\"a\"] + 1$.",
		"Let ~x~: Float be 1.\nPrint $x / 2$.",
		"Let ~x~: String? be null.\nSet ~x~ to \"a\".\nPrint $x + \"b\"$.",
		"Print $false and \"a\" - 1 > 0$.",
		"Struct: Box\n  - ~x~: Integer\nTask: F\n  Return $Box(x=1)$.\n  Output Format:\n    - ~x~: Integer\nPrint $F()$.",
		"Print $2 ^ -1 + 0.5$, $[1] + [\"a\"]$, $(1,) + (2,)$.",
		"Task: Pick\n  Inputs: ~x~ defaulting to 3\n  Return $x + 1$.\nPrint $Pick()$, $Pick(1)$.",
		"Task: Sum\n  Inputs: any number of ~xs~\n  Let ~t~ be 0.\n  For each ~x~ in ~xs~:\n    Add ~x~ to ~t~.\n  Return ~t~.\nPrint $Sum()$, $Sum(1, 2)$, $Sum(...[3])$.",
		"Struct: Box\n  - ~x~\nLet ~b~ be $Box(x=\"a\")$.\nSet $b.x$ to 1.\nPrint $b.x + 1$.",
		"Task: Stop\n  Inputs: ~x~\n  Try:\n    Raise ValueError with \"no\".\n  Catch TypeError:\n    Print 1.\n  Return $x + 1$.\nTry:\n  Print $Stop(\"a\")$.\nCatch ValueError:\n  Print 1.",
		"Let ~a~ be \"x\".\nTry:\n  Set ~a~ to 1.\n  Raise ValueError.\nCatch ValueError:\n  Print $a + 1$.",
		"Let ~a~ be \"x\".\nTry:\n  Print 1.\nFinally:\n  Set ~a~ to 1.\nPrint $a + 1$.",
		"Let ~a~ be \"x\".\nWhile true:\n  Set ~a~ to 1.\n  Stop the loop.\nPrint $a + 1$.",
		"Let ~a~ be \"x\".\nFor each ~i~ from 1 to 2:\n  Try:\n    Set ~a~ to 1.\n    Skip to the next iteration.\n  Finally:\n    Print 2.\nPrint $a + 1$.",
	} {
		list, fault := look(t, src)
		if len(list) > 0 || fault != nil {
			t.Errorf("found %d, ran into %v\n%s", len(list), fault, src)
			for _, f := range list {
				t.Errorf("  line %d: %v", f.At.Pos.Line, f.Fault)
			}
		}
	}
}
