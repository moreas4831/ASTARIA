package main

import (
	"strings"
	"testing"

	bc "astaria/internal/bytecode"
)

func TestShowcaseResults(t *testing.T) {
	for name, out := range map[string]string{"comparison": "5\n", "conversion": "123\n", "exit": "", "consent": "Annual Report\n"} {
		command("run", example("ai/"+name)).want(t, 0, out)
	}
}
func TestShowcaseErrors(t *testing.T) {
	for _, tt := range []struct{ name, kind string }{
		{"key-error", "KeyError"},
		{"index-error", "IndexError"},
		{"type-error", "TypeError"},
		{"division-by-zero", "DivisionByZeroError"},
		{"overflow", "OverflowError"},
		{"file-not-found", "FileNotFoundError"},
		{"permission-error", "PermissionError"},
		{"file-exists", "FileExistsError"},
		{"encoding-error", "EncodingError"},
		{"recursion", "RecursionError"},
		{"name-error", "NameError"},
		{"output-format", "OutputFormatError"},
		{"precondition", "PreconditionError"},
		{"missing-module", "CompileError"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := example("ai/" + tt.name)
			code := 1
			if tt.kind == "CompileError" {
				code = 2
			}
			r := command("run", file)
			if code == 2 {
				r.want(t, 2, "", tt.kind+":")
			} else {
				r.fails(t, tt.kind)
			}
			if strings.Contains(r.diag, "●") {
				t.Fatal(r.diag)
			}
		})
	}
}

// TestSourceInDiagnostics shows a line without letting it control the terminal.
func TestSourceInDiagnostics(t *testing.T) {
	var out strings.Builder
	(&cli{err: &out}).source(bc.Pos{File: "a.astr", Line: 1, Column: 3, Source: "\t\x1b[2J"})
	if out.String() != "  at a.astr:1:3\n      \uFFFD[2J\n       ^\n" {
		t.Errorf("%q", out.String())
	}
	out.Reset()
	(&cli{err: &out}).source(bc.Pos{File: "a.astr", Line: 1, Column: 1 << 40, Source: "ab"}) // from a damaged .slbc
	if out.String() != "  at a.astr:1:1099511627776\n    ab\n      ^\n" {
		t.Errorf("%q", out.String())
	}
	long := "Print the length of [" + strings.Repeat("1, ", 400000) + "1]."
	runText(t, long).want(t, 0, "400001\n")
}

func TestControlCharactersInErrors(t *testing.T) {
	r := command("run", source(t, "Raise ValueError with \"a\x1b[2J\nb\"."))
	if r.code != 1 || strings.Contains(r.diag, "\x1b") || !strings.Contains(r.diag, "ValueError: a\uFFFD[2J\n") {
		t.Fatalf("%d %q", r.code, r.diag)
	}
}
