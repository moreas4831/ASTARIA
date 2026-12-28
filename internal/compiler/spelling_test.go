package compiler

import "testing"

func TestSlip(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"Pritn", "print", true}, {"prnt", "Print", true}, {"eah", "each", true}, {"printt", "print", true}, {"prant", "print", true}, {"aab", "aaab", true},
		{"print", "Print", false}, {"prn", "print", false}, {"pirtn", "print", false}, {"fro", "for", false}, {"id", "idk", false}, {"", "each", false},
	} {
		if slip(c.a, c.b) != c.want || slip(c.b, c.a) != c.want {
			t.Errorf("%s and %s: want %v", c.a, c.b, c.want)
		}
	}
}
