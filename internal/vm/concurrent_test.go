package vm_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"astaria/internal/compiler"
	"astaria/internal/vm"
)

// Reuse one compiled program concurrently. Each run has isolated globals,
// and each worker receives the globals visible at its own start.
func TestStabilityConcurrentRuns(t *testing.T) {
	const source = `# References
- collections
# Instructions
Let ~counts~ be {}.
Let ~values~ be [].
Task: Work
    Inputs: ~n~
    Repeat the following 64 times:
        Set $counts["x"]$ to $collections.get(counts,"x",0)+1$.
        Append ~n~ to ~values~.
    Return $counts["x"]$ and $length(values)$.
Set $counts["x"]$ to 1.
Append 1 to ~values~.
Start $Work(1)$ as ~a~.
Set $counts["x"]$ to 2.
Append 2 to ~values~.
Start $Work(2)$ as ~b~.
Wait for any of ~a~ and ~b~.
Let ~r~ be $waitForResults(b,a)$.
Print $r[0].value$, $r[1].value$, ~values~, $counts["x"]$.
Print $waitForResults(a,b) == r$.`
	path := filepath.Join(t.TempDir(), "parallel.astr")
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(source, "~", "`")), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := compiler.Compile(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for i := range 8 {
		group.Go(func() {
			var out, diag bytes.Buffer
			code, failure := vm.Run(p, vm.Options{Out: &out, Err: &diag})
			if code != 0 || failure != nil || diag.Len() != 0 || out.String() != "(65, 65)(66, 66)[1, 2]2\ntrue\n" {
				t.Errorf("run %d: code %d, %v, stdout %q, stderr %q", i, code, failure, out.String(), diag.String())
			}
		})
	}
	group.Wait()
}

// Containers are updated in place only while nothing else can see them, and
// keys that are equal find the same item however large the dictionary is.
func TestContainersAreValues(t *testing.T) {
	const source = `Let ~d~ be {}.
Task: Change
    Set $d[1]$ to "changed".
    Return 2.
For each ~i~ from 1 to 40000:
    Set $d[i]$ to ~i~.
Let ~old~ be ~d~.
Set $d[1.0]$ to "new".
Set $d[(1, "a")]$ to 0.
Add 1 to $d[(1.0, "a")]$.
Print $d[1]$, $old[1]$, $d[(1, "a")]$, $length(d)$, $length(old)$, $d contains 40001$ separated by " ".
Print $d[Change()]$, $d[1]$ separated by " ".
Remove $d[1]$.
Print $d contains 1$, $d[40000]$ separated by " ".
Let ~a~ be [[1, 2], [3]].
Let ~row~ be $a[0]$.
Append 9 to $a[0]$.
Set $a[-1][0]$ to ~a~.
Print ~a~, ~row~ separated by " ".`
	path := filepath.Join(t.TempDir(), "values.astr")
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(source, "~", "`")), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := compiler.Compile(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	_, failure := vm.Run(p, vm.Options{Out: &out, Err: &out})
	const want = "new 1 1 40001 40000 false\n2 changed\nfalse 40000\n[[1, 2, 9], [[[1, 2, 9], [3]]]] [1, 2]\n"
	if failure != nil || out.String() != want {
		t.Errorf("%v\ngot  %q\nwant %q", failure, out.String(), want)
	}
}
