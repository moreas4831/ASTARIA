package compiler

import (
	"cmp"
	"errors"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// damage is one way a tutorial program can be broken.
type damage struct {
	how  string
	text string // the whole file
	row  string // what the damaged row said at first
	lost string // what is missing from it
	now  string // what it says instead
	at   int    // which row it was
}

var quotes = regexp.MustCompile("\"[^\"]*\"|[`$]")

var pieces4 = regexp.MustCompile("\"[^\"]*\"|`[^`]*`|\\$[^$]*\\$|[\\pL\\pN_]+|[^\\s]")

// damages breaks a program in every place, one place at a time, and in some
// ways everywhere at once.
func damages(src string) (list []damage) {
	rows := strings.Split(strings.TrimSuffix(src, "\n"), "\n")
	clean := prepareSource(strings.Join(rows, "\n")).rows
	inside, _ := insideText(clean, nil) // What a text says cannot be wrong.
	for i, row := range clean {
		inside[i+1] = inside[i+1] || strings.TrimSpace(row) == "" // Neither can a comment.
	}
	put := func(how string, n int, row, lost string) {
		if row = strings.TrimRight(row, " "); row != rows[n] {
			changed := slices.Clone(rows)
			changed[n] = row
			list = append(list, damage{how, strings.Join(changed, "\n") + "\n", rows[n], lost, row, n + 1})
		}
	}
	every := func(how string, change func(string) string) {
		var changed []string
		for n, row := range rows {
			if !inside[n+1] && !strings.HasPrefix(row, ">") {
				row = change(row)
			}
			changed = append(changed, row)
		}
		list = append(list, damage{how: how, text: strings.Join(changed, "\n") + "\n"})
	}
	code := func(change func(string) string) func(string) string {
		return func(row string) string { return outside(row, change) }
	}
	remove := func(marks ...string) func(string) string {
		return func(row string) string {
			return quotes.ReplaceAllStringFunc(row, func(part string) string {
				if slices.Contains(marks, part) {
					return ""
				}
				return part // Text stays as it is.
			})
		}
	}
	every("no backticks", remove("`"))
	every("no dollars", remove("$"))
	every("no backticks or dollars", remove("`", "$"))
	every("small letters", code(func(s string) string {
		first := strings.IndexFunc(s, func(r rune) bool { return r >= 'A' && r <= 'Z' })
		if first >= 0 && !strings.HasPrefix(strings.TrimSpace(s), "#") && !strings.Contains(s, "](") {
			return s[:first] + strings.ToLower(s[first:first+1]) + s[first+1:]
		}
		return s
	}))
	every("no end marks", func(row string) string { return strings.TrimSuffix(row, ".") })
	every("no colons", func(row string) string { return strings.TrimSuffix(row, ":") })
	every("tabs", func(row string) string { return strings.ReplaceAll(row, "    ", "\t") })
	every("no list marks", func(row string) string {
		if strings.Contains(row, "](") || strings.HasPrefix(row, "- ") {
			return row
		}
		return regexp.MustCompile(`^( *)(?:\d+\.|-) `).ReplaceAllString(row, "$1")
	})
	every("no heading marks", func(row string) string {
		return regexp.MustCompile(`^#+ `).ReplaceAllString(row, "")
	})
	every("no empty rows", func(row string) string { return row })
	last := &list[len(list)-1]
	last.text = regexp.MustCompile(`\n\n+`).ReplaceAllString(last.text, "\n")

	for n, row := range rows {
		s := strings.TrimSpace(row)
		if s == "" || inside[n+1] || strings.HasPrefix(s, ">") || strings.HasPrefix(s, "|--") {
			continue
		}
		for _, at := range pieces4.FindAllStringIndex(row, -1) {
			piece := row[at[0]:at[1]]
			without := strings.TrimRight(row[:at[0]], " ") + row[at[1]:]
			if strings.TrimSpace(row[:at[0]]) == "" {
				without = row[:at[0]] + strings.TrimLeft(row[at[1]:], " ")
			}
			if !strings.Contains(without, ",]") { // That is another way to write a list.
				put("dropped", n, without, piece)
			}
			if regexp.MustCompile(`^\pL{4,}$`).MatchString(piece) {
				put("typo", n, row[:at[0]]+piece[:1]+piece[2:3]+piece[1:2]+piece[3:]+row[at[1]:], piece)
				put("short", n, row[:at[0]]+piece[:2]+piece[3:]+row[at[1]:], piece)
			}
			if len(piece) > 2 && strings.ContainsAny(piece[:1], "\"`$") {
				put("half open", n, row[:at[1]-1]+row[at[1]:], piece)
			}
		}
		if n+1 < len(rows) && strings.TrimSpace(rows[n+1]) != "" {
			changed := slices.Clone(rows)
			changed[n] += " " + strings.TrimSpace(rows[n+1])
			changed = slices.Delete(changed, n+1, n+2)
			list = append(list, damage{"joined", strings.Join(changed, "\n") + "\n", rows[n], rows[n+1], changed[n], n + 1})
		}
		if width(row) > 0 {
			put("not indented", n, strings.TrimLeft(row, " "), "")
			put("less indented", n, row[2:], "")
		}
	}
	return list
}

// editor mends a file and knows what it said before.
type editor struct {
	script
	damage
	rows  map[string]string // every row, by its words
	first []string          // the rows as they were
	tries int
}

// same compares rows the way a person does who only looks at the words.
func same(s string) string {
	s = regexp.MustCompile(`^\s*(?:\d+\.|-) `).ReplaceAllString(s, "")
	return strings.ToLower(strings.TrimRight(strings.NewReplacer("`", "", "$", "", " ", "", "#", "").Replace(s), ".:"))
}

var onLine = regexp.MustCompile(`(?m)^Line#(\d+)(?: of \S+)?  (.*)`)

func (e *editor) Ask(q string) (string, bool) {
	a := e.reply(q)
	e.log.WriteString(q + "\n> " + a + "\n")
	return a, a != "(left)"
}

var numbered = regexp.MustCompile(`(?m)^  (\d)  (.*(?:\n     .*)*)`)

func (e *editor) reply(q string) string {
	if e.tries++; e.tries > 8 || e.row == "" && e.tries > 4 {
		return "(left)"
	}
	last := ""
	for _, m := range numbered.FindAllStringSubmatch(q, -1) {
		label, _, _ := strings.Cut(m[2], ", which ")
		place, there := strings.CutPrefix(label, "line it up with ")
		_, value, _ := strings.Cut(place, "  ")
		name, _, both := strings.Cut(label, ", and Line#")
		switch {
		case there && e.stood(value) == e.stood(asked(q)), label == "move this line into the block above it" && strings.Contains(e.how, "indented"),
			both && slices.ContainsFunc(slices.Collect(maps.Values(e.rows)), mentioning(name).MatchString), // The name is right where it is used.
			strings.HasSuffix(label, " should have it too") && strings.HasPrefix(label, e.lost+", and "),
			!both && e.lost != "" && (same(label) == same(e.lost) || label == "the text "+e.lost), e.row != "" && same(label) == same(e.row),
			strings.HasSuffix(label, " give something back") && strings.Contains(strings.ToLower(e.row), "return "):
			return m[1]
		}
		if !strings.HasPrefix(label, "remove this line") {
			last = m[1]
		}
		if strings.HasPrefix(label, "write") {
			break
		}
	}
	if last != "" && !strings.Contains(q[strings.LastIndex(q, "\nType "):], ", or ") && !strings.Contains(q, "\nType skip") {
		return last
	}
	if strings.Contains(q, "Nothing is indented under this line.") {
		below := ""
		for _, m := range numberedRow.FindAllStringSubmatch(q, -1) {
			if e.stood(m[2]) <= e.stood(asked(q)) {
				break
			}
			below = m[1]
		}
		if below != "" {
			return below
		}
	}
	if e.row == "" { // The row it shows is the one to say again.
		return cmp.Or(e.rows[same(asked(q))], "(left)")
	}
	whole := strings.Contains(q, "What should it say?") || strings.Contains(q, "Type the whole line") || strings.Contains(q, "Type one step") || e.tries%3 == 0
	whole = whole || strings.Contains(q, "Which file did you mean") || strings.Contains(q, "Which one did you mean") || strings.Contains(q, "needs a module called")
	if e.lost == "" || e.how == "joined" || whole {
		return strings.TrimSpace(e.row)
	}
	if was, now := splitCells(e.row), splitCells(e.now); strings.Contains(q, "What should the cell say?") {
		for i := range was {
			if i < len(now) && was[i] != now[i] {
				return strings.TrimSpace(was[i])
			}
		}
	}
	// What it cannot read is said again as a whole, and not only the lost word.
	if m := unread.FindStringSubmatch(q); m != nil {
		part := strings.Join(m[1:], "")
		for _, row := range strings.Split(e.text, "\n") {
			before, after, ok := strings.Cut(strings.TrimRight(row, "."), part)
			was := strings.TrimRight(e.row, ".")
			if ok && len(before)+len(after) <= len(was) && strings.HasPrefix(was, before) && strings.HasSuffix(was, after) {
				return was[len(before) : len(was)-len(after)]
			}
		}
	}
	return strings.Trim(e.lost, "`$")
}

// asked is the row that a question shows.
func asked(q string) string {
	if m := onLine.FindStringSubmatch(q); m != nil {
		return m[2]
	}
	return ""
}

// stood is how far in a row was before the damage.
func (e *editor) stood(row string) int {
	for _, first := range e.first {
		if same(first) == same(row) || same(row) == same(e.now) && first == e.row {
			return width(first)
		}
	}
	return 0
}

var numberedRow = regexp.MustCompile(`(?m)^ {4} ?(\d+)  (.*)$`)
var unread = regexp.MustCompile(`"(.*)" means here|read "(.*)" as one|compare in "(.*)"\.`)

// TestBrokenTutorial breaks the programs of the tutorial and gives the answers
// of somebody who knows what they said. Nothing may change into another program
// without a question, and a conversation ends with a program or with the way out.
// How many of them end with the program is not what this is about.
func TestBrokenTutorial(t *testing.T) {
	const step = 25 // One in 25 is enough to notice when something breaks.
	var mu sync.Mutex
	seen, n, good, all := map[string]bool{}, 0, 0, 0
	t.Run("all", func(t *testing.T) {
		for _, l := range lessons(t) {
			var list []damage
			for _, d := range damages(l.source()) {
				key := d.how + d.row + changedRow(l.source(), d.text)
				if d.row != "" && seen[key] {
					continue
				}
				seen[key] = true
				if n++; d.row == "" || n%step == 0 {
					list = append(list, d)
				}
			}
			t.Run(l.title, func(t *testing.T) {
				t.Parallel()
				program, err := Compile(l.write(t, t.TempDir(), l.source()), nil)
				if err != nil {
					t.Fatal(err)
				}
				want := meaningOf(program)
				rows := map[string]string{}
				for _, row := range strings.Split(l.source(), "\n") {
					rows[same(row)] = strings.TrimSpace(row)
				}
				path := l.write(t, t.TempDir(), "")
				for _, d := range list {
					if err := os.WriteFile(path, []byte(d.text), 0o600); err != nil {
						t.Fatal(err)
					}
					if _, err := Compile(path, nil); err == nil {
						continue // Nobody can notice this.
					}
					e := &editor{damage: d, rows: rows, first: strings.Split(l.source(), "\n")}
					began := time.Now()
					got, err := Compile(path, &Options{Ask: e})
					ok, spent := err == nil && meaningOf(got) == want, time.Since(began)
					mu.Lock()
					if all++; ok {
						good++
					}
					mu.Unlock()
					if !ok {
						t.Logf("%s, %v\n%s\n%s", d.how, err, changedRow(l.source(), d.text), e.log.String())
					}
					if err == nil && !ok && e.tries == 0 {
						t.Errorf("%s became another program without a question", d.how)
					}
					if err != nil && e.tries == 0 && !errors.Is(err, ErrStuck) || spent > 2*time.Second {
						t.Errorf("%s: %v after %v", d.how, err, spent)
					}
				}
			})
		}
	})
	t.Logf("%d of %d ended with the program", good, all)
}

// changedRow shows where two texts differ.
func changedRow(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for len(x) > 0 && len(y) > 0 && x[0] == y[0] {
		x, y = x[1:], y[1:]
	}
	for len(x) > 0 && len(y) > 0 && x[len(x)-1] == y[len(y)-1] {
		x, y = x[:len(x)-1], y[:len(y)-1]
	}
	return "  - " + strings.Join(x, "\n  - ") + "\n  + " + strings.Join(y, "\n  + ")
}
