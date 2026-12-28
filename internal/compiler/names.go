package compiler

import (
	"regexp"
	"slices"
	"strings"
)

// parameters reads the names of inputs, each with a default if it has one.
func parameters(s string) (string, bool) {
	var list []string
	s = strings.ReplaceAll(s, "` `", "`, `")
	for _, p := range splitAt(s, ',') {
		name, value, given := strings.Cut(p, " defaulting to ")
		if !given {
			name, value, given = strings.Cut(p, "=")
		}
		name, rest := strings.CutPrefix(strings.TrimSpace(name), "any number of ")
		name, _, _ = strings.Cut(name, ":")
		name = strings.Trim(strings.TrimSpace(name), "`")
		if words := strings.Fields(name); len(words) == 2 && !strings.Contains(p, "`") {
			name = words[1] // int width
		}
		if !identifier(name) {
			return "", false
		}
		p = "`" + name + "`"
		if rest {
			p = "any number of " + p
		}
		if given {
			code, ok := (&answers{file: true}).plain(strings.TrimSpace(value), false)
			if !ok {
				return "", false
			}
			p += " defaulting to " + code
		}
		list = append(list, p)
	}
	return strings.Join(list, ", "), true
}

var (
	defining = pattern("^(?i:let|define) `([^`]+)`")
	valued   = pattern("^(?i:let|set) `([^`]+)`(?:: \\w+)? (?:be|to) (.)")
	binding1 = pattern("(?i:call it|as) `([^`]+)`")
	plain    = pattern(`[A-Za-z_][A-Za-z_0-9]*`)
	ticked   = pattern("`([^`]+)`")

	givenNames = pattern("^(?i:given) `[^`]+`(?:(?:, and|,| and) `[^`]+`)*")
)

// visible lists the names that row n can use, nearest first.
func visible(rows []string, n int) (names []string) {
	at := depth(rows[n-1])
	add := func(list [][]string) {
		for _, m := range list {
			if !slices.Contains(names, m[1]) {
				names = append(names, m[1])
			}
		}
	}
	for i := n - 2; i >= 0; i-- {
		s := strings.TrimSpace(rows[i])
		d := depth(rows[i])
		if s == "" || d > at {
			continue
		}
		s = marker().ReplaceAllString(s, "")
		if d < at {
			at = d
			if hasPrefixWord(s, "for") {
				head, _, _ := strings.Cut(s, " in ")
				if left, _, ok := strings.Cut(s, " from "); ok && len(left) < len(head) {
					head = left
				}
				add(ticked().FindAllStringSubmatch(head, -1))
			} else {
				add(binding1().FindAllStringSubmatch(s, -1))
				if hasPrefixWord(s, "catch") {
					add(ticked().FindAllStringSubmatch(s, 1))
				}
			}
			continue
		}
		add(defining().FindAllStringSubmatch(s, 1))
		if hasPrefixWord(s, "ask") || hasPrefixWord(s, "start") {
			add(binding1().FindAllStringSubmatch(s, -1))
		}
		if hasPrefixWord(s, "inputs") || hasPrefixWord(s, "given") || strings.HasPrefix(s, "## `") {
			add(ticked().FindAllStringSubmatch(s, -1))
		}
	}
	return names
}

// texts lists the names that hold a text, by the last row that gives them a value.
func texts(rows []string) (names []string) {
	for _, row := range rows {
		if m := valued().FindStringSubmatch(marker().ReplaceAllString(strings.TrimSpace(row), "")); m != nil {
			names = slices.DeleteFunc(names, func(n string) bool { return n == m[1] })
			if m[2] == `"` {
				names = append(names, m[1])
			}
		}
	}
	return names
}

// fileReader reads row n of a file, where only what is certain counts.
func fileReader(rows []string, n int, names []string, m made, unit string) *answers {
	return &answers{names: names, texts: texts(rows[:n-1]), made: m, file: true, unit: unit}
}

// visible also knows that a Python function keeps its names to itself.
func (w *tidying) visible(n int) []string {
	rows := (&source{rows: w.rows}).layout()
	at := depth(rows[n-1])
	for i := n - 1; i > 0; i-- {
		if d := depth(rows[i-1]); strings.TrimSpace(rows[i-1]) != "" && d < at {
			at = d
			if hasPrefixWord(w.origin[i-1], "def") {
				return visible(append(slices.Repeat([]string{""}, i), rows[i:]...), n)
			}
		}
	}
	return visible(rows, n)
}

// outlives finds where to declare a name that is made inside a block and used after it.
func (w *tidying) outlives(n int, name string) int {
	at := depth(w.rows[n-1])
	mention := regexp.MustCompile(`(?:^|[^\pL\pN_])` + regexp.QuoteMeta(name) + `(?:$|[^\pL\pN_])`)
	fresh := regexp.MustCompile("^(?i:let |set )?`?" + regexp.QuoteMeta(name) + "`? *(?:=[^=]|be |to )")
	for i := n; i < len(w.rows); i++ {
		s := strings.TrimSpace(w.rows[i])
		if s == "" || depth(w.rows[i]) >= at {
			continue
		}
		at = depth(w.rows[i])
		for j := i; j < len(w.rows) && depth(w.rows[j]) >= at; j++ {
			s = strings.TrimSpace(w.rows[j])
			if depth(w.rows[j]) == at && fresh.MatchString(s) {
				break
			}
			bare := outside(s, func(part string) string { return part })
			if !mention.MatchString(unquoted(bare)) {
				continue
			}
			for k := n - 1; k > 0; k-- {
				head := strings.TrimSpace(w.rows[k-1])
				if head == "" || depth(w.rows[k-1]) >= depth(w.rows[n-1]) {
					continue
				}
				if hasPrefixWord(head, "task") || hasPrefixWord(head, "def") || hasPrefixWord(head, "function") {
					return 0
				}
				if depth(w.rows[k-1]) <= at && !hasPrefixWord(head, "else") && !hasPrefixWord(head, "elif") && !hasPrefixWord(head, "otherwise") && continues(head) != "try" {
					return k
				}
			}
			return 0
		}
	}
	return 0
}

// unquoted blanks out text, except for what is inserted into it.
func unquoted(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '"' {
			end := skipQuoted(s, i)
			if end < 0 {
				break
			}
			if strings.Contains(s[i:end], "{") {
				b.WriteString(s[i:end])
			}
			i = end - 1
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
