package compiler

import "strings"

// slip is the only idea of a typo there is: one letter that is wrong, missing or
// too many, or two neighbours that changed places. Capitals do not matter. Words
// of three letters are too short to tell, and anything further off is not
// guessed at.
func slip(a, b string) bool {
	if max(len(a), len(b)) < 4 || len(a)-len(b) > 1 || len(b)-len(a) > 1 {
		return false
	}
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for a != "" && b != "" && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	return len(a)+len(b) > 0 && len(a) < 2 && len(b) < 2 || len(a) == 2 && len(b) == 2 && a[0] == b[1] && a[1] == b[0]
}

// near finds the one word that a misspelled word is meant to be.
func near(s string, words []string) string {
	found := ""
	for _, w := range words {
		if slip(s, w) {
			if found != "" {
				return ""
			}
			found = w
		}
	}
	return found
}

// similar is near for names, where a capital letter can be the whole mistake.
func similar(s string, names []string) string {
	for _, n := range names {
		if n != s && strings.EqualFold(n, s) {
			return n
		}
	}
	return near(s, names)
}
