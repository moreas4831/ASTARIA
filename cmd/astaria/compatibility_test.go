package main

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bc "astaria/internal/bytecode"
)

func TestSourceExtension(t *testing.T) {
	t.Chdir(t.TempDir())
	// Legacy paths are valid inside a saved SLBC image only.
	old := writeFile(t, "example.slop", `Print "hello".`)
	for _, mode := range []string{"run", "test", "build"} {
		command(mode, old).want(t, 2, "", "expected a .astr source file")
	}
}

// These binaries and stderr transcripts were produced by 0.6.0-dev.
// Never regenerate them using the runner under test.
func TestPreviousRelease(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version uint16
		code    int
		out     string
	}{
		{"v1", 1, 0, "시작\n9007199254740993\n"},
		{"v2", 2, 1, "[[1, 42]]\n"},
		{"v3", 3, 0, "succeeded 완료\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, err := filepath.Abs(filepath.Join("testdata", "slbc060", tc.name))
			if err != nil {
				t.Fatal(err)
			}
			raw := []byte(readFile(t, base+".slbc"))
			if string(raw[:4]) != "SLBC" || binary.LittleEndian.Uint16(raw[4:]) != 1 || binary.LittleEndian.Uint16(raw[6:]) != tc.version {
				t.Fatal("incorrect fixture version")
			}
			// Old bytecode retains its paths. The commentary that followed each
			// result was removed in 0.9.1.
			diag, _, ok := strings.Cut(readFile(t, base+".stderr"), "\n● SLOP")
			if !ok {
				t.Fatal("missing commentary in fixture")
			}
			t.Chdir(t.TempDir())
			for _, ext := range []string{".slbc", ".astr"} {
				want := result{tc.code, tc.out, diag}
				args := []string{"run", base + ext}
				if ext == ".astr" {
					want.diag = strings.ReplaceAll(diag, tc.name+".slop:", tc.name+".astr:")
				}
				if got := invoke("", args...); got != want {
					t.Errorf("%s: got %#v, want %#v", ext, got, want)
				}
				if tc.version == 1 {
					if got := readFile(t, "marker.txt"); got != "ready" {
						t.Fatal(got)
					}
					if err := os.Remove("marker.txt"); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestRejectBeforeInitialization(t *testing.T) {
	raw := []byte(readFile(t, "testdata/slbc060/v1.slbc"))
	le := binary.LittleEndian
	// The program would print and write marker.txt. Even damage to
	// the very last instruction must prevent both effects.
	end := int(le.Uint64(raw[16+2*20+4:]))
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		name   string
		change func([]byte)
	}{
		{"format", func(b []byte) { b[4] = 2 }},
		{"instruction version", func(b []byte) { b[6] = 6 }},
		{"entry module", func(b []byte) { b[8] = 1 }},
		{"unknown instruction", func(b []byte) { b[end-8] = 255 }},
		{"reserved", func(b []byte) { b[end-6] = 1 }},
		{"unused operand", func(b []byte) { b[end-4] = 1 }},
		{"unknown builtin", func(b []byte) { copy(b[bytes.LastIndex(b, []byte("files.writeText")):], "files.writeTest") }},
		{"invalid module", func(b []byte) { copy(b[bytes.Index(b, []byte("v1.slop")):], "/1.slop") }},
		{"invalid cleanup", func(b []byte) { b[end-8] = byte(bc.EndCleanup) }},
		{"checksum", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := bytes.Clone(raw)
			if tc.change != nil {
				tc.change(bad)
				le.PutUint32(bad[len(bad)-4:], crc32.ChecksumIEEE(bad[:len(bad)-4]))
			} else {
				bad[len(bad)-1] ^= 1
			}
			path := writeFile(t, "invalid.slbc", string(bad))
			r := invoke("", "run", path)
			if r.code != 2 || r.out != "" || !strings.HasPrefix(r.diag, "Invalid bytecode:") {
				t.Errorf("got %#v", r)
			}
			if _, err := os.Stat("marker.txt"); !os.IsNotExist(err) {
				t.Error("ran side effects before validation")
				os.Remove("marker.txt")
			}
		})
	}
}

func TestModuleIdentity(t *testing.T) {
	dir := t.TempDir()
	dep := writeFile(t, filepath.Join(dir, "first.astr"), `Print "once".
Task: Value
    Return 7.`)
	if err := os.Link(dep, filepath.Join(dir, "second.astr")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	main := writeFile(t, filepath.Join(dir, "main.astr"), `# References
- first.astr
- second.astr
# Instructions
Print $first.Value()$, $second.Value()$.`)
	command("run", main).want(t, 0, "once\n77\n")
	file := filepath.Join(dir, "app.slbc")
	command("build", main, "-o", file).want(t, 0, "")
	command("run", file).want(t, 0, "once\n77\n")
}
