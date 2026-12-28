package main

import (
	"strings"
	"testing"
)

func TestEnglishPredicates(t *testing.T) {
	for _, cond := range []string{
		"2 equals 2", "2 is exactly 2", "2 is more than 1", "2 exceeds 1",
		"2 is greater than or equal to 2 or false", "2 is less than or equal to 2",
		"2 is no more than 2", "2 is no less than 2", "2 is above 1", "2 is below 3",
		"2 does not equal 1", "2 does not exceed 2", "2 must exceed 1", "2 must not exceed 2",
		"2 must not equal 3", "2 must not be exactly 3", "2 is not exactly 1",
		"2 must be no more than 2", "2 must be no less than 2", "2 must be more than 1",
		"2 must not be greater than or equal to 3", "2 is not less than or equal to 1",
		"2 is not above 2", "2 is not below 2", "2 is not more than 2",
		"0 is not positive", "0 is not negative", "0 must never be negative",
		"3 is not divisible by 2", "3 is not between 1 and 2", "3 is not strictly between 1 and 3",
		"true is not false", "false is not true", "true must not be false",
		"1 is in [1]", "1 is not in [2]", "1 is one of (1,2)", "1 is not one of []",
		"1 must be in [1]", "1 must not be in [2]", "1 must be one of [1]", "1 must not be one of (2,)",
		"[1] must contain 1", "[1] must not contain 2", `"a" is in "abc"`, `"k" is in {"k":1}`,
		"[0] is non-empty", "[0] is **NON-EMPTY**", "[0] must be non-empty", "1 is of type integer", "1 must be of type Integer",
		"1 is not of type string", "1 must not be of type String",
		"both 2 is between 1 and 3 and true", "neither false nor (true and false)",
		"BOTH true AND NEITHER false NOR false", "not (1 equals 2)",
		"not (both false and $1/0$)", "not (neither true nor $1/0$)",
		"not (2 exceeds 2)", "not (2 is above 2)", "not (2 is below 2)", "not (2 is more than 2)",
		"not (2 is no less than 3)", "not (2 is no more than 1)", "not (2 equals 3)",
	} {
		t.Run(cond, func(t *testing.T) { runText(t, "If "+cond+", display 1.").want(t, 0, "1\n") })
	}
	for _, cond := range []string{`"a" is one of "abc"`, `"x" must not be one of {"x":1}`, "1 is not one of 2", "1 is non-empty", "1 is not false", "both true and 1", "neither false nor 1"} {
		runText(t, "If "+cond+", print 1.").fails(t, "TypeError")
	}
	for _, cond := range []string{
		"1 must be not equal to 2", "1 must not be not empty", "1 is not no more than 1", "1 is not no less than 1",
		"1 is not non-empty", "[1] is non - empty", "[1] is non-emptyand true", "not not true", "1 should equal 1",
		"1 has to equal 1", "1 must equals 1", "both true or false", "neither true and false", "either true or false",
		"1 is one [1]", "1 is greater than or equal 2",
	} {
		reject(t, "If "+cond+", print 1.")
	}
	reject(t, "Print $1 equals 1$.", "Print $1 is one of [1]$.", "Print $both true and true$.")
	for _, cond := range []string{"1 exceeds 0", "1 must not be below 0", "1 is no less than 1"} {
		command("run", source(t, "If "+cond+", print 1.")).want(t, 0, "1\n")
	}
}

func TestNegatedFormulaPredicates(t *testing.T) {
	for _, tc := range []struct{ condition, want string }{
		{"3 is not divisible by 2", "true"},
		{"-6 is not divisible by 3", "false"},
		{"0 is not divisible by 3", "false"},
		{"true is not true", "false"},
		{"false is not true", "true"},
		{"false is not false", "false"},
		{"true is not false", "true"},
	} {
		t.Run(tc.condition, func(t *testing.T) {
			runText(t, "Print $"+tc.condition+"$.").want(t, 0, tc.want+"\n")
			runText(t, "If "+tc.condition+":\n  Print true.\nOtherwise:\n  Print false.").want(t, 0, tc.want+"\n")
		})
	}
	runText(t, `Let ~n~ be 5.
If $n is not divisible by 1 + 1 and true is not false$, print "${n is not divisible by 2}".`).want(t, 0, "true\n")
	for _, expr := range []string{"1 is not true", "null is not false", "1.5 is not divisible by 2", "1 is not divisible by 2.0"} {
		runText(t, "Print $"+expr+"$.").fails(t, "TypeError")
	}
	runText(t, "Print $3 is not divisible by 0$.").want(t, 1, "", "DivisionByZeroError")
	reject(t, "Print $1 is not positive$.", "Print $1 is not in [1]$.", "Print $1 is not divisible by$.")
}

func TestEnglishInstructions(t *testing.T) {
	runText(t, `Task: Hello
    Kindly display "Hello".
I want you to run $Hello()$.
I need you to repeat 2 times:
    For every ~n~ from 1 to 4:
        If ~n~ equals 1, continue to the next iteration.
        If ~n~ equals 3, exit the loop.
        Display ~n~.
For every ~x~ in [5]:
    Display ~x~.
Exit the program with exit code 7.
Display "unreachable".`).want(t, 7, "Hello\n2\n2\n5\n")
	for _, arm := range []string{"If successful", "If no errors occur"} {
		runText(t, `Try the following:
    Print 1.
Catch:
    Print 2.
`+arm+`:
    Print 3.
In any case:
    Print 4.
Try:
    Try the following:
        Raise ValueError with "again".
    If an error occurs:
        Raise the error again.
    In any case:
        Display 5.
Catch ValueError as ~e~:
    Print $e.message$.`).want(t, 0, "1\n3\n4\n5\nagain\n")
	}
	reject(t, "Run 1.", "Call $f()$.", "Output 1.", "Kindly please print 1.", "Kindly try the following:\n  Print 1.\nFinally:\n  Print 2.", "Repeat 2 turns:\n  Print 1.", "Raise the error again.")
}

func TestEnglishJobs(t *testing.T) {
	const jobs = `Task: Echo
    Inputs: ~x~
    Return ~x~.
Start $Echo(1)$ in the background as ~a~.
Start $Echo(2)$ as ~b~.
Start $Echo(3)$ as ~c~.
`
	for _, names := range []string{"~a~", "~a~ and ~b~", "~a~ or ~b~", "~a~, ~b~ and ~c~", "~a~, ~b~, or ~c~"} {
		runText(t, jobs+"Wait for "+names+" to finish.\n"+`Let ~r~ be $waitForResults(c,b,a)$.
Print $r[0].status$, $r[0].value$, $r[1].value$, $r[2].value$.`).want(t, 0, "succeeded123\n")
	}
	runText(t, jobs+`Let ~r~ be the results of the following concurrent tasks:
    - Run $Echo(4)$.
    - Perform $Echo(5)$.
Print $r[0].value$, $r[1].value$.`).want(t, 0, "45\n")
	for _, bad := range []string{"~a~ and ~b~", "~a~, ~b~ to finish", "~a~ and ~b~ or ~c~ to finish", "~a~, and ~b~ to finish", "~a~ or ~b~ and ~c~ to finish"} {
		reject(t, jobs+"Wait for "+bad+".")
	}
	reject(t, jobs+"Print $resultsOf(a)$.")
}

func TestEnglishValuesAndTime(t *testing.T) {
	runText(t, "Print the type of 1.").want(t, 0, "Integer\n")
	for _, ref := range []string{"# Skills\n- [clock](time)", "# References\n- time"} {
		runText(t, ref+"\n# Instructions\n"+`Let ~n~ be 0.
Wait for ~n~ seconds.
Wait for ~n~ second.
Wait for ~n~ millisecond.
Repeat 1 time:
  Let ~m~ be 1.
Wait for $n + 1$ milliseconds.
If the current time is of type Integer, print the type of the current time.`).want(t, 0, "Integer\n")
	}
	for _, pair := range []string{"-1 seconds", "-1 milliseconds", "0.5 seconds", "false milliseconds"} {
		kind := "TypeError"
		if strings.HasPrefix(pair, "-") {
			kind = "ValueError"
		}
		runText(t, "# Skills\n- time\n# Instructions\nWait for "+pair+".").want(t, 1, "", kind)
	}
	reject(t, "Print the current time.", "Wait for 0 seconds.", "Wait for 0 milliseconds.", "# Skills\n- [time](text)\n# Instructions\nPrint the current time.", "Print $the type of 1$.")
}
