package compiler

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Every way to say a sentence in the list must be one the parser reads.
func TestSentencesAreGrammar(t *testing.T) {
	fill := map[string]string{"VALUE": "1", "NUMBER": "2", "FORMULA": "$open()$", "CALL": "$Job(1)$", "CONDITION": "`a` is greater than 2", "VALUES": "1, 2", "NAME": "`x`", "TARGET": "`a`", "TARGETS": "`a` and `b`", "TYPE": "Integer", "TITLE": "Thing", "STRUCT": "Point", "ERROR": "ValueError", "ERRORS": "ValueError or KeyError", "ALL": "`a` and `b`", "JOB": "`a`", "JOBS": "`a`, `b` and `c`", "INPUTS": "`a`, `b` defaulting to 2, any number of `c`", "GIVEN": "`a`, `b` and `c`"}
	say := func(v *variant) string {
		var words []string
		for _, e := range v.bits {
			if e.slot != nil {
				words = append(words, fill[e.slot.reads])
			} else {
				words = append(words, e.words[0])
			}
		}
		return strings.NewReplacer(" :", ":", " ,", ",").Replace(strings.Join(words, " "))
	}
	count := 0
	check := func(before string, list []*variant) {
		for _, v := range list {
			s := say(v)
			line := s
			switch {
			case v.ends(","):
				line += " print 1."
			case v.ends(":"):
				line += "\n    Print 1."
			default:
				line += "."
			}
			switch {
			case strings.Contains(s, "concurrent"):
				line = s + "\n    - Run $Job(1)$."
			case strings.Contains(s, "Point"):
				line = s + "\n    - `x`: 1"
			case strings.HasPrefix(v.form, "Struct"), strings.HasPrefix(v.form, "Define a struct"):
				line = s + "\n    - `x`"
			case strings.HasPrefix(v.form, "Enum"), strings.HasPrefix(v.form, "Define an enum"):
				line = s + "\n    - Red"
			case strings.HasPrefix(v.form, "Error"):
				line = s + "\n    Message: \"no\""
			case strings.HasPrefix(s, "Task"):
				line = s + "\n    Print 1."
			case strings.HasPrefix(s, "Depending"):
				line = s + "\n    1: Print 1."
			case strings.HasPrefix(s, "For"):
				line = strings.Replace(line, "and `x`", "and `y`", 1)
			case v.owner == "try" && !strings.HasPrefix(v.form, "Catch"):
				line += "\nCatch:\n    Print 2."
				if strings.HasPrefix(v.form, "If a") || strings.HasPrefix(v.form, "(Finally") {
					line = s + "\n    Print 1."
				}
			case strings.HasPrefix(v.form, "Try"):
				line += "\nFinally:\n    Print 2."
			}
			count++
			path := filepath.Join(t.TempDir(), "Main.astr")
			if err := os.WriteFile(path, []byte(before+line+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			d, err := Read(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, h := range d.Holes {
				if h.Want != Meaning && !h.naming {
					t.Errorf("%s\n%v", line, h.Err)
				}
			}
		}
	}
	check("", shapes("", statements...))
	check("", slices.DeleteFunc(append(shapes("row", slices.Concat(tasks, structs, enums, errorBlocks)...), shapes("", slices.Concat(givens, errorLines)...)...), func(v *variant) bool { return strings.HasPrefix(v.form, "Given") && v.ends(":") }))
	check("If 1 is equal to 1:\n    Print 1.\n", shapes("if", otherwise...))
	check("Try:\n    Print 1.\n", shapes("try", attempts...))
	if count < 80 {
		t.Errorf("only %d sentences", count)
	}
}

// bit is a place, or a word that can be written in a few ways.
type bit struct {
	words []string
	slot  *part
}

// variant is one way to write a sentence, without choices.
type variant struct {
	*sentence
	bits  []bit
	owner string // the block it goes on with: "if" or "try"; a "row" is no sentence of its own
}

func (s *variant) ends(mark string) bool {
	last := s.bits[len(s.bits)-1]
	return last.slot == nil && last.words[0] == mark
}

// shapes writes out every way to say the sentences.
func shapes(owner string, list ...*sentence) (all []*variant) {
	for _, s := range list {
		for _, e := range expand(s.parts) {
			if len(e) == 0 {
				continue
			}
			v := &variant{sentence: s, bits: e, owner: owner}
			all = append(all, v)
		}
	}
	return all
}

func expand(parts []part) [][]bit {
	all := [][]bit{nil}
	add := func(options [][]bit) {
		var next [][]bit
		for _, a := range all {
			for _, o := range options {
				next = append(next, append(slices.Clone(a), o...))
			}
		}
		all = next
	}
	for i := range parts {
		p := &parts[i]
		switch p.kind {
		case 'w':
			add([][]bit{{{words: []string{p.word}}}})
		case 's':
			if p.word == "STATEMENT" {
				continue // the next sentence on the line
			}
			add([][]bit{{{slot: p}}})
		case '?', '|':
			var options [][]bit
			var words []string
			if p.kind == '?' {
				options = append(options, nil)
			}
			for _, a := range p.alts {
				if len(a) == 1 && a[0].kind == 's' && a[0].word == "STEP" || slices.ContainsFunc(a, func(x part) bool { return x.word == "NOTHING" }) {
					continue
				}
				if !p.differ && len(a) == 1 && a[0].kind == 'w' && a[0].word != ":" && a[0].word != "," {
					words = append(words, a[0].word)
					continue
				}
				options = append(options, expand(a)...)
			}
			if len(words) > 0 {
				options = append(options, []bit{{words: words}})
			}
			if len(options) > 0 {
				add(options)
			}
		}
	}
	return all
}

// Lines that somebody stopped writing halfway.
func TestHalfWrittenLines(t *testing.T) {
	const collapsed = "Let a be 9.9.\nLet b be 9.11.\nIf `a` is than `b`:\n\tprint Otherwise:\n\tprint\n"
	for name, c := range map[string]struct {
		src     string
		answers []string
		want    string
	}{
		"two lines in one":    {collapsed, []string{"a is greater than b", `print "A"`, `print "B"`}, "Let `a` be 9.9.\nLet `b` be 9.11.\nIf `a` is greater than `b`:\n\tPrint \"A\".\n\tprint \"B\"\n"},
		"the other way round": {"Let `a` be 1.\nIf `a` is than 2:\n  Print 1.\n", []string{"3", "if 2 is greater than a"}, "Let `a` be 1.\nIf 2 is greater than `a`:\n  Print 1.\n"},
		"another value":       {"Let `a` be 1.\nIf `a` is than 2:\n  Print 1.\n", []string{`if a is greater than 2:`}, "Let `a` be 1.\nIf `a` is greater than 2:\n  Print 1.\n"},
		"half a comparison":   {"Let `a` be 1.\nIf `a` is greater:\n  Print 1.\n", []string{`a is greater than 0`}, "Let `a` be 1.\nIf `a` is greater than 0:\n  Print 1.\n"},
		"on one line":         {"Let `a` be 1.\nIf `a` is 1:\n  Print \"A\" otherwise print \"B\"\n", []string{`print "A"`}, "Let `a` be 1.\nIf `a` is equal to 1:\n  Print \"A\".\n"},
		"a missing word":      {"Let `x` 5.\nPrint \"x is \" `x`.\n", []string{`let x be 5`}, "Let `x` be 5.\nPrint \"x is \", `x`.\n"},
		"no unit":             {"Wait for 0.\n", []string{`wait for 0 seconds`}, "# Skills\n- time\n\n# Instructions\nWait for 0 seconds.\n"},
		"which order":         {"Let `xs` be [2, 1].\nSort `xs` in order.\n", []string{`sort xs in descending order`}, "Let `xs` be [2, 1].\nSort `xs` in descending order.\n"},
		"a loop":              {"For each `i` from 1 9:\n  Print `i`.\n", []string{`for each i from 1 to 9:`}, "For each `i` from 1 to 9:\n  Print `i`.\n"},
		"half of two":         {"Let `a` be 1.\nIf `a` is greater than 0 and `a` is less:\n  Print 1.\n", []string{`a is greater than 0 and a is less than 9`}, "Let `a` be 1.\nIf `a` is greater than 0 and `a` is less than 9:\n  Print 1.\n"},
		"until when":          {"Let `n` be 3.\nRepeat until n greater:\n  Add 1 to `n`.\n", []string{`n is greater than 5`}, "Let `n` be 3.\nRepeat until `n` is greater than 5:\n  Add 1 to `n`.\n"},
		"a list":              {"Let `xs` be [1].\nAppend 2 `xs`.\n", []string{`append 2 to xs`}, "Let `xs` be [1].\nAppend 2 to `xs`.\n"},
		"a handler":           {"Try:\n  Print 1.\nIf an error, call it `e`:\n  Print `e`.\n", []string{`if an error occurs, call it e:`}, "Try:\n  Print 1.\nIf an error occurs, call it `e`:\n  Print `e`.\n"},
		"no handler":          {"Try:\n  Print 1.\nPrint 2.\n", []string{"print 3"}, "Try:\n  Print 1.\nIf an error occurs:\n  Print 3.\nPrint 2.\n"},
		"inputs":              {"Task: Double\n  Inputs `x`\n  Return $x * 2$.\nPrint $Double(2)$.\n", nil, "Task: Double\n  Inputs: `x`\n  Return $x * 2$.\nPrint $Double(2)$.\n"},
		"a not is never lost": {"Let `a` be 1.\nIf `a` not than 2:\n  Print 1.\n", []string{`if a is not greater than 2:`}, "Let `a` be 1.\nIf `a` is not greater than 2:\n  Print 1.\n"},
	} {
		t.Run(name, func(t *testing.T) {
			got, s, err := talk(t, c.src, c.answers...)
			if got != c.want || err != nil || len(s.answers) > 0 {
				t.Errorf("%v, unused %q\n%s\ngot  %q\nwant %q", err, s.answers, s.log.String(), got, c.want)
			}
		})
	}
}
