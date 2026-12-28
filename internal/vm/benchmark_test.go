package vm_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"astaria/internal/compiler"
	"astaria/internal/vm"
)

// Use real ASTARIA workloads. Generate fixtures and compile once, and check
// every output byte outside the timer. The VM starts fresh each iteration.
func BenchmarkWorkloads(b *testing.B) {
	sizes := map[string][]int{"merge": {128, 512, 2048}, "words": {1024, 4096, 8192}, "file": {64 << 10, 1 << 20, 8 << 20}}
	for _, name := range []string{"merge", "words", "file"} {
		for _, n := range sizes[name] {
			b.Run(fmt.Sprintf("%s/%d", name, n), func(b *testing.B) {
				examples, err := filepath.Abs("../../cmd/astaria/testdata/programs")
				if err != nil {
					b.Fatal(err)
				}
				b.Chdir(b.TempDir())
				write := func(file, text string) {
					if err := os.WriteFile(file, []byte(text), 0600); err != nil {
						b.Fatal(err)
					}
				}
				read := func(path string) string {
					data, err := os.ReadFile(filepath.Join(examples, path))
					if err != nil {
						b.Fatal(err)
					}
					return string(data)
				}
				var src string
				var want strings.Builder
				switch name {
				case "merge":
					for _, f := range []string{"Merge.astr", "MergeSort.astr"} {
						write(f, read("merge-sort/"+f))
					}
					items := make([]int, n)
					literals := make([]string, n)
					for i := range items {
						items[i] = (i*73+41)%(n/2) - n/4
						literals[i] = strconv.Itoa(items[i])
					}
					src = strings.Replace(read("merge-sort/main.astr"), "[8, 3, 5, 1, 9]", "["+strings.Join(literals, ", ")+"]", 1)
					slices.Sort(items)
					for _, v := range items {
						fmt.Fprintln(&want, v)
					}
				case "words":
					var data strings.Builder
					for i := 0; i < n/8; i++ {
						// Use a fixed-width suffix so word69 cannot stop the file read.
						fmt.Fprintf(&data, "word%04d ", i)
						fmt.Fprintf(&want, "word%04d: 8\n", i)
					}
					write("input.txt", strings.Repeat(data.String(), 8))
					src = read("words/main.astr")
				case "file":
					write("input.txt", strings.Repeat("가abcde", n/8))
					src = "# References\n- files\n# Instructions\nPrint $length(files.readText(\"input.txt\"))$."
					fmt.Fprintln(&want, n/8*6)
					b.SetBytes(int64(n))
				}
				write("main.astr", src)
				p, err := compiler.Compile("main.astr", nil)
				if err != nil {
					b.Fatal(err)
				}
				expected := want.String()
				var out, diag bytes.Buffer
				opts := vm.Options{Out: &out, Err: &diag}
				b.ReportAllocs()
				b.ResetTimer()
				for range b.N {
					code, fault := vm.Run(p, opts)
					b.StopTimer()
					if code != 0 || fault != nil || diag.Len() != 0 || out.String() != expected {
						b.Fatalf("exit %d, error %v, stderr %s, output length %d, want %d", code, fault, &diag, out.Len(), len(expected))
					}
					out.Reset()
					b.StartTimer()
				}
			})
		}
	}
}
