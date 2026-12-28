// Package chat shows the conversation about a document, in a terminal and in
// the playground alike.
package chat

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"unicode"
)

// Screen talks to one person. What is said waits until ASTARIA has finished
// its turn, and then appears under one name.
type Screen struct {
	In      *bufio.Reader
	Out     io.Writer
	pending []string
	asked   bool
}

func (s *Screen) Say(text string) { s.pending = append(s.pending, text) }

// Flush shows what has been said.
func (s *Screen) Flush() {
	lines := strings.Split(strings.Join(s.pending, "\n"), "\n")
	s.pending = nil
	if strings.HasPrefix(lines[0], "    ") {
		lines = append([]string{""}, lines...)
	}
	for i, l := range lines {
		if i == 0 {
			l = strings.TrimRight("ASTARIA: "+l, " ")
		} else if l != "" && !strings.HasPrefix(l, "    ") {
			l = "  " + l
		}
		fmt.Fprintln(s.Out, Visible(l))
	}
}

func (s *Screen) Ask(question string) (string, bool) {
	s.asked = true
	s.Say(question)
	s.Flush()
	fmt.Fprint(s.Out, "You: ")
	a, err := s.In.ReadString('\n')
	if err != nil && strings.TrimSpace(a) == "" {
		fmt.Fprintln(s.Out)
		return "", false
	}
	return strings.TrimRight(a, "\r\n"), true
}

// Finish ends the conversation, if there was one, before the program starts.
func (s *Screen) Finish(mode string) {
	if !s.asked && len(s.pending) == 0 {
		return
	}
	text := map[string]string{"run": "Running it now.", "test": "Testing it now.", "build": "Building it now."}[mode]
	if s.asked {
		text = "That's everything. " + text
	}
	s.Say(text)
	s.Flush()
	fmt.Fprintln(s.Out)
}

// Visible keeps control characters in a line from doing things to the terminal.
func Visible(row string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return unicode.ReplacementChar
		}
		return r
	}, strings.ReplaceAll(row, "\t", "  "))
}
