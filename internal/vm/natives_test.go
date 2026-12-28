package vm

import (
	"strings"
	"testing"

	bc "astaria/internal/bytecode"
)

// The compiler accepts exactly the functions that the VM has.
func TestNatives(t *testing.T) {
	for name := range bc.Builtins {
		if natives[name] == nil && !strings.HasPrefix(name, "files.") {
			t.Errorf("%s has no implementation", name)
		}
	}
	for name := range natives {
		if _, ok := bc.Builtins[name]; !ok {
			t.Errorf("%s cannot be called", name)
		}
	}
}

// Excel and Notepad put a byte order mark before the text.
func TestByteOrderMark(t *testing.T) {
	if got := Display(parseCSV(nil, nil, []any{"\uFEFFname,age"})); got != `[["name", "age"]]` {
		t.Errorf("csv: %q", got)
	}
	if got := Display(parseJSON(nil, nil, []any{"\uFEFF[1]"})); got != "[1]" {
		t.Errorf("json: %q", got)
	}
}
