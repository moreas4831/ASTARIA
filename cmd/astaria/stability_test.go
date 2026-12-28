package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStabilityNestedAssignment(t *testing.T) {
	runText(t, `Struct: Span
    - ~start~: Integer
    - ~end~: Integer
    Constraints:
        At all times:
            - $start <= end$
Struct: Window
    - ~spans~: List
    Constraints:
        At all times:
            - $spans[0].end <= 30$
Let ~w~ be $Window(spans=[Span(start=1,end=10)])$.
Let ~saved~ be ~w~.
Let ~other~ be 0.
Try:
    Set ~other~ and $w.spans[0].start$ to $(1,20)$.
Catch InvariantError:
    Print ~other~, $w == saved$.
Try:
    Set $w.spans[0].end$ and ~other~ to $(40,2)$.
Catch InvariantError:
    Print ~other~, $w == saved$.
Try:
    Set ~other~ and $w.spans[0].end$ to $(3,"bad")$.
Catch TypeError:
    Print ~other~, $w == saved$.
Try:
    Set $w.spans[0].start$ and $w.spans[-1].start$ to $(2,3)$.
Catch ValueError:
    Print ~other~, $w == saved$.
Set $w.spans[0].start$ and $w.spans[0].end$ to $(20,30)$.
Print $w.spans[0]$, $saved.spans[0]$.`).want(t, 0, "0true\n0true\n0true\n0true\nSpan(start=20, end=30)Span(start=1, end=10)\n")
}

func TestStabilityCleanupContext(t *testing.T) {
	runText(t, `Task: Work
    Try:
        Raise ValueError.
    Catch ValueError:
        Try:
            Raise KeyError.
        Finally:
            Raise IOError.
    Finally:
        Print "outer".
Try:
    Perform $Work()$.
Catch IOError as ~e~:
    Print $e.context.type$.
    Print $e.context.context.type$.`).want(t, 0, "outer\nKeyError\nValueError\n")
	runText(t, `Task: Work
    Try:
        Raise ValueError.
    Finally:
        Try:
            Raise KeyError.
        Catch KeyError:
            Raise IOError.
Try:
    Perform $Work()$.
Catch IOError as ~e~:
    Print $e.context.type$.
    Print $e.context.context.type$.`).want(t, 0, "KeyError\nValueError\n")
	runText(t, `Task: Work
    Try:
        Try:
            Return 7.
        Finally:
            Print "inner".
    Finally:
        Print "outer".
Print $Work()$.`).want(t, 0, "inner\nouter\n7\n")
}

func TestStabilityGuardChain(t *testing.T) {
	file := source(t, astaria(`Task: Emit
    Print "visible".
Task: Wrap
    Try:
        Return 1.
    Finally:
        Perform $Emit()$.
Task: Relay
    Start $Wrap()$ as ~inner~.
    Return $waitForResults(inner)[0].error.type$.
Task: Restricted
    Guardrails:
        - Do not print anything.
    Start $Relay()$ as ~outer~.
    Return ~outer~.
Print $waitForResults(Restricted())[0].value$.
Perform $Emit()$.`))
	command("run", file).want(t, 0, "RuntimeError\nvisible\n")
	command("run", file).want(t, 0, "RuntimeError\nvisible\n")
}

func TestStabilityPublishedValues(t *testing.T) {
	runText(t, `# References
- collections
# Instructions
Let ~d~ be {}.
Let ~a~ be [].
Set $d["x"]$ to 1.
Append 1 to ~a~.
Task: Copy
    Set $d["x"]$ to 9.
    Append 9 to ~a~.
    Return $d["x"]$ and ~a~.
Start $Copy()$ as ~j~.
Append 2 to ~a~.
Set $d["x"]$ to $collections.get(d, "x", 0) + 1$.
Let ~old~ be ~d~.
Let ~part~ be $a[:1]$.
Set $d["x"]$ to 3.
Append 7 to ~part~.
Append ~a~ to ~a~.
Let ~fallback~ be $collections.get(d, "missing", d)$.
Set $d["x"]$ to 4.
Print $waitForResults(j)[0].value$, ~a~, ~part~.
Print $old["x"]$, $fallback["x"]$, $d["x"]$.`).want(t, 0, "(9, [1, 9])[1, 2, [1, 2]][1, 7]\n234\n")
}

func TestStabilityReboundField(t *testing.T) {
	runText(t, `Struct: Box
    - ~status~
Let ~box~ be $Box(status=0)$.
Task: Change
    Start $length([])$ as ~j~.
    Set ~box~ to $waitForResults(j)[0]$.
    Return 3.
Try:
    Set $box.status$ to $Change()$.
Catch TypeError:
    Print $box.status$.`).want(t, 0, "succeeded\n")
}

func TestStabilityInvariantSideEffects(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "data", "safe")
	runText(t, `# References
- files
# Instructions
Task: Check
    Inputs: ~n~
    If ~n~ is equal to 2:
        Perform $files.write(box.handle,"bad")$.
    Return true.
Struct: Box
    - ~handle~: Stream
    - ~n~: Integer
    Constraints:
        At all times:
            - $Check(n)$
Let ~box~ be $Box(handle=files.openText("data","update"),n=1)$.
Try:
    Set $box.n$ to 2.
Catch RuntimeError:
    Print $box.n$, $files.read(box.handle,4)$.
Set $box.n$ to 3.
Print $box.n$.`).want(t, 0, "1safe\n3\n")
	if got := readFile(t, "data"); got != "safe" {
		t.Fatalf("invariant changed the file to %q", got)
	}
}

func TestStabilityLookupAndIteration(t *testing.T) {
	runText(t, `# References
- collections
# Instructions
Let ~d~ be {1: 42}.
Set $d["a"]$ to 1.
Set $d["b"]$ to 2.
Print $collections.get(d, 1, 0)$.
For each ~key~ and ~value~ in ~d~:
    Print ~key~, ~value~.
    Set $d["b"]$ to 3.
    Set $d["c"]$ to 4.
Task: Change
    Set $d["b"]$ to 9.
    Return "b".
Print $collections.get(d,Change(),0)$, $d["b"]$.
Set $d["b"]$ to null.
Print $collections.get(d,"b",0)$.
Let ~values~ be [{"x": 1}, {"x": 2}].
For each ~item~ in ~values~:
    Set $item["x"]$ to 7.
    Set $item["y"]$ to 8.
Print $values[0]["x"]$, $values[1]["x"]$.
Let ~buf~ be $Bytes([1])$.
Append 2 to ~buf~.
Let ~copy~ be ~buf~.
Append 3 to ~buf~.
Try:
    Append 256 to ~buf~.
Catch ValueError:
    Print ~copy~, ~buf~.`).want(t, 0, "42\n142\na1\nb2\n39\nnull\n12\nBytes([1, 2])Bytes([1, 2, 3])\n")
}

func TestStabilityNestedCancellation(t *testing.T) {
	// Wait for the child to enter both protected blocks. The child
	// cannot advance until cancellation interrupts its HTTP request.
	ready := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/waiting" {
			close(ready)
			<-r.Context().Done()
			return
		}
		select {
		case <-ready:
			fmt.Fprint(w, "ok")
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	src := strings.ReplaceAll(`# References
- http
# Instructions
Task: Work
    Try:
        Try:
            Perform $http.get("URL/waiting")$.
        Finally:
            Print "inner".
            Raise IOError.
    Catch IOError:
        Print "resumed".
    Finally:
        Print "outer".
        Raise ValueError.
Start $Work()$ as ~j~.
Perform $http.get("URL/ready")$.
Cancel ~j~.
Wait for ~j~.
Let ~r~ be $waitForResults(j)[0]$.
Print $r.status$, $r.error.type$, $r.error.context.type$.`, "URL", server.URL)
	runText(t, src).want(t, 0, "inner\nouter\nfailedValueErrorIOError\n")
}
