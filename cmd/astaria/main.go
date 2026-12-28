package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	bc "astaria/internal/bytecode"
	"astaria/internal/chat"
	"astaria/internal/compiler"
	"astaria/internal/pack"
	"astaria/internal/vm"
)

const usage = `ASTARIA - A Structured Token Architecture for Reproducible Interpretation and Automation

  astaria run FILE.astr [options]   Run a prompt
  astaria test FILE.astr [options]  Check the prompt's examples
  astaria build FILE.astr [-o PATH] Save bytecode or a standalone executable
  astaria run FILE.slbc [options]   Run verified bytecode

  --standalone                    Bundle ASTARIA with the prompt
  --recursion-limit N             Set the active call limit (default 1000)
  --full-trace                    Include complete linked error traces

  --version                       Print the version
  --help                          Show this help`
const version = "1.0.0"

type cli struct {
	gap       int
	embedded  *bc.Program
	fullTrace bool
	ask       *chat.Screen // nil when nobody can answer
	in        io.Reader
	out, err  io.Writer
}

// Track the end of the program's last Print on either stream. Separators
// belong to the CLI's stderr, even after Print ... without a newline.
type programOutput struct {
	dst io.Writer
	gap *int
}

func (w programOutput) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	for _, b := range p[:n] {
		if b == '\n' {
			*w.gap = max(0, *w.gap-1)
		} else {
			*w.gap = 2
		}
	}
	return n, err
}

func (c *cli) space() {
	if c.gap > 0 {
		fmt.Fprint(c.err, strings.Repeat("\n", c.gap))
	}
}

// say writes a message, which can quote anything a program has read.
func (c *cli) say(text string) {
	for row := range strings.SplitSeq(text, "\n") {
		fmt.Fprintln(c.err, chat.Visible(row))
	}
}

func (c *cli) source(p bc.Pos) {
	fmt.Fprintln(c.err, "  at", p)
	if p.Source != "" {
		row := []rune(p.Source)
		before := row[:min(max(0, p.Column-1), len(row))]
		padding := len(before) + strings.Count(string(before), "\t")
		fmt.Fprintf(c.err, "    %s\n    %s^\n", chat.Visible(p.Source), strings.Repeat(" ", padding))
	}
}
func (c *cli) diagnose(e *vm.Fault) {
	if e.Context != nil {
		if c.fullTrace {
			c.diagnose(e.Context)
		} else {
			for prev := e.Context; prev != nil; prev = prev.Context {
				fmt.Fprint(c.err, "Previous error: ", chat.Visible(prev.Error()))
				if len(prev.Trace) > 0 {
					fmt.Fprint(c.err, " at ", prev.Trace[0])
				}
				fmt.Fprintln(c.err)
			}
		}
	}
	for i := len(e.Trace) - 1; i >= 0; i-- {
		c.source(e.Trace[i])
		end := i
		for i > 0 && e.Trace[i-1] == e.Trace[end] {
			i--
		}
		if end > i {
			fmt.Fprintf(c.err, "  ... %d more calls at this location\n", end-i)
		}
	}
	c.say(e.Error())
}

// request is what a command line asks for.
type request struct {
	names      []string // what is not an option
	output     string
	standalone bool
	limit      int
}

func (c *cli) execute(args []string) int {
	r, code := c.options(args)
	if r == nil {
		return code
	}
	c.err = programOutput{c.err, &c.gap}
	if c.embedded != nil {
		if len(r.names) != 0 || r.standalone || r.output != "" {
			return c.refuse(3, "Unexpected arguments for a standalone program.")
		}
		return c.run(c.embedded, false, r.limit)
	}
	if len(r.names) != 2 {
		return c.refuse(3, usage)
	}
	mode, path := r.names[0], r.names[1]
	if mode != "build" && (mode != "run" && mode != "test" || r.standalone || r.output != "") {
		return c.refuse(3, usage)
	}
	if strings.HasSuffix(path, ".slbc") {
		if mode != "run" {
			return c.refuse(3, "Use run for bytecode.")
		}
		return c.runFile(path, r.limit)
	}
	p, code := c.compile(path, mode)
	if p == nil {
		return code
	}
	if mode != "build" {
		return c.run(p, mode == "test", r.limit)
	}
	if r.output == "" {
		r.output = pack.Output(path, r.standalone)
	}
	if e := pack.Write(r.output, p, r.standalone); e != nil {
		return c.refuse(2, "Build failed:", e)
	}
	return 0
}

func (c *cli) refuse(code int, why ...any) int {
	fmt.Fprintln(c.err, why...)
	return code
}

// options reads the command line. Without a request, the code ends the program.
func (c *cli) options(args []string) (r *request, code int) {
	r = &request{limit: 1000}
	for i := 0; i < len(args); i++ {
		switch s := args[i]; s {
		case "--help", "-h":
			fmt.Fprintln(c.out, usage)
			return nil, 0
		case "--version":
			fmt.Fprintln(c.out, "astaria", version)
			return nil, 0
		case "--full-trace":
			c.fullTrace = true
		case "--standalone":
			r.standalone = true
		case "-o", "--output":
			i++
			if i >= len(args) || args[i] == "" || r.output != "" {
				return nil, c.refuse(3, "Expected one output path.")
			}
			r.output = args[i]
		case "--recursion-limit":
			i++
			if i >= len(args) {
				return nil, c.refuse(3, "Expected a recursion limit.")
			}
			n, e := strconv.Atoi(args[i])
			if e != nil || n < 1 {
				return nil, c.refuse(3, "Expected a positive recursion limit.")
			}
			r.limit = n
		default:
			if strings.HasPrefix(s, "-") {
				return nil, c.refuse(3, "Unknown or unsupported option:", s)
			}
			r.names = append(r.names, s)
		}
	}
	return r, 0
}

// runFile runs bytecode that was built before.
func (c *cli) runFile(path string, limit int) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return c.refuse(2, err)
	}
	p, err := bc.Decode(data)
	if err != nil {
		return c.refuse(2, "Invalid bytecode:", err)
	}
	return c.run(p, false, limit)
}

// compile reads a document and settles what is missing in it, if there is
// somebody to ask. Without a program, the code ends this one.
func (c *cli) compile(path, mode string) (p *bc.Program, code int) {
	options := &compiler.Options{}
	if c.ask != nil {
		options.Ask = c.ask
	}
	p, err := compiler.Compile(path, options)
	var wrong *compiler.Error
	switch {
	case err == nil:
		if c.ask != nil {
			c.ask.Finish(mode)
		}
		return p, 0
	case err == compiler.ErrStuck:
		c.ask.Flush()
		return nil, 2
	case err == compiler.ErrLeft:
		return nil, 2
	case errors.As(err, &wrong):
		c.source(wrong.Pos)
		c.say("CompileError: " + wrong.Message)
		return nil, 2
	}
	return nil, c.refuse(4, "Internal error:", err)
}
func (c *cli) run(p *bc.Program, test bool, limit int) int {
	opts := vm.Options{In: bufio.NewReader(c.in), Out: programOutput{c.out, &c.gap}, Err: c.err, Limit: limit}
	if test {
		return c.report(vm.Test(p, opts))
	}
	code, e := vm.Run(p, opts)
	if e != nil {
		c.space()
		c.diagnose(e)
	}
	return code
}

func (c *cli) report(tests []vm.Result) int {
	passed := 0
	for _, r := range tests {
		where := fmt.Sprintf("%s:%d %s", filepath.Base(r.Example.Pos.File), r.Example.Pos.Line, r.Task)
		switch {
		case r.Passed:
			passed++
			fmt.Fprintln(c.err, "PASS", where)
		case r.Err != nil:
			fmt.Fprintln(c.err, "ERROR", where)
			c.diagnose(r.Err)
		default:
			fmt.Fprintf(c.err, "FAIL %s: expected %s, got %s\n", where, vm.Display(r.Example.Expected), vm.Display(r.Actual))
		}
	}
	fmt.Fprintf(c.err, "%d/%d passed\n", passed, len(tests))
	if passed != len(tests) {
		return 1
	}
	return 0
}
func main() {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintln(os.Stderr, "Internal error:", r)
			os.Exit(4)
		}
	}()
	c := cli{in: os.Stdin, out: os.Stdout, err: os.Stderr}
	path, err := os.Executable()
	if err != nil {
		fmt.Fprintln(c.err, err)
		os.Exit(4)
	}
	p, err := pack.Read(path)
	if err != nil {
		fmt.Fprintln(c.err, "Invalid executable:", err)
		os.Exit(2)
	}
	c.embedded = p
	if p == nil {
		c.ask = person()
	}
	os.Exit(c.execute(os.Args[1:]))
}
