package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The two rows of an example in a task, and what is left of them.
func TestExampleRows(t *testing.T) {
	const task = "Task: Add\n    Inputs: `a`, `b` defaulting to 1\n    Return $a + b$.\n    Examples:\n"
	const good = task + "        - Input: 1, 2\n          Output: 3\n"
	for name, rows := range map[string]string{
		"no mark":     "        Input: 1, 2\n          Output: 3\n",
		"misspelled":  "        - Inptu: 1, 2\n          Ouput: 3\n",
		"no colons":   "        - Input 1, 2\n          Output 3\n",
		"on one line": "        - Input: 1, 2 Output: 3\n",
		"no labels":   "        - 1, 2\n          3\n",
	} {
		if after, s, err := talk(t, task+rows); err != nil || after != good {
			t.Errorf("%s: %v\n%s\n%s", name, err, s.log.String(), after)
		}
	}
	// Nobody can tell where this text ends.
	src := task + "        - Input: \"1, 2\n          Output: 3\n"
	if after, s, err := talk(t, src, "Input: 1, 2"); err != nil || after != good {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
	}
	path := filepath.Join(t.TempDir(), "main.astr")
	table := task + "        | a | Output |\n        |---|---|\n        | 1 | 2 |\n"
	if err := os.WriteFile(path, []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Compile(path, nil)
	if err == nil || !strings.Contains(err.Error(), "cannot be a table") {
		t.Error(err)
	}
}

// What a struct says about itself can be asked for by name.
func TestStructConstraints(t *testing.T) {
	const good = "Struct: Box\n    - `size`: Integer, defaulting to 0\n    Constraints:\n        At all times:\n            - `size` must be at least 0.\n"
	small := strings.NewReplacer("Struct", "struct", "Integer", "integer", "Constraints", "constraints", "At all", "at all").Replace(good)
	if after, s, err := talk(t, small); err != nil || strings.Replace(after, "struct", "Struct", 1) != good {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
	}
}

// A first row that lost its name is what the question is about, and not the header.
func TestFirstFieldWithoutName(t *testing.T) {
	const good = "Struct: Box\n    - `items`, defaulting to [0]\n    - `size`: Integer, defaulting to 0\n"
	after, s, err := talk(t, strings.Replace(good, " `items`", "", 1), "1", "print 1", "- `items`, defaulting to [0]")
	if err != nil || after != good || strings.Contains(s.log.String(), "Nothing is written") {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
	}
}

// Whoever repeats a name means it, so the typo is in the row that defines it.
func TestNameRepeated(t *testing.T) {
	for name, good := range map[string]string{
		"error":  "Define TapeError as a type of ValueError.\nTry:\n    Raise TapeError with \"no\".\nCatch TapeError:\n    Print 1.\n",
		"struct": "Struct: Taped\n    - `size`: Integer, defaulting to 0\nLet `box` be $Taped()$.\nPrint $box.size$.\n",
	} {
		right := map[string]string{"error": "TapeError", "struct": "Taped"}[name]
		wrong := strings.Replace(right, "ap", "pa", 1)
		if after, s, err := talk(t, strings.Replace(good, right, wrong, 1), right, "2"); err != nil || after != good {
			t.Errorf("%s: %v\n%s\n%s", name, err, s.log.String(), after)
		}
	}
}
