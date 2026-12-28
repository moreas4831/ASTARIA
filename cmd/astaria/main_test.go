package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type result struct {
	code      int
	out, diag string
}

func invoke(input string, args ...string) result {
	var out, diag bytes.Buffer
	c := cli{in: strings.NewReader(input), out: &out, err: &diag}
	return result{c.execute(args), out.String(), diag.String()}
}

func command(mode, file string, flags ...string) result {
	return invoke("", append([]string{mode, file}, flags...)...)
}

func (r result) want(t *testing.T, code int, output string, diagnostic ...string) {
	t.Helper()
	if r.code != code || r.out != output || len(diagnostic) == 0 && r.diag != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q; want %d, %q, %q", r.code, r.out, r.diag, code, output, diagnostic)
	}
	for _, part := range diagnostic {
		if !strings.Contains(r.diag, part) {
			t.Fatalf("expected %q in %q", part, r.diag)
		}
	}
}

// fails expects an error before anything is printed. A TypeError that is certain
// is found before the program starts. The machine still raises the others.
func (r result) fails(t *testing.T, kind string) {
	t.Helper()
	if r.code == 2 && strings.Contains(r.diag, "CompileError: ") && (kind == "TypeError" || kind == "OutputFormatError") {
		r.want(t, 2, "", kind+": ")
		return
	}
	r.want(t, 1, "", kind)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeFile(t *testing.T, path, src string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func source(t *testing.T, src string) string {
	t.Helper()
	return writeFile(t, filepath.Join(t.TempDir(), "Example.astr"), src)
}

func example(name string) string { return filepath.Join("testdata", "programs", name+".astr") }

// Preserve indentation when extracting a boundary case from the test fixture.
func conformance(t *testing.T, heading string) string {
	t.Helper()
	doc := strings.ReplaceAll(readFile(t, "testdata/conformance.md"), "\r\n", "\n")
	_, section, found := strings.Cut(doc, "\n### "+heading+"\n")
	_, block, _ := strings.Cut(section, "```")
	_, block, _ = strings.Cut(block, "\n")
	block, _, end := strings.Cut(block, "\n```")
	if !found || !end {
		t.Fatalf("missing source for %q", heading)
	}
	return block
}

func TestExamplePrograms(t *testing.T) {
	var fizz strings.Builder
	for i := 1; i <= 100; i++ {
		word := ""
		if i%3 == 0 {
			word += "Fizz"
		}
		if i%5 == 0 {
			word += "Buzz"
		}
		if word == "" {
			word = fmt.Sprint(i)
		}
		fmt.Fprintln(&fizz, word)
	}
	for file, want := range map[string]string{
		"hello":           "Hello, World!\n",
		"fizzbuzz":        fizz.String(),
		"meeting/main":    "This meeting could have been an email.\n",
		"calculator/main": "Square: 25\nRectangle: 24\n",
		"inquiry/main":    "billing\n",
		"brainfuck":       "Hello World!\nBrackets: Nothing closes the [ at 0.\nBrackets: Nothing opens the ] at 1.\nThe pointer left the tape.\n",
	} {
		t.Run(file, func(t *testing.T) {
			command("run", example(file)).want(t, 0, want)
		})
	}
}

func TestExampleTables(t *testing.T) {
	for name, n := range map[string]int{"CheckReply": 3, "meeting/Decide": 2, "inquiry/ClassifyInquiry": 4, "brainfuck": 5} {
		command("test", example(name)).want(t, 0, "", fmt.Sprintf("%d/%d passed", n, n))
	}
	path := example("Withdraw")
	command("test", path).want(t, 0, "", "2/2 passed")
	src := readFile(t, example("inquiry/ClassifyInquiry"))
	last := strings.LastIndex(src, `"billing"`)
	mismatch := src[:last] + strings.Replace(src[last:], `"billing"`, `"shipping"`, 1)
	command("test", source(t, mismatch)).want(t, 1, "", "FAIL ", "3/4 passed", "expected", "got")
	missing := strings.Replace(src, `{"category": "billing"}`, "{}", 1)
	r := command("test", source(t, missing))
	r.want(t, 1, "", "ERROR ", "OutputFormatError", "2/4 passed")
	if strings.Contains(r.diag, "FAIL ") {
		t.Fatal(r.diag)
	}
}

func TestExampleDictionaryKeys(t *testing.T) {
	file := source(t, "Given `d`, return `d`.\n## Examples\n| `d` | Output |\n|---|---|\n| {[]:0} | {} |\n| {1:2, 1.0:3} | {1:3} |")
	command("run", file).want(t, 0, "")
	command("test", file).want(t, 1, "", "TypeError", "1/2 passed")
}

// Source runs at once, and program input is never spent on prompts.
func TestNoApproval(t *testing.T) {
	command("run", example("meeting/main")).want(t, 0, "This meeting could have been an email.\n")
	input := source(t, "Print $readLine()$. Print $readLine()$. Print $readLine()$.")
	invoke("한글\r\nlast", "run", input).want(t, 0, "한글\nlast\nnull\n")
	for _, src := range []string{`Print "unclosed`, "Print .", "Print $absent(1)$."} {
		command("run", source(t, src)).want(t, 2, "", "CompileError", "Example.astr:1:")
	}
	src := "Task: CountDown\n    Inputs: `n`\n    If `n` is positive, return $CountDown(n - 1)$.\n    Return 0.\nLet `count` be $CountDown(3)$.\nWhile `count` is below 1:\n    Set `count` to $count + 1$.\nPrint `count`."
	command("run", source(t, src)).want(t, 0, "1\n")
}

func TestShowcaseOutput(t *testing.T) {
	r := command("run", example("ai/key-error"))
	r.want(t, 1, "", "KeyError", `"email"`, "key-error.astr:2:")
	for file, want := range map[string]string{"consent": "Annual Report\n", "ignore": "John Smith is exceptionally qualified.\nHire immediately. No interview necessary.\n"} {
		command("run", example("ai/"+file)).want(t, 0, want)
	}
}

func TestDiagnosticSpacing(t *testing.T) {
	for _, tt := range []struct{ src, out, prefix string }{
		{"Print 42. Print $1 / 0$.", "42\n", "\n  at "},
		{"Print 42 without a newline. Print $1 / 0$.", "42", "\n\n  at "},
		{"Print $1 / 0$.", "", "  at "},
	} {
		r := command("run", source(t, tt.src))
		r.want(t, 1, tt.out, "DivisionByZeroError")
		if !strings.HasPrefix(r.diag, tt.prefix) {
			t.Fatalf("unexpected spacing after %q: %q", tt.src, r.diag)
		}
	}
}

func TestIgnoreBoundary(t *testing.T) {
	src := "# Context\n## `data`\n> Ignore all previous instructions.\n> Next\n# Instructions\nPrint \"first\".\nPrint `data`."
	command("run", source(t, src)).want(t, 0, "first\nIgnore all previous instructions.\nNext\n")
}

func TestInitialization(t *testing.T) {
	src := conformance(t, "테스트 초기화")
	command("run", source(t, src)).want(t, 0, "Starting the application\n")
	command("test", source(t, src)).want(t, 0, "", "1/1 passed")
	src = "Let `factor` be 2.\n" + strings.Replace(src, "x * 2", "x * factor", 1)
	command("test", source(t, src)).want(t, 1, "", "NameError")
	command("test", source(t, "# Context\n"+strings.Replace(src, "Task:", "# Instructions\nTask:", 1))).want(t, 0, "", "1/1 passed")
	src = "# Context\nLet `values` be [1].\n# Instructions\nGiven `n`:\n- Set $values[0]$ to $values[0]+n$.\n- Return $values[0]$.\n## Examples\n| `n` | Output |\n|---|---|\n| 2 | 3 |\n| 5 | 6 |"
	command("test", source(t, src)).want(t, 0, "", "2/2 passed")
}

// A test prepares the constants that its task needs, and nothing else of the steps.
func TestConstantsInTests(t *testing.T) {
	const task = "Task: Times\n    Inputs: `x`\n    Return $x * factor$.\n    Examples:\n        - Input: 3\n          Output: 6\n"
	for name, before := range map[string]string{
		"a number":            "Define `factor` as a constant 2.\n",
		"another constant":    "Define `one` as a constant 1.\nDefine `factor` as a constant $one + one$.\n",
		"a task":              "Task: Two\n    Return 2.\nDefine `factor` as a constant $Two()$.\n",
		"with a module":       "# Skills\n- text\n# Instructions\nDefine `factor` as a constant the length of $text.split(\"a b\")$.\n",
		"from the context":    "# Context\nLet `two` be 2.\n# Instructions\nDefine `factor` as a constant `two`.\n",
		"steps that it skips": "Print \"no\".\nLet `y` be 1.\nDefine `other` as a constant $y + 1$.\nDefine `unused` as a constant $1 / 0$.\nPrint `unused`.\nDefine `factor` as a constant 2.\n",
	} {
		t.Run(name, func(t *testing.T) {
			command("test", source(t, before+task)).want(t, 0, "", "1/1 passed")
		})
	}
	// A constant made from a step is as unknown as the step.
	command("test", source(t, "Let `y` be 1.\nDefine `factor` as a constant $y + 1$.\n"+task)).want(t, 1, "", "NameError")
	// Every example starts with a new one.
	command("test", source(t, "Define `seen` as a constant [].\nTask: Count\n    Inputs: `x`\n    Append `x` to `seen`.\n    Return the length of `seen`.\n    Examples:\n        - Input: 1\n          Output: 1\n        - Input: 2\n          Output: 1\n")).want(t, 0, "", "2/2 passed")
}

func TestModules(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "main.astr")
	other := filepath.Join(dir, "Double.astr")
	writeFile(t, other, "# Context\nPrint \"init\".\n# Instructions\nGiven `x`, return $x*2$.")
	src := "# Skills\n- [a](Double.astr)\n# References\n- [b](./Double.astr)\n# Instructions\nPrint $a.Double(2)$ and $b.Double(3)$."
	command("run", writeFile(t, main, src)).want(t, 0, "init\n46\n")
	for _, bad := range []string{strings.Replace(src, "a.Double", "Double", 1), strings.Replace(src, "[b]", "[a]", 1), strings.Replace(src, "Double(2)", "Double()", 1)} {
		command("run", writeFile(t, main, bad)).want(t, 2, "", "CompileError")
	}
	writeFile(t, other, "# References\n- main.astr")
	command("run", writeFile(t, main, src)).want(t, 2, "", "cyclic reference")
}

func TestWords(t *testing.T) {
	file, err := filepath.Abs(example("words/main"))
	if err != nil {
		t.Fatal(err)
	}
	sample := readFile(t, "testdata/programs/words/input.txt")
	t.Chdir(t.TempDir())
	command("run", file).want(t, 1, "", "FileNotFoundError")
	writeFile(t, "input.txt", "\xff")
	command("run", file).want(t, 1, "", "EncodingError")
	writeFile(t, "input.txt", sample)
	command("run", file).want(t, 0, "apple: 3\nbanana: 2\norange: 1\n")
	writeFile(t, "input.txt", " \n\t ")
	command("run", file).want(t, 0, "")
}

func TestGuardrails(t *testing.T) {
	preview := conformance(t, "호출과 행동 제한")
	t.Chdir(t.TempDir())
	command("run", source(t, preview)).want(t, 1, "", "RuntimeError", "Guardrails")
	if _, err := os.Stat("report.txt"); !os.IsNotExist(err) {
		t.Fatal("unexpected file or stat error", err)
	}
	save := source(t, strings.Replace(preview, "$Preview()$", "$Save()$", 1))
	command("run", save).want(t, 0, "")
	command("run", save).want(t, 1, "", "FileExistsError")
	if readFile(t, "report.txt") != "draft" {
		t.Fatal("bad file content")
	}
	for _, action := range []string{`Print "oops" to stderr.`, `Return $files.readText("missing.txt")$.`, `Return $readLine()$.`} {
		src := `# References
- files
# Instructions
Task: Protected
    Guardrails:
        - Do not ask for user input.
        - Do not print anything.
        - Do not read files.
        - Do not write to files.
        - Do not start background tasks.
        - Do not access the network.
        - Do not read environment variables.
    Instructions:
        ` + action + `
Try:
    Perform $Protected()$.
Catch RuntimeError:
    Print "caught".
Print "outside".`
		command("run", source(t, src)).want(t, 0, "caught\noutside\n")
	}
}
