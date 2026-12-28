package compiler

import (
	"strings"
	"testing"
)

// A step is written down when it can only mean one thing, and asked about when
// it can mean several. It is the same for a row of a file and for an answer.
func TestMeanings(t *testing.T) {
	const before = "Let `x` be 5.\nLet `xs` be [2, 1].\n"
	for _, c := range []struct{ said, want string }{
		{"print 1+1", "Print $1+1$."},
		{"print 2*3", "Print $2*3$."},
		{"y = 5+5", "Let `y` be $5+5$."},
		{"ys = 1, 2, 3", "Let `ys` be [1, 2, 3]."},
		{"let ys be an empty list", "Let `ys` be []."},
		{"append 3 xs", ""}, // a word is missing,
		{"let y 5", ""},
		{"if 3 < x < 10: print x", "If 3 is less than `x` and `x` is less than 10, print `x`."},
		{"if x isnt 4: print x", "If `x` is not equal to 4, print `x`."},
		{"print 2024-12-25", ""}, // a date or a calculation
		{"do not print x", ""},
		{"sort xs in order", ""},  // up or down
		{"wait 1", ""},            // seconds or milliseconds
		{"if x 3: print x", ""},   // compared how?
		{"print hello world", ""}, // text or not
		{"remove eggs xs", ""},    // a word would be lost
	} {
		file, inFile, _ := talk(t, before+c.said+"\n")
		typed, _, _ := talk(t, "", "let x be 5", "let xs be [2, 1]", c.said)
		if c.want == "" {
			if !strings.Contains(file, c.said) || !strings.HasSuffix(inFile.log.String(), "> (left)\n") {
				t.Errorf("%s was not asked about:\n%s", c.said, inFile.log.String())
			}
			if typed != before {
				t.Errorf("%s became %q", c.said, typed)
			}
			continue
		}
		typed = strings.Replace(typed, ":\n    Print", ", print", 1) // A row of a file stays one row.
		if want := before + c.want + "\n"; file != want || typed != want {
			t.Errorf("%s\n   file %q\n  typed %q\n   want %q", c.said, file, typed, want)
		}
	}
}

// Two ways to write the same thing are one meaning.
func TestSameMeaning(t *testing.T) {
	r := &answers{names: []string{"x"}}
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"If `x` is greater than 3, print `x`.", "If `x` is greater than 3:\n    Print `x`.", true},
		{"Print `x`.", "print x", false}, // The second is no sentence.
		{"Print `x`.", "Print \"x\".", false},
		{"Print 1.", "Print 1.0.", false},
	} {
		a, ok := r.meaning(strings.Split(c.a, "\n"))
		b, both := r.meaning(strings.Split(c.b, "\n"))
		if (ok && both && a == b) != c.same {
			t.Errorf("%q and %q: %v %v\n%s\n%s", c.a, c.b, ok, both, a, b)
		}
	}
}

// A formula that is cut in the middle once read itself for ever.
func TestChainedInsideFormula(t *testing.T) {
	r := &answers{names: []string{"i", "j", "a", "b"}}
	for _, s := range []string{"$i < a and j < b$", "$i < a < b$", "$i < a and j < b", "i < a < b < 3"} {
		if code, err := r.condition(s, &Hole{Want: Condition}); err == nil && len(code) > 2*len(s)+40 {
			t.Errorf("%s became %s", s, code)
		}
	}
}
