package compiler

import (
	"cmp"
	"slices"
	"strings"
	"sync"
)

// words are the fixed words of all sentences. They tell a word of a sentence from
// a name that nobody has explained yet.
type words struct{ openers, all map[string]bool } // what sentences start with, and every one of them

var vocabulary = sync.OnceValue(func() words {
	w := words{map[string]bool{}, map[string]bool{}}
	for _, s := range slices.Concat(statements, tasks, structs, enums, errorBlocks, errorLines, givens, inputRows, otherwise, attempts) {
		w.read(s.parts, true)
	}
	add := func(text string) {
		for _, word := range strings.Fields(text) {
			w.all[word] = true
		}
	}
	add("is not does must be")
	for _, s := range states {
		add(s.words)
	}
	for _, v := range verbs {
		add(v.word + " " + v.plain)
	}
	return w
})

// read adds the words of a sentence. It tells whether what comes next can still
// be the first word.
func (w words) read(parts []part, first bool) bool {
	for _, p := range parts {
		switch p.kind {
		case 'w':
			if word := strings.ToLower(p.word); len(word) > 1 {
				w.all[word] = true
				if first && word != "in" && word != "on" {
					w.openers[word] = true
				}
			}
			first = false
		case 's':
			first = false
		case '?', '|':
			next := p.kind == '?' && first
			for _, a := range p.alts {
				next = w.read(a, first) || next
			}
			first = next
		}
	}
	return first
}

func related(word string) bool { return vocabulary().all[strings.ToLower(word)] }

// likely is what an example has in a place, by the kind it is read as.
var likely = map[string]string{
	"ITEMS": `["Kim", "Lee"]`, "LIST": "names", "ITEM": "names[0]", "VALUE": `"Hello"`, "NUMBER": "3", "FORMULA": "$Double(2)$", "CALL": "Double(2)", "CONDITION": "total is greater than 3", "VALUES": `"Hello"`,
	"NAME": "name", "TARGET": "total", "TARGETS": "total", "TYPE": "Integer", "TITLE": "Double", "STRUCT": "Point", "ERROR": "ValueError",
	"ERRORS": "ValueError", "ALL": "a and b", "JOB": "a", "JOBS": "a and b", "INPUTS": "price", "GIVEN": "price",
}

// example is the sentence that a row begins like, with something in every place,
// or "". It shows what the row can look like and says nothing about its meaning.
// The one that has more of the words is closer, and the shortest is the simplest.
func example(row string, header bool) (best string) {
	most := 0
	words := strings.Fields(strings.ToLower(marker().ReplaceAllString(row, "")))
	for i, w := range words {
		words[i] = strings.Trim(w, ".,:")
	}
	for _, s := range slices.Concat(statements, givens, attempts, otherwise) {
		lead := 0
		for _, l := range s.leads {
			n := 0
			for n < min(len(l), len(words)) && asciiEqual(l[n], words[n]) {
				n++
			}
			lead = max(lead, n)
		}
		if lead == 0 {
			continue
		}
		own := vocabularyOf(s)
		for _, w := range words {
			if own[w] {
				lead += 100
			}
		}
		if like := s.filled(header); lead > most || lead == most && simpler(like, best) {
			best, most = like, lead
		}
	}
	return best
}

// simpler prefers an example with a plain value in it, and then the shorter one.
func simpler(a, b string) bool {
	x, y := strings.ContainsAny(a, `"3`), strings.ContainsAny(b, `"3`)
	return x && !y || x == y && len(a) < len(b)
}

func vocabularyOf(s *sentence) map[string]bool {
	w := words{map[string]bool{}, map[string]bool{}}
	w.read(s.parts, true)
	return w.all
}

// filled writes a sentence with something in every place.
func (s *sentence) filled(header bool) string {
	var list []string
	var write func(parts []part)
	write = func(parts []part) {
		for _, p := range parts {
			switch p.kind {
			case 'w':
				list = append(list, p.word)
			case 's':
				if p.word == "STATEMENT" {
					list = append(list, `print "Hello"`)
				} else {
					list = append(list, cmp.Or(likely[p.word], likely[p.reads]))
				}
			case '?':
				if len(s.parts) == 2 { // It is all there is to show.
					write(p.alts[0])
				}
			case '|':
				pick, last := p.alts[0], p.alts[len(p.alts)-1]
				if len(last) == 1 && last[0].word == ":" {
					if header {
						pick = last
					}
				} else if len(last) == 1 && last[0].word == pick[0].word+"s" {
					pick = last // Most numbers need it.
				} else {
					pick = slices.MinFunc(p.alts, func(a, b []part) int { return len(a) - len(b) })
				}
				write(pick)
			}
		}
	}
	write(s.parts)
	return strings.NewReplacer(" ,", ",", " :", ":", `Add "Hello"`, "Add 3", `Subtract "Hello"`, "Subtract 3").Replace(strings.Join(list, " "))
}
