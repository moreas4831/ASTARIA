package vm

import (
	"bufio"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	bc "astaria/internal/bytecode"
)

// A stream is a value. Each operation borrows a file descriptor only for
// its duration. Copies retain independent positions and closed states.
type stream struct {
	// Cache the byte position only while the underlying file is unchanged.
	bytePos, sizeAtRead int64
	stamp               time.Time
	version             uint64
	path, mode          string
	pos                 int
	binary, closed      bool
}

func (s stream) String() string { return "Stream(" + quoted(s.path) + ")" }
func (s stream) size(data []byte) int {
	if s.binary {
		return len(data)
	}
	if !utf8.Valid(data) {
		fault("EncodingError", "Invalid UTF-8 in %s.", s.path)
	}
	return utf8.RuneCount(data)
}
func (s stream) at(data []byte, n int) int {
	if s.binary {
		return min(n, len(data))
	}
	i := 0
	for n > 0 && i < len(data) {
		_, width := utf8.DecodeRune(data[i:])
		i += width
		n--
	}
	return i
}
func (s stream) read() []byte {
	d, e := os.ReadFile(s.path)
	ioFailure(e)
	return d
}

// Build the result in its final storage. The size is only a hint: pipes
// and files that change after Stat still have to be read through EOF.
func (s stream) readText() string {
	file, err := os.Open(s.path)
	ioFailure(err)
	defer file.Close()
	var out strings.Builder
	if info, err := file.Stat(); err == nil && info.Size() > 0 {
		out.Grow(int(min(info.Size(), 64<<20)))
	}
	_, err = io.Copy(&out, file)
	ioFailure(err)
	text := out.String()
	if !utf8.ValidString(text) {
		fault("EncodingError", "Invalid UTF-8 in %s.", s.path)
	}
	return text
}
func (s stream) value(data []byte) any {
	if s.binary {
		return Bytes(data)
	}
	return string(data)
}
func (s stream) data(x any) []byte {
	if !s.binary {
		return []byte(asString(x))
	}
	d, ok := x.(Bytes)
	if !ok {
		fault("TypeError", "Expected Bytes.")
	}
	return d
}
func (s *stream) write(v any, initial bool) {
	s.stamp = time.Time{}
	data := s.data(v)
	size := s.size(data)
	flags := os.O_WRONLY
	switch {
	case initial && s.mode == "create":
		flags |= os.O_CREATE | os.O_EXCL
	case initial && s.mode == "overwrite":
		flags |= os.O_CREATE | os.O_TRUNC
	case s.mode == "append":
		flags |= os.O_CREATE | os.O_APPEND
	default:
		old := s.read()
		if s.pos > s.size(old) {
			fault("InvalidSeekError", "Position is past the end of the file.")
		}
		a, b := s.at(old, s.pos), s.at(old, s.pos+size)
		data = append(append(old[:a:a], data...), old[b:]...)
		flags |= os.O_TRUNC
	}
	file, e := os.OpenFile(s.path, flags, 0666)
	ioFailure(e)
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	ioFailure(writeErr)
	ioFailure(closeErr)
	if s.mode == "append" && !initial {
		s.pos = s.size(s.read())
	} else {
		s.pos += size
	}
}
func (m *Machine) fileOp(f *frame, name string, args []any) any {
	if bc.StreamOp(name) {
		return m.streamOp(f, name, args)
	}
	m.files.Lock()
	defer m.files.Unlock()
	s := stream{path: asString(args[0]), binary: strings.HasSuffix(name, "Bytes")}
	switch name {
	case "files.readText", "files.readBytes":
		f.guard(bc.NoRead, "reading files")
		utf8Only(args, 1)
		if s.binary {
			return Bytes(s.read())
		}
		return s.readText()
	case "files.writeText", "files.writeBytes":
		m.writeFile(f, s, args)
		return void{}
	case "files.openText", "files.openBytes":
		return m.openFile(f, s, args)
	}
	panic("unknown file operation")
}

func (m *Machine) streamOp(f *frame, name string, args []any) any {
	loc, ok := args[0].(location)
	if !ok {
		fault("TypeError", "Expected stream location.")
	}
	m.checkWritable(loc.root)
	s, ok := loc.value().(stream)
	if !ok {
		fault("TypeError", "Expected Stream.")
	}
	if s.closed {
		fault("ClosedStreamError", "Stream is closed.")
	}
	// Release the I/O lock before validating an updated struct containing a stream.
	value := func() any {
		m.files.Lock()
		defer m.files.Unlock()
		if s.version != m.fileVersion {
			s.stamp = time.Time{}
		}
		if name == "files.write" {
			m.fileVersion++
		}
		s.version = m.fileVersion
		return s.operate(f, name, args)
	}()
	m.commitOne(f, loc, s)
	return value
}

func (m *Machine) writeFile(f *frame, s stream, args []any) {
	f.guard(bc.NoWrite, "writing files")
	s.mode = "create"
	if len(args) > 2 {
		s.mode = asString(args[2])
	}
	utf8Only(args, 3)
	switch s.mode {
	case "create", "append", "overwrite":
	case "update":
		f.guard(bc.NoRead, "opening files for update")
	default:
		fault("ValueError", "Invalid write mode %q.", s.mode)
	}
	m.fileVersion++
	s.write(args[1], true)
}

func (m *Machine) openFile(f *frame, s stream, args []any) stream {
	s.mode = asString(args[1])
	utf8Only(args, 2)
	switch s.mode {
	case "read", "update":
		f.guard(bc.NoRead, "reading files")
		flags := os.O_RDONLY
		if s.mode == "update" {
			f.guard(bc.NoWrite, "opening files for update")
			flags = os.O_RDWR
		}
		file, e := os.OpenFile(s.path, flags, 0)
		ioFailure(e)
		ioFailure(file.Close())
	case "create", "append", "overwrite":
		f.guard(bc.NoWrite, "writing files")
		m.fileVersion++
		s.write(s.value(nil), true)
	default:
		fault("ValueError", "Invalid open mode %q.", s.mode)
	}
	return s
}
func (s *stream) operate(f *frame, name string, args []any) any {
	switch name {
	case "files.close":
		s.closed = true
	case "files.seek":
		if s.mode == "read" || s.mode == "update" {
			f.guard(bc.NoRead, "seeking in files")
		} else {
			f.guard(bc.NoWrite, "seeking in files")
		}
		pos := integer(args[1])
		if pos < 0 || pos > int64(s.size(s.read())) {
			fault("InvalidSeekError", "Invalid position %d.", pos)
		}
		s.pos = int(pos)
		s.stamp = time.Time{}
	case "files.write":
		f.guard(bc.NoWrite, "writing files")
		if s.mode == "read" {
			fault("PermissionError", "Read-only stream.")
		}
		s.write(args[1], false)
	case "files.read", "files.readLine":
		f.guard(bc.NoRead, "reading files")
		if s.mode != "read" && s.mode != "update" {
			fault("PermissionError", "Write-only stream.")
		}
		var n int64
		keep := false
		if name == "files.read" {
			n = integer(args[1])
			if n <= 0 {
				fault("ValueError", "Expected a positive count.")
			}
		} else {
			if s.binary {
				fault("TypeError", "Line input requires a text stream.")
			}
			if len(args) > 1 {
				keep = boolean(args[1])
			}
		}
		return s.readPart(n, keep)
	}
	return void{}
}

// Consume only the requested range. Recompute the byte position after a
// seek or a write through another cursor, since UTF-8 widths may change.
func (s *stream) readPart(n int64, keep bool) any {
	file, e := os.Open(s.path)
	ioFailure(e)
	defer func() { ioFailure(file.Close()) }()
	info, e := file.Stat()
	ioFailure(e)
	if s.binary {
		if int64(s.pos) >= info.Size() {
			return nil
		}
		d := make(Bytes, min(n, info.Size()-int64(s.pos)))
		got, e := file.ReadAt(d, int64(s.pos))
		if e != io.EOF {
			ioFailure(e)
		}
		s.pos += got
		if got == 0 {
			return nil
		}
		return d[:got]
	}
	cached := s.stamp.Equal(info.ModTime()) && s.sizeAtRead == info.Size()
	if cached {
		_, e = file.Seek(s.bytePos, io.SeekStart)
		ioFailure(e)
	} else {
		s.bytePos = 0
	}
	r := bufio.NewReader(file)
	next := func() (rune, bool) {
		ch, size, e := r.ReadRune()
		if e == io.EOF {
			return 0, false
		}
		ioFailure(e)
		if ch == utf8.RuneError && size == 1 {
			fault("EncodingError", "Invalid UTF-8 in %s.", s.path)
		}
		s.bytePos += int64(size)
		return ch, true
	}
	if !cached {
		for i := 0; i < s.pos; i++ {
			if _, ok := next(); !ok {
				return nil
			}
		}
		s.stamp = info.ModTime()
		s.sizeAtRead = info.Size()
	}
	var out strings.Builder
	for i := int64(0); n == 0 || i < n; i++ {
		ch, ok := next()
		if !ok {
			if i == 0 {
				return nil
			}
			break
		}
		s.pos++
		if n == 0 && (ch == '\r' || ch == '\n') {
			if keep {
				out.WriteRune(ch)
			}
			if ch == '\r' {
				if peek, _ := r.Peek(1); len(peek) == 1 && peek[0] == '\n' {
					s.pos++
					s.bytePos++
					if keep {
						out.WriteByte('\n')
					}
				}
			}
			break
		}
		out.WriteRune(ch)
	}
	return out.String()
}
