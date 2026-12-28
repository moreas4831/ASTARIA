package compiler

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	bc "astaria/internal/bytecode"
)

// Spelling is the compiler's job: a sentence that can mean only one thing is
// rewritten as ASTARIA would say it. Sentences that already work are never
// touched, so only rows with a hole get here.

// pattern is an expression that is compiled when it is first used. Programs that
// can be read as they are never need the ones for broken lines.
func pattern(text string) func() *regexp.Regexp {
	return sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(text) })
}

// tidying is one file while its rows are rewritten.
type tidying struct {
	rows   []string
	origin []string // what each rewritten row said at first
	was    []int    // which row of the file it is, or 0
	unit   string   // one step of indentation
	made   made     // what the program declares
	lines  *source
	added  []string // standard modules
	gone   []string // rows that were left out, the way they are shown
	id     []int    // which row it was at the start of a round; negative for a part of it
}

func newTidying(f *source) *tidying {
	w := &tidying{rows: slices.Clone(f.rows), origin: make([]string, len(f.rows)), unit: "    ", lines: f}
	for i, row := range w.rows {
		w.was, w.id = append(w.was, i+1), append(w.id, i+1)
		w.rows[i] = strings.TrimSuffix(row, "\r")
	}
	// The usual step from a header to what is under it.
	steps, before, leads := map[string]int{}, "", []string{}
	header := false
	for _, row := range w.rows {
		s := strings.TrimSpace(row)
		if s == "" || hasPrefixWord(s, "output") {
			continue // The output of an example lines up with its input.
		}
		lead := indentation(row)
		if more, deeper := strings.CutPrefix(lead, before); deeper && more != "" && header {
			steps[more]++
		}
		header = strings.HasSuffix(s, ":") || areaCalled(s) != program
		if before = lead; lead != "" {
			leads = append(leads, lead)
		}
	}
	for _, step := range slices.SortedFunc(maps.Keys(steps), func(a, b string) int { return len(b) - len(a) }) {
		if steps[step] > steps[w.unit] || steps[step] == steps[w.unit] && len(step) < len(w.unit) && !mostly(leads, w.unit) {
			w.unit = step
		}
	}
	return w
}

// mostly reports whether at least half of the indentations are made of a step.
func mostly(leads []string, step string) bool {
	n := 0
	for _, lead := range leads {
		if strings.ReplaceAll(lead, step, "") == "" {
			n++
		}
	}
	return 2*n >= len(leads)
}
func (w *tidying) clone() *tidying {
	c := *w
	c.was, c.id = slices.Clone(w.was), slices.Clone(w.id)
	c.rows, c.origin, c.added = slices.Clone(w.rows), slices.Clone(w.origin), slices.Clone(w.added)
	c.gone = slices.Clone(w.gone)
	return &c
}
func (w *tidying) text() string {
	end := "\n"
	if len(w.lines.rows) > 1 && strings.HasSuffix(w.lines.rows[0], "\r") {
		end = "\r\n"
	}
	return w.lines.mark + strings.Join(w.rows, end)
}

// splitOff marks a row that was split off the one above it.
const splitOff = -1

// put replaces row n. The first new row remembers what stood there.
func (w *tidying) put(n int, rows ...string) {
	was := w.origin[n-1]
	if was == "" {
		was = strings.TrimSpace(w.rows[n-1])
	}
	origins := make([]string, len(rows))
	from := make([]int, len(rows))
	if len(rows) > 0 {
		origins[0], from[0] = was, w.was[n-1]
	}
	for i := 1; i < len(from); i++ {
		from[i] = splitOff
	}
	ids := make([]int, len(rows))
	for i := range ids {
		if ids[i] = -w.id[n-1]; i == 0 {
			ids[i] = w.id[n-1]
		}
	}
	w.id = slices.Replace(w.id, n-1, n, ids...)
	w.was = slices.Replace(w.was, n-1, n, from...)
	w.rows = slices.Replace(w.rows, n-1, n, rows...)
	w.origin = slices.Replace(w.origin, n-1, n, origins...)
}
func (w *tidying) insert(n int, rows ...string) {
	w.id = slices.Insert(w.id, n-1, make([]int, len(rows))...)
	w.was = slices.Insert(w.was, n-1, make([]int, len(rows))...)
	w.rows = slices.Insert(w.rows, n-1, rows...)
	w.origin = slices.Insert(w.origin, n-1, make([]string, len(rows))...)
}

// tidy rewrites what it can and reports what changed. There is no draft if
// nothing did.
func (t *conversation) tidy(d *Draft) (*Draft, []string, error) {
	works := map[string]*tidying{}
	overlay := map[string]string{}
	for _, h := range d.Holes {
		path := t.place(h)
		if h.fatal || works[path] != nil {
			continue
		}
		w, after, err := t.straighten(path, overlay)
		if err != nil {
			return nil, nil, err
		}
		if works[path] = w; after != nil {
			d, overlay[path] = after, w.text()
		}
	}
	d, err := t.rewriteRows(d, works, overlay)
	if err != nil {
		return nil, nil, err
	}
	var changes []string
	same := true
	for _, path := range slices.Sorted(maps.Keys(works)) {
		w := works[path]
		if w.lines == nil || w.text() == w.lines.old {
			continue
		}
		same = false
		if err := t.store(path, w); err != nil {
			return nil, nil, err
		}
		changes = append(changes, w.changes(func(row int) bool {
			h := d.Holes // The first one is shown in a moment.
			return len(h) > 0 && h[0].Start.Line == row && !h[0].naming && h[0].Want != Body && t.place(h[0]) == path
		})...)
	}
	if same {
		return nil, nil, nil
	}
	return d, changes, nil
}

// rewriteRows rewrites the rows with holes, as long as that makes them right.
func (t *conversation) rewriteRows(d *Draft, works map[string]*tidying, files map[string]string) (*Draft, error) {
	tried := map[string]bool{}
	// Rewriting ends, even if two spellings should ever lead to each other.
	for turns := 0; turns < 40; {
		next, edits := map[string]*tidying{}, t.rewrites(d, works, tried)
		if len(edits) == 0 {
			break
		}
		changed := maps.Clone(files)
		for _, e := range edits {
			next[e.path] = e.work
			changed[e.path] = e.work.text()
		}
		after, err := Read(t.path, &Options{files: changed})
		if err != nil {
			return nil, err
		}
		good := true
		for _, e := range edits {
			if slices.ContainsFunc(after.Holes, func(x *Hole) bool {
				return t.place(x) == e.path && e.work.partOf(x.Start.Line, e.id) && (x.Have != "" || x.Want == File) && !x.naming && !x.below()
			}) {
				good, tried[e.key] = false, true
			}
		}
		if good {
			maps.Copy(works, next)
			files, d = changed, after
			turns++
		}
	}
	return d, nil
}

// store writes a tidied file and keeps the places in it that are still open.
func (t *conversation) store(path string, w *tidying) error {
	if err := t.write(path, w.lines.old, w.text()); err != nil {
		return err
	}
	if len(t.history) > 0 {
		// It follows from the last answer, so /back undoes both.
		t.history = append(t.history, moment{path: path, before: w.lines.old, after: w.text(), blocks: t.blocks, follows: true})
	}
	t.blocks = slices.Clone(t.blocks)
	for i, b := range t.blocks {
		if at := slices.Index(w.was, b.row); b.path == path && at >= 0 {
			t.blocks[i].row = at + 1
		}
	}
	return nil
}

// changes tells what was rewritten, except for rows that are still unfinished.
func (w *tidying) changes(unfinished func(row int) bool) (list []string) {
	for i, was := range w.origin {
		now := strings.TrimSpace(w.rows[i])
		if from := w.was[i]; was == "" && from > 0 && now != "" && strings.TrimSpace(w.lines.rows[from-1]) == "" {
			was = "(empty)"
		}
		if was == "" || was == now || unfinished(i+1) {
			continue
		}
		list = append(list, fmt.Sprintf("    %d  %s  ->  %s", i+1, was, now))
		for j := i + 1; j < len(w.rows) && w.was[j] == splitOff; j++ {
			list = append(list, fmt.Sprintf("    %d  and  %s", j+1, strings.TrimSpace(w.rows[j])))
		}
	}
	list = append(list, w.gone...)
	for _, name := range w.added {
		list = append(list, "    I added the "+name+" module, because the prompt needs it.")
	}
	return list
}

// rewrite is a row that got another spelling.
type rewrite struct {
	path, key string
	work      *tidying
	id        int
}

// rewrites tidies every row with a hole, all in one go. The compiler then reads
// the result once, and what it does not accept is left out the next time.
func (t *conversation) rewrites(d *Draft, works map[string]*tidying, tried map[string]bool) (edits []rewrite) {
	next := map[string]*tidying{}
	done := map[string]bool{}
	for _, h := range d.Holes {
		if h.fatal || h.Want == Choice || h.Start.Line != h.End.Line {
			continue
		}
		path := t.place(h)
		if works[path] == nil || works[path].lines == nil {
			continue
		}
		w := next[path]
		if w == nil {
			w = works[path].clone()
			for i := range w.id {
				w.id[i] = i + 1
			}
			next[path] = w
		}
		id := h.Start.Line
		if h.Want == Body { // Rows without a list mark are not seen as rows.
			f := &source{rows: works[path].rows}
			if a := areaOf(f, id); a.steps() || a.title == "" && a.write == nil || f.first(id) == 0 || h.Err.rule == noHandler || h.Err.rule == noField {
				continue
			}
			id = f.first(id)
		}
		n := slices.Index(w.id, id) + 1
		if n == 0 || done[fmt.Sprint(path, id)] {
			continue
		}
		key := path + "\n" + w.rows[n-1] + "\n" + strings.Join(w.visible(n), ",")
		if tried[key] {
			continue
		}
		try := w.clone()
		if _, _, ok := try.row(n, h); !ok || try.text() == w.text() {
			tried[key] = true
			continue
		}
		done[fmt.Sprint(path, id)] = true
		*w = *try
		edits = append(edits, rewrite{path, key, w, id})
	}
	return edits
}

// partOf reports whether a row came from the row with that number.
func (w *tidying) partOf(n, id int) bool {
	return n > 0 && n <= len(w.id) && (w.id[n-1] == id || w.id[n-1] == -id)
}

// straighten gives every row of a file its place, as far as that only takes marks
// like "#" or a new line. What takes more is asked about later.
func (t *conversation) straighten(path string, overlay map[string]string) (*tidying, *Draft, error) {
	f, err := open(path)
	if err != nil {
		return nil, nil, err
	}
	if strings.Contains(strings.ReplaceAll(f.old, "\r\n", "\n"), "\r") {
		return &tidying{}, nil, nil
	}
	w := newTidying(f)
	w.made = t.made()
	next := w.clone()
	fenced := next.fences()
	reshaped, _ := next.reshape(t.falls)
	if !fenced && !reshaped {
		broken := t.stumbles(f, t.draft)
		if quoted := next.quotations(broken); !next.headings(broken) && !quoted {
			return w, nil, nil
		}
	}
	files := maps.Clone(overlay)
	files[path] = next.text()
	after, err := Read(t.path, &Options{files: files})
	if err != nil {
		return nil, nil, err
	}
	return next, after, nil
}

// fences puts right the row that begins a text, if there is one that ends it. What
// is between them can look like anything, so this comes before all else.
func (w *tidying) fences() (changed bool) {
	inside, name := w.texts(), false
	for n := 1; n <= len(w.rows); n++ {
		s := strings.TrimSpace(w.rows[n-1])
		if s == "" || inside[n] {
			continue
		}
		if s == `"` || s == `".` {
			if k := w.opener(n); k > 0 {
				w.put(k, strings.TrimRight(w.rows[k-1], " \t")+` "`)
				return true
			}
		}
		m := beginsText().FindStringSubmatch(s)
		if m != nil && (m[1] != "" && len(m[2]) > 2 || m[1] == "" && len(m[2]) < 3 && name) {
			fence := strings.Repeat(m[2][:1], max(3, len(m[2])))
			if slices.ContainsFunc(w.rows[n:], func(row string) bool { return strings.TrimSpace(row) == fence }) {
				if m[1] == "" {
					w.put(n, fence)
				} else {
					w.put(n, m[1], fence)
				}
				return true
			}
		}
		name = strings.HasPrefix(s, "#") && !sectionOf(s)
	}
	return false
}

// opener is the row above a quote that ends a text, if all it misses is the quote
// that begins the text, or 0.
func (w *tidying) opener(n int) int {
	r := &answers{made: w.made, file: true, unit: w.unit}
	for k := n - 1; k > 0; k-- {
		row := strings.TrimSpace(w.rows[k-1])
		if strings.HasPrefix(row, "#") && sectionOf(row) {
			return 0
		}
		if row != "" && !r.right(row) && r.right(row+` "a"`) {
			return k
		}
	}
	return 0
}

func (t *conversation) place(h *Hole) string {
	return filepath.Join(filepath.Dir(t.path), filepath.FromSlash(h.Start.File))
}

var (
	neighbors  = pattern(`("(?:[^"]|"")*") +"`)
	beginsText = pattern("^(?:(##.*\\S)[ \t]+)?(`+|~+)$")
	numbered1  = pattern(`^(\d+)[ )]+(.*)$`)
	quotedText = pattern(`"(?:[^"]|"")*"`)
	determined = pattern(`^(?i:an?|the) `)
	marker     = pattern(`^(?:[-*]|\d+\.)[ \t]+`)
	remark     = pattern(`[ \t]*<!--.*-->[ \t]*$`)
	importing  = pattern(`^(?i:import|use)\s+([A-Za-z]+)(?:\s+(?i:module|library))?;?$`)
	nothing    = []string{"pass", "do nothing", "show nothing", "print nothing"}
	taskHead   = pattern(`^(?:(?i:task):?|def|function|func|fn)\s+([A-Za-z_]\w*)\s*\((.*)\)\s*:?$`)
	inputs     = pattern(`^(?i:inputs)(?:\s*:\s*|\s+)(.+?)\.?$`)
	halfField  = pattern("^(`[^`]+`) +([^:]+)$")
	taking     = pattern(`^(?i:inputs?:?|(?:it |the task )?takes(?: an? inputs?(?: called)?)?|take|given|with(?: inputs?)?)\s+(.+?)\.?$`)
	called     = pattern("[A-Za-z_][A-Za-z_0-9.]*\\(")
)

// broken is a row with a hole while it is tidied.
type broken struct {
	w    *tidying
	n    int
	h    *Hole
	row  string // as it is in the file
	lead string // what stays in front of it: the indentation, and later its list mark
	s    string // the rest of it
	note string // a comment at the end
	at   *spot
	area *area
}

// span is the rows that took the place of a row. Without ok it stays as it was.
type span struct {
	from, to int
	ok       bool
}

var asItWas = &span{}

// row rewrites the row with a hole.
func (w *tidying) row(n int, h *Hole) (from, to int, ok bool) {
	if h.naming {
		return w.rename(n, h)
	}
	if from, to, ok = w.reads(n, h, w.rows[n-1]); ok {
		return from, to, true
	}
	row, f := w.rows[n-1], &source{rows: w.rows}
	lead := indentation(row) + marker().FindString(strings.TrimSpace(row))
	text := strings.TrimSpace(strings.TrimPrefix(row, lead))
	if name, found := strings.CutSuffix(text, ":"); found {
		if part := near(name, f.parts(f.over(n))); part != "" {
			w.put(n, lead+part+":")
			return n, n, true
		}
	}
	first, rest, _ := strings.Cut(text, " ")
	word := strings.TrimRight(first, ":")
	if right := near(word, slices.Collect(maps.Keys(vocabulary().openers))); right != "" && f.takesSteps(n) {
		fixed := strings.TrimSpace(right + first[len(word):] + " " + rest) // Only its first word has a typo.
		if from, to, ok = w.reads(n, h, lead+fixed); !ok && (&answers{made: w.made, file: true}).right(fixed) {
			w.put(n, lead+finish(strings.TrimRight(fixed, ".")))
			return n, n, true
		}
	}
	return from, to, ok
}

// takesSteps reports whether steps stand where row n is.
func (f *source) takesSteps(n int) bool {
	a := areaOf(f, f.over(n))
	return a == program || a.title == "# Instructions" || a.steps()
}

// reads tries one after the other what a row can be, and the first one that knows it decides.
func (w *tidying) reads(n int, h *Hole, row string) (from, to int, ok bool) {
	f := &source{rows: w.rows}
	b := &broken{w: w, n: n, h: h, row: row, lead: indentation(row), s: strings.TrimSpace(row)}
	if m := remark().FindStringIndex(b.s); m != nil && m[0] > 0 {
		b.s, b.note = b.s[:m[0]], " "+strings.TrimSpace(b.s[m[0]:])
	}
	b.at = &spot{r: fileReader(w.rows, n, w.visible(n), w.made, w.unit), f: f, header: f.over(n), half: true}
	b.area = areaOf(f, b.at.header)
	for _, try := range []func(*broken) *span{(*broken).declaration, (*broken).cells, (*broken).comment, (*broken).part, (*broken).module, (*broken).nothing, (*broken).step} {
		if done := try(b); done != nil {
			return done.from, done.to, done.ok
		}
	}
	return 0, 0, false
}

// settle puts rows in its place, with the indentation and the comment it had.
func (b *broken) settle(rows []string) *span {
	rows[0] += b.note
	b.w.put(b.n, indent(b.lead, rows)...)
	return &span{b.n, b.n + len(rows) - 1, true}
}

// leaveOut takes out a row that says something, so it is shown.
func (w *tidying) leaveOut(n int) {
	w.gone = append(w.gone, fmt.Sprintf("    %d  %s  ->  (left out)", w.was[n-1], strings.TrimSpace(w.rows[n-1])))
	w.put(n)
}

// gone takes the row out.
func (b *broken) gone() *span {
	b.w.put(b.n)
	return &span{ok: true}
}

func (b *broken) declaration() *span {
	if indentation(b.row) != "" || b.area != program && b.area.title != "# Instructions" {
		return nil
	}
	rows, err := b.at.r.declaration(strings.TrimRight(marker().ReplaceAllString(b.s, ""), " :"))
	if err != nil || rows == nil || rows[0] == b.s {
		return nil
	}
	if first := b.at.f.first(b.n); first > 0 { // They line up with what is under it already.
		for i := range rows[1:] {
			rows[i+1] = indentation(b.w.rows[first-1]) + strings.TrimSpace(rows[i+1])
		}
	}
	return b.settle(rows)
}

func (b *broken) cells() *span {
	switch {
	case b.h.Want == File:
		return asItWas
	case !strings.HasPrefix(b.s, "|") || b.at.header == 0 || !b.at.doc():
		return nil
	}
	rows, err := b.at.cells(b.n, b.s)
	if err != nil || rows[0] == b.s {
		return asItWas
	}
	return b.settle(rows)
}

// comment reads a comment the way another language writes it.
func (b *broken) comment() *span {
	b.s = paired(b.s)
	if m := numbered1().FindStringSubmatch(b.s); m != nil && startsStep(m[2]) {
		b.s = m[1] + ". " + m[2] // "2) Print"
	}
	switch s := b.s; {
	case headingOf(s) != nil || sectionEnd(s) > 0:
		return nil
	case strings.HasPrefix(s, "//"), strings.HasPrefix(s, "#") && !strings.HasPrefix(s, "##"), strings.HasPrefix(s, "/*") && strings.HasSuffix(s, "*/"):
	case s == "-", s == "*", s == "-.": // an item with nothing in it
		b.w.leaveOut(b.n)
		return &span{ok: true}
	default:
		b.s, b.note = trailing(s, b.note)
		return nil
	}
	if strings.Trim(b.s, "/#* ") == "" {
		if strings.HasPrefix(b.s, "#") && b.at.f.sectioned() {
			return asItWas // a heading that lost its name
		}
		return b.gone()
	}
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimLeft(b.s, "/#*"), "*/"))
	if strings.HasPrefix(b.s, "#") && !strings.Contains(text, " ") && b.at.f.sectioned() {
		return asItWas // It can be a heading just as well.
	}
	if strings.Contains(text, "--") {
		return asItWas
	}
	b.w.put(b.n, b.lead+"<!-- "+text+" -->")
	return &span{b.n, b.n, true}
}

// part reads a row of an area that does not have steps.
func (b *broken) part() *span {
	if b.area.title == "# Instructions" || b.area.steps() {
		return nil
	}
	if b.area.quotes() || b.area.title == "# Context" {
		if _, step := b.at.r.sentence(b.s); step {
			return asItWas // Code only becomes text if the answer is yes.
		}
		if b.area.title == "# Context" && !names1(b.s, true) {
			return asItWas // It is a text without a name.
		}
	}
	if title := b.at.f.title(b.at.header, b.s); title != "" {
		return b.settle([]string{title})
	}
	s := b.s
	if !b.area.quotes() { // What a text says stays as it is.
		s = marker().ReplaceAllString(s, "")
	}
	rows, err := b.area.write(b.at, s)
	if m := halfField().FindStringSubmatch(s); err != nil && m != nil {
		rows, err = b.area.write(b.at, m[1]+": "+m[2]) // It lost its colon.
	}
	if err != nil || rows[0] == b.s {
		return asItWas
	}
	return b.settle(rows)
}

func (b *broken) module() *span {
	if item := marker().FindString(b.s); item != "" {
		b.lead, b.s = b.lead+item, b.s[len(item):]
	}
	b.s = strings.TrimSpace(strings.TrimSuffix(b.s, ";"))
	m := importing().FindStringSubmatch(b.s)
	if m == nil {
		return nil
	}
	name := strings.ToLower(m[1])
	if !standard(name) {
		return asItWas
	}
	b.w.put(b.n)
	at := b.w.module(name)
	return &span{at, at, true}
}

// nothing takes out what only other languages need.
func (b *broken) nothing() *span {
	if oneOf(b.s, nothing) && !b.w.alone(b.n) || b.s == "end" {
		return b.gone()
	}
	return nil
}

func (b *broken) step() *span {
	w, n := b.w, b.n
	if m := inputs().FindStringSubmatch(b.s); m != nil {
		list, ok := parameters(m[1])
		if !ok {
			return asItWas
		}
		w.put(n, b.lead+"Inputs: "+list+b.note)
		return &span{n, n, true}
	}
	r := fileReader(w.rows, n, w.visible(n), w.made, w.unit)
	message := func(row string) string { return row }
	for i := b.at.header; i > 0; i = b.at.f.over(i) {
		head := strings.TrimSpace(w.rows[i-1])
		r.handles = r.handles || continues(head) == "try" && !hasPrefixWord(head, "else") && !hasPrefixWord(head, "finally")
		if m := ticked().FindStringSubmatch(head); m != nil && hasPrefixWord(w.origin[i-1], "except") {
			// As text, an error of Python is only its message.
			e := m[1]
			message = strings.NewReplacer("`"+e+"`", "$"+e+".message$", "${"+e+"}", "${"+e+".message}", "String("+e+")", e+".message").Replace
		}
	}
	// An inline condition cannot be followed by "otherwise".
	if i := b.at.f.next(n); i > 0 {
		next := strings.TrimSpace(w.rows[i-1])
		r.block = hasPrefixWord(next, "else") || hasPrefixWord(next, "elif") || hasPrefixWord(next, "otherwise")
	}
	said, open := b.s, opensText(b.s) && strings.Count(b.s, `"`)%2 != 0
	if open {
		said += `"` // The string goes on below.
	}
	list, _ := r.exactly(said)
	if b.at.f.first(n) > 0 && !strings.HasSuffix(said, ":") { // A header that lost its colon still has its rows.
		if header, _ := r.exactly(strings.TrimRight(said, " .;") + ":"); len(header) == 1 && len(header[0]) == 1 && strings.HasSuffix(header[0][0], ":") {
			list = header
		}
	}
	if len(list) != 1 || open && (len(list[0]) > 1 || !strings.HasSuffix(list[0][0], `"".`)) {
		return asItWas // Nobody knows what it means, or it has to be asked.
	}
	rows := list[0]
	if len(rows) > 1 && strings.HasSuffix(rows[len(rows)-1], ":") {
		return asItWas // What is under the second one would no longer line up.
	}
	if open {
		rows[0] = strings.TrimSuffix(rows[0], `".`)
	}
	if len(rows) == 1 && plainly(rows[0]+b.note) == plainly(strings.TrimPrefix(b.row, b.lead)) {
		return asItWas
	}
	if hasPrefixWord(rows[0], "print") || strings.Contains(b.s, "str(") {
		rows[0] = message(rows[0])
	}
	if name, found := strings.CutPrefix(rows[0], "Let `"); found && !hasPrefixWord(b.s, "let") {
		name, _, _ = strings.Cut(name, "`")
		if at := w.outlives(n, name); at > 0 {
			// Other languages keep a name after the block that made it.
			w.insert(at, indentation(w.rows[at-1])+"Let `"+name+"` be null.")
			n++
			rows[0] = "Set `" + name + "` to " + strings.TrimPrefix(rows[0], "Let `"+name+"` be ")
		}
	}
	rows[0] += b.note
	for i := range rows {
		if i > 0 && marker().MatchString(strings.TrimLeft(b.lead, " \t")) {
			return asItWas
		}
		rows[i] = b.lead + rows[i]
	}
	w.put(n, rows...)
	return &span{n, n + len(rows) - 1, true}
}

// plainly leaves out what does not matter for the meaning of a sentence.
var prose = pattern(`^[A-Za-z']+ [A-Za-z]`)

func plainly(s string) string {
	return strings.ToLower(strings.TrimRight(strings.Join(strings.Fields(s), ""), "."))
}

// trailing moves a comment in another style to the end of the row.
func trailing(s, note string) (string, string) {
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '"' || s[i] == '`' || s[i] == '\'':
			if end := strings.IndexByte(s[i+1:], s[i]); end >= 0 {
				i += end + 1
			}
		case i > 0 && (s[i] == '#' || strings.HasPrefix(s[i:], "// ")) && s[i-1] == ' ':
			// "7 // 2" is a division.
			text := strings.TrimSpace(strings.TrimLeft(s[i:], "/#"))
			if s[i] == '/' && !prose().MatchString(text) && !strings.HasSuffix(strings.TrimSpace(s[:i]), ";") && !strings.HasSuffix(strings.TrimSpace(s[:i]), `"`) || arguments(s[:i]) == nil || strings.Contains(text, "--") {
				continue
			}
			return strings.TrimSpace(s[:i]), note + " <!-- " + text + " -->"
		}
	}
	return s, note
}

// alone reports whether a row is all there is under its header.
func (w *tidying) alone(n int) bool {
	f := &source{rows: w.rows}
	for i := n - 1; i > 0; i-- {
		if strings.TrimSpace(w.rows[i-1]) != "" && depth(w.rows[i-1]) < depth(w.rows[n-1]) {
			return f.first(i) == n && f.end(i) == n
		}
	}
	return false
}

func standard(module string) bool {
	for name := range bc.Builtins {
		if strings.HasPrefix(name, module+".") {
			return true
		}
	}
	return false
}

// module adds a standard module to the file and returns the row it is on.
func (w *tidying) module(name string) int {
	item := "- " + name
	if !slices.Contains(w.added, name) {
		w.added = append(w.added, name)
	}
	last, title := 0, 0
	for i, row := range w.rows {
		s := strings.TrimSpace(row)
		switch {
		case s == item && last > 0:
			return i + 1
		case s == "# Skills" || s == "# References":
			last = i + 1
		case last == i && last > 0 && strings.HasPrefix(s, "- "):
			last = i + 1
		case s == "# Instructions" || s == "# Context":
			if last == 0 && title >= 0 {
				w.insert(i+1, "# Skills", item, "")
				return i + 2
			}
		case i == title && s == "":
			title++
		case i == title && strings.HasPrefix(s, "# "):
			title = -i - 2 // the title's row is known, and there is only one
		}
	}
	if last > 0 {
		w.insert(last+1, item)
		return last + 1
	}
	for i, row := range w.rows {
		if s := strings.TrimSpace(row); s == "# Instructions" || s == "# Context" {
			w.insert(i+1, "# Skills", item, "")
			return i + 2
		}
	}
	if title < 0 {
		at := -title
		w.insert(at, "", "# Skills", item, "", "# Instructions")
		return at + 2
	}
	w.insert(1, "# Skills", item, "", "# Instructions")
	return 2
}

// typeName is the type that has a name except for its capitals, or the name as it
// was if there are several or none.
func (m made) typeName(name string) string {
	plain := strings.TrimSuffix(name, "?")
	found := englishType(plain)
	for _, n := range m.of("struct", "enum") {
		if strings.EqualFold(n, plain) {
			if n == plain || found != plain {
				return name
			}
			found = n
		}
	}
	return found + name[len(plain):]
}

// rename corrects a name that nothing defines when only one thing can be meant.
func (w *tidying) rename(n int, h *Hole) (from, to int, ok bool) {
	if h.Err.rule == noTime {
		at := w.module("time")
		return at, at, true
	}
	if h.Want != Meaning {
		return 0, 0, false
	}
	row := w.rows[n-1]
	if code := w.made.typeName(h.Have); (h.Kind == "TYPE" || h.Kind == "STRUCT") && code != h.Have { // Only the capital is missing.
		at := []rune(row)
		w.put(n, string(at[:h.Start.Column-1])+code+string(at[h.End.Column-1:]))
		return n, n, true
	}
	if standard(h.Have) && strings.Contains(row, h.Have+".") {
		at := w.module(h.Have)
		return at, at, true
	}
	if s := modern(row); s != row && strings.Contains(row, h.Have) {
		w.put(n, s)
		return n, n, true
	}
	return 0, 0, false
}
