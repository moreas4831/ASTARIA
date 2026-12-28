package compiler

import (
	"fmt"
	"iter"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	bc "astaria/internal/bytecode"
)

// Sentences are tidied, never interpreted: the same thing written another way is
// accepted, and anything that is not certain is asked about.

// answers reads what someone wrote, in a file or as an answer. It knows the names in the program.
type answers struct {
	names   []string
	texts   []string // the names that hold a text
	made    made     // what the program declares
	file    bool     // case matters, and a short condition stays on one line
	block   bool     // unless something follows it
	unit    string   // one step of indentation
	handles bool     // an error was caught, so it can go on
}

// made is everything a program declares, by its kind: task, struct, enum, error
// or module.
type made map[string][]string

func (m made) of(kinds ...string) (names []string) {
	for _, k := range kinds {
		names = append(names, m[k]...)
	}
	return names
}

// unreadable explains why an answer was not used.
type unreadable string

func (u unreadable) Error() string { return string(u) }

// isNot says that an answer does not fit a place.
func isNot(a string, h *Hole) error {
	switch h.Kind {
	case "NUMBER":
		return unreadable(fmt.Sprintf("I need a number here, and I can't read \"%s\" as one.", a))
	case "CALL", "FORMULA":
		return unreadable(fmt.Sprintf("I need a task to run here, and I can't read \"%s\" as one.", a))
	case "ERROR", "ERRORS":
		return unreadable(fmt.Sprintf("I don't know an error called \"%s\".", a))
	case "TASK":
		return unreadable(fmt.Sprintf("I don't know a task called \"%s\".", a))
	case "TYPE":
		return unreadable(fmt.Sprintf("I don't know a type called \"%s\".", a))
	case "MEMBER":
		return unreadable(fmt.Sprintf("That enum doesn't have a value called \"%s\".", a))
	case "STRUCT":
		return unreadable(fmt.Sprintf("I don't know a struct called \"%s\".", a))
	}
	switch h.Want {
	case Condition:
		return unreadable(fmt.Sprintf("I can't see what to compare in \"%s\".", a))
	case Name:
		if _, there := fits[h.Kind]; there {
			return unreadable(fmt.Sprintf("I need a variable here, and I can't read \"%s\" as one.", a))
		}
		return unreadable(fmt.Sprintf("I can't use \"%s\" as a name.", a))
	}
	return unreadable(fmt.Sprintf("I'm not sure what \"%s\" means here.", a))
}

var fillers = []string{"the answer is", "it is", "it's", "its", "i think", "um", "uh", "well", "okay", "ok", "just", "please"}

var grouped = pattern(`\d{1,3}(?:,\d{3})+(?:\.\d+)?`)
var numeral = pattern(`^[+-]?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?$`)

var operator = pattern(` (?:[-+*/%^<>]|//|[<>=!]=) `)
var numberWords = strings.Fields("zero one two three four five six seven eight nine ten eleven twelve")

// outsides goes through the parts of a text that are not quoted or in a formula.
func outsides(s string) iter.Seq2[int, int] {
	return func(yield func(start, end int) bool) {
		start := 0
		for i := 0; i < len(s); i++ {
			if s[i] != '"' && s[i] != '`' && s[i] != '$' {
				continue
			}
			end := i + 2 + strings.IndexByte(s[i+1:], s[i])
			if s[i] != '$' {
				end = skipQuoted(s, i)
			}
			if end <= i+1 {
				break // It never ends, so it is no quote.
			}
			if !yield(start, i) {
				return
			}
			start, i = end, end-1
		}
		yield(start, len(s))
	}
}

// outside applies a change to those parts.
func outside(s string, change func(string) string) string {
	var b strings.Builder
	last := 0
	for start, end := range outsides(s) {
		b.WriteString(s[last:start])
		b.WriteString(change(s[start:end]))
		last = end
	}
	return b.String()
}

// ungroup turns 52,000 into 52000.
func ungroup(s string) string {
	if strings.ContainsAny(s, "[{(") {
		return s
	}
	return outside(s, func(part string) string {
		at := 0
		var b strings.Builder
		for _, m := range grouped().FindAllStringIndex(part, -1) {
			// 1,2345 and 1.5,000 are not grouped numbers.
			free := (m[0] == 0 || !strings.ContainsRune("0123456789.,", rune(part[m[0]-1]))) && (m[1] == len(part) || part[m[1]] < '0' || part[m[1]] > '9')
			b.WriteString(part[at:m[0]])
			text := part[m[0]:m[1]]
			if free {
				text = strings.ReplaceAll(text, ",", "")
			}
			b.WriteString(text)
			at = m[1]
		}
		return b.String() + part[at:]
	})
}

func hasPrefixWord(s, prefix string) bool {
	if len(s) < len(prefix) || !asciiEqual(s[:len(prefix)], prefix) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[len(prefix):])
	return len(s) == len(prefix) || !identPart(r) && r != '\''
}
func unfill(s string) string {
	for {
		before := s
		for _, f := range fillers {
			if hasPrefixWord(s, f) {
				s = strings.TrimLeft(s[len(f):], " ,:")
			}
		}
		if s == before {
			return s
		}
	}
}

// unframe removes the words of the statement that surround the hole.
func unframe(s string, h *Hole) string {
	if before := strings.TrimSpace(h.before); before != "" && hasPrefixWord(s, before) {
		s = strings.TrimSpace(s[len(before):])
	} else if words := strings.Fields(before); len(words) > 1 {
		if last := words[len(words)-1]; hasPrefixWord(s, last) {
			s = strings.TrimSpace(s[len(last):])
		}
	}
	for _, w := range h.after {
		if len(w) > 1 && len(s) > len(w) && asciiEqual(s[len(s)-len(w):], w) && s[len(s)-len(w)-1] == ' ' {
			return strings.TrimSpace(s[:len(s)-len(w)])
		}
	}
	return s
}

// forms lists an answer as it is and then with less and less around it.
func forms(a string, h *Hole) []string {
	list := []string{a}
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(list, s) {
			list = append(list, s)
		}
	}
	add(strings.TrimRight(a, ".!"))
	for _, s := range slices.Clone(list) {
		add(unframe(s, h))
	}
	for _, s := range slices.Clone(list) {
		add(unfill(s))
		add(unframe(unfill(s), h))
	}
	return list
}

// parsed reads a text as one part of a statement.
func parsed(s string, read1 func(*cursor) *expr) (x *expr, e *Error) {
	defer func() {
		if e = caught(recover()); e != nil {
			x = nil
		}
	}()
	p := bc.Pos{File: "answer", Line: 1, Column: 1, Source: s}
	parts := split(line{Pos: p, text: s})
	if len(parts) != 1 || parts[0].terminated || parts[0].text != s {
		fail(p, "expected one value")
	}
	c := read(parts[0])
	x = read1(c)
	c.done()
	return x, nil
}

// assignable tells "total price = 5" from "if x = 5".
func assignable(s string) bool {
	words := strings.Fields(strings.ToLower(s))
	return identifier(joined(s)) && len(words) <= 3 && !slices.Contains(words, "be") && !slices.Contains(commandWords, words[0])
}

var commandWords = strings.Fields("print display let set add subtract ask sort if otherwise repeat for while")

// starters are the other words that a step of a beginner starts with.
var starters = strings.Fields("say show write make find calculate count")

// early refuses an answer that belongs to a later question: the next step, or
// the end of the program, while a part of this step is still missing.
func (r *answers) early(s, part string) error {
	first, _, more := strings.Cut(strings.ToLower(s), " ")
	switch {
	case r.file:
		return nil
	case oneOf(strings.TrimSuffix(s, ":"), finished[:5]):
		return unreadable(fmt.Sprintf("This step isn't finished yet. It still needs a %s.", part))
	case oneOf(s, skips) && !slices.Contains(r.names, s):
		return unreadable(fmt.Sprintf("This can't be skipped. The step still needs a %s.", part))
	case slices.Contains(commandWords, first), first == "else", strings.HasSuffix(s, ":") && startsStep(s), more && slices.Contains(starters, first):
		return unreadable(fmt.Sprintf("\"%s\" sounds like a whole step, and I only need a %s here.", s, part))
	}
	return nil
}

// joined makes one name out of several words.
func joined(s string) string { return strings.Join(strings.Fields(strings.Trim(s, "`")), "_") }

func (r *answers) known(s string) (string, bool) { return r.among(r.names, s) }
func (r *answers) among(names []string, s string) (string, bool) {
	s = joined(s)
	if slices.Contains(names, s) {
		return s, true
	}
	if r.file {
		return "", false
	}
	found := ""
	for _, n := range names {
		if strings.EqualFold(n, s) && found != n {
			if found != "" {
				return "", false
			}
			found = n
		}
	}
	return found, found != ""
}

// quoteNames puts backticks around names the program already has.
func (r *answers) quoteNames(s string) string {
	return outside(s, func(part string) string {
		for _, n := range r.names {
			if spaced := strings.ReplaceAll(n, "_", " "); spaced != n {
				part = strings.ReplaceAll(part, spaced, n)
			}
		}
		var b strings.Builder
		for i := 0; i < len(part); {
			c, n := utf8.DecodeRuneInString(part[i:])
			if !identStart(c) {
				b.WriteString(part[i : i+n])
				i += n
				continue
			}
			end := i + n
			for end < len(part) {
				c, n := utf8.DecodeRuneInString(part[end:])
				if !identPart(c) && c != '\'' {
					break
				}
				end += n
			}
			word := part[i:end]
			if slices.Contains(r.names, word) && !reserved(word) {
				word = "`" + word + "`"
			}
			b.WriteString(word)
			i = end
		}
		return b.String()
	})
}

// plain reads a value that needs no questions.
func (r *answers) plain(s string, number bool) (string, bool) {
	s = ungroup(besideText(s, starred))
	if number {
		s = strings.Trim(s, `"'“”‘’`)
		if i := slices.IndexFunc(numberWords, func(w string) bool { return strings.EqualFold(w, s) }); i >= 0 {
			return fmt.Sprint(i), true
		}
	}
	if n, ok := r.known(s); ok {
		return "`" + n + "`", true
	}
	if m := nothingIn().FindStringSubmatch(s); m != nil {
		return map[bool]string{true: "[]", false: "{}"}[strings.EqualFold(m[1], "list")], true
	}
	if of, ok := cutWord(strings.TrimPrefix(s, "the "), "length of"); ok {
		code, ok := r.plain(of, false)
		return "the length of " + code, ok
	}
	for _, v := range []string{s, r.quoteNames(s)} {
		if x, e := parsed(v, (*cursor).value); e == nil {
			if number && x.op == "const" {
				switch x.val.(type) {
				case int64, float64:
				default:
					return "", false
				}
			}
			return v, true
		}
	}
	if at := strings.IndexAny(bare(s), ".["); at > 0 {
		if owner := bare(s)[:at]; slices.Contains(r.names, owner) || slices.Contains(r.made.of("enum", "module"), owner) {
			if x, e := parsed(r.formula(s), (*cursor).value); e == nil && x.op != "tuple" {
				return r.formula(s), true
			}
		}
	}
	if code, ok := r.collection(s); ok {
		return code, true
	}
	formula := r.formula(r.quoteNames(s))
	if operator().MatchString(s) || strings.HasSuffix(s, ")") || strings.HasSuffix(s, "]") || strings.ContainsAny(s, "+-*/%^") { // Text would have quotes.
		if x, e := parsed(formula, (*cursor).value); e == nil && x.op != "tuple" {
			return formula, true
		}
	}
	return "", false
}

// formula writes a calculation, a call or a part of something. Tasks are called
// the way they were declared.
func (r *answers) formula(s string) string {
	s = besideText(s, unmark)
	for _, task := range r.made["task"] {
		if r.file {
			break // Capitals matter there.
		}
		for i := 0; i+len(task) < len(s); i++ {
			if s[i+len(task)] == '(' && strings.EqualFold(s[i:i+len(task)], task) && (i == 0 || !identPart(rune(s[i-1])) && s[i-1] != '.') {
				s = s[:i] + task + s[i+len(task):]
			}
		}
	}
	return "$" + s + "$"
}

// besideText changes what is not inside quotes, formulas and names included.
func besideText(s string, change *strings.Replacer) string {
	var b strings.Builder
	last := 0
	for i := 0; i < len(s); i++ {
		if s[i] != '"' {
			continue
		}
		end := skipQuoted(s, i)
		if end < 0 {
			break // It never ends, so it is no quote.
		}
		b.WriteString(change.Replace(s[last:i]) + s[i:end])
		last, i = end, end-1
	}
	return b.String() + change.Replace(s[last:])
}

var (
	unmark  = strings.NewReplacer("`", "", "$", "")
	starred = strings.NewReplacer("×", "*")
)

// collection reads the parts of a list or a dictionary one by one.
func (r *answers) collection(s string) (string, bool) {
	list, dict := strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]"), strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}")
	if !list && !dict {
		return "", false
	}
	parts := arguments(strings.TrimRight(neighbors().ReplaceAllString(s[1:len(s)-1], `$1, "`), ", "))
	for i, part := range parts {
		var ready []string
		if key, value, ok := cutColon(part); ok && dict {
			ready = []string{key, value}
		} else if ready = []string{part}; dict {
			return "", false
		}
		for j := range ready {
			code, ok := r.plain(strings.TrimSpace(ready[j]), false)
			if !ok {
				return "", false
			}
			ready[j] = code
		}
		parts[i] = strings.Join(ready, ": ")
	}
	code := s[:1] + strings.Join(parts, ", ") + s[len(s)-1:]
	_, err := parsed(code, (*cursor).value)
	return code, err == nil && len(parts) > 0
}

func quote(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// word reports whether a text can be a name that nobody has explained yet.
func word(s string) bool {
	return identifier(s) && !strings.ContainsRune(s, ' ') && !slices.Contains([]string{"the", "an"}, strings.ToLower(s))
}

func (r *answers) value(a string, h *Hole) (string, error) {
	if h.Kind == "ITEMS" && numeral().MatchString(strings.TrimRight(a, " .!")) {
		return "", unreadable(fmt.Sprintf("I need several things to go through here, and %s is only one number.", a))
	}
	if strings.HasPrefix(a, `"`) {
		if end := skipQuoted(a, 0); end > 0 && strings.HasPrefix(a[end:], ":") { // A whole row, and not one text.
			return "", isNot(a, h)
		}
	}
	list := forms(a, h)
	for _, s := range list {
		if code, ok := r.plain(s, h.Kind == "NUMBER"); ok {
			return code, nil
		}
	}
	if h.Kind == "NUMBER" {
		return "", isNot(a, h)
	}
	s := unframe(a, h)
	if inner := strings.Trim(s, `"'“”‘’`); inner != "" && (len(inner) < len(s)) && strings.ContainsRune(`"'“‘`, []rune(s)[0]) && !(r.file && strings.ContainsAny(inner, "\"`$")) {
		return quote(inner), nil
	}
	if h.Kind == "CALL" || h.Kind == "FORMULA" {
		return "", isNot(a, h)
	}
	// Anything can be printed, but elsewhere this is an answer to a question nobody asked.
	if h.Kind != "OUTPUT" {
		if err := r.early(s, "value"); err != nil {
			return "", err
		}
	}
	if !r.file && oneOf(s, []string{"yes", "no"}) && !slices.Contains(r.names, s) {
		return "", unreadable("I need a value here, so I can't use a yes or a no.")
	}
	if word(s) {
		return "`" + s + "`", nil // Text has quotes. Whoever forgot them is asked what the name is.
	}
	// In a file nobody was asked for a value, so loose words could be anything.
	// Nobody goes through a phrase letter by letter without quotes around it.
	if r.file || h.Kind == "ITEMS" || strings.ContainsAny(s, "\"`$") || !strings.ContainsFunc(s, func(r rune) bool { return r > unicode.MaxASCII || unicode.IsLetter(r) }) {
		return "", isNot(a, h)
	}
	return quote(s), nil
}

func (r *answers) name(a string, h *Hole) (string, error) {
	if _, there := r.known(a); !there && (strings.Contains(a, " ") || oneOf(a, finished[:5])) {
		if err := r.early(a, "name"); err != nil {
			return "", err
		}
	}
	for _, s := range forms(a, h) {
		for _, f := range []string{"call it ", "the ", "a ", "an ", "each ", "every "} {
			if len(s) > len(f) && asciiEqual(s[:len(f)], f) {
				s = s[len(f):]
			}
		}
		s = strings.Trim(s, `"'`)
		if (alike[h.Kind] == "TARGET" || strings.HasPrefix(h.Kind, "TARGET")) && !strings.Contains(s, "$") && (strings.HasSuffix(s, "]") || dotted().MatchString(s)) {
			s = r.formula(s)
		}
		if x, e := parsed(s, (*cursor).target); e == nil && (x.op == "name" || h.Kind != "" && strings.Contains(s, "$")) {
			return s, nil
		}
		s = strings.Trim(s, "`")
		if n, ok := r.known(s); ok {
			return "`" + n + "`", nil
		}
		words := strings.Fields(s)
		if len(words) > 1 && h.Kind != "" && h.Kind != "NAME" {
			continue // It has to be a name that is there already.
		}
		if len(words) <= 3 && !(len(words) > 1 && numeral().MatchString(words[len(words)-1])) {
			if s = strings.Join(words, "_"); identifier(s) {
				return "`" + s + "`", nil
			}
		}
	}
	return "", isNot(a, h)
}

// Each phrase is another way to write the comparison next to it.
var comparisons = [][2]string{
	{"is greater than or equal to", "is at least"}, {"is at least", "is at least"}, {">=", "is at least"}, {"≥", "is at least"},
	{"is less than or equal to", "is at most"}, {"is at most", "is at most"}, {"<=", "is at most"}, {"≤", "is at most"},
	{"is not equal to", "is not equal to"}, {"is not divisible by", "is not divisible by"}, {"is divisible by", "is divisible by"},
	{"is greater than", "is greater than"}, {"is bigger than", "is greater than"}, {"is larger than", "is greater than"}, {"is higher than", "is greater than"}, {"is more than", "is greater than"}, {"is above", "is greater than"}, {"is over", "is greater than"},
	{"is less than", "is less than"}, {"is smaller than", "is less than"}, {"is lower than", "is less than"}, {"is fewer than", "is less than"}, {"is below", "is less than"}, {"is under", "is less than"},
	{"is the same as", "is equal to"}, {"is equal to", "is equal to"}, {"equals", "is equal to"},
	{"does not contain", "does not contain"}, {"doesn't contain", "does not contain"}, {"doesnt contain", "does not contain"}, {"contains", "contains"}, {"starts with", "starts with"}, {"ends with", "ends with"},
	{"!=", "is not equal to"}, {"≠", "is not equal to"}, {"==", "is equal to"}, {"=", "is equal to"}, {">", "is greater than"}, {"<", "is less than"},
	{"is not", "is not equal to"}, {"isn't", "is not equal to"}, {"isnt", "is not equal to"}, {"is", "is equal to"},
}

// chained matches "0 < x < 10", which compares the middle twice.
var chained = pattern("^([^\"<>=]+)( <=? )([^\"<>=]+)( <=? )([^\"<>=]+)$")
var symbols = pattern(`\s*(>=|<=|!=|==|≥|≤|≠|=|<|>)\s*`)
var described = []string{"is not positive", "is not negative", "is not empty", "is empty", "is not blank", "is blank", "is positive", "is negative", "is true", "is false", "is not null", "is null"}

// cut splits a text at a phrase that stands on its own, ignoring quoted parts.
func cut(s, phrase string) (left, right string, ok bool) {
	for start, end := range outsides(s) {
		part := s[start:end]
		lower := strings.ToLower(part)
		if i := strings.Index(lower, " "+phrase+" "); i >= 0 && len(lower) == len(part) {
			at := start + i
			return strings.TrimSpace(s[:at]), strings.TrimSpace(s[at+len(phrase)+2:]), true
		}
	}
	return "", "", false
}

func (r *answers) condition(a string, h *Hole) (string, error) {
	list := forms(a, h)
	for _, s := range slices.Clone(list) {
		for _, f := range []string{"if ", "while ", "until "} {
			if len(s) > len(f) && asciiEqual(s[:len(f)], f) {
				list = append(list, s[len(f):])
			}
		}
	}
	for _, s := range list {
		if code, ok := r.plainCondition(s); ok {
			return code, nil
		}
	}
	s := outside(list[len(list)-1], func(part string) string { return symbols().ReplaceAllString(part, " $1 ") })
	return r.clause(s, a)
}
func (r *answers) plainCondition(s string) (string, bool) {
	s = ungroup(besideText(s, starred))
	for _, v := range []string{s, r.quoteNames(s)} {
		// A lone value is not a condition unless it is one of the program's names.
		if x, e := parsed(v, func(c *cursor) *expr { return c.expression(1) }); e == nil && (x.op != "const" || v == "true" || v == "false") {
			return v, true
		}
	}
	return "", false
}

func (r *answers) clause(s, a string) (string, error) {
	s = strings.TrimSpace(s)
	if code, ok := r.plainCondition(s); ok {
		return code, nil
	}
	if strings.Contains(s, "(") {
		if x, e := parsed(r.formula(s), func(c *cursor) *expr { return c.expression(1) }); e == nil && x.op != "const" {
			return r.formula(s), nil
		}
	}
	if !strings.Contains(strings.ToLower(s), " between ") {
		for _, joint := range []string{"or", "and"} {
			if left, right, ok := cut(s, joint); ok {
				x, err := r.clause(left, a)
				if err != nil {
					return "", err
				}
				y, err := r.clause(right, a)
				return x + " " + joint + " " + y, err
			}
		}
	}
	if hasPrefixWord(s, "not") {
		code, err := r.clause(s[len("not"):], a)
		return "not " + code, err
	}
	if m := chained().FindStringSubmatch(s); m != nil {
		x, err := r.clause(m[1]+m[2]+m[3], a)
		if err != nil {
			return "", err
		}
		y, err := r.clause(m[3]+m[4]+m[5], a)
		return x + " and " + y, err
	}
	for _, c := range comparisons {
		left, right, ok := cut(s, c[0])
		if !ok || left == "" || right == "" {
			continue
		}
		if c[0] == "is" || c[0] == "is not" {
			if slices.ContainsFunc(described, func(state string) bool { return strings.HasSuffix(strings.ToLower(s), " "+state) }) {
				break
			}
		}
		x, err := r.side(left, a)
		if err != nil {
			return "", err
		}
		y, err := r.side(right, a)
		if err != nil {
			return "", err
		}
		return x + " " + c[1] + " " + y, nil
	}
	for _, state := range described {
		if n := len(s) - len(state); n > 1 && asciiEqual(s[n:], state) {
			x, err := r.side(strings.TrimSpace(s[:n]), a)
			return x + " " + state, err
		}
	}
	return "", isNot(a, &Hole{Want: Condition})
}

// stateWords are the last words of "is empty" and the like. In a file, a word
// that is nearly one of them is a slip and not a name.
var stateWords = sync.OnceValue(func() (list []string) {
	for _, state := range described {
		list = append(list, state[strings.LastIndex(state, " ")+1:])
	}
	slices.Sort(list)
	return slices.Compact(list)
})

func (r *answers) side(s, a string) (string, error) {
	if code, ok := r.plain(s, false); ok {
		return code, nil
	}
	if word(s) && !related(s) && near(s, stateWords()) == "" {
		return "`" + s + "`", nil
	}
	return "", isNot(a, &Hole{Want: Condition})
}

func (r *answers) typeName(a string, h *Hole) (string, error) {
	for _, s := range forms(a, h) {
		for _, f := range []string{"a ", "an "} {
			if len(s) > len(f) && asciiEqual(s[:len(f)], f) {
				s = s[len(f):]
			}
		}
		if n := englishType(strings.ToLower(s)); n != strings.ToLower(s) {
			return n, nil
		}
		if _, e := parsed(s, func(c *cursor) *expr { c.typeName(); return nil }); e == nil {
			return s, nil
		}
	}
	return "", isNot(a, h)
}

// errorName reads the name of an error that exists. Case and spaces do not matter.
func (r *answers) errorName(a string, h *Hole) (string, error) {
	var list []string
	for _, s := range strings.Split(unframe(strings.TrimRight(a, ".!"), h), " or ") {
		s = strings.ReplaceAll(strings.Trim(s, " `\""), " ", "")
		found := ""
		for n := range bc.Parents {
			if strings.EqualFold(n, s) {
				found = n
			}
		}
		if n, ok := r.among(r.made["error"], s); ok && found == "" {
			found = n
		}
		if found == "" {
			return "", isNot(a, h)
		}
		list = append(list, found)
	}
	return strings.Join(list, " or "), nil
}

// task reads the name of a task, or a whole call of one.
func (r *answers) task(a string, h *Hole) (string, error) {
	s := strings.Trim(strings.TrimRight(a, ".!"), "`$ ")
	name, inputs, call := strings.Cut(s, "(")
	if n, ok := r.among(slices.Concat(r.made["task"], r.made["struct"]), name); ok {
		name = n
	} else if _, ok := bc.Builtins[name]; !ok {
		return "", isNot(a, h)
	}
	if !call {
		return name, nil
	}
	s = name + "(" + inputs
	if x, e := parsed("$"+s+"$", (*cursor).value); e != nil || x.op != "call" {
		return "", isNot(a, h)
	}
	return s, nil
}

// piece reads the answer for a hole inside a statement.
func (r *answers) piece(a string, h *Hole) (string, error) {
	switch h.Kind {
	case "ERROR", "ERRORS":
		return r.errorName(a, h)
	case "TASK":
		return r.task(a, h)
	case "STRUCT":
		if n, ok := r.among(r.made["struct"], strings.TrimRight(a, ".!")); ok {
			return n, nil
		}
		return "", isNot(a, h)
	case "MEMBER":
		if n, ok := r.among(r.made["member"], strings.TrimRight(a, ".!")); ok {
			return n, nil
		}
		return "", isNot(a, h)
	case "TITLE":
		if n := strings.ReplaceAll(strings.Trim(a, "`.! "), " ", "_"); identifier(n) && !reserved(n) {
			return n, nil
		}
		return "", isNot(a, h)
	}
	switch h.Want {
	case Name:
		return r.name(a, h)
	case Condition:
		return r.condition(a, h)
	case Type:
		return r.typeName(a, h)
	}
	return r.value(a, h)
}

var assignment = pattern("^(?i:let |set )?(`?[^\"$=<>!]+?`?) *= *([^=].*)$")
var naming = pattern("^(?i:let) (`?[A-Za-z_][\\w ]*?`?) be (.+)$")
var nothingIn = pattern(`^(?i:(?:an? )?(?:new )?empty (list|dictionary))$`)
var question = pattern(`^(?i:ask)(?: (?i:the (?:user|player|person)(?: for)?|(?:(?:user|player|person) )?for))? (.+?)(?:,? and (?i:call it|name it|(?:save|store|keep) it (?:as|in))(?: (.+))?)?$`)
var unparted = pattern("^([^\"]+?) ((?i:print|display|say|show|write|ask|add|subtract|set|let|stop) .+)$") // "if a is 1 print a"
var eachName = pattern("^For each `(\\w+)`")                                                               // "for each n in xs: print it"
var pronoun = pattern(`\b(?i:it)\b`)
var thenClause = pattern(`(?i),? then `)

// statement reads an answer as one or two lines of code. Lines under a header are indented.
func (r *answers) statement(a string) ([]string, error) {
	bad := isNot(a, &Hole{Want: Instruction})
	a = marker().ReplaceAllString(strings.TrimSpace(a), "")
	s := strings.TrimRight(a, " .!")
	if u := unfill(s); u != "" && !hasPrefixWord(s, "please") {
		s = u
	}
	loops := []string{"for", "while", "until", "repeat", "loop"}
	head, body, ok := oneLine(s, loops...)
	if m := unparted().FindStringSubmatch(s); !ok && m != nil && slices.ContainsFunc(loops, func(w string) bool { return hasPrefixWord(s, w) }) {
		head, body, ok = strings.TrimRight(m[1], ", "), m[2], true
	}
	if ok {
		rows, err := r.statement(head + ":")
		if err != nil || !strings.HasSuffix(rows[0], ":") {
			return nil, bad
		}
		if m := eachName().FindStringSubmatch(rows[0]); m != nil {
			body = outside(body, func(part string) string { return pronoun().ReplaceAllString(part, m[1]) })
		}
		more, err := r.statement(body)
		return r.under(rows[0], more), err
	}
	var more string
	if code, ok := r.quiet(s); !ok || code != s {
		rows := r.familiar(s)
		if s = rows[0]; len(rows) > 1 {
			more = rows[1]
		}
	}
	for _, w := range [][2]string{{"else", "otherwise"}, {"for every", "for each"}} {
		if hasPrefixWord(s, w[0]) {
			s = w[1] + s[len(w[0]):]
		}
	}
	if s != "" && asciiEqual(s, "for") {
		s = "for each"
	}
	if m := naming().FindStringSubmatch(s); m != nil && nothingIn().MatchString(m[2]) {
		s = "let " + m[1] + " be " + r.ready(m[2])
	} else if m != nil && len(arguments(m[2])) > 1 {
		if list, ok := r.collection("[" + m[2] + "]"); ok { // Several values are a list.
			s = "let " + m[1] + " be " + list
		}
	}
	if m := assignment().FindStringSubmatch(s); m != nil && assignable(m[1]) {
		name := joined(m[1])
		if values := arguments(ungroup(m[2])); len(values) > 1 { // Several values are a list.
			if list, ok := r.collection("[" + m[2] + "]"); ok {
				m[2] = list
			}
		}
		s = "let `" + name + "` be " + r.ready(m[2])
		if n, ok := r.known(name); ok && !hasPrefixWord(a, "let") {
			s = "set `" + n + "` to " + r.ready(m[2])
		}
	}
	if hasPrefixWord(s, "otherwise") {
		return r.otherwise(strings.TrimLeft(s[len("otherwise"):], " ,:"))
	}
	if (line{tokens: tokenizeQuietly(s + ":")}).continues() {
		if code, err := r.fix(strings.TrimSuffix(s, ":")+":", attempts, r.piece, bad); err == nil {
			return []string{finish(code)}, nil
		}
	}
	if hasPrefixWord(s, "if") {
		s = outside(s, func(part string) string { return thenClause().ReplaceAllString(part, ", ") })
		if head, body, ok := inlineIf(s); ok {
			return r.conditional(head, body)
		}
		if m := unparted().FindStringSubmatch(s); m != nil {
			return r.conditional(m[1], m[2])
		}
	}
	m := question().FindStringSubmatch(s)
	if m != nil && m[2] != "" && strings.HasPrefix(m[1], "\"") && skipQuoted(m[1], 0) == len(m[1]) {
		s = "ask " + m[1] + " and call it " + m[2]
	} else if m != nil && !strings.HasPrefix(m[1], "\"") {
		// The question has its own end mark, so it is read before the sentence is split.
		value, err := r.value(m[1], &Hole{Want: Value, Ask: "What should I ask?"})
		if _, known := r.known(m[1]); word(m[1]) && !known {
			value = quote(m[1])
		}
		if err != nil && !strings.ContainsAny(m[1], "\"`$") {
			value, err = quote(m[1]), nil // What to ask is always text.
		}
		if err != nil {
			return nil, err
		}
		s = "ask " + value + " and call it " + m[2]
	}
	if hasPrefixWord(s, "print") || hasPrefixWord(s, "display") {
		if rows, err := r.print(s, a[len(strings.TrimRight(a, " .!")):]); rows != nil || err != nil {
			return rows, err
		}
	}
	code, err := r.fix(s, nil, r.piece, bad)
	if err != nil {
		return nil, err
	}
	if more != "" {
		return []string{finish(code), more}, nil
	}
	return []string{finish(code)}, nil
}

func (r *answers) otherwise(rest string) ([]string, error) {
	if rest == "" {
		return []string{"Otherwise:"}, nil
	}
	rows, err := r.statement(rest)
	if !hasPrefixWord(rest, "if") {
		return r.under("Otherwise:", rows), err
	}
	if err != nil {
		return nil, err
	}
	rows[0] = "Otherwise, i" + rows[0][1:]
	return rows, nil
}

// conditional reads an If with its only step, which can stay on its line.
func (r *answers) conditional(head, body string) ([]string, error) {
	rows, err := r.statement(head)
	if err != nil {
		return nil, err
	}
	more, err := r.statement(body)
	if err == nil && r.file && !r.block && len(more) == 1 && !strings.HasSuffix(more[0], ":") {
		return []string{strings.TrimSuffix(rows[0], ":") + ", " + strings.ToLower(more[0][:1]) + more[0][1:]}, nil
	}
	return r.under(rows[0], more), err
}

// print reads what to print. The end marks can belong to the text.
func (r *answers) print(s, marks string) ([]string, error) {
	verb, rest, _ := strings.Cut(strings.TrimSuffix(s+marks, "."), " ")
	loud := strings.HasSuffix(strings.TrimSpace(marks), "!")
	if code, clean := r.quiet(s); clean && !(loud && strings.Contains(rest, ",") && !strings.Contains(rest, `"`)) {
		return []string{finish(code)}, nil
	}
	if rest = strings.TrimSpace(rest); rest == "" {
		return nil, nil
	}
	value, err := r.value(rest, &Hole{Want: Value, Ask: "What should I print?"})
	return []string{finish(verb + " " + value)}, err
}

func (r *answers) under(header string, body []string) []string {
	unit := r.unit
	if unit == "" {
		unit = "    "
	}
	rows := []string{header}
	for _, row := range body {
		rows = append(rows, unit+row)
	}
	return rows
}

// inlineIf splits "if a, b" at the comma that ends the condition.
func inlineIf(s string) (head, body string, ok bool) {
	pos, depth := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '`':
			end := skipQuoted(s, i)
			if end < 0 {
				return "", "", false
			}
			i = end - 1
		case '$':
			end := strings.IndexByte(s[i+1:], '$')
			if end < 0 {
				return "", "", false
			}
			i += end + 1
		case '[', '(', '{':
			depth++
		case ']', ')', '}':
			depth--
		case ',':
			if depth == 0 && i+1 < len(s) && s[i+1] == ' ' {
				pos = i
			}
		}
		if pos > 0 {
			break
		}
	}
	if pos == 0 {
		return "", "", false
	}
	return s[:pos], strings.TrimSpace(s[pos+1:]), true
}

// finish gives a statement its capital letter and its end mark.
func finish(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	s = string(unicode.ToUpper(r)) + s[n:]
	if !strings.HasSuffix(s, ":") && !strings.HasSuffix(s, "?") {
		s += "."
	}
	return s
}

// quiet fixes a statement only as far as that needs no questions.
func (r *answers) quiet(s string) (string, bool) {
	code, err := r.fix(s, nil, func(have string, h *Hole) (string, error) {
		if h.Want == Value {
			if code, ok := r.plain(have, h.Kind == "NUMBER"); ok {
				return code, nil
			}
			if word(have) && h.Kind != "NUMBER" {
				return "`" + have + "`", nil
			}
			return "", unreadable("")
		}
		return r.piece(have, h)
	}, unreadable(""))
	return code, err == nil
}

// fix adds the fixed words that a statement leaves out at its end, and tidies
// every part that cannot be read as it is. Empty parts are left as holes.
func (r *answers) fix(s string, among []*sentence, tidy func(string, *Hole) (string, error), bad error) (string, error) {
	// Outside a formula, "*" marks emphasis. Another sign stands in for it until the formula is found.
	s = outside(ungroup(s), func(part string) string { return strings.ReplaceAll(part, "*", "×") })
	for range 20 {
		var added []string
		holes, broken := r.glance(s, among, &added)
		if broken {
			return "", bad
		}
		if len(added) > 0 {
			for _, w := range added {
				if w != ":" {
					s += " "
				}
				s += w
			}
			continue
		}
		i := slices.IndexFunc(holes, func(h *Hole) bool { return h.Have != "" })
		if i < 0 {
			if besideText(s, starred) != s {
				return "", bad
			}
			return s, nil
		}
		if !strings.HasSuffix(s, ":") {
			// With the mark that a header ends with, all of it can make sense.
			if more, broken := r.glance(s+":", among, nil); !broken && len(more) == 0 {
				return s + ":", nil
			}
		}
		h := holes[i]
		if h.Want == Instruction || h.Want == Body || h.Want == Choice || h.Want == File {
			return "", bad
		}
		code, err := tidy(h.Have, h)
		if err != nil {
			return "", err
		}
		if code == h.Have {
			return "", bad
		}
		row := []rune(s)
		s = string(row[:h.Start.Column-1]) + code + string(row[h.End.Column-1:])
	}
	return "", bad
}

// glance reads one row by itself: a statement, or one of the given sentences.
func (r *answers) glance(s string, among []*sentence, added *[]string) (holes []*Hole, broken bool) {
	b := &book{structs: r.made["struct"], checked: !r.file}
	ls := prepareSource(s).lines("answer", b)
	if len(ls) != 1 || ls[0].broken || ls[0].raw || ls[0].list || strings.HasPrefix(s, "#") || strings.Contains(s, "\n") {
		return nil, true
	}
	ls[0].open = added
	p := parser{book: b, lines: ls}
	p.attempt(func() {
		if among == nil {
			p.statement(false)
			return
		}
		c := read(p.pop())
		c.input = func(c *cursor) { c.name(false) }
		form := among[0]
		if len(among) > 1 {
			if form = c.find(among, false); form == nil {
				fail(c.pos(), "expected another sentence")
			}
		}
		c.say(form, false)
		c.done()
	})
	for _, h := range b.holes {
		if h.Want != Body {
			holes = append(holes, h)
		}
	}
	return holes, false
}

// bare is a name without its marks.
func bare(code string) string { return strings.Trim(code, "`$") }
