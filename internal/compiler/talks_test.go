package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every conversation that once went wrong is kept in testdata/talks.txt: the
// file it began with, what was said, and the file it left. All of them have to
// stay as they are, so that mending one place cannot quietly break another.
// To accept a change on purpose, read the difference and run the test again with
// ASTARIA_TALKS=write.
func TestTalks(t *testing.T) {
	path := filepath.Join("testdata", "talks.txt")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const next, part = "=====\n", "---\n"
	var all []string
	for _, c := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), next) {
		src, rest, _ := strings.Cut(c, part)
		said := rest
		if i := strings.LastIndex(rest, "\n"+part); i >= 0 {
			said = rest[:i+1]
		}
		var answers []string
		for _, row := range strings.Split(said, "\n") {
			if a, ok := strings.CutPrefix(row, "> "); ok && a != "(left)" {
				answers = append(answers, a)
			}
		}
		after, s, err := talk(t, src, answers...)
		if err != nil {
			s.log.WriteString(err.Error() + "\n")
		}
		if len(s.answers) > 0 {
			t.Errorf("not needed any more: %q\n%s", s.answers, s.log.String())
		}
		if after != "" && !strings.HasSuffix(after, "\n") {
			after += "\n"
		}
		got := src + part + s.log.String() + part + after
		if got != c && os.Getenv("ASTARIA_TALKS") == "" {
			t.Errorf("was\n%s\nis now\n%s", c, got)
		}
		all = append(all, got)
	}
	if os.Getenv("ASTARIA_TALKS") == "write" {
		if err := os.WriteFile(path, []byte(strings.Join(all, next)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
