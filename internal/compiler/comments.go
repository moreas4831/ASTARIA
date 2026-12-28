package compiler

import (
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	bc "astaria/internal/bytecode"
)

// A comment is whitespace, including any newlines inside it. Keep a mapping
// back to physical lines for diagnostics.
type sourceDocument struct {
	text     string
	raw      []string
	rows     []string
	spans    map[int][]resumePoint
	unclosed *bc.Pos
}

type resumePoint struct {
	column int // first column after a comment in the logical line
	pos    bc.Pos
}

func (l line) atColumn(col int) bc.Pos {
	if len(l.resumes) > 0 {
		n := sort.Search(len(l.resumes), func(i int) bool { return l.resumes[i].column > col })
		if n > 0 {
			r := l.resumes[n-1]
			p := r.pos
			p.File = l.File
			p.Column += col - r.column
			return p
		}
	}
	p := l.Pos
	p.Column = col
	return p
}

func prepareSource(src string) sourceDocument {
	src = strings.TrimPrefix(strings.ReplaceAll(src, "\r\n", "\n"), "\uFEFF")
	raw := strings.Split(src, "\n")
	d := sourceDocument{text: src, raw: raw, rows: raw}
	if !strings.Contains(src, "<!--") || !utf8.ValidString(src) {
		return d
	}
	d.spans = make(map[int][]resumePoint)
	d.rows = slices.Clone(raw)
	r := commentReader{doc: &d}
	for ; r.at < len(d.rows); r.at++ {
		r.line()
	}
	d.text = strings.Join(d.rows, "\n")
	return d
}

// commentReader takes the comments out of a document. A row can go on in a
// later one after a comment, so what it puts together is a logical line.
type commentReader struct {
	doc    *sourceDocument
	at     int    // the physical row
	row    string // its text
	start  int    // where it starts in the document
	next   int    // where the next one starts
	quoted int    // where the last quote ends in the document, or -1
	fence  string // what closes the code block
	math   bool   // inside $…$

	out     strings.Builder
	leading bool // nothing but spaces so far
	kept    int  // up to where the row has been written
	columns int  // written so far
	passed  int  // columns of the physical row before kept
}

func (r *commentReader) enter() {
	r.start, r.row = r.next, r.doc.rows[r.at]
	r.next += len(r.row) + 1
}

func (r *commentReader) line() {
	r.enter()
	if r.fence != "" {
		if closes(r.row, r.fence) {
			r.fence = ""
		}
		return
	}
	first := r.at
	r.out.Reset()
	r.kept, r.columns, r.passed = 0, 0, 0
	r.leading = r.quoted <= r.start
	if r.leading {
		r.math = false
	}
	heading := false
	for j := max(0, r.quoted-r.start); j < len(r.row); {
		if r.leading && blankAt(r.row, j) {
			j++
			continue
		}
		if !r.math && strings.HasPrefix(r.row[j:], "<!--") {
			j = r.comment(j)
			pos := bc.Pos{Line: r.at + 1, Column: r.passed + 1, Source: r.row}
			r.doc.spans[first] = append(r.doc.spans[first], resumePoint{r.columns + 1, pos})
			continue
		}
		if r.leading {
			r.leading = false
			if r.row[j] == '>' {
				break
			}
			if r.fence = fenceOf(r.row[j:]); r.fence != "" {
				break
			}
			heading = r.row[j] == '#'
		}
		if !heading && r.row[j] == '$' {
			r.math = !r.math
		}
		if !heading && (r.row[j] == '"' || r.row[j] == '`') {
			r.quoted = skipQuoted(r.doc.text, r.start+j)
			if r.quoted < 0 {
				break
			}
			j = r.quoted - r.start
			continue
		}
		j++
	}
	if len(r.doc.spans[first]) != 0 {
		r.out.WriteString(r.row[r.kept:])
		r.doc.rows[first] = r.out.String()
	}
}

// comment passes the comment at j and returns where the row goes on.
func (r *commentReader) comment(j int) int {
	r.write(r.row[r.kept:j])
	src, from := r.doc.text, r.start+j+len("<!--")
	end := len(src)
	if n := strings.Index(src[from:], "-->"); n >= 0 {
		end = from + n + len("-->")
	} else {
		r.doc.unclosed = &bc.Pos{Line: r.at + 1, Column: utf8.RuneCountInString(r.row[:j]) + 1, Source: r.row}
	}
	for end >= r.next && r.at+1 < len(r.doc.rows) {
		r.at++
		r.enter()
		r.doc.rows[r.at] = ""
		r.kept, r.passed = 0, 0
	}
	j = end - r.start
	if text := r.out.String(); r.leading || strings.HasSuffix(text, " ") || strings.HasSuffix(text, "\t") {
		// Avoid adding indentation or doubling a heading's separator.
		for blankAt(r.row, j) {
			j++
		}
	} else if j < len(r.row) && !blankAt(r.row, j) {
		r.write(" ")
	}
	r.passed += utf8.RuneCountInString(r.row[r.kept:j])
	r.kept = j
	return j
}

func (r *commentReader) write(s string) {
	r.out.WriteString(s)
	r.columns += utf8.RuneCountInString(s)
}

func blankAt(s string, i int) bool { return i < len(s) && (s[i] == ' ' || s[i] == '\t') }

// fenceOf is the mark that opens a code block, if a row starts with one.
func fenceOf(s string) string {
	if !strings.HasPrefix(s, "```") && !strings.HasPrefix(s, "~~~") {
		return ""
	}
	return s[:len(s)-len(strings.TrimLeft(s, s[:1]))]
}

func closes(row, fence string) bool {
	tail := strings.TrimRight(row, " \t")
	return strings.HasPrefix(tail, fence) && strings.Trim(tail, fence[:1]) == ""
}
