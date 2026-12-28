package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// within fails a test that takes far too long. What it guards against takes
// minutes, so a slow computer passes too.
func within(t *testing.T, limit time.Duration, run func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); run() }()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("not done after %v", limit)
	}
}

func TestLargeFiles(t *testing.T) {
	for name, unit := range map[string]string{
		"try":    "Try:\n    Print 1.\nCatch Error as `e`:\n    Print `e`.\n",
		"loop":   "For each `i` from 1 to 2:\n    Print `i`.\n",
		"branch": "If 1 is less than 2:\n    Print 1.\nOtherwise:\n    Print 2.\n",
	} {
		t.Run(name, func(t *testing.T) {
			src := strings.Repeat(unit, 2000)
			within(t, 20*time.Second, func() {
				if _, err := Compile("Main.astr", &Options{Source: &src}); err != nil {
					t.Error(err)
				}
			})
		})
	}
}

// A file can lose all its line breaks. Every way to split it cannot be tried.
func TestJoinedFile(t *testing.T) {
	unit := "Task: T Inputs: `a` 1. Let `b` be $a + 1$. 2. If `b` is greater than 2, return `b`. 3. Return 0. "
	within(t, 30*time.Second, func() {
		if _, _, err := talk(t, strings.Repeat(unit, 6)); err == nil {
			t.Error("compiled")
		}
	})
}

func TestQuoteBeforeListItem(t *testing.T) {
	for _, lead := range []string{"`", "    ```", "\"\" ", "$$ "} {
		talk(t, "Let `a` be 1.\n"+lead+"      3. If $length(a)$ is at least 2, append `a` to `b`.\nPrint `a`.\n)$.\n")
	}
}

func TestSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Main.astr")
	check := func(want string) {
		t.Helper()
		data, err := os.ReadFile(path)
		files, _ := os.ReadDir(dir)
		if err != nil || string(data) != want || len(files) != 1 {
			t.Fatalf("%q, %v, %v", data, err, files)
		}
	}
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := save(path, "new"); err != nil {
		t.Fatal(err)
	}
	check("new")
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	err = save(path, "open elsewhere")
	reader.Close()
	if err != nil {
		t.Fatal(err)
	}
	check("open elsewhere")

	link := filepath.Join(t.TempDir(), "Link.astr")
	if os.Symlink(path, link) == nil { // Windows may not allow it.
		if err := save(link, "linked"); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatal("the link was replaced")
		}
		check("linked")
		save(path, "open elsewhere")
	}

	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0o600)
	if os.Geteuid() != 0 && save(path, "forced") == nil {
		t.Fatal("wrote to a read-only file")
	}
	if os.Geteuid() != 0 {
		check("open elsewhere")
	}
}
