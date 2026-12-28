package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtendedExamples(t *testing.T) {
	for name, want := range map[string]string{"merge-sort/main": "1\n3\n5\n8\n9\n", "orders": "Total: 3000\n", "multi-file/main": ""} {
		command("run", example(name)).want(t, 0, want)
		command("run", example(name)).want(t, 0, want)
	}
	dir := t.TempDir()
	for _, file := range []string{"Merge", "MergeSort"} {
		writeFile(t, filepath.Join(dir, file+".astr"), readFile(t, example("merge-sort/"+file)))
	}
	for input, want := range map[string]string{"[]": "", "[3, 1, 3, 1]": "1\n1\n3\n3\n", "[7]": "7\n", "[2, 1]": "1\n2\n"} {
		file := writeFile(t, filepath.Join(dir, "main.astr"), strings.Replace(readFile(t, example("merge-sort/main")), "[8, 3, 5, 1, 9]", input, 1))
		command("run", file).want(t, 0, want)
	}
	orders := readFile(t, example("orders"))
	command("run", source(t, orders+"\nPrint $request.total$.")).want(t, 0, "Total: 3000\n0\n")
	command("run", source(t, strings.Replace(orders, "`quantity`: 3", "`quantity`: 0", 1))).want(t, 0, "Order rejected.\n")
	files := readFile(t, example("multi-file/main"))
	t.Chdir(dir)
	writeFile(t, "a.txt", "Hello World")
	writeFile(t, "c.txt", "One Two Three")
	src := files + "\nPrint $wordCounts[0].value$, $wordCounts[1].error.type$, $wordCounts[2].value$."
	command("run", source(t, src)).want(t, 0, "2FileNotFoundError3\n")
}

func TestExtendedLanguage(t *testing.T) {
	for _, tt := range []struct{ src, out string }{
		{`Print $[1,2,3][-2:]$, $"한글🙂"[:2]$, $[1,2][8:2]$.`, "[2, 3]한글[]"},
		{`Define ~items~ as a constant {"a": [[1, 2]]}.
Let ~copy~ be ~items~.
Append 4 to $items["a"][0]$.
Remove $items["a"][0][-2]$.
Print ~items~, ~copy~.`, `{"a": [[1, 4]]}{"a": [[1, 2]]}`},
		{`Task: Area
    Inputs: ~width~, ~height~ defaulting to ~width~
    Return $width * height$.
Task: Count
    Inputs: any number of ~xs~
    Return $length(xs)$.
Let ~measure~ be the task Area.
Print $measure(...[3,4])$, $Area(3)$, $Count(...(1,2),3,...[])$.`, "1293"},
		{`Task: Pair
    Return 1 and 2.
Let ~x~ be 0. Let ~y~ be 0.
Set ~x~ and ~y~ to $Pair()$.
Print $(x,y)$, $(1,)$, $()$.`, "(1, 2)(1,)()"},
		{`Struct: Span
    - ~start~: Integer
    - ~end~: Integer
    Constraints:
        At all times:
            - $start <= end$
Let ~s~ be $Span(start=1,end=10)$.
Try:
    Set $s.start$ to 20.
Catch InvariantError:
    Print ~s~.
Set $s.start$ and $s.end$ to $(20,30)$.
Print ~s~.`, "Span(start=1, end=10)\nSpan(start=20, end=30)"},
		{`Enum: Color
    - Red: "red"
    - Blue
Print $Color.Red.value$.
Try:
    Print $Color.Blue.value$.
Catch ValueError:
    Print "missing".`, "red\nmissing"},
		{`Task: Test
    Inputs: ~x~
    Constraints:
        Before returning the result:
            - $result == original.x + 1$
    Try:
        Set ~x~ to $x + 1$.
        Return ~x~.
    Finally:
        Print "cleanup".
Print $Test(2)$.`, "cleanup\n3"},
		{`Task: Fail
    Try:
        Return 1.
    Finally:
        Raise ValueError with "cleanup".
Try:
    Perform $Fail()$.
Catch ValueError as ~e~:
    Print $e.message$.`, "cleanup"},
		{`Error: BadData
    Parent: ValueError
    Message: "bad"
Try:
    Try:
        Raise BadData.
    Catch ValueError or IOError as ~e~:
        Print $e.message$.
        Reraise.
    Finally:
        Raise KeyError.
If a KeyError occurs, call it ~e~:
    Print $e.context.type$.`, "bad\nBadData"},
		{`Repeat the following 3 times:
    Try:
        Skip to the next iteration.
    Finally:
        Print "next".
Depending on 2:
    - 1: Print "bad".
    - 2: Print "good".
    - Otherwise: Print "no".`, "next\nnext\nnext\ngood"},
		{`Task: Job
    Inputs: ~v~
    Return ~v~.
Start $Job(1)$ as ~a~.
Start $Job(null)$ as ~b~.
Wait for any of ~a~ and ~b~.
Wait for all of ~b~ and ~a~.
Let ~results~ be $waitForResults(b,a)$.
Print $results[0].value$, $results[1].hasValue$, $results[1].value$.`, "1truenull"},
		{`Task: Busy
    While true:
        Let ~x~ be 1.
Start $Busy()$ as ~work~.
Cancel ~work~.
Wait for ~work~.
Print $waitForResults(work)[0].status$.`, "cancelled"},
		{`Task: Job
    Print "forbidden".
Task: Guard
    Guardrails:
        - Do not print anything.
    Start $Job()$ as ~work~.
    Return ~work~.
Print $waitForResults(Guard())[0].error.type$.`, "RuntimeError"},
	} {
		t.Run(tt.src[:min(20, len(tt.src))], func(t *testing.T) {
			command("run", source(t, strings.ReplaceAll(tt.src, "~", "`"))).want(t, 0, tt.out+"\n")
		})
	}
}
func TestFileStreams(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "x", "A가BC\r\n\n")
	src := `# References
- files
# Instructions
With $files.openText("x","update")$ as ~s~:
    Let ~copy~ be ~s~.
    Perform $files.seek(s,1)$.
    Perform $files.write(s,"X")$.
    Print $files.readLine(s)$.
    Print $files.readLine(copy,true)$ without a newline.
    Print $files.readLine(s)$.
    Print $files.readLine(s)$.
Let ~data~ be $Bytes([0,255])$.
Append 1 to ~data~.
Set $data[-1]$ to 42.
Remove $data[0]$.
Perform $files.writeBytes("bytes",data)$.
With $files.openBytes("bytes","read")$ as ~bin~:
    Print $files.read(bin,8)$.
`
	command("run", source(t, strings.ReplaceAll(src, "~", "`"))).want(t, 0, "BC\nAXBC\r\n\nnull\nBytes([255, 42])\n")
	if s := readFile(t, "x"); s != "AXBC\r\n\n" {
		t.Fatal(s)
	}
}

func TestLibrary(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	defer server.Close()
	src := fmt.Sprintf(`# References
- bitwise
- regex
- json
- csv
- time
- random
- http
# Instructions
Print $bitwise.and(5,3)$, $bitwise.shift_left(2,2)$, $regex.matches("a+", "aaa")$.
Print $json.stringify(json.parse("{""a"":[1,null]}"))$.
Print $csv.stringify(csv.parse("a,b"))$ without a newline.
Print $time.parse(time.format(12))$, $random.integer(7,7)$.
Print $http.get("%s")["body"]$.`, server.URL)
	command("run", source(t, src)).want(t, 0, "18true\n{\"a\":[1,null]}\na,b\n127\nok\n")
}

func TestCancellationDuringCleanup(t *testing.T) {
	// The second request releases the parent only after the child has entered
	// the protected region. No scheduler timing assumptions or sleeps.
	for _, bad := range []bool{false, true} {
		ready := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/start" {
				close(ready)
			} else {
				<-ready
			}
			fmt.Fprint(w, "ok")
		}))
		cleanup, want := "Print \"closed\".", "closed\ncancelled\n"
		if bad {
			cleanup = "Raise IOError with \"failed to close\"."
			want = "failed\nIOError\n"
		}
		src := fmt.Sprintf(`# References
- http
- time
# Instructions
Task: Count
    Try:
        Perform $http.get("%s/start")$.
        Perform $time.sleep(30000)$.
    Finally:
        %s
Start $Count()$ as ~j~.
Perform $http.get("%s/ready")$.
Cancel ~j~.
Let ~r~ be $waitForResults(j)[0]$.
Print $r.status$.
If $r.status == "failed"$, print $r.error.type$.`, server.URL, cleanup, server.URL)
		r := command("run", source(t, strings.ReplaceAll(src, "~", "`")))
		server.Close()
		r.want(t, 0, want)
	}
}

func TestJobIsolationAndOutput(t *testing.T) {
	src := `Let ~items~ be [].
Task: Announce
    Inputs: ~name~
    Append ~name~ to ~items~.
    Print "[", ~name~, "]".
    Return ~items~.
Let ~results~ be the results of running these tasks concurrently:
    - Perform $Announce("A")$.
    - Perform $Announce("B")$.
Print $results[0].value$, $results[1].value$, ~items~.`
	file := source(t, strings.ReplaceAll(src, "~", "`"))
	for range 30 {
		r := command("run", file)
		if r.code != 0 || r.diag != "" || !strings.HasSuffix(r.out, "[\"A\"][\"B\"][]\n") || !(strings.HasPrefix(r.out, "[A]\n[B]\n") || strings.HasPrefix(r.out, "[B]\n[A]\n")) {
			t.Fatal(r)
		}
	}
}

func TestChecksAndControlTransfers(t *testing.T) {
	run := func(src string, flags ...string) result {
		return command("run", source(t, strings.ReplaceAll(src, "~", "`")), flags...)
	}
	test := `Task: Check
    Constraints:
        Before returning the result:
            - $result == 1$
    Return "bad".
    Output Format:
        Return an Integer.
Print $Check()$.`
	run(test).fails(t, "OutputFormatError")
	run(strings.Replace(test, `"bad"`, "0", 1)).want(t, 1, "", "PostconditionError")
	run(`Try:
    Try:
        End the program with exit code 9.
    Finally:
        Raise ValueError.
Finally:
    Print "last".`).want(t, 9, "last\n", "ValueError")
	run(`Try:
    Raise KeyError.
Catch Error:
    Raise ValueError.`).want(t, 1, "", "Previous error: KeyError", "ValueError")
	run(`Task: Recurse
    Return $Recurse()$.
Try:
    Perform $Recurse()$.
Catch RecursionError:
    Print "limit".`, "--recursion-limit", "3").want(t, 0, "limit\n")
	run(`Task: NoResult
    Return.
Start $NoResult()$ as ~a~.
Wait for ~a~ to finish.
Cancel ~a~.
Print $waitForResults(a)[0].hasValue$.`).want(t, 0, "false\n")
	for _, tt := range []struct{ guard, op string }{
		{"access the network", `Perform $http.get("invalid")$.`},
		{"read environment variables", `Print $os.getenv("PATH")$.`},
		{"start background tasks", `Start $length([1])$ as ~a~.`},
	} {
		run("# References\n- os\n- http\n# Instructions\nTask: Check\n    Guardrails:\n        - Do not "+tt.guard+".\n    "+tt.op+"\nPerform $Check()$.").want(t, 1, "", "RuntimeError", "Guardrails")
	}
}

func TestStructExamples(t *testing.T) {
	src := `Define an enum named Color with the following values:
    - Red: 1
Define a struct named Paint with the following fields:
    - ~color~: Color, defaulting to $Color.Red$
Task: Echo
    Inputs: ~paint~
    Return ~paint~.
    Examples:
        - Input: $Paint()$
          Output: $Paint(color=Color.Red)$`
	command("test", source(t, strings.ReplaceAll(src, "~", "`"))).want(t, 0, "", "1/1 passed")
}
