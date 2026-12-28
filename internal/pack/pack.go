// Package pack appends a verified SLBC image to a copy of the host runner.
// No SDK, local source file, or external executable is needed at run time.
package pack

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	bc "astaria/internal/bytecode"
)

// Keep the original eight-byte signature for the version 1 standalone format.
const magic = "SLOP-EXE"
const footerSize = 24

func Output(source string, standalone bool) string {
	base := strings.TrimSuffix(filepath.Base(source), ".astr")
	if !standalone {
		return base + ".slbc"
	}
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}
func Read(path string) (*bc.Program, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if info.Size() < footerSize {
		return nil, nil
	}
	var footer [footerSize]byte
	end := info.Size() - footerSize
	if _, e = f.ReadAt(footer[:], end); e != nil {
		return nil, e
	}
	if string(footer[16:]) != magic {
		return nil, nil
	}
	n := binary.LittleEndian.Uint64(footer[:8])
	if n > uint64(end) || footer[8] != 1 || footer[9] > 3 || !bytes.Equal(footer[10:16], make([]byte, 6)) {
		return nil, errors.New("invalid standalone trailer")
	}
	// Up to 0.9.0, footer[9] stored --jailbreak and --harness. Both are ignored.
	src := make([]byte, n)
	if _, e = f.ReadAt(src, end-int64(n)); e != nil {
		return nil, e
	}
	return bc.Decode(src)
}

func Write(path string, p *bc.Program, standalone bool) error {
	src, e := bc.Encode(p)
	if e != nil {
		return e
	}
	if _, e = bc.Decode(src); e != nil {
		return fmt.Errorf("checking output: %w", e)
	}
	if e = replaceable(path, standalone); e != nil {
		return e
	}
	dir := filepath.Dir(path)
	tmp, e := os.CreateTemp(dir, ".astaria-build-*")
	if e != nil {
		// Name the folder, not the temporary file in it.
		if at, ok := e.(*os.PathError); ok {
			e = at.Err
		}
		return fmt.Errorf("cannot write to %s: %w", dir, e)
	}
	name := tmp.Name()
	defer func() { tmp.Close(); os.Remove(name) }()
	if standalone {
		e = bundle(tmp, src)
	} else {
		_, e = tmp.Write(src)
		if e == nil {
			e = tmp.Chmod(0644)
		}
	}
	if e != nil {
		return e
	}
	if e = tmp.Close(); e != nil {
		return e
	}
	if standalone {
		if check, e := Read(name); check == nil || e != nil {
			return errors.New("standalone verification failed")
		}
	}
	return os.Rename(name, path)
}

// replaceable allows only a previous ASTARIA artifact to be replaced. A
// misspelled -o must never replace source, user data, or the compiler itself.
func replaceable(path string, standalone bool) error {
	dest, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil
	} else if e != nil {
		return e
	}
	if !dest.Mode().IsRegular() {
		return fmt.Errorf("not a regular output file: %s", path)
	}
	if standalone {
		if old, e := Read(path); old == nil || e != nil {
			return fmt.Errorf("refusing to overwrite %s", path)
		}
		return nil
	}
	old, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	if _, e = bc.Decode(old); e != nil {
		return fmt.Errorf("refusing to overwrite %s", path)
	}
	return nil
}

// bundle writes this VM, the program and a footer that says where it starts.
func bundle(tmp *os.File, src []byte) error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	host, e := os.Open(exe)
	if e != nil {
		return e
	}
	defer host.Close()
	if _, e = io.Copy(tmp, host); e != nil {
		return e
	}
	if e = tmp.Chmod(0755); e != nil {
		return e
	}
	var footer [footerSize]byte
	binary.LittleEndian.PutUint64(footer[:], uint64(len(src)))
	footer[8] = 1
	copy(footer[16:], magic)
	_, e = tmp.Write(append(src[:len(src):len(src)], footer[:]...))
	return e
}
