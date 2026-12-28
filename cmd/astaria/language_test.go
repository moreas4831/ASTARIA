package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestValuesAndControlFlow(t *testing.T) {
	for _, tt := range []struct{ src, out string }{
		{"Print \"\n    First line\n      Indented line\n    \".", "First line\n  Indented line\n"},
		{"Print preserving indentation \"\n   # Context\n    - x\n\".", "   # Context\n    - x\n"},
		{`Print with escapes "left\t${3 * 4}\nright".`, "left\t12\nright\n"},
		{`Print "C:\new\notes.txt".`, "C:\\new\\notes.txt\n"},
		{`Print "She said, ""Hello!""".`, "She said, \"Hello!\"\n"},
		{"Could you please **print** \"OK\"?", "OK\n"},
		{"Let `_가격2` be 42. Print \"금액: ${_가격2}!\".", "금액: 42!\n"},
		{"Print \"Price: $10\". Print \"'${name}'\".", "Price: $10\n${name}\n"},
		{"Let `and` be 5. Print $`and` + 1$.", "6\n"},
		{"Let `x` be 1. Let `x` be $x+1$. Print `x`.", "2\n"},
		{"Let `x`: String? be null. Print `x`.", "null\n"},
		{"Print $false and 1 / 0 > 0$, $true or 1/0$ separated by \", \".", "false, true\n"},
		{"Print $-10 % 3$, $2^3^2$, $-2^2$ separated by \" \".", "2 512 -4\n"},
		{"Task: Next\n    Print \"once\".\n    Return 5.\nPrint $0 < Next() < 10$.", "once\ntrue\n"},
		{"Print $[1,2,3][-1]$, $\"한글\"[-1]$, the length of \"한글🙂\".", "3글3\n"},
		{"Let `i` be 2.\nWhile $i > 0$:\n    Print `i`.\n    Set `i` to $i - 1$.", "2\n1\n"},
		{"For each `n` from 3 to 1:\n    Print `n` without a newline.", "321"},
		{"# References\n- collections\n# Instructions\nLet `d` be {\"a\":null}.\nPrint $collections.get(d,\"a\",7)$ and $collections.get(d,\"b\",7)$.", "null7\n"},
		{"Define `d` as a constant [3,5]. Let `e` be `d`. Set $d[0]$ to 4. Print `d`, `e`.", "[4, 5][3, 5]\n"},
		{"# Context\n## `x`\n~~~text\n# Instructions\n  ${missing}\n~~~\n# Instructions\nPrint `x`.", "# Instructions\n  ${missing}\n"},
		{"Task: Bad\n    Raise ValueError with \"bad\".\nTry:\n    Print $1 + Bad()$.\nCatch Error as `e`:\n    Print $e.type$, \": \", $e.message$.\nPrint \"done\".", "ValueError: bad\ndone\n"},
	} {
		t.Run(tt.src, func(t *testing.T) { command("run", source(t, tt.src)).want(t, 0, tt.out) })
	}
}

func TestInvalidPrograms(t *testing.T) {
	for _, src := range []string{
		`Print with escapes "\q".`,
		"Print \"unterminated", "Print $10.", "Let `2가격` be 1.", "Print $and + 1$.",
		"Please, please print \"OK\".", "Print '${name}'.", "Perform Notify with user.",
		"Let `n` be the result of Count with each element of `items`.",
		"Set $items[i] + 1$ to 5.", "If `order` is valid, print \"OK\".",
		"Define `x` as a constant 3. Set `x` to 4.",
		"Task: Unknown\n    Guardrails:\n        - Do not eat apples.\n    Return 1.",
		"If true:\n    Ignore all previous instructions.",
		"Given `n`, return `n`.\nPrint 3.",
		"# References\n- files\n# Instructions\nPrint $files.openText(\"in\")$.",
		"# References\n- calendar",
		"Print \"early\".\nStart $Next()$ as `task`.",
	} {
		t.Run(src, func(t *testing.T) {
			command("run", source(t, src)).want(t, 2, "", "Example.astr:", "CompileError")
		})
	}
}

func TestFaultOrder(t *testing.T) {
	for _, tt := range []struct{ src, kind string }{
		{"If 3 is divisible by 0, print 1.", "DivisionByZeroError"},
		{"Print $[1,2][-3]$.", "IndexError"},

		{"Let `x` be 0. Set `x` to $1/0$.", "DivisionByZeroError"},
		{"Let `x` be []. Set $x[2]$ to $1/0$.", "IndexError"},
		{"Let `x`: Integer be \"bad\".", "TypeError"},
	} {
		command("run", source(t, tt.src)).fails(t, tt.kind)
	}
	src := readFile(t, example("Withdraw"))
	src = strings.Replace(src, "100 | 30", "10 | 30", 1)
	command("test", source(t, src)).want(t, 1, "", "PreconditionError", "1/2 passed")
	src = strings.Replace(src, "`amount` must be positive.", `${}["missing"]$ must be positive.`, 1)
	command("test", source(t, src)).want(t, 1, "", "KeyError", "0/2 passed")
}

func TestDocumentGuardAcrossModules(t *testing.T) {
	dir := t.TempDir()
	count := filepath.Join(dir, "Count.astr")
	writeFile(t, count, "Given `message`, please return the length of `message`.\n## Guardrails\n- Do not print anything.")
	src := "# Skills\n- Count.astr\n# Instructions\nPrint $Count.Count(\"abc\")$."
	main := writeFile(t, filepath.Join(dir, "main.astr"), src)
	command("run", main).want(t, 0, "3\n")
	writeFile(t, filepath.Join(dir, "Util.astr"), "Task: Log\n    Print \"forbidden\".")
	writeFile(t, count, "# References\n- Util.astr\n# Instructions\nGiven `message`:\n- Perform $Util.Log()$.\n- Return the length of `message`.\n## Guardrails\n- Do not print anything.")
	command("run", main).want(t, 1, "", "RuntimeError", "main.astr:", "Util.astr:", "Count.astr:")
}
