package compiler

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	bc "astaria/internal/bytecode"
)

// source is a file split into rows. A row keeps its carriage return, so every
// line that is not edited stays exactly as it was.
type source struct {
	path, old, mark string // mark is the byte order mark, if there is one
	rows            []string
	shape           []string // see layout
}

// layout is the rows the way their indentation counts. What a text says can stand
// anywhere, so it is shown under the row that the text begins on.
func (f *source) layout() []string {
	if f.shape != nil {
		return f.shape
	}
	f.shape = f.rows
	if !slices.ContainsFunc(f.rows, func(row string) bool {
		return strings.Count(row, `"`)%2 != 0 || fenceOf(strings.TrimSpace(row)) != "" || strings.Contains(row, "<!--")
	}) {
		return f.shape
	}
	clean := prepareSource(strings.Join(f.rows, "\n")).rows
	in, _ := insideText(clean, nil)
	lead := ""
	for i, row := range f.rows {
		comment := strings.TrimSpace(clean[i]) == "" && strings.TrimSpace(row) != "" && !strings.HasPrefix(strings.TrimSpace(row), "<!--")
		if !in[i+1] && !comment {
			lead = indentation(row)
			continue
		}
		if &f.shape[0] == &f.rows[0] {
			f.shape = slices.Clone(f.rows)
		}
		f.shape[i] = lead + "    " + strings.TrimSpace(row)
	}
	return f.shape
}

func open(path string) (*source, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := &source{path: path, old: string(data)}
	text, marked := strings.CutPrefix(f.old, "\uFEFF")
	if marked {
		f.mark = "\uFEFF"
	}
	f.rows = strings.Split(text, "\n")
	return f, nil
}

// cause is what went wrong with a file, without the name of the file.
func cause(err error) error {
	var e *os.PathError
	if errors.As(err, &e) {
		return e.Err
	}
	return err
}

// save replaces a file in one step, so a full disk or a power cut leaves the old
// text or the new one, never half of it.
func save(path, text string) error {
	path, err := filepath.EvalSymlinks(path) // A link stays a link.
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0) // Refuse what nobody may write to.
	if err != nil {
		return err
	}
	info, err := f.Stat()
	f.Close()
	if err != nil {
		return err
	}
	f, err = os.CreateTemp(filepath.Dir(path), ".astaria-save-*")
	if errors.Is(err, os.ErrPermission) { // Only the file itself may be written.
		return os.WriteFile(path, []byte(text), info.Mode())
	} else if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Chmod(info.Mode()), f.Sync(), f.Close()); err != nil {
		return err
	}
	if os.Rename(f.Name(), path) != nil { // Windows keeps a file that is open elsewhere.
		return os.WriteFile(path, []byte(text), info.Mode())
	}
	return nil
}

func indentation(row string) string { return row[:len(row)-len(strings.TrimLeft(row, " \t"))] }
func indent(lead string, rows []string) []string {
	out := make([]string, len(rows))
	inside, _ := insideText(rows, nil)
	for i, row := range rows {
		if out[i] = lead + row; inside[i+1] { // Every space of it counts.
			out[i] = row
		}
	}
	return out
}

func depth(row string) int {
	lead := indentation(row)
	return len(lead) + strings.Count(lead, "\t")
}

// edit is a changed copy of a source. Rows from..to are the new ones.
type edit struct {
	source
	from, to int
	at, size int // rows inserted before row at
	blocks   []block
	opens    int    // a header whose rows are asked for next
	added    bool   // nothing was there before
	sure     bool   // it is what was asked for, so it is not doubted again
	quiet    bool   // the answer was used as it was typed
	defines  string // a name that must have a meaning afterwards
	left     int    // columns of a span that was filled, on row from
	right    int
}

func (e *edit) text() string { return e.mark + strings.Join(e.rows, "\n") }

func (e *edit) ending() string {
	if strings.HasSuffix(e.rows[0], "\r") {
		return "\r"
	}
	return ""
}

func (e *edit) replace(first, last int, rows []string) {
	end := e.ending()
	if last == len(e.rows) && !strings.HasSuffix(e.rows[last-1], "\r") {
		end = "" // The file ends without a new line.
	}
	rows = slices.Clone(rows)
	for i := range rows {
		if i+1 < len(rows) {
			rows[i] += e.ending()
		} else {
			rows[i] += end
		}
	}
	e.shape = nil
	e.rows = slices.Replace(e.rows, first-1, last, rows...)
	e.from, e.to = first, first+len(rows)-1
	e.at, e.size = last+1, len(rows)-(last-first+1)
}

func (e *edit) insert(row int, rows []string) {
	if row > len(e.rows) {
		// Finish the last line before adding one after it.
		e.rows[len(e.rows)-1] += e.ending()
		e.rows = append(e.rows, "")
	}
	end := e.ending()
	rows = slices.Clone(rows)
	for i := range rows {
		rows[i] += end
	}
	e.shape = nil
	e.rows = slices.Insert(e.rows, row-1, rows...)
	e.from, e.to, e.added = row, row+len(rows)-1, true
	e.at, e.size = row, len(rows)
}

// append adds rows where the steps of the file end.
func (e *edit) append(rows []string) {
	for i, row := range e.rows {
		if hasPrefixWord(row, "given") {
			at, _ := e.place(i+1, stepRank)
			e.insert(at, rows)
			return
		}
	}
	at, same := e.place(0, stepRank)
	if at > 1 {
		previous := strings.TrimSpace(e.rows[at-2])
		section := false
		for _, row := range e.rows {
			section = section || areaCalled(row).level == ofFile
		}
		switch {
		case section && same == 0:
			rows = append([]string{"", "# Instructions"}, rows...)
		case previous == "# Instructions":
		case strings.HasPrefix(previous, "#"), indentation(e.rows[at-2]) != "" && declares(e.header(at-1)), declares(rows[0]):
			rows = append([]string{""}, rows...)
		}
	}
	e.insert(at, rows)
}

// declares reports whether a row begins a declaration, which stands apart.
func declares(row string) bool {
	return slices.ContainsFunc([]string{"task", "given", "struct", "enum", "error"}, func(w string) bool { return hasPrefixWord(row, w) })
}

// header is the outermost line above a row.
func (e *edit) header(row int) string {
	for row > 1 && (indentation(e.rows[row-1]) != "" || strings.TrimSpace(e.rows[row-1]) == "") {
		row--
	}
	return strings.TrimSpace(e.rows[row-1])
}

// span puts code in place of part of a row, with one space on each side where words meet.
func (e *edit) span(start, end bc.Pos, code string) {
	first, last := []rune(e.rows[start.Line-1]), []rune(e.rows[end.Line-1])
	left := string(first[:start.Column-1])
	right := string(last[end.Column-1:])
	if start == end {
		if trimmed := strings.TrimRight(left, " \t"); trimmed != "" {
			left = trimmed + " "
		}
		right = strings.TrimLeft(right, " \t")
		if right != "" && !strings.ContainsRune(".,:!?\r", rune(right[0])) {
			right = " " + right
		}
	}
	if r := []rune(left); start != end && len(r) > 0 && identPart(r[len(r)-1]) && strings.ContainsFunc(code[:min(1, len(code))], func(c rune) bool { return identPart(c) || strings.ContainsRune("\"`$", c) }) {
		left += " " // What was there needed no space, as in "be]".
	}
	e.shape = nil
	e.rows = slices.Replace(e.rows, start.Line-1, end.Line, left+code+right)
	e.from, e.to = start.Line, start.Line
	e.at, e.size = end.Line+1, start.Line-end.Line
	e.left = len([]rune(left)) + 1
	e.right = e.left + len([]rune(code))
}

// touches reports whether a hole is in the new text.
// swap replaces code in the rows that the edit wrote.
func (e *edit) swap(old, code string) {
	for i := e.from - 1; i < min(e.to, len(e.rows)); i++ {
		if strings.Contains(e.rows[i], old) {
			e.shape = nil
			e.rows[i] = strings.Replace(e.rows[i], old, code, 1)
			return
		}
	}
}

func (e *edit) touches(h *Hole) bool {
	if h.Start.Line < e.from || h.Start.Line > e.to {
		return false
	}
	return e.right == 0 || h.Start.Column < e.right && h.End.Column > e.left
}
