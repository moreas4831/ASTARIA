package pack

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bc "astaria/internal/bytecode"
)

func TestStandaloneEnvelope(t *testing.T) {
	raw, err := os.ReadFile("../../cmd/astaria/testdata/slbc060/v1.slbc")
	if err != nil {
		t.Fatal(err)
	}
	// The host is opaque to Read. Keep this independent of the host OS.
	image := append([]byte("host"), raw...)
	image = append(image, make([]byte, footerSize)...)
	start := len(image) - footerSize
	binary.LittleEndian.PutUint64(image[start:], uint64(len(raw)))
	image[start+8] = 1
	image[start+9] = 3 // Old builds may carry the retired --jailbreak and --harness bits.
	copy(image[start+16:], magic)
	path := filepath.Join(t.TempDir(), "program")
	read := func(data []byte) error {
		if e := os.WriteFile(path, data, 0600); e != nil {
			t.Fatal(e)
		}
		p, e := Read(path)
		if e == nil && p == nil {
			t.Fatal("lost embedded program")
		}
		if e != nil && p != nil {
			t.Fatal("invalid executable returned a program")
		}
		return e
	}
	if e := read(image); e != nil {
		t.Fatal(e)
	}
	for _, offset := range []int{start - 1, start, start + 7, start + 8, start + 9, start + 10, start + 15} {
		bad := bytes.Clone(image)
		bad[offset] ^= 255
		if read(bad) == nil {
			t.Errorf("accepted invalid byte at %d", offset)
		}
	}
}

// The message names the folder that cannot be written to, and no temporary file.
func TestMissingFolder(t *testing.T) {
	raw, err := os.ReadFile("../../cmd/astaria/testdata/slbc060/v1.slbc")
	if err != nil {
		t.Fatal(err)
	}
	p, err := bc.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "none")
	err = Write(filepath.Join(dir, "x.slbc"), p, false)
	if err == nil || !strings.HasPrefix(err.Error(), "cannot write to "+dir+": ") || strings.Contains(err.Error(), "astaria-build") {
		t.Fatal(err)
	}
}
