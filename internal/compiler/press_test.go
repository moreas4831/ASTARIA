package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// presser answers like the editor up to one question and presses something there.
// Then it either goes back or gives the simplest answer to whatever comes next.
type presser struct {
	*editor
	at      int // the question where it presses
	press   string
	back    bool
	n       int
	numbers []string // what the menu there offers
	asked   string   // every question up to there
	menu    string   // the last one
	skipped bool
	stuck   int
	wrong   string
}

var menuRow = regexp.MustCompile(`(?m)^  (\d)  (.*)`)

func (p *presser) Ask(q string) (string, bool) {
	p.log.WriteString(q + "\n")
	a, ok := p.answer(q)
	p.log.WriteString("> " + a + "\n")
	return a, ok
}

func (p *presser) answer(q string) (string, bool) {
	if p.n++; p.n <= p.at {
		p.asked += q + "\n"
	}
	switch {
	case p.n > p.at+30:
		return "", false
	case p.n < p.at:
		a := p.editor.reply(q)
		return a, a != "(left)"
	case p.n == p.at:
		p.menu = q
		for _, m := range menuRow.FindAllStringSubmatch(q, -1) {
			p.numbers = append(p.numbers, m[1])
		}
		return p.press, p.press != ""
	case p.back && p.n == p.at+1:
		return "/back", !strings.Contains(q, "I can only take one")
	case p.back:
		if i := strings.LastIndex(q, "\nLine#"); !strings.Contains(p.asked, strings.TrimSpace(q[i+1:])) {
			p.wrong = "/back leads to another question"
		}
		return "", false
	}
	return p.simple(q), true
}

var lineRow = regexp.MustCompile(`(?m)^ +(\d+)  \S`)

// simple is an answer that somebody can give who only reads the question.
func (p *presser) simple(q string) string {
	if strings.Contains(q, "I can only take one") {
		return p.simple(p.menu)
	}
	if menuRow.MatchString(q) {
		p.menu = q
	}
	for _, want := range []string{"remove this line", "leave it", "keep it as it is"} {
		for _, m := range menuRow.FindAllStringSubmatch(q, -1) {
			if strings.HasPrefix(m[2], want) {
				return m[1]
			}
		}
	}
	way := q[strings.LastIndex(q, "\nType ")+1:]
	if strings.Contains(q, "\nType skip") {
		way = q[:strings.LastIndex(q, "\nType skip")]
		way = way[strings.LastIndex(way, "\nType ")+1:]
	}
	whole := strings.Contains(q, "What should it say?") || strings.Contains(way, "whole line")
	_, like, _ := strings.Cut(way, "like: ")
	switch {
	case strings.Contains(q, "Type skip"):
		return "skip"
	case strings.Contains(q, "\nType remove it"):
		return "remove it"
	case strings.Contains(q, "Type done") || strings.Contains(q, "or done"):
		return "done"
	case strings.Contains(q, "Type the number in front"):
		if m := lineRow.FindStringSubmatch(q); m != nil {
			return m[1]
		}
		return "/back"
	case menuRow.MatchString(q):
		return "1"
	case strings.HasPrefix(way, "Type the whole line, like: "):
		return like
	case whole && !p.skipped:
		p.skipped = true
		return "skip"
	case whole && p.stuck < 2:
		p.stuck++
		return "/back"
	case whole || strings.Contains(way, " step"):
		return `print "Hi"`
	case strings.Contains(way, "greater, less"):
		return "greater"
	case strings.Contains(way, "one word"):
		return fmt.Sprintf("thing%d", p.n)
	case strings.Contains(way, "type"):
		return "Integer"
	case strings.Contains(way, "error"):
		return "ValueError"
	case strings.Contains(way, "comparison"):
		return "1 is equal to 1"
	case strings.Contains(way, "a list"):
		return "[1, 2]"
	case strings.Contains(way, "module"):
		return "text"
	case strings.Contains(way, "one of these: "):
		_, list, _ := strings.Cut(way, ": ")
		return strings.Split(list, ",")[0]
	case strings.Contains(way, "Type the name of a task, like "):
		_, name, _ := strings.Cut(way, ", like ")
		return strings.TrimSuffix(strings.TrimSpace(name), ".")
	case strings.Contains(way, "a task with its inputs"):
		return samplesIn(q)[0]
	}
	return "3"
}

// Whatever is pressed at a question, going back leads to it again, and going on
// ends with a program that runs.
func TestEveryChoice(t *testing.T) {
	step, from := 1600, 0
	fmt.Sscan(os.Getenv("PRESS_STEP"), &step, &from)
	var mu sync.Mutex
	var failed []string
	pressed, n := 0, from
	t.Run("all", func(t *testing.T) {
		for _, l := range lessons(t) {
			var list []damage
			for _, d := range damages(l.source()) {
				if n++; n%step == 0 {
					list = append(list, d)
				}
			}
			t.Run(l.title, func(t *testing.T) {
				t.Parallel()
				rows := map[string]string{}
				for _, row := range strings.Split(l.source(), "\n") {
					rows[same(row)] = strings.TrimSpace(row)
				}
				dir := t.TempDir()
				for _, d := range list {
					run := func(at int, press string, back bool) (*presser, string) {
						path := l.write(t, dir, d.text)
						p := &presser{editor: &editor{damage: d, rows: rows, first: strings.Split(l.source(), "\n")}, at: at, press: press, back: back}
						if _, err := Compile(path, &Options{Ask: p}); err != nil && press != "" && !back {
							p.wrong = err.Error()
						}
						after, _ := os.ReadFile(path)
						return p, string(after)
					}
					for at := 1; at <= 3; at++ {
						p, _ := run(at, "", false)
						if p.n < at {
							break
						}
						for _, press := range slices.Concat(p.numbers, []string{"/back", "/change", "skip", "done"}) {
							for _, back := range []bool{false, true} {
								if back && press == "/back" {
									continue
								}
								q, after := run(at, press, back)
								mu.Lock()
								if pressed++; q.wrong != "" {
									failed = append(failed, fmt.Sprintf("#### %s | %s | question %d, %s: %s\n%s\n%s\n%s", l.title, d.how, at, press, q.wrong, changedRow(l.source(), d.text), q.log.String(), changedRow(l.source(), after)))
								}
								mu.Unlock()
							}
						}
					}
				}
			})
		}
	})
	t.Logf("pressed %d, wrong %d", pressed, len(failed))
	if path := os.Getenv("PRESS"); path != "" {
		os.WriteFile(filepath.FromSlash(path), []byte(strings.Join(failed, "\n\n")), 0o600)
	} else if len(failed) > 0 {
		t.Error(strings.Join(failed, "\n\n"))
	}
}
