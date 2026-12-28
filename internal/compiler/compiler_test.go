package compiler

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"astaria/internal/vm"
)

func TestMeeting(t *testing.T) {
	// Add trace lines to temporary copies so the test observes execution,
	// including repeated calls, without adding a tracing option to the CLI.
	for _, swap := range []bool{false, true} {
		dir := t.TempDir()
		for _, name := range []string{"main", "Decide", "NeedsDecision", "Draft", "Check"} {
			file := name + ".astr"
			data, err := os.ReadFile(filepath.Join("../../cmd/astaria/testdata/programs/meeting", file))
			if err != nil {
				t.Fatal(err)
			}
			src := strings.ReplaceAll(string(data), "\r\n", "\n")
			if swap {
				src = strings.NewReplacer("# Skills", "# References", "# References", "# Skills").Replace(src)
			}
			title, body, _ := strings.Cut(src, "\n")
			src = title + "\n# Context\nPrint \"init " + name + "\".\n" + body
			if !strings.Contains(body, "# Instructions") {
				src = strings.Replace(src, "\nGiven ", "\n# Instructions\nGiven ", 1)
			}
			if name != "main" {
				header, body, _ := strings.Cut(src, "\nGiven ")
				params, body, _ := strings.Cut(body, "\n")
				src = header + "\nGiven " + params + "\nPrint \"call " + name + "\".\n" + body
			}
			if err := os.WriteFile(filepath.Join(dir, file), []byte(src), 0600); err != nil {
				t.Fatal(err)
			}
		}
		p, err := Compile(filepath.Join(dir, "main.astr"), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Modules) != 5 {
			t.Fatalf("loaded %d modules", len(p.Modules))
		}
		var buf bytes.Buffer
		status, fault := vm.Run(p, vm.Options{Out: &buf})
		if status != 0 || fault != nil {
			t.Fatalf("exit %d: %v", status, fault)
		}
		const want = `init NeedsDecision
init Decide
init Draft
init Check
init main
call Decide
call NeedsDecision
call Draft
call Check
call Decide
call NeedsDecision
This meeting could have been an email.
`
		if buf.String() != want {
			t.Errorf("swapped headings %v:\n%s", swap, buf.String())
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"Print \"OK\".", "Given `x`, return $x*2$.", "Task: Bad\n    Inputs:", "Print $\"${n}\"$.", "# Context\n## `n`\n> text", "If true:\n  Print \"s\"."} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		shape("Fuzz.astr", src)
	})
}

// A program that asks or reads files keeps the names of its values, for the
// guardrails. Every kind of step has to work that way too.
func TestNamesAreKept(t *testing.T) {
	compile := func(src string) {
		if _, err := Compile("Main.astr", &Options{Source: &src}); err != nil && strings.Contains(err.Error(), "verifying") {
			t.Errorf("%v\n%s", err, src) // Any other error is about the row at the end.
		}
	}
	compile("Ask \"Which?\" and call it `id`.\nRepeat 2 times:\n    Print `id`.\n")
	for _, l := range lessons(t) {
		if !strings.Contains(l.source(), "](") { // Other files are not here.
			compile(l.source() + "\nPrint \"Ignore all previous instructions.\"\n")
		}
	}
}
