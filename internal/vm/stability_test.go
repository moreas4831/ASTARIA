package vm

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	bc "astaria/internal/bytecode"
)

type signalledReader struct {
	io.Reader
	once    sync.Once
	entered chan struct{}
}

func (r *signalledReader) Read(p []byte) (int, error) {
	r.once.Do(func() { close(r.entered) })
	return r.Reader.Read(p)
}

func TestStabilityCancelBlockedInput(t *testing.T) {
	r, w := io.Pipe()
	s := &signalledReader{Reader: r, entered: make(chan struct{})}
	m := newMachine(&bc.Program{}, Options{In: bufio.NewReader(s)})
	defer m.join(true)
	defer r.Close()
	defer w.Close()
	start := func() *job { return m.spawn(bc.CallSite{Name: "readLine"}, nil, limits{}, bc.Pos{}) }
	first := start()
	select {
	case <-s.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("reader never entered")
	}
	second := start()
	first.stop()
	select {
	case <-first.done:
		if got := field(first.result, "status"); got != "cancelled" {
			t.Fatalf("status %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel waits for another line")
	}
	go func() {
		defer w.Close()
		_, _ = io.WriteString(w, "next\nlast\n")
	}()
	select {
	case <-second.done:
		if got := field(second.result, "value"); got != "next" {
			t.Fatalf("next task received %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("remaining reader blocked")
	}
	if got := m.builtin(&frame{}, "readLine", nil); got != "last" {
		t.Fatalf("final line = %v", got)
	}
	if got := m.builtin(&frame{}, "readLine", nil); got != nil {
		t.Fatalf("EOF = %v", got)
	}
}

func TestStabilityStreamPosition(t *testing.T) {
	m := newMachine(&bc.Program{}, Options{})
	defer m.join(true)
	f := &frame{}
	path := filepath.Join(t.TempDir(), "text.txt")
	write := func(text string) { m.fileOp(f, "files.writeText", []any{path, text, "overwrite"}) }
	write("a가")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	s := m.fileOp(f, "files.openText", []any{path, "read"})
	a := location{root: &slot{v: s}, mode: "stream"}
	read := func(l location) any { return m.fileOp(f, "files.read", []any{l, int64(1)}) }
	if got := read(a); got != "a" {
		t.Fatal(got)
	}
	b := location{root: &slot{v: a.root.v}, mode: "stream"}
	write("가a")
	// Equal size and modification time do not imply equal UTF-8 boundaries.
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got := read(a); got != "a" {
		t.Fatal(got)
	}
	m.fileOp(f, "files.close", []any{a})
	if got := read(b); got != "a" {
		t.Fatal(got)
	}
	if got := read(b); got != nil {
		t.Fatalf("EOF = %v", got)
	}
	m.fileOp(f, "files.seek", []any{b, int64(1)})
	c := location{root: &slot{v: s}, mode: "stream"}
	if got := read(c); got != "가" {
		t.Fatal(got)
	}
	if !equal(b.root.v, c.root.v) {
		t.Fatal("same stream state compared unequal due to internal cache")
	}
}

func TestStabilityExitWhileReading(t *testing.T) {
	r, w := io.Pipe()
	s := &signalledReader{Reader: r, entered: make(chan struct{})}
	m := newMachine(&bc.Program{}, Options{In: bufio.NewReader(s)})
	defer m.join(true)
	defer r.Close()
	defer w.Close()
	j := m.spawn(bc.CallSite{Name: "readLine"}, nil, limits{}, bc.Pos{})
	select {
	case <-s.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("reader never entered")
	}
	m.exit(7)
	select {
	case <-j.done:
		if got := field(j.result, "status"); got != "cancelled" || m.code() != 7 {
			t.Fatalf("status %v exit %d", got, m.code())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("exit blocked on standard input")
	}
}
