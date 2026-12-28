package compiler

import (
	"slices"
	"strings"
)

// A broken row is read as what belongs in its place. The table of areas says
// what that is, so a file is mended the same way as it is written from nothing.

// over is the header that a row stands under, or 0. Headings do not indent what
// is under them.
func (f *source) over(n int) int {
	if header := parent(f.layout(), n); header > 0 {
		return header
	}
	for i := n - 1; i > 0; i-- {
		if strings.TrimSpace(f.rows[i-1]) != "" && f.flat(i) && f.end(i) >= n {
			return i
		}
	}
	return 0
}

// holder is the nearest header around a row that can have rows under it, or 0.
// Rows that are indented by mistake can follow a plain step.
func (f *source) holder(n int) int {
	for n = f.over(n); n > 0; n = f.over(n) {
		if f.carries(n) {
			break
		}
	}
	return n
}

// carries reports whether row n can have rows under it.
func (f *source) carries(n int) bool {
	row := strings.TrimSpace(f.rows[n-1])
	return strings.HasSuffix(row, ":") || !strings.HasSuffix(row, ".") && areaCalled(heading(f, n)).heads[0] != ""
}

// read turns a text into the rows that can stand under the header.
func (s *spot) read(a string) ([]string, error) {
	if title := s.f.names(s.header, strings.TrimSpace(a)); title != "" {
		return []string{title}, nil
	}
	if list, ok := cutWord(marker().ReplaceAllString(strings.TrimSpace(a), ""), "inputs"); ok && s.f.holds(s.header, &area{level: ofTask}) {
		if names, ok := parameters(listed(strings.TrimRight(list, " ."))); ok {
			return []string{"Inputs: " + names}, nil
		}
	}
	area := areaOf(s.f, s.header)
	if s.header == 0 || area.title == "# Instructions" {
		if rows, err := s.r.declaration(strings.TrimSpace(a)); rows != nil || err != nil {
			return rows, err
		}
	}
	return area.write(s, marker().ReplaceAllString(strings.TrimSpace(a), ""))
}

// cells tidies a row of a table. The first two rows are always the same.
func (s *spot) cells(n int, row string) ([]string, error) {
	first := s.f.first(s.header)
	examples := areaOf(s.f, s.header).title == "Examples"
	head := "| Field | Type |"
	if examples {
		head = strings.Replace("| `"+strings.Join(append(s.takes(), "Output"), "` | `")+"` |", "`Output`", "Output", 1)
	}
	line := strings.Repeat("|---", strings.Count(head, "|")-1) + "|"
	rule := func(s string) bool { return strings.Contains(s, "--") && strings.Trim(s, "|-: ") == "" }
	switch {
	case n == first && rule(row):
		return []string{head, row}, nil
	case n == first && strings.Contains(row, "--"):
		return []string{head, line}, nil
	case n == first:
		if n < len(s.f.rows) && strings.HasPrefix(strings.TrimSpace(s.f.rows[n]), "|") && !strings.Contains(s.f.rows[n], "--") {
			return []string{head, line}, nil
		}
		return []string{head}, nil
	case strings.HasPrefix(s.f.rows[first-1], "|") && n == first+1 && !strings.ContainsFunc(row, identPart):
		return []string{line}, nil
	}
	fields := splitCells(row)
	if width := strings.Count(head, "|") - 1; len(fields) == 2*width+1 && strings.TrimSpace(fields[width]) == "" {
		var rows []string // two rows on one line
		for _, part := range [][]string{fields[:width], fields[width+1:]} {
			more, err := s.cells(n, "|"+strings.Join(part, "|")+"|")
			if err != nil {
				return nil, err
			}
			rows = append(rows, more...)
		}
		return rows, nil
	}
	return s.fields(fields, examples)
}

// fields writes the cells of a row the way they should be.
func (s *spot) fields(fields []string, examples bool) ([]string, error) {
	for i, field := range fields {
		h := &Hole{Want: Value, Kind: "VALUE"}
		if !examples {
			if h = (&Hole{Want: Name, Kind: "NAME"}); i > 0 {
				h = &Hole{Want: Type, Kind: "TYPE"}
			}
		}
		code, err := s.r.piece(strings.TrimSpace(field), h)
		if err != nil {
			return nil, err
		}
		fields[i] = code
	}
	return []string{"| " + strings.Join(fields, " | ") + " |"}, nil
}

// splitCells cuts a table row at its bars, except the ones that are text.
func splitCells(row string) (list []string) {
	row = strings.Trim(strings.TrimSpace(row), "|")
	start := 0
	for i := 0; i < len(row); i++ {
		switch {
		case row[i] == '\\':
			i++
		case row[i] == '|':
			list = append(list, row[start:i])
			start = i + 1
		}
	}
	return append(list, row[start:])
}

// halfTicked finds the mark of a name that has only one of its two.
var halfTicked = pattern("`([A-Za-z_][A-Za-z0-9_]*)|([A-Za-z_][A-Za-z0-9_]*)`")

// paired puts right marks that have no partner. One beside a word says that the
// word is a name. The others are dropped, since the row can be read without them.
func paired(s string) string {
	masked := func(q string) string { return strings.Repeat("x", len(q)) }
	clean := ticked().ReplaceAllStringFunc(quotedText().ReplaceAllStringFunc(s, masked), masked)
	if at := halfTicked().FindStringIndex(clean); at != nil && strings.Count(clean, "`") == 1 {
		s = s[:at[0]] + "`" + strings.Trim(s[at[0]:at[1]], "`") + "`" + s[at[1]:]
	}
	for _, mark := range []string{"`", "$"} {
		count := 0
		clean := quotedText().ReplaceAllStringFunc(s, func(q string) string { return strings.Repeat("x", len(q)) })
		count = strings.Count(clean, mark)
		if count%2 == 0 {
			continue
		}
		var b strings.Builder
		for i := range len(s) {
			if clean[i] != mark[0] {
				b.WriteByte(s[i])
			}
		}
		s = b.String()
	}
	return s
}

// returns reports whether a "Return" has fallen out of its task.
func (f *source) returns() (out bool) {
	for _, row := range f.rows {
		if s := marker().ReplaceAllString(row, ""); hasPrefixWord(s, "given") {
			return false // The whole file is a task.
		} else if hasPrefixWord(s, "return") {
			out = true
		}
	}
	return out
}

// next is the first row with something on it after row n, or 0.
func (f *source) next(n int) int {
	for i := n + 1; i <= len(f.rows); i++ {
		if strings.TrimSpace(f.rows[i-1]) != "" {
			return i
		}
	}
	return 0
}

// reach is the indentation of the block that ends right above row n, if it gives
// a name that the row could use there.
func (f *source) reach(n int, name string) (lead string, ok bool) {
	rows := f.layout()
	for i := n - 1; i > 0; i-- {
		row := rows[i-1]
		if strings.TrimSpace(row) == "" {
			continue
		}
		gives := slices.Contains(given1(row), name)
		if depth(row) > depth(rows[n-1]) {
			if gives {
				return indentation(row), true
			}
			continue
		}
		first := f.first(i)
		if gives && first > 0 && depth(row) == depth(rows[n-1]) { // the header of the block
			return indentation(rows[first-1]), true
		}
		break
	}
	return "", false
}

// around shows a row between the ones next to it.
func (f *source) around(n int) (shown []string) {
	over := n - 1
	for over > 0 && strings.TrimSpace(f.rows[over-1]) == "" {
		over--
	}
	outer := ""
	for _, i := range []int{over, n, f.next(n)} {
		if i == 0 {
			continue
		}
		s := strings.TrimRight(f.rows[i-1], "\r")
		if shown = append(shown, s); len(shown) == 1 || depth(s) < depth(outer) {
			outer = s
		}
	}
	for i, s := range shown {
		shown[i] = "    " + strings.TrimPrefix(s, indentation(outer))
	}
	return shown
}

// sectioned reports whether a file has sections.
func (f *source) sectioned() bool {
	return slices.ContainsFunc(f.rows, func(row string) bool {
		return strings.HasPrefix(row, "#") && sectionOf(strings.TrimSpace(row))
	})
}

// isTitle reports whether a row is the header of a part, word for word. Then it is
// not a sentence that lost something.
func isTitle(row string) bool {
	return slices.ContainsFunc(areas, func(a *area) bool { return a.title != "" && asciiEqual(row, a.title+":") })
}

// sentencesOn counts the sentences on a row, or is 0 if that cannot be told. The
// number of a list item has a dot too, but it is no sentence.
func sentencesOn(row string) (n int) {
	defer func() {
		if caught(recover()) != nil {
			n = 0
		}
	}()
	return len(split(line{text: marker().ReplaceAllString(strings.TrimSpace(row), "")}))
}

// shown is a few rows without the indentation that all of them have.
func shown(rows []string) string {
	least := slices.MinFunc(rows, func(a, b string) int { return depth(a) - depth(b) })
	list := make([]string, len(rows))
	for i, row := range rows {
		list[i] = strings.ReplaceAll(strings.TrimPrefix(row, indentation(least)), "\t", "    ")
	}
	return strings.Join(list, "\n")
}

// when says under which condition a row is reached.
func (t *conversation) when(f *source, n int) string {
	at := depth(f.rows[n-1])
	for i := n - 1; i > 0; i-- {
		s := strings.TrimSpace(f.rows[i-1])
		if s == "" || depth(f.rows[i-1]) >= at {
			continue
		}
		s = strings.ToLower(s[:1]) + strings.TrimSuffix(strings.NewReplacer("`", "", "$", "").Replace(s[1:]), ":")
		if s == "otherwise" || hasPrefixWord(s, "if") && !strings.Contains(s, "\"") {
			return " " + s
		}
		return ""
	}
	return ""
}
