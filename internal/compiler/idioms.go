package compiler

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// idiom is a common way to say something, and the sentence ASTARIA has for it.
// In a sentence, <1> is what the pattern found first, <value 1> is that as a
// value, <formula 1> as a calculation, <name 1> as one name, and <1 or x> is x
// when nothing was found.
type idiom struct {
	says   func() *regexp.Regexp // every row fits when there is no pattern
	means  string
	write  func(r *answers, m []string) []string // when a sentence is not enough; nil if it is something else after all
	header bool                                  // the colon at the end does not matter
	again  bool                                  // what it means can be another idiom from further down
}

// The first idiom that fits is taken, so the narrow ones come before the wide ones.
var idioms []idiom

func init() {
	idioms = []idiom{
		{says: printing, write: printOne, again: true},
		{says: together, write: runTogether, header: true},
		{says: beside, means: "<1>, <2>"},
		{says: element, write: changeElement},
		{says: braced, means: "<1>: <2>", again: true},
		{write: oneRow},
		{write: printMany},

		// Numbers that change
		{says: increasing, means: "add <2 or 1> to `<1>`"},
		{says: decreasing, means: "subtract <2 or 1> from `<1>`"},
		{says: plusPlus, means: "add 1 to `<1>`"},
		{says: minusMinus, means: "subtract 1 from `<1>`"},
		{says: compound, write: calculate},

		// Input, names and output
		{says: reading, write: askText},
		{says: converting, write: askNumber},
		{says: constant, means: "define `<1>` as a constant <value 2>"},
		{says: declared, means: "let `<1>` be <value 2>"},
		{says: printing, write: printCall},
		{says: saying, means: "print <1>"},

		// Lists
		{says: appending, means: "append <value 2> to `<1>`"},
		{says: deleting, means: "remove <formula 1>"},
		{says: sortCall, means: "sort `<1>`"},
		{says: sorting, write: sortNamed},

		// Loops
		{says: counting, write: countTo, header: true},
		{says: ranging, write: countRange, header: true},
		{says: forEach, write: eachOf, header: true},
		{says: forFrom, write: eachFrom, header: true},
		{says: untilThen, means: "repeat <0>", again: true},
		{says: asLongAs, means: "while<1>"},
		{says: counted, write: repeatTimes, header: true},

		// Errors
		{says: catching, write: catchError, header: true},
		{says: throwing, write: raiseError},

		// Conditions
		{says: enclosed, write: unwrap, header: true},
		{says: elseIf, means: "otherwise, if<1>"},

		// Plain words
		{says: changing, means: "set `<name 1>` to <value 2>"},
		{says: storing, write: func(r *answers, m []string) []string { return []string{r.assign(m[2], m[1])} }},
		{says: making, write: makeValue},
		{says: being, write: isValue},
		{says: afterwards, write: conditionLast},
		{says: calling, write: runCall},
	}
}

// familiar turns a common way to say something into the sentence ASTARIA has
// for it. The parts are tidied later. A second row can follow.
func (r *answers) familiar(s string) []string {
	s = strings.TrimSpace(strings.TrimSuffix(written(s), ";"))
	if v, ok := exact[strings.ToLower(s)]; ok {
		return []string{v}
	}
	for _, p := range idioms {
		text := s
		if p.header {
			text = strings.TrimSpace(strings.TrimSuffix(s, ":"))
		}
		m := []string{text}
		if p.says != nil {
			if m = p.says().FindStringSubmatch(text); m == nil {
				continue
			}
		}
		rows := []string{r.sentenceFor(p.means, m)}
		if p.write != nil {
			rows = p.write(r, m)
		}
		if rows == nil {
			continue
		}
		if !p.again {
			return rows
		}
		s = rows[0]
	}
	return []string{s}
}

// sentenceFor puts what a pattern found into a sentence.
func (r *answers) sentenceFor(means string, m []string) string {
	return blank1().ReplaceAllStringFunc(means, func(slot string) string {
		part := blank1().FindStringSubmatch(slot)
		n, _ := strconv.Atoi(part[2])
		text := m[n]
		if text == "" {
			return part[3]
		}
		switch part[1] {
		case "value":
			return r.ready(text)
		case "formula":
			return r.formula(text)
		case "name":
			return joined(text)
		}
		return text
	})
}

var blank1 = pattern(`<(?:(value|formula|name) )?(\d)(?: or ([^>]*))?>`)

// printOne reads print(x). Without its parentheses it is a sentence already.
func printOne(_ *answers, m []string) []string {
	if m[1] == "" || len(arguments(m[1])) != 1 {
		return nil
	}
	return []string{"print " + m[1]}
}

func runTogether(r *answers, _ []string) []string {
	return []string{r.assign("results", "") + "the results of running these tasks concurrently:"}
}

func changeElement(r *answers, m []string) []string {
	value := r.ready(m[3])
	switch {
	case m[2] == "=":
		return []string{"set " + r.formula(m[1]) + " to " + value}
	case m[2] == "-=":
		return []string{"subtract " + value + " from " + r.formula(m[1])}
	case strings.HasPrefix(value, `"`):
		return nil // Text is joined, not added.
	}
	return []string{"add " + value + " to " + r.formula(m[1])}
}

// oneRow reads "if x > 5: print x".
func oneRow(_ *answers, m []string) []string {
	if head, body, ok := oneLine(m[0], "if", "elif", "else", "otherwise"); ok {
		return []string{head + ", " + body}
	}
	return nil
}

func printMany(r *answers, m []string) []string {
	if !hasPrefixWord(m[0], "print") {
		return nil
	}
	rest := strings.TrimSpace(m[0][len("print"):])
	if list := arguments(ungroup(rest)); len(list) > 1 {
		ok := true
		for i, v := range list {
			code, fine := r.plain(v, false)
			if ok = ok && (fine || word(v)); fine {
				list[i] = code
			}
		}
		if code := "print " + strings.Join(list, ", "); ok && code != m[0] {
			return []string{code}
		}
	}
	if list := separate(r, rest); len(list) > 1 && strings.Contains(rest, `"`) {
		return []string{"print " + strings.Join(list, ", ")}
	}
	// Joined to text, a number would have to become text first. Print does that by itself.
	if list := pieces(rest); len(list) > 1 && strings.HasPrefix(list[0], `"`) {
		return []string{"print " + strings.Join(list, ", ")}
	}
	return nil
}

// separate lists values that only lack the commas between them. Something else than
// a value there can mean anything, so then there are none.
func separate(r *answers, s string) (list []string) {
	for s = strings.TrimSpace(s); s != ""; s = strings.TrimLeft(s, " ,") {
		end := 0
		switch s[0] {
		case '"', '`':
			end = skipQuoted(s, 0)
		case '$':
			end = strings.IndexByte(s[1:], '$') + 2
		default:
			if end = strings.IndexAny(s, " ,"); end < 0 {
				end = len(s)
			}
		}
		if end < 2 && !strings.ContainsFunc(s[:1], identPart) || end > len(s) {
			return nil
		}
		code, ok := r.plain(s[:end], false)
		if !ok {
			return nil
		}
		list, s = append(list, code), s[end:]
	}
	return list
}

func calculate(r *answers, m []string) []string {
	name, sign, value := joined(m[1]), m[2], m[3]
	switch {
	case !identifier(name):
		return nil
	case sign == "+" && !strings.Contains(value, `"`) && !slices.Contains(r.texts, name): // Text is joined, not added.
		return []string{"add " + r.ready(value) + " to `" + name + "`"}
	case sign == "-":
		return []string{"subtract " + r.ready(value) + " from `" + name + "`"}
	case operator().MatchString(value):
		value = "(" + value + ")"
	}
	return []string{"set `" + name + "` to $" + name + " " + sign + " " + value + "$"}
}

func askText(_ *answers, m []string) []string {
	if arguments(m[2]) == nil {
		return nil
	}
	return []string{"ask " + cmp.Or(m[2], `""`) + " and call it `" + m[1] + "`"}
}

// askNumber reads int(input("…")), which takes two steps.
func askNumber(_ *answers, m []string) []string {
	return []string{"ask " + cmp.Or(m[3], `""`) + " and call it `" + m[1] + "`", "Set `" + m[1] + "` to $" + m[2] + "(" + m[1] + ")$."}
}

// printCall reads print(x, y), which puts spaces in between.
func printCall(r *answers, m []string) []string {
	list, end := arguments(m[1]), ""
	if n := len(list); n > 1 && strings.ReplaceAll(list[n-1], " ", "") == `end=""` {
		list, end = list[:n-1], " without a newline"
	}
	if len(list) == 0 || list[0] == "" {
		return nil
	}
	for i := range list {
		list[i] = r.ready(list[i])
	}
	if len(list) > 1 {
		end = ` separated by " "` + end
	}
	return []string{"print " + strings.Join(list, ", ") + end}
}

func sortNamed(_ *answers, m []string) []string {
	s := "sort `" + m[1] + "`"
	if m[2] != "" {
		s += " in " + strings.ToLower(m[2]) + " order"
	}
	return []string{s}
}

// countTo reads for (i = 0; i < 10; i++).
func countTo(_ *answers, m []string) []string {
	if m[1] != m[3] || m[3] != m[6] {
		return nil
	}
	return []string{countUp(m[1], m[2], m[5], m[4] == "<")}
}

func countRange(_ *answers, m []string) []string {
	list := arguments(m[2])
	if len(list) == 1 {
		if m[1] == "_" {
			return []string{"repeat " + times(list[0])}
		}
		list = []string{"0", list[0]}
	}
	if len(list) != 2 {
		return nil
	}
	return []string{countUp(m[1], list[0], list[1], true)}
}

func eachOf(_ *answers, m []string) []string {
	from := downTo(m[4])
	if m[1] != "" {
		from = strings.TrimSuffix(from, ")")
	}
	if left, right, ok := cut(" "+strings.TrimPrefix(from, "from "), "to"); ok && !strings.ContainsAny(from, `"[`) {
		return []string{"for each `" + m[2] + "` from " + left + " to " + right + ":"}
	}
	s := "for each `" + m[2] + "`"
	if m[3] != "" {
		s += " and `" + m[3] + "`"
	}
	return []string{s + " in " + from + ":"}
}

func eachFrom(_ *answers, m []string) []string {
	return []string{"for each `" + m[1] + "` from " + downTo(m[2]) + ":"}
}

func downTo(s string) string {
	if strings.Contains(s, "steps") || !downward().MatchString(s) {
		return s
	}
	return downward().ReplaceAllString(s, " to ") + " in steps of -1"
}

func repeatTimes(_ *answers, m []string) []string {
	for _, w := range []string{"until", "time", "times", "the"} {
		if hasPrefixWord(m[1], w) {
			return nil
		}
	}
	return []string{"repeat " + times(m[1]) + ":"}
}

func times(n string) string {
	if n == "1" {
		return "1 time"
	}
	return n + " times"
}

// errorNames has the names of other languages for an error of ASTARIA.
var errorNames = map[string]string{
	"Exception": "Error", "BaseException": "Error", "Throwable": "Error",
	"ZeroDivisionError": "DivisionByZeroError", "OSError": "IOError", "UnicodeDecodeError": "EncodingError",
	"NumberFormatException": "ValueError", "IllegalArgumentException": "ValueError",
}

func errorName(s string) string {
	s = strings.TrimSpace(s)
	if name, ok := errorNames[s]; ok {
		return name
	}
	if name, ok := strings.CutSuffix(s, "Exception"); ok && name != "" {
		return name + "Error"
	}
	return s
}

// catchError reads "except (A, B) as e" and "catch (A | B e)".
func catchError(_ *answers, m []string) []string {
	s, name := unwrapped(m[1]), strings.Trim(m[2], "`")
	if hasPrefixWord(m[0], "catch") && s == m[1] {
		return nil // It is a sentence already, or close to one.
	}
	if s == "" {
		return []string{"catch:"}
	}
	list := either().Split(s, -1)
	if words := strings.Fields(list[len(list)-1]); name == "" && len(words) == 2 && s != m[1] {
		list[len(list)-1], name = words[0], words[1]
	}
	if name == "" && len(list) == 1 && identifier(s) && strings.ToLower(s[:1]) == s[:1] {
		return []string{"catch `" + s + "`:"}
	}
	for i := range list {
		if list[i] = errorName(list[i]); !identifier(list[i]) {
			return nil
		}
	}
	if s = "catch " + strings.Join(list, " or "); name != "" {
		s += " as `" + name + "`"
	}
	return []string{s + ":"}
}

// raiseError reads "raise ValueError(x)" and "throw new Error(x)".
func raiseError(r *answers, m []string) []string {
	name, list := m[1], arguments(m[2])
	_, known := r.known(name)
	switch {
	case m[2] == "" && r.handles && (known || name == ""):
		return []string{"raise the error again"}
	case !identifier(name) || known || len(list) > 1 || strings.ToUpper(name[:1]) != name[:1]:
		return nil
	case m[2] == "":
		return []string{"raise " + errorName(name)}
	}
	return []string{"raise " + errorName(name) + " with " + r.ready(list[0])}
}

func unwrap(_ *answers, m []string) []string {
	if arguments(m[2]) == nil {
		return nil
	}
	return []string{m[1] + " " + m[2] + ":"}
}

func makeValue(r *answers, m []string) []string {
	if v, ok := r.sure(m[2]); ok {
		return []string{r.assign(m[1], v)}
	}
	return nil
}

func isValue(r *answers, m []string) []string {
	v, ok := r.sure(m[2])
	if !ok && !r.file && word(m[2]) { // In a file, it can be a condition that lost its place.
		v, ok = "`"+m[2]+"`", true // Whether it is text is asked.
	}
	switch {
	case !ok || strings.HasSuffix(m[0], ":") || !assignable(m[1]):
		return nil
	case hasPrefixWord(m[0], "let"):
		return []string{"let `" + joined(m[1]) + "` be " + v}
	}
	return []string{r.assign(m[1], v)}
}

// conditionLast reads "print x if y".
func conditionLast(_ *answers, m []string) []string {
	bare := unquoted(m[0])
	if strings.HasSuffix(m[0], ":") || hasPrefixWord(m[0], "otherwise") || hasPrefixWord(m[0], "else") || strings.Contains(bare, " else ") || !strings.Contains(bare, " if ") {
		return nil
	}
	first, _, _ := strings.Cut(strings.ToLower(m[1]), " ")
	if first == "return" || exact[strings.ToLower(m[1])] != "" || first != "if" && slices.Contains(commandWords, first) {
		return []string{"if " + m[2] + ", " + m[1]}
	}
	return nil
}

func runCall(r *answers, m []string) []string {
	if arguments(m[0]) == nil {
		return nil
	}
	return []string{"run " + r.formula(m[0])}
}

// Functions that other languages know under another name.
var functions = map[string]string{
	"len": "length", "int": "Integer", "parseInt": "Integer", "float": "Float", "parseFloat": "Float", "str": "String",
	"sqrt": "math.sqrt", "max": "math.max", "min": "math.min", "abs": "math.abs", "round": "math.round",
}

// modern replaces the names of functions and the marks that ASTARIA writes as words.
func modern(s string) string {
	var b strings.Builder
	start := 0
	flush := func(end int) {
		part := s[start:end]
		b.WriteString(called().ReplaceAllStringFunc(part, func(call string) string {
			name := strings.TrimSuffix(call, "(")
			if f, ok := functions[name]; ok {
				return f + "("
			}
			if f, ok := strings.CutPrefix(name, "Math."); ok {
				return "math." + f + "("
			}
			return call
		}))
	}
	for i := 0; i < len(s); i++ {
		if s[i] == '"' || s[i] == '`' {
			end := skipQuoted(s, i)
			if end < 0 {
				break
			}
			flush(i)
			b.WriteString(s[i:end])
			start, i = end, end-1
		}
	}
	flush(len(s))
	return b.String()
}

var (
	escaped    = pattern(`^"(?:[^"\\]|\\.)*"`)
	special    = pattern(`\\[nrt"\\]`)
	braced     = pattern(`^((?i:if|else if|elif|else)\b[^{}]*?) *\{ *([^{};]+?);? *\}$`)
	untilThen  = pattern(`(?s)^(?i:until)\b.*$`)
	asLongAs   = pattern(`(?s)^(?i:as long as)\b(.*)$`)
	elseIf     = pattern(`(?s)^(?i:elif)\b(.*)$`)
	downward   = pattern(`(?i) down to `)
	curly      = strings.NewReplacer("“", `"`, "”", `"`, "‘", "'", "’", "'")
	inserted   = pattern(`\{([A-Za-z_][^{}"]*)\}`)
	constants  = pattern(`\b(True|TRUE|False|FALSE|None|NULL|nil|undefined)\b`)
	declared   = pattern(`^(?:var|int|float|double|string|bool|auto) ([A-Za-z_]\w*) *= *([^=].*)$`)
	constant   = pattern("^(?i:const) `?([A-Za-z_]\\w*)`? *= *([^=].*)$")
	compound   = pattern("^(`?[A-Za-z_][^=+*/%-]*?`?) *(\\+|-|\\*|/|%)= *(.+)$")
	plusPlus   = pattern("^`?([A-Za-z_]\\w*)`? *\\+\\+$")
	minusMinus = pattern("^`?([A-Za-z_]\\w*)`? *--$")
	increasing = pattern("^(?i:increment|increase) `?([A-Za-z_]\\w*)`?(?: (?i:by) (.+))?$")
	decreasing = pattern("^(?i:decrement|decrease) `?([A-Za-z_]\\w*)`?(?: (?i:by) (.+))?$")
	printing   = pattern(`^(?:print|console\.log|echo|puts) *\((.*)\)$`)
	saying     = pattern(`^(?i:echo|show|say|write|output) ([^=].*)$`)
	reading    = pattern("^(?:let |var )?`?([A-Za-z_]\\w*)`? *= *(?:input|prompt) *\\((.*?)\\)$")
	converting = pattern("^(?:let |var )?`?([A-Za-z_]\\w*)`? *= *(Integer|Float) *\\( *(?:input|prompt) *\\((.*?)\\) *\\)$")
	appending  = pattern("^`?([A-Za-z_]\\w*)`?\\.(?:append|push) *\\((.+)\\)$")
	deleting   = pattern(`^del ([A-Za-z_]\w*\[.+\])$`)
	sorting    = pattern("^(?i:sort) `?([A-Za-z_]\\w*)`?(?:,? (?:in )?(?i:(ascending|descending))(?: order)?)?$")
	sortCall   = pattern("^`?([A-Za-z_]\\w*)`?\\.sort *\\(\\)$")
	counting   = pattern("^(?i:for) *\\(? *(?:let |var |int )?([A-Za-z_]\\w*) *= *(.+?); *([A-Za-z_]\\w*) *(<=?) *(.+?); *([A-Za-z_]\\w*)\\+\\+ *\\)?$")
	ranging    = pattern("^(?i:for)(?: each)? `?([A-Za-z_]\\w*)`? in range *\\((.+)\\)$")
	forEach    = pattern("^(?i:for each|for every|foreach|for) *(\\()? *(?:let |const |var )?`?([A-Za-z_]\\w*)`?(?:(?:,| and) *`?([A-Za-z_]\\w*)`?)? +(?:in|of) +(.+)$")
	forFrom    = pattern("^(?i:for each|for every|for) +`?([A-Za-z_]\\w*)`? *(?:=|from) *(.+)$")
	counted    = pattern(`^(?i:repeat|loop|do this) (.+?)(?: times?)?$`)
	catching   = pattern("(?s)^(?i:except|catch)\\b *(.*?)(?: +(?i:as) +(`?[A-Za-z_]\\w*`?))?$")
	throwing   = pattern(`^(?:raise|throw)\b *(?:new +)?([\w.]*) *(?:\((.*)\))?(?: from \w+)?$`)
	either     = pattern(` *(?:\||,|\bor\b) *`)
	enclosed   = pattern(`^(?i:(if|while|until|elif|else if|otherwise, if)) *\((.*)\)$`)
	changing   = pattern("^(?i:change) `?(.+?)`? to (.+)$")
	storing    = pattern("^(?i:store) (.+) in `?([A-Za-z_]\\w*)`?$")
	making     = pattern("^(?i:make) `?([A-Za-z_]\\w*)`? (?:be )?(.+)$")
	being      = pattern("^(?:(?i:let|set) )?(`?[A-Za-z_][\\w ]*?`?) is (.+)$")
	afterwards = pattern(`^(.+[^,]) if (.+)$`)
	together   = pattern(`^(?i:run|do|perform)\b[^(]*\b(?i:concurrently|at the same time|at once|in parallel)$`)
	calling    = pattern(`^[A-Za-z_][\w.]*\(.*\)$`)
	element    = pattern(`^([A-Za-z_]\w*(?:\.\w+|\[[^\]]+\])+) *(=|\+=|-=) *([^=].*)$`)
	beside     = pattern(`^((?i:print) "(?:[^"]|"")*") +([A-Za-z_]\w*)$`)
)

// oneLine splits "if x > 5: print x".
func oneLine(s string, words ...string) (head, body string, ok bool) {
	if !slices.ContainsFunc(words, func(w string) bool { return hasPrefixWord(s, w) }) {
		return "", "", false
	}
	level := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '`':
			end := skipQuoted(s, i)
			if end < 0 {
				return "", "", false
			}
			i = end - 1
		case '(', '[', '{':
			level++
		case ')', ']', '}':
			level--
		case ':':
			if level == 0 {
				head, body = strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:])
				if hasPrefixWord(head, "elif") {
					head = "otherwise, if" + head[len("elif"):]
				}
				return head, body, body != ""
			}
		}
	}
	return "", "", false
}

// pieces splits a sum at its plus signs. Other text gives a single piece.
func pieces(s string) (list []string) {
	level, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '`':
			end := skipQuoted(s, i)
			if end < 0 {
				return nil
			}
			i = end - 1
		case '(', '[', '{':
			level++
		case ')', ']', '}':
			level--
		case ',':
			if level == 0 {
				return nil
			}
		case '+':
			if level == 0 {
				list = append(list, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	return append(list, strings.TrimSpace(s[start:]))
}

var exact = map[string]string{
	"break": "stop the loop", "stop": "stop the loop", "continue": "skip to the next iteration", "next": "skip to the next iteration", "skip": "skip to the next iteration",
	"exit": "end the program", "exit()": "end the program", "quit": "end the program", "quit()": "end the program", "loop forever": "while true",
}

// strings writes text the way ASTARIA does: "…", with ${…} for what is inserted.
func written(s string) string {
	s = besideText(s, curly)
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		free := i == 0 || strings.IndexByte(" ([{,=:+", s[i-1]) >= 0
		if c == 'f' && free && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\'') {
			if end := strings.IndexByte(s[i+2:], s[i+1]); end >= 0 && !strings.ContainsAny(inserted().ReplaceAllString(s[i+2:i+2+end], ""), "{}") {
				text := quote(inserted().ReplaceAllString(s[i+2:i+2+end], "$${$1}"))
				if special().MatchString(text) {
					text = "with escapes " + text
				}
				b.WriteString(text)
				i += end + 2
				continue
			}
		}
		if m := escaped().FindString(s[i:]); c == '"' && special().MatchString(m) && !strings.HasSuffix(s[:i], "with escapes ") {
			text := quote(strings.ReplaceAll(m[1:len(m)-1], `\"`, `"`))
			if special().MatchString(text) {
				text = "with escapes " + text
			}
			b.WriteString(text)
			i += len(m) - 1
			continue
		}
		if c == '"' || c == '`' {
			if end := skipQuoted(s, i); end > 0 {
				b.WriteString(s[i:end])
				i = end - 1
				continue
			}
		}
		if c == '\'' && free {
			if end := strings.IndexByte(s[i+1:], '\''); end >= 0 {
				after := i + end + 2
				if after == len(s) || strings.IndexByte(" )]},:+", s[after]) >= 0 {
					b.WriteString(quote(s[i+1 : i+1+end]))
					i = after - 1
					continue
				}
			}
		}
		b.WriteByte(c)
	}
	s = outside(b.String(), func(part string) string {
		part = constants().ReplaceAllStringFunc(part, func(w string) string {
			switch strings.ToLower(w) {
			case "true", "false":
				return strings.ToLower(w)
			}
			return "null"
		})
		part = strings.ReplaceAll(strings.ReplaceAll(part, "===", "=="), "!==", "!=")
		return strings.NewReplacer("&&", "and", "||", "or", "**", "^").Replace(part)
	})
	return modern(s)
}

// arguments splits a list at its commas.
func arguments(s string) (list []string) {
	level, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '`':
			end := skipQuoted(s, i)
			if end < 0 {
				return []string{s}
			}
			i = end - 1
		case '(', '[', '{':
			level++
		case ')', ']', '}':
			level--
			if level < 0 {
				return nil
			}
		case ',':
			if level == 0 {
				list = append(list, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if level != 0 {
		return nil
	}
	return append(list, strings.TrimSpace(s[start:]))
}

func (r *answers) assign(name, value string) string {
	name = joined(name)
	if n, ok := r.known(name); ok {
		return "set `" + n + "` to " + r.ready(value)
	}
	return "let `" + name + "` be " + r.ready(value)
}

// ready puts a value into its final form if it can be read as it is. A sum
// has to be marked as one before it becomes part of a sentence.
func (r *answers) ready(s string) string {
	if code, ok := r.plain(s, false); ok {
		return code
	}
	return s
}

// sure reads a value that cannot be the rest of a sentence.
func (r *answers) sure(s string) (string, bool) {
	code, ok := r.plain(s, false)
	return code, ok && (code != "`"+joined(s)+"`" || slices.Contains(r.names, joined(s)))
}

// countUp counts upwards. ASTARIA would count down from 0 to -1, so a loop that
// might have no turns says which way it goes.
func countUp(name, from, to string, short bool) string {
	a, e1 := strconv.ParseInt(from, 10, 32)
	b, e2 := strconv.ParseInt(to, 10, 32)
	steps := " in steps of 1"
	if short {
		if e2 == nil {
			to = strconv.FormatInt(b-1, 10)
			b--
		} else {
			to += " - 1"
		}
	}
	if e1 == nil && e2 == nil && a <= b {
		steps = ""
	}
	return "for each `" + name + "` from " + from + " to " + to + steps + ":"
}

// unwrapped takes off the parentheses around a whole text.
func unwrapped(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		if in := s[1 : len(s)-1]; arguments(in) != nil {
			return strings.TrimSpace(in)
		}
	}
	return s
}

// splitAt splits a text at a mark that is not inside quotes or brackets.
func splitAt(s string, mark byte) (list []string) {
	level, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '`':
			end := skipQuoted(s, i)
			if end < 0 {
				return []string{s}
			}
			i = end - 1
		case strings.IndexByte("([{", c) >= 0:
			level++
		case strings.IndexByte(")]}", c) >= 0:
			level--
		case c == mark && level == 0:
			list = append(list, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	return append(list, strings.TrimSpace(s[start:]))
}
