package compiler

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	bc "astaria/internal/bytecode"
)

// lesson is one program of the tutorial with the files it refers to.
type lesson struct {
	title, name string
	files       map[string]string
}

func (l lesson) source() string { return l.files[l.name] }

// lessons reads every program from the tutorial itself, so that a new example
// is tested as soon as it is written.
func lessons(t *testing.T) (list []lesson) {
	t.Helper()
	page, err := os.ReadFile(filepath.Join("..", "..", "local-site", "en.html"))
	if err != nil {
		t.Fatal(err)
	}
	_, tutorial, _ := strings.Cut(strings.ReplaceAll(string(page), "\r\n", "\n"), `<section id="learn"`)
	sample := regexp.MustCompile(`(?s)<div class="sample snippet[^>]*><div class="topline"><strong>([^<]+\.astr)</strong>.*?<pre>(.*?)</pre>`)
	tags := regexp.MustCompile(`<[^>]+>`)
	files := map[string]string{}
	seen := map[string]bool{}
	for i, chapter := range strings.Split(tutorial, `<article id="learn-`)[1:] {
		for _, m := range sample.FindAllStringSubmatch(chapter, -1) {
			name := html.UnescapeString(m[1])
			code := strings.TrimRight(html.UnescapeString(tags.ReplaceAllString(m[2], "")), "\n") + "\n"
			files[name] = code
			if seen[name+code] {
				continue
			}
			seen[name+code] = true
			with := map[string]string{}
			for n, s := range files {
				with[n] = s
			}
			list = append(list, lesson{fmt.Sprintf("%02d %s", i, name), name, with})
		}
	}
	if len(list) < 10 {
		t.Fatalf("only %d programs in the tutorial", len(list))
	}
	// One that is harder than anything in the tutorial, and one with guardrails.
	for _, name := range []string{"brainfuck.astr", "guarded.astr"} {
		code, err := os.ReadFile(filepath.Join("..", "..", "cmd", "astaria", "testdata", "programs", name))
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, lesson{"extra " + name, name, map[string]string{name: strings.ReplaceAll(string(code), "\r\n", "\n")}})
	}
	return append(list, parts(t)...)
}

// parts are programs that use every part of a prompt that the tutorial does not.
func parts(t *testing.T) (list []lesson) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "parts.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "===== ")[1:] {
		name, code, _ := strings.Cut(part, "\n")
		if file, ok := strings.CutPrefix(name, "file: "); ok {
			list[len(list)-1].files[file] = code
			continue
		}
		list = append(list, lesson{"part " + name, name, map[string]string{name: code}})
	}
	return list
}

// write puts the files in a folder, with another text for the main one.
func (l lesson) write(t *testing.T, dir, main string) string {
	t.Helper()
	for n, s := range l.files {
		if n == l.name {
			s = main
		}
		if err := os.WriteFile(filepath.Join(dir, n), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, l.name)
}

// meaning is everything a program does, without where it is written.
func meaningOf(p *bc.Program) string {
	var b strings.Builder
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer, reflect.Interface:
			if v.IsNil() {
				b.WriteString("nil ")
				return
			}
			walk(v.Elem())
		case reflect.Struct:
			if v.Type() == reflect.TypeOf(bc.Pos{}) {
				return
			}
			b.WriteString(v.Type().Name() + "{")
			for i := range v.NumField() {
				walk(v.Field(i))
			}
			b.WriteString("}\n")
		case reflect.Slice, reflect.Array:
			b.WriteString("[")
			for i := range v.Len() {
				walk(v.Index(i))
			}
			b.WriteString("]")
		case reflect.Map:
			keys := v.MapKeys()
			sort.Slice(keys, func(i, j int) bool { return keys[i].String() < keys[j].String() })
			for _, k := range keys {
				b.WriteString(k.String() + "=")
				walk(v.MapIndex(k))
			}
		default:
			fmt.Fprintf(&b, "%#v ", v)
		}
	}
	walk(reflect.ValueOf(p))
	return b.String()
}

// typist writes a program from memory: one line at a time, and "done" where a
// block ends.
type typist struct {
	script
	rows []string // what is left to say
	open []int    // the indentation of the headers that are still open
	said func(string) string
	over int // how often it said that there is nothing left
}

var goesOn = regexp.MustCompile(`^(Otherwise|Catch|Finally|If an? \w+ occurs)`)

func (s *typist) Ask(q string) (string, bool) {
	s.log.WriteString(q + "\n> ")
	if strings.Contains(q, "What should I do next?\n") {
		s.open = nil // Everything is closed already.
	}
	a, ok := s.next()
	if s.count++; s.count > 300 {
		ok = false
	}
	if !ok {
		a = "(left)"
	}
	s.log.WriteString(a + "\n")
	return a, ok
}
func (s *typist) next() (string, bool) {
	if len(s.rows) > 0 && strings.HasSuffix(s.log.String(), " when that's all.\n> ") && strings.Contains(s.log.String()[strings.LastIndex(s.log.String(), "\nWhat ")+1:], "What is the next line of the text?") {
		row := s.rows[0] // Texts are typed as they are, with their spaces.
		s.rows = s.rows[1:]
		return row, true
	}
	at, row := 0, ""
	if len(s.rows) > 0 {
		row = strings.TrimSpace(s.rows[0])
		at = width(s.rows[0])
	}
	if n := len(s.open); n > 0 && s.open[n-1] >= at {
		same := s.open[n-1] == at
		if s.open = s.open[:n-1]; !same || !goesOn.MatchString(row) {
			return "done", true
		}
	}
	if len(s.rows) == 0 {
		s.over++
		return "done", s.over < 10
	}
	if s.rows = s.rows[1:]; len(s.rows) > 0 && width(s.rows[0]) > at && !strings.HasPrefix(row, "- Input:") {
		s.open = append(s.open, at)
	}
	return s.said(row), true
}
func width(row string) int { return len(row) - len(strings.TrimLeft(row, " ")) }

func TestTutorialFromNothing(t *testing.T) {
	marker := regexp.MustCompile(`^(\d+\.|-) `)
	for how, said := range map[string]func(string) string{
		"as written": func(s string) string { return s },
		"casually": func(s string) string {
			s = marker.ReplaceAllString(s, "")
			if strings.HasPrefix(s, ">") || fenceOf(s) != "" {
				return s
			}
			s = quotes.ReplaceAllStringFunc(s, func(part string) string {
				if len(part) > 1 || part == `"` {
					return part // Text stays as it is.
				}
				return ""
			})
			return strings.TrimRight(s, ".:")
		},
	} {
		for _, l := range lessons(t) {
			t.Run(how+"/"+l.title, func(t *testing.T) {
				want, err := Compile(l.write(t, t.TempDir(), l.source()), nil)
				if err != nil {
					t.Fatal(err)
				}
				path := l.write(t, t.TempDir(), "")
				who := &typist{said: said}
				rows := strings.Split(l.source(), "\n")
				inside, _ := insideText(prepareSource(l.source()).rows, nil)
				for i, row := range rows {
					if strings.TrimSpace(row) != "" || inside[i+1] {
						who.rows = append(who.rows, row)
					}
				}
				got, err := Compile(path, &Options{Ask: who})
				after, _ := os.ReadFile(path)
				if err != nil || meaningOf(got) != meaningOf(want) {
					t.Errorf("%v\n%s\n=====\n%s", err, who.log.String(), after)
				}
			})
		}
	}
}
