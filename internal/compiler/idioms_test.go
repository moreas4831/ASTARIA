package compiler

import (
	"slices"
	"testing"
)

func TestIdioms(t *testing.T) {
	for said, want := range map[string][]string{
		`x = input("Name?")`:                {"Ask \"Name?\" and call it `x`."},
		`x = input(f(x))`:                   {"Ask $f(x)$ and call it `x`."},
		`x = int(input("Size?"))`:           {"Ask \"Size?\" and call it `x`.", "Set `x` to $Integer(x)$."},
		`let x = parseInt(prompt())`:        {"Ask \"\" and call it `x`.", "Set `x` to $Integer(x)$."},
		`print("a" + x)`:                    {"Print \"a\", `x`."}, // again: print(…) is one thing, and the sum in it another
		`if (x > 1) { print(x); }`:          {"If `x` is greater than 1, print `x`."},
		`for i in range(3):`:                {"For each `i` from 0 to 2:"},
		`for i = 9 down to 1`:               {"For each `i` from 9 to 1 in steps of -1:"},
		`print("3 × “4”")`:                  {"Print \"3 × “4”\"."}, // Text stays as it is.
		`print(“3” + 3 × x)`:                {"Print \"3\", $3 * x$."},
		"let y be length(\"${x}.txt\" + x)": {"Let `y` be $length(\"${x}.txt\" + x)$."}, // The dollar in text stays.
		`until x > 3:`:                      {"Repeat until `x` is greater than 3:"},
	} {
		r := &answers{names: []string{"x"}, file: true}
		if got, err := r.statement(said); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: got %q, %v", said, got, err)
		}
	}
	// Only names are inserted into f"…". Anything else in braces is asked about.
	for _, line := range []string{`print(f"{1 + 2}")`, `print(f"{x}, {1 + 2}")`, `print(f"{{x}}")`, `print(f"{}")`} {
		if after, _, err := talk(t, "Let `x` be 7.\n"+line+"\n"); err == nil || after != "Let `x` be 7.\n"+line+"\n" {
			t.Errorf("%s: %v\n%s", line, err, after)
		}
	}
	after, s, err := talk(t, "x = int(input(\"Size?\"))\nprint(x * 2)\n")
	if want := "Ask \"Size?\" and call it `x`.\nSet `x` to $Integer(x)$.\nPrint $x * 2$.\n"; err != nil || after != want {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
	}
}
