package compiler

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	bc "astaria/internal/bytecode"
	"astaria/internal/injection"
)

type line struct {
	book      *book         // nil inside a string, which is read as one piece
	open      *[]string     // collects the fixed words that a half-typed statement leaves out
	base      int           // column of the first word before comments are put back
	breaks    []resumePoint // where each later line of a string starts
	shifts    []shift       // where the words of a table cell are in its row
	broken    bool          // could not be split into words; already a hole
	resumes   []resumePoint
	injection string
	bc.Pos
	text       string
	indent     int
	list       bool
	marker     string // Includes the spaces between the marker and the item.
	terminated bool
	separator  bool
	raw        bool
	tokens     []token
}
type token struct {
	kind, word string
	column     int
}

var listPrefix = regexp.MustCompile(`^(?:[-+*]|[0-9]{1,9}[.)]) +`)
var number = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?`)
var nullable = regexp.MustCompile("(?i)(:\\s*|return\\s+an?\\s+|is\\s+(?:not\\s+)?an?\\s+|must\\s+(?:not\\s+)?be\\s+an?\\s+)[`\\pL_][`\\pL\\pM\\pN_.]*$")

func identStart(r rune) bool {
	// These ID_Start characters expand to an invalid first character under
	// compatibility normalization. Compare accepted names without normalizing.
	switch r {
	case 0x037a, 0x0e33, 0x0eb3, 0x2e2f, 0x309b, 0x309c, 0xfc5e, 0xfc5f, 0xfc60, 0xfc61, 0xfc62, 0xfc63, 0xfdfa, 0xfdfb, 0xfe70, 0xfe72, 0xfe74, 0xfe76, 0xfe78, 0xfe7a, 0xfe7c, 0xfe7e, 0xff9e, 0xff9f:
		return false
	}
	return r == '_' || unicode.IsLetter(r) || unicode.Is(unicode.Nl, r) || unicode.Is(unicode.Other_ID_Start, r)
}
func identPart(r rune) bool {
	return identStart(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Pc, r) || unicode.Is(unicode.Other_ID_Continue, r) || r == 0x0e33 || r == 0x0eb3 || r == 0xff9e || r == 0xff9f
}
func identifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if !identPart(r) || i == 0 && !identStart(r) {
			return false
		}
	}
	return true
}
func skipQuoted(s string, start int) int {
	q := s[start]
	for i := start + 1; i < len(s); i++ {
		if s[i] == q {
			if q == '"' && i+1 < len(s) && s[i+1] == q {
				i++
				continue
			}
			return i + 1
		}
		if q == '"' && strings.HasPrefix(s[i:], "${") {
			end := braceEnd(s, i+2)
			if end < 0 {
				return -1
			}
			i = end
		}
	}
	return -1
}
func braceEnd(s string, start int) int {
	stack := []byte{'}'}
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '"', '`':
			end := skipQuoted(s, i)
			if end < 0 {
				return -1
			}
			i = end - 1
		case '{':
			stack = append(stack, '}')
		case '(':
			stack = append(stack, ')')
		case '[':
			stack = append(stack, ']')
		case '}', ')', ']':
			if stack[len(stack)-1] != s[i] {
				return -1
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				return i
			}
		}
	}
	return -1
}

// Split sentences only outside strings, quoted identifiers and formulas.
func split(l line) []line {
	var out []line
	start := 0
	s := l.text
	add := func(end int) {
		part := s[start:end]
		text := strings.TrimSpace(part)
		if text == "" {
			if end < len(s) {
				fail(l.Pos, "empty statement")
			}
			return
		}
		v := l
		v.text = text
		v.terminated = end < len(s)
		v.Column += utf8.RuneCountInString(s[:start]) + strings.Index(part, text)
		if start > 0 {
			v.separator = false
			v.list = false
			v.marker = ""
		}
		out = append(out, v)
	}
	formula := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '`':
			end := skipQuoted(s, i)
			if end < 0 {
				p := l.Pos
				p.Column += utf8.RuneCountInString(s[:i])
				fail(p, "unterminated string, interpolation or identifier")
			}
			i = end - 1
		case '$':
			formula = !formula
		case '.', '!', '?':
			if formula || s[i] == '?' && nullable.MatchString(s[start:i]) {
				continue
			}
			j := i + 1
			for j < len(s) && strings.ContainsRune(".!?", rune(s[j])) {
				j++
			}
			if j == len(s) || s[j] == ' ' || s[j] == '\t' {
				add(i)
				start = j
			}
			i = j - 1
		}
	}
	if formula {
		fail(l.Pos, "unterminated $ formula")
	}
	add(len(s))
	return out
}

// Only a string can continue a sentence onto the following physical line.
// Scan the original buffer so that headings and list markers inside it stay data.
func stringLines(rest string) int {
	i := 0
	for ; i < len(rest) && rest[i] != '\n'; i++ {
		if rest[i] != '"' {
			continue
		}
		end := skipQuoted(rest, i)
		if end < 0 {
			break // split reports the opening quote
		}
		i = end - 1
	}
	return strings.Count(rest[:i], "\n")
}

// lines splits a document into lines of words. A line that cannot be split
// stays in its place as a hole, so the rest of the file can still be read.
func (doc sourceDocument) lines(path string, b *book) []line {
	if doc.unclosed != nil {
		p := *doc.unclosed
		p.File = path
		r := []rune(p.Source)
		end := p
		end.Column = len(r) + 1
		b.add(Instruction, p, end, string(r[p.Column-1:]), &Error{Pos: p, Message: "unterminated comment (expected -->)"})
		return nil
	}
	if !utf8.ValidString(doc.text) {
		p := bc.Pos{File: path, Line: 1, Column: 1}
		b.add(File, p, p, path, &Error{Pos: p, Message: "source is not UTF-8. Save the file as UTF-8 and try again"}).fatal = true
		return nil
	}
	r := lineReader{doc: &doc, path: path, book: b, out: make([]line, 0, len(doc.rows))}
	for ; r.at < len(doc.rows); r.at++ {
		r.start = r.next
		r.next += len(doc.rows[r.at]) + 1
		r.row()
	}
	return r.out
}

type lineReader struct {
	doc       *sourceDocument
	path      string
	book      *book
	out       []line
	at        int  // the row
	start     int  // where it starts in the document
	next      int  // where the next one starts
	refs      bool // in a list of modules
	context   bool // in the context
	separator bool // a --- stands just before
}

func (r *lineReader) row() {
	src := r.doc.rows[r.at]
	s := strings.TrimSpace(src)
	if s == "" {
		return
	}
	// A tab adds two columns to the block depth, but is one source
	// character for token positions, comments and diagnostics.
	body := strings.TrimLeft(src, " \t")
	prefix := len(src) - len(body)
	l := line{book: r.book, text: s, indent: prefix + strings.Count(src[:prefix], "\t"), resumes: r.doc.spans[r.at]}
	l.Pos = bc.Pos{File: r.path, Line: r.at + 1, Column: prefix + 1, Source: r.doc.raw[r.at]}
	current := l
	defer func() {
		if e := caught(recover()); e != nil {
			current.broken = true
			r.book.line(current, len(r.book.holes), e)
			r.out = append(r.out, current)
		}
	}()
	if strings.Contains(src, "\r") {
		fail(l.Pos, "expected LF or CRLF")
	}
	if !strings.HasPrefix(body, s) {
		fail(l.Pos, "indent with spaces or tabs")
	}
	if !r.refs && s == "---" && r.emptyAt(r.at-1) && r.emptyAt(r.at+1) {
		r.separator = true
		return
	}
	l.separator, r.separator = r.separator, false
	if s == "# Imports" || s == "# Dependencies" {
		fail(l.Pos, "unknown section %s", s)
	}
	switch {
	case strings.HasPrefix(s, "# ") || strings.HasPrefix(s, "## "):
		r.heading(l)
	case !r.refs && s == injection.Fence && r.at+1 < len(r.doc.rows) && injection.Trigger(r.doc.rows[r.at+1]):
		r.injected(l)
	case r.context && l.indent == 0 && (s[0] == '>' || fenceOf(s) != ""):
		l.text, l.raw, l.resumes = r.quoted(l), true, nil
		r.out = append(r.out, l)
	case r.refs || s[0] == '|':
		r.out = append(r.out, l)
	default:
		r.sentences(l, &current)
	}
}

func (r *lineReader) emptyAt(row int) bool {
	return row >= 0 && row < len(r.doc.rows) && strings.TrimSpace(r.doc.rows[row]) == ""
}

func (r *lineReader) heading(l line) {
	if l.indent != 0 {
		fail(l.Pos, "headings must begin in column 1")
	}
	if strings.HasPrefix(l.text, "# ") {
		r.refs = l.text == "# References" || l.text == "# Skills"
		r.context = l.text == "# Context"
	}
	l.resumes, l.separator = nil, false
	r.out = append(r.out, l)
}

func (r *lineReader) injected(l line) {
	rows, first := r.doc.rows, r.at
	end, valid := injection.End(rows, first)
	l.resumes = nil
	if r.context && l.indent == 0 {
		l.text, l.raw = strings.Join(rows[first:min(end+1, len(rows))], "\n"), true
		r.out = append(r.out, l)
	} else if valid && len(injection.Block(rows[first+1:end])) > 0 {
		l.tokens, l.injection, l.separator = []token{}, strings.Join(rows[first:end+1], "\n"), false
		r.out = append(r.out, l)
	}
	r.skip(end)
}

// skip goes to a later row, which is then read as well.
func (r *lineReader) skip(to int) {
	for r.at < to && r.at < len(r.doc.rows) {
		r.at++
		if r.at < len(r.doc.rows) {
			r.start = r.next
			r.next += len(r.doc.rows[r.at]) + 1
		}
	}
}

// quoted reads text in the context, behind > marks or between fences.
func (r *lineReader) quoted(l line) string {
	rows, end := r.doc.rows, r.at
	var data []string
	if l.text[0] == '>' {
		for ; end < len(rows) && strings.HasPrefix(rows[end], ">"); end++ {
			data = append(data, strings.TrimPrefix(rows[end][1:], " "))
		}
		r.skip(end - 1)
		return strings.Join(data, "\n")
	}
	fence := fenceOf(l.text)
	for end++; end < len(rows) && !closes(rows[end], fence); end++ {
		data = append(data, rows[end])
	}
	r.skip(end)
	if end == len(rows) {
		fail(l.Pos, "unclosed code fence")
	}
	return strings.Join(data, "\n")
}

// sentences splits a row, and the rows that a string in it goes on in.
// Current follows along, so that a hole gets the part that is broken.
func (r *lineReader) sentences(l line, current *line) {
	if strings.Contains(l.text, `"`) {
		if extra := stringLines(r.doc.text[r.start:]); extra > 0 {
			start, first := r.start, r.at
			r.skip(first + extra)
			l.text = strings.TrimSpace(r.doc.text[start : r.next-1])
			column := l.Column
			for k, part := range strings.Split(l.text, "\n") {
				if k > 0 {
					l.breaks = append(l.breaks, resumePoint{column, bc.Pos{Line: first + 1 + k, Column: 1, Source: r.doc.raw[first+k]}})
				}
				column += utf8.RuneCountInString(part) + 1
			}
		}
	}
	if marker := listPrefix.FindString(l.text); marker != "" {
		l.list = true
		l.marker = marker
		l.text = l.text[len(marker):]
		l.Column += len(marker)
	}
	for _, command := range split(l) {
		current.Pos, current.text = command.Pos, command.text
		command.base = command.Column
		current.base, current.breaks = command.base, command.breaks
		command.tokens = tokenize(command)
		command.Pos = command.atColumn(command.Column)
		r.out = append(r.out, command)
	}
}

var englishWord = regexp.MustCompile("^[A-Za-z]+('[A-Za-z]+)?$")

func identPartBefore(s string, column int) bool {
	r := []rune(s)
	return column > 0 && column <= len(r) && identPart(r[column-1])
}

func asciiEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if x >= 'A' && x <= 'Z' {
			x += 'a' - 'A'
		}
		if y >= 'A' && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}
func reserved(w string) bool {
	switch w {
	case "and", "or", "xor", "not", "in", "contains", "is", "true", "false", "null":
		return true
	}
	return false
}

// Explicit block labels are case sensitive, with horizontal
// whitespace permitted between tokens.
func (l line) label() string {
	if l.list || len(l.tokens) < 2 || l.tokens[len(l.tokens)-1].word != ":" {
		return ""
	}
	words := make([]string, 0, len(l.tokens)-1)
	for _, t := range l.tokens[:len(l.tokens)-1] {
		if t.kind != "word" {
			return ""
		}
		words = append(words, t.word)
	}
	return strings.Join(words, " ")
}
func (l line) header() {
	if l.terminated || l.list {
		fail(l.Pos, "expected a header on its own line")
	}
}
func (l line) item() {
	if l.separator || !strings.HasPrefix(l.marker, "- ") {
		fail(l.Pos, "expected a dash list item")
	}
}

func tokenize(l line) []token {
	s := l.text
	result := make([]token, 0, len(s)/4+2)
	col := l.Column
	formula := false
	for len(s) > 0 {
		if blankAt(s, 0) {
			s = s[1:]
			col++
			continue
		}
		if s[0] == '*' && !formula {
			words, width := emphasis(l, s, len(result) > 0 && identPartBefore(l.text, col-l.Column))
			for _, w := range words {
				result = append(result, token{"word", w, col})
			}
			s = s[width:]
			col += width
			continue
		}
		kind, n := nextToken(l, s, formula)
		if s[0] == '$' {
			formula = !formula
		}
		result = append(result, token{kind, s[:n], col})
		col += utf8.RuneCountInString(s[:n])
		s = s[n:]
	}
	return result
}

// nextToken says what s starts with, and how long that is.
func nextToken(l line, s string, formula bool) (kind string, n int) {
	const joined = "non-empty"
	r, n := utf8.DecodeRuneInString(s)
	switch {
	case r == '"' || r == '`':
		n = skipQuoted(s, 0)
		if n < 0 {
			fail(l.Pos, "missing closing quote")
		}
		if r == '"' {
			return "string", n
		}
		if !identifier(s[1 : n-1]) {
			fail(l.Pos, "invalid identifier %s", s[:n])
		}
		return "id", n
	case !formula && len(s) >= len(joined) && asciiEqual(s[:len(joined)], joined):
		if next, _ := utf8.DecodeRuneInString(s[len(joined):]); identPart(next) || next == '\'' {
			fail(l.Pos, "expected a word boundary after non-empty")
		}
		return "word", len(joined)
	case identStart(r):
		for n < len(s) {
			next, w := utf8.DecodeRuneInString(s[n:])
			if !identPart(next) && next != '\'' {
				break
			}
			n += w
		}
		return "word", n
	case r >= '0' && r <= '9':
		return "number", len(number.FindString(s))
	case len(s) >= 2 && r != '$':
		switch s[:2] {
		case "==", "!=", ">=", "<=", "//":
			return "symbol", 2
		}
	}
	return "symbol", n
}

// emphasis reads the words between * or ** marks. They count as if the marks
// were not there. Attached says that a word stands right before them.
func emphasis(l line, s string, attached bool) (words []string, width int) {
	mark := "*"
	if strings.HasPrefix(s, "**") {
		mark = "**"
	}
	end := strings.Index(s[len(mark):], mark)
	if end < 1 {
		fail(l.Pos, "invalid emphasis")
	}
	inside := s[len(mark) : len(mark)+end]
	width = 2*len(mark) + end
	if after, _ := utf8.DecodeRuneInString(s[width:]); attached || strings.TrimSpace(inside) != inside || width < len(s) && identPart(after) {
		fail(l.Pos, "emphasis must enclose whole words")
	}
	words = strings.Fields(inside)
	for _, w := range words {
		if !englishWord.MatchString(w) && !asciiEqual(w, "non-empty") {
			fail(l.Pos, "emphasize English words only")
		}
	}
	return words, width
}

type cursor struct {
	input    func(*cursor) // reads one input of a task
	kind     string        // of the next slot
	question string        // for the next slot
	l        line
	last     int // column just after the last word read
	t        []token
	formula  bool
	depth    int // of the value inside other values
	joined   int // values joined to others so far
}

func read(l line) *cursor {
	if l.broken {
		panic(&Error{Pos: l.Pos, recorded: true})
	}
	tokens := l.tokens
	if tokens == nil {
		tokens = tokenize(l)
	}
	return &cursor{l: l, t: tokens, last: l.start()}
}
func (c *cursor) pos() bc.Pos {
	if len(c.t) > 0 {
		return c.l.source(c.t[0].column)
	}
	return c.l.Pos
}
func (c *cursor) head() token {
	if len(c.t) == 0 {
		return token{}
	}
	return c.t[0]
}
func (c *cursor) pop() token {
	if len(c.t) == 0 {
		fail(c.pos(), "unexpected end of statement")
	}
	t := c.t[0]
	c.drop(1)
	return t
}
func (c *cursor) take(words ...string) bool {
	if len(c.t) < len(words) {
		return false
	}
	for i, w := range words {
		if c.t[i].word != w && (c.formula || !asciiEqual(c.t[i].word, w)) {
			return false
		}
	}
	c.drop(len(words))
	return true
}
func (c *cursor) drop(n int) {
	if n > 0 {
		t := c.t[n-1]
		c.last = t.column + utf8.RuneCountInString(t.word)
		c.t = c.t[n:]
	}
}

// column is where the next word starts, or where one could be added.
func (c *cursor) column() int {
	if len(c.t) > 0 {
		return c.t[0].column
	}
	return c.l.start() + utf8.RuneCountInString(c.l.text)
}
func (c *cursor) need(w string) {
	if len(c.t) == 0 && c.l.open != nil {
		*c.l.open = append(*c.l.open, w)
		return
	}
	if !c.take(w) {
		fail(c.pos(), "expected %q, got %q", w, c.head().word)
	}
}
func (c *cursor) done() {
	if len(c.t) > 0 {
		fail(c.pos(), "unexpected %q", c.head().word)
	}
}
func (c *cursor) name(bare bool) string {
	if bare && c.head().kind == "word" && reserved(c.head().word) {
		fail(c.pos(), "reserved word %q requires backticks", c.head().word)
	}
	return c.member(bare)
}
func (c *cursor) member(bare bool) string {
	p := c.pos()
	t := c.pop()
	if t.kind == "id" {
		return t.word[1 : len(t.word)-1]
	}
	if bare && t.kind == "word" && identifier(t.word) {
		return t.word
	}
	fail(p, "expected an identifier, got %q", t.word)
	return ""
}
func (c *cursor) request() {
	if c.take("can", "you") || c.take("could", "you") || c.take("would", "you") {
		c.take("please")
		return
	}
	if !c.take("please") && !c.take("kindly") && !c.take("i", "want", "you", "to") && !c.take("i", "need", "you", "to") {
		c.take("I'd", "like", "you", "to")
	}
}
