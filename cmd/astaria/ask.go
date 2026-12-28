package main

import (
	"bufio"
	"os"

	"astaria/internal/chat"
)

// person finds someone to ask. The answers do not come from standard input,
// which belongs to the program. Redirected diagnostics mean that nobody is reading.
func person() *chat.Screen {
	if !terminal(os.Stderr) {
		return nil
	}
	in, err := os.OpenFile(controlTerminal, os.O_RDWR, 0)
	if err != nil {
		return nil
	}
	return &chat.Screen{In: bufio.NewReader(in), Out: os.Stderr}
}
