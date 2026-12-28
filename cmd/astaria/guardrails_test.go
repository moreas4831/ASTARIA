package main

import (
	"path/filepath"
	"testing"
)

const quiet = "# Guardrails\n- Do not print anything.\n"

// # Guardrails holds for every step and task of the file, for what they call
// and for commands in text.
func TestFileGuardrails(t *testing.T) {
	const forbidden = "Guardrails forbid printing."
	for name, src := range map[string]string{
		"step":       quiet + "# Instructions\nPrint 1.",
		"task":       quiet + "# Instructions\nTask: T\n    Print 1.\nPerform $T()$.",
		"started":    quiet + "# Instructions\nTask: T\n    Print 1.\nStart $T()$ as `j`.\nWait for `j`.\nRaise RuntimeError with $waitForResults(j)[0].error.message$.",
		"text":       quiet + "# Instructions\nLet `line` be $readLine()$.",
		"at the end": "# Instructions\nPrint 1.\n" + quiet,
		"title":      "# Shop\n" + quiet + "# Instructions\nPrint 1.",
		"document":   quiet + "# Instructions\nGiven `n`:\nPrint `n`.",
		"both":       "# Guardrails\n- Do not read files.\n# Instructions\nTask: T\n    Guardrails:\n        - Do not print anything.\n    Print 1.\nPerform $T()$.",
	} {
		file := source(t, src)
		args := []string{"run", file}
		if name == "document" {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "Doc.astr"), src)
			args[1] = writeFile(t, filepath.Join(dir, "main.astr"), "# References\n- Doc.astr\n# Instructions\nPerform $Doc.Doc(1)$.")
		}
		got := invoke(order("Print 1.")+"\n", args...)
		got.want(t, 1, "", forbidden)
		saved := filepath.Join(t.TempDir(), "a.slbc")
		command("build", args[1], "-o", saved).want(t, 0, "")
		if again := invoke(order("Print 1.")+"\n", "run", saved); again != got {
			t.Errorf("%s, saved: %#v, not %#v", name, again, got)
		}
	}
	command("run", source(t, quiet+"# Instructions\nTry:\n    Print 1.\nCatch RuntimeError as `e`:\n    Let `x` be 2.\nLet `y` be 2.")).want(t, 0, "")
	command("run", source(t, quiet+"- Do not read files.\n# Instructions\nLet `x` be 1.")).want(t, 0, "")
}

func TestFileGuardrailsInModules(t *testing.T) {
	dir := t.TempDir()
	file := func(name, src string) string { return writeFile(t, filepath.Join(dir, name), src) }
	file("Lib.astr", "Task: Say\n    Print \"lib\".")
	file("Loud.astr", "Print \"loading\".\nTask: Say\n    Print \"loud\".")
	file("Mid.astr", "# References\n- Loud.astr\n# Instructions\nLet `x` be 1.")
	file("Quiet.astr", quiet+"# Instructions\nTask: Say\n    Print \"quiet\".\nTask: Pass\n    Return 1.")

	// It holds for the tasks of other files, and for what loading them does.
	command("run", file("a.astr", "# References\n- Lib.astr\n"+quiet+"# Instructions\nPerform $Lib.Say()$.")).want(t, 1, "", "Guardrails forbid printing.")
	command("run", file("b.astr", "# References\n- Loud.astr\n"+quiet+"# Instructions\nLet `x` be 1.")).want(t, 1, "", "Guardrails forbid printing.")
	command("run", file("c.astr", "# References\n- Mid.astr\n"+quiet+"# Instructions\nLet `x` be 1.")).want(t, 1, "", "Guardrails forbid printing.")
	// It says nothing about the file that uses it.
	command("run", file("d.astr", "# References\n- Quiet.astr\n# Instructions\nPrint $Quiet.Pass()$.\nPerform $Quiet.Say()$.")).want(t, 1, "1\n", "Guardrails forbid printing.")
	// A file that two others use is free where the other one calls it.
	file("Strict.astr", "# References\n- Lib.astr\n"+quiet+"# Instructions\nLet `x` be 1.")
	command("run", file("e.astr", "# References\n- Strict.astr\n- Lib.astr\n# Instructions\nPerform $Lib.Say()$.")).want(t, 0, "lib\n")
}

func TestFileGuardrailErrors(t *testing.T) {
	for src, want := range map[string]string{
		"# Guardrails\n# Instructions\nPrint 1.":                            "empty Guardrails",
		"# Guardrails\n- Do not eat apples.\n# Instructions\nPrint 1.":      "unknown guardrail",
		"# Guardrails\n- Do not change `x`.\n# Instructions\nLet `x` be 1.": "Do not change outside a task",
		"# Guardrails\n- Do not read files.\nPrint 1.":                      "use # Instructions after guardrails",
	} {
		command("run", source(t, src)).want(t, 2, "", want)
	}
}
