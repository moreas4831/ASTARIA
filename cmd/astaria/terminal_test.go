package main

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"astaria/internal/chat"
)

// Questions are answered at the terminal while standard input stays with the
// program. An isolated process keeps the test away from the developer's keys.
func TestConversationTerminal(t *testing.T) {
	const child = "ASTARIA_TEST_PRIVATE_CONSOLE"
	const typed = "1\r가 나\r"
	if os.Getenv(child) == "1" {
		typeKeys(t, typed)
		in, err := os.OpenFile(controlTerminal, os.O_RDWR, 0)
		if err != nil || !terminal(in) {
			t.Fatal("no terminal", err)
		}
		var out, diag bytes.Buffer
		c := cli{ask: &chat.Screen{In: bufio.NewReader(in), Out: &diag}, in: os.Stdin, out: &out, err: &diag}
		n := c.execute([]string{"run", "main.astr"})
		if n != 0 || out.String() != "입력\n1\n가 나\n" || strings.Count(diag.String(), "You: ") != 2 {
			t.Fatalf("exit %d, stdout %q, stderr %q", n, out.String(), diag.String())
		}
		return
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestConversationTerminal$")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), child+"=1")
	cmd.Stdin = strings.NewReader("입력\r\n")
	writeFile(t, cmd.Dir+"/main.astr", "Print $readLine()$.\nPrint .\nPrint .\n")
	privateTerminal(t, cmd, typed)
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("private terminal: %v %v\n%s", e, ctx.Err(), b)
	}
	want := "Print $readLine()$.\nPrint 1.\nPrint \"가 나\".\n"
	if got := readFile(t, cmd.Dir+"/main.astr"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Without a terminal, an unfinished program is an error and its file is left alone.
func TestNobodyToAsk(t *testing.T) {
	for src, code := range map[string]int{"Print .": 2, "Split the bill.": 2, "": 0} {
		path := source(t, src)
		for _, mode := range []string{"run", "test", "build"} {
			args := []string{mode, path}
			if mode == "build" {
				args = append(args, "-o", t.TempDir()+"/out.slbc")
			}
			if r := invoke("1\ndone\n", args...); r.code != code || r.out != "" {
				t.Errorf("%s %q: %+v", mode, src, r)
			}
		}
		if got := readFile(t, path); got != src {
			t.Errorf("%q became %q", src, got)
		}
	}
}
