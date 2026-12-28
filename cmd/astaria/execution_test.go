package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBoundaryGuards(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "data", "safe")
	prefix := `# References
- files
- os
- http
- network
# Instructions
Task: Child
    Print "leak".
Task: Protected
    Inputs: ~s~
    Guardrails:
        - Do not %s.
    Instructions:
        %s
Let ~stream~ be $files.openText("data","update")$.
`
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }))
	defer server.Close()
	for _, tt := range []struct{ guard, action string }{
		{"write to files", `Perform $files.write(s,"BAD")$.`},
		{"read files", `Print $files.read(s,2)$.`},
		{"read files", `Perform $files.openText("data","update")$.`},
		{"write to files", `Perform $files.openText("data","overwrite")$.`},
		{"print anything", `Print "leak" to stderr.`},
		{"read environment variables", `Print $os.getenv("PATH")$.`},
		{"ask for user input", `Print $readLine()$.`},
		{"access the network", `Print $network.lookup("127.0.0.1")$.`},
		{"access the network", `Perform $http.get("` + server.URL + `")$.`},
		{"start background tasks", "Start $Child()$ as ~work~."},
		{"start background tasks", "Let ~r~ be the results of running these tasks concurrently:\n            - Perform $Child()$."},
	} {
		t.Run(tt.action, func(t *testing.T) {
			src := fmt.Sprintf(prefix, tt.guard, tt.action) + `Try:
    Perform $Protected(stream)$.
Catch RuntimeError as ~e~:
    Print $e.type$.
Print $readLine()$.`
			r := invoke("intact\n", "run", source(t, astaria(src)))
			r.want(t, 0, "RuntimeError\nintact\n")
			if readFile(t, "data") != "safe" || requests.Load() != 0 {
				t.Fatal(r)
			}
		})
	}
	runText(t, fmt.Sprintf(prefix, "write to files", "Return $files.read(s,1)$.")+"Print $Protected(stream)$, $files.read(stream,1)$.").want(t, 0, "ss\n")
}

func TestStandardModules(t *testing.T) {
	t.Setenv("ASTARIA_TEST_VALUE", "yes")
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		w.WriteHeader(201)
		fmt.Fprint(w, r.Method, r.Header.Get("Content-Type"), string(data))
	}))
	defer server.Close()
	src := `# Skills
- [bits](bitwise)
- math
- os
- text
- time
- random
- network
- http
- regex
- json
- csv
# Instructions
Print $bits.or(2,1)$, $bits.xor(6,3)$, $bits.not(0)$, $bits.shift_right(-4,1)$.
Print $math.sqrt(9)$, $text.repeat("a",2)$, $text.repeat("b",0)$, $text.split("  a　b ")$.
Print $os.name()$, $os.cwd()$, $os.getenv("ASTARIA_TEST_VALUE")$, $os.getenv("ASTARIA_55C80360_UNSET")$.
Print $network.lookup("127.0.0.1")$.
Let ~response~ be $http.post("` + server.URL + `","ok","text/plain")$.
Print $response["status"]$, $response["body"]$.
Let ~now~ be $time.now()$.
Perform $time.sleep(1)$.
Print $now <= time.now()$, $time.parse("1970","2006")$, $time.format(0,"2006")$.
Let ~n~ be $random.float()$.
Print $0 <= n < 1$, $1 <= random.integer(1,3) <= 3$.
Print $regex.findAll("a+","a baa")$, $regex.replace("a","aba","x")$.
Print $json.stringify(json.parse("{""b"":1,""a"":false}"))$.
Print $csv.parse("a,""b,c""")$.`
	runText(t, src).want(t, 0, "35-1-2\n3aa[\"a\", \"b\"]\n"+runtime.GOOS+cwd+"yesnull\n[\"127.0.0.1\"]\n201POSTtext/plainok\ntrue01970\ntruetrue\n[\"a\", \"aa\"]xbx\n{\"b\":1,\"a\":false}\n[[\"a\", \"b,c\"]]\n")
	for _, tt := range []struct{ expr, kind string }{
		{`math.sqrt(-1)`, "ArithmeticError"}, {`bits.shift_left(1,63)`, "OverflowError"}, {`bits.shift_right(1,-1)`, "ValueError"},
		{`json.stringify({1:true})`, "TypeError"}, {`json.parse("1 2")`, "ValueError"}, {`csv.stringify([[1]])`, "TypeError"}, {`regex.matches("[","a")`, "ValueError"},
		{`text.repeat("x",-1)`, "ValueError"}, {`random.integer(2,1)`, "ValueError"}, {`time.sleep(-1)`, "ValueError"}, {`time.parse("bad")`, "ValueError"},
	} {
		prefix, _, _ := strings.Cut(src, "Print ")
		runText(t, prefix+"Perform $"+tt.expr+"$.").fails(t, tt.kind)
	}
	invoke("\n\r\n", "run", source(t, `Print $readLine()$, $readLine()$, $readLine()$ separated by "/".`)).want(t, 0, "//null\n")
}

func TestTextLines(t *testing.T) {
	prefix := "# References\n- text\n- json\n# Instructions\n"
	runText(t, prefix+`Print $text.lines(json.parse("""\n  a b \r\n\r\n \t\n가\rc\n"""))$.
Print $text.lines("one")$, $text.lines("")$, $text.lines(json.parse(""" \n"""))$, $length(text.lines(""))$.`).want(t, 0, "[\"  a b \", \"가\", \"c\"]\n[\"one\"][][]0\n")
	runText(t, prefix+"Print $text.lines(1)$.").fails(t, "TypeError")
}

func TestStreamModes(t *testing.T) {
	t.Chdir(t.TempDir())
	prefix := "# Skills\n- files\n# Instructions\n"
	runText(t, prefix+`Perform $files.writeText("x","old")$.
Perform $files.writeText("x","A가","overwrite","UTF-8")$.
With $files.openText("x","append")$ as ~out~:
    Perform $files.seek(out,0)$.
    Perform $files.write(out,"B")$.
Task: First
    Inputs: ~s~
    Return $files.read(s,1)$.
With $files.openText("x","update")$ as ~s~:
    Print $First(s)$,$files.read(s,1)$.
    Perform $files.seek(s,3)$.
    Perform $files.write(s,"C")$.
    Print $files.read(s,1)$.
Print $files.readText("x","UTF-8")$.
With $files.openBytes("b","create")$ as ~b~:
    Perform $files.write(b,Bytes([255]))$.
Perform $files.writeBytes("b",Bytes([1]),"append")$.
Print $files.readBytes("b")$.`).want(t, 0, "AA\nnull\nA가BC\nBytes([255, 1])\n")
	for _, tt := range []struct{ op, kind string }{
		{`files.seek(s,5)`, "InvalidSeekError"}, {`files.seek(s,-1)`, "InvalidSeekError"}, {`files.read(s,0)`, "ValueError"},
		{`files.write(s,"bad")`, "PermissionError"}, {`files.writeText("x","bad","read")`, "ValueError"}, {`files.openText("x","create")`, "FileExistsError"}, {`files.openBytes("missing","update")`, "FileNotFoundError"}, {`files.readText("x","invalid")`, "EncodingError"}, {`Bytes([256])`, "ValueError"},
		{`files.close(s)$. Perform $files.read(s,1)`, "ClosedStreamError"},
	} {
		runText(t, prefix+`Let ~s~ be $files.openText("x","read")$. Perform $`+tt.op+"$.").want(t, 1, "", tt.kind)
	}
	if readFile(t, "x") != "A가BC" {
		t.Fatal("failed operation changed file")
	}
}

func TestStreamLocations(t *testing.T) {
	t.Chdir(t.TempDir())
	writeFile(t, "notes", "abc")
	runText(t, `# Skills
- files
# Instructions
Let ~s~ be $files.openText("notes","read")$.
Start $files.read(s,1)$ as ~worker~.
Wait for ~worker~.
Print $waitForResults(worker)[0].value$, $files.read(s,...[2])$.
Let ~copies~ be [~s~].
Print $files.read(copies[0],1)$, $files.read(s,1)$.`).want(t, 0, "aab\ncc\n")
	reject(t, `# Skills
- files
# Instructions
Print $files.read(...[files.openText("notes","read"),2])$.`)
}

func TestGuardAfterReturn(t *testing.T) {
	// The worker cannot reach Print until the caller has received its handle.
	returned := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/release" {
			close(returned)
		} else {
			select {
			case <-returned:
			case <-r.Context().Done():
				return
			}
		}
		fmt.Fprint(w, "ok")
	}))
	defer server.Close()
	src := strings.ReplaceAll(`# Skills
- http
# Instructions
Task: Worker
    Perform $http.get("URL/wait")$.
    Print "unexpected".
Task: Parent
    Guardrails:
        - Do not print anything.
    Start $Worker()$ as ~j~.
    Return ~j~.
Let ~worker~ be $Parent()$.
Perform $http.get("URL/release")$.
Print $waitForResults(worker)[0].error.type$.`, "URL", server.URL)
	runText(t, src).want(t, 0, "RuntimeError\n")
}

// TestLargeValues has values that used to end the VM itself or to take minutes.
func TestLargeValues(t *testing.T) {
	src := "# References\n- text\n- json\n# Instructions\n"
	runText(t, src+`Try:
  Print $text.repeat("ab", 2000000000000)$.
Catch OverflowError as ~e~:
  Print $e.type$.
Try:
  Print $json.parse(text.repeat("[", 3000000))$.
Catch ValueError as ~e~:
  Print $e.type$.
Print $json.stringify({"a": "<b> & ""c"""})$, $json.parse("{""a"":1,""b"":2,""a"":3}")$.`).want(t, 0, "OverflowError\nValueError\n{\"a\":\"<b> & \\\"c\\\"\"}{\"a\": 3, \"b\": 2}\n")
	runText(t, "Try:\n  Print $[1] / 0$.\nCatch DivisionByZeroError:\n  Print 1.").fails(t, "TypeError")
}
