// Browser entry point. Run a document in a disposable worker, which keeps its
// files in memory.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"syscall/js"

	bc "astaria/internal/bytecode"
	"astaria/internal/chat"
	"astaria/internal/compiler"
	"astaria/internal/vm"
)

var communityGET = regexp.MustCompile(`^https://moreas4831[.]github[.]io/ASTARIA/community/(ko|en)/posts/[0-9]{4}[.]json$`)

// The Korean and English pages share this build.
func say(ko, en string) string {
	if js.Global().Get("englishPage").Truthy() {
		return en
	}
	return ko
}

type output struct{ bytes.Buffer }

// The worker can request a line without blocking the browser's UI thread.
type terminalInput struct {
	out     *output
	pending strings.Reader
	eof     bool
}

func (in *terminalInput) Read(p []byte) (int, error) {
	if in.eof {
		return 0, io.EOF
	}
	if in.pending.Len() == 0 {
		line := make(chan js.Value, 1)
		receive := js.FuncOf(func(_ js.Value, args []js.Value) any {
			line <- args[0].Get("data")
			return nil
		})
		js.Global().Set("onmessage", receive)
		js.Global().Call("postMessage", map[string]any{"input": in.out.String()})
		value := <-line
		js.Global().Set("onmessage", js.Null())
		receive.Release()
		if value.IsNull() {
			in.eof = true
			return 0, io.EOF
		}
		in.pending.Reset(value.String() + "\n")
		fmt.Fprintln(in.out, value.String()) // as a terminal shows what is typed
	}
	return in.pending.Read(p)
}

func (o *output) Write(p []byte) (int, error) {
	if o.Len()+len(p) > 65536 {
		panic(say("출력이 64 KiB를 넘었습니다.", "The output exceeded 64 KiB."))
	}
	return o.Buffer.Write(p)
}
func (o *output) WriteString(s string) (int, error) { return o.Write([]byte(s)) }
func execute() (result string) {
	defer func() {
		if r := recover(); r != nil {
			result = fmt.Sprint(r)
		}
	}()
	page := js.Global()
	name := page.Get("documentName").String()
	mode := "run"
	if page.Get("testMode").Bool() {
		mode = "test"
	}

	var o output
	in := bufio.NewReader(&terminalInput{out: &o}) // answers and program input come from one place
	talk := &chat.Screen{In: in, Out: &o}
	p, err := compiler.Compile("/"+name, &compiler.Options{Ask: talk})
	page.Call("closeSources") // The program itself cannot change a document.
	var wrong *compiler.Error
	switch {
	case err == nil:
		talk.Finish(mode)
	case err == compiler.ErrStuck:
		talk.Flush()
		return o.String()
	case err == compiler.ErrLeft:
		return o.String()
	case errors.As(err, &wrong):
		fmt.Fprintln(&o, wrong)
		return o.String()
	default:
		return err.Error()
	}
	opts := vm.Options{In: in, Out: &o, Err: &o, Limit: 256, AllowGET: communityGET.MatchString}
	if mode == "test" {
		o.report(name, vm.Test(p, opts))
	} else {
		o.run(p, opts)
	}
	if o.Len() == 0 {
		return say("실행 완료 · 출력 없음", "Finished · no output")
	}
	return o.String()
}

func (o *output) run(p *bc.Program, opts vm.Options) {
	code, fault := vm.Run(p, opts)
	if fault != nil {
		fmt.Fprintln(o, fault)
		if len(fault.Trace) > 0 {
			fmt.Fprintln(o, fault.Trace[0])
		}
	} else if code != 0 {
		fmt.Fprintln(o, say("종료 코드", "Exit code"), code)
	}
}

func (o *output) report(name string, results []vm.Result) {
	if len(results) == 0 {
		fmt.Fprint(o, say("검사할 예시가 없습니다.", "There are no examples to test."))
		return
	}
	passed := 0
	for _, r := range results {
		where := fmt.Sprintf("%s:%d %s", name, r.Example.Pos.Line, r.Task)
		switch {
		case r.Passed:
			passed++
			fmt.Fprintln(o, "PASS", where)
		case r.Err != nil:
			fmt.Fprintln(o, "ERROR", where, r.Err)
		default:
			fmt.Fprintf(o, "FAIL %s: expected %s, got %s\n", where, vm.Display(r.Example.Expected), vm.Display(r.Actual))
		}
	}
	fmt.Fprintf(o, "%d/%d passed\n", passed, len(results))
}
func main() { js.Global().Call("postMessage", execute()) }
