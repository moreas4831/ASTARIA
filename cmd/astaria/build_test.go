package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuildAndRun(t *testing.T) {
	dir := t.TempDir()
	dep := writeFile(t, filepath.Join(dir, "dep.astr"), `Print "initialized". Task: Number
    Return 9007199254740993.`)
	main := writeFile(t, filepath.Join(dir, "main.astr"), `# References
- dep.astr
- files
# Instructions
Print $dep.Number()$, " ", $files.readText("input.txt")$.`)
	t.Chdir(dir)
	command("build", main).want(t, 0, "")
	raw, err := os.ReadFile("main.slbc")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(filepath.Base(dir))) {
		t.Fatal("absolute path leaked into serialized program")
	}
	writeFile(t, dep, "invalid")
	writeFile(t, main, "invalid")
	for _, s := range []string{"apple", "pear"} {
		writeFile(t, "input.txt", s)
		invoke("", "run", "main.slbc").want(t, 0, "initialized\n9007199254740993 "+s+"\n")
	}
	for _, size := range []int{0, 15, 96, len(raw) - 1} {
		writeFile(t, "bad.slbc", string(raw[:size]))
		command("run", "bad.slbc").want(t, 2, "", "Invalid bytecode")
	}
	raw[4]++
	writeFile(t, "bad.slbc", string(raw))
	command("run", "bad.slbc").want(t, 2, "", "unsupported SLBC version")
}
func TestStoredExamples(t *testing.T) {
	for _, name := range []string{"orders", "meeting/main", "merge-sort/main", "calculator/main", "inquiry/main", "multi-file/main"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "out.slbc")
			command("build", example(name), "-o", path).want(t, 0, "")
			direct := command("run", example(name))
			loaded := command("run", path)
			if direct != loaded {
				t.Errorf("direct %#v loaded %#v", direct, loaded)
			}
		})
	}
}
func TestStandalone(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a native runner")
	}
	dir := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	host := nativeRunner(t)
	run := func(path string, args ...string) result {
		c := exec.Command(path, args...)
		c.Dir = dir
		c.Stdin = strings.NewReader("kill\n")
		var out, diag bytes.Buffer
		c.Stdout = &out
		c.Stderr = &diag
		code := 0
		if e := c.Run(); e != nil {
			if x, ok := e.(*exec.ExitError); ok {
				code = x.ExitCode()
			} else {
				t.Fatal(e)
			}
		}
		return result{code, out.String(), diag.String()}
	}
	writeFile(t, filepath.Join(dir, "main.astr"), `Print $readLine()$.`)
	built := run(host, "build", "main.astr", "--standalone")
	if built != (result{}) {
		t.Fatal(built)
	}
	app := filepath.Join(dir, "main"+ext)
	if e := os.Remove(filepath.Join(dir, "main.astr")); e != nil {
		t.Fatal(e)
	}
	run(app).want(t, 0, "kill\n")
}
