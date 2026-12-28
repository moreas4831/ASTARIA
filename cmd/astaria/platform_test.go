package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"astaria/internal/pack"
)

// CI can supply the exact runner being distributed. A prebuilt test binary
// can then exercise a clean machine with no Go installation.
func nativeRunner(t *testing.T) string {
	t.Helper()
	host := os.Getenv("ASTARIA_TEST_RUNNER")
	if host == "" {
		host = filepath.Join(t.TempDir(), pack.Output("astaria.astr", true))
		if b, e := exec.Command("go", "build", "-trimpath", "-o", host, ".").CombinedOutput(); e != nil {
			t.Fatalf("building host: %v: %s", e, b)
		}
	}
	if !filepath.IsAbs(host) {
		t.Fatal("ASTARIA_TEST_RUNNER must be absolute")
	}
	if b, e := exec.Command(host, "--version").CombinedOutput(); e != nil || string(b) != "astaria "+version+"\n" {
		t.Fatalf("runner version: %v %s", e, b)
	}
	return host
}

func runNative(t *testing.T, dir, input, exe string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, exe, args...)
	c.Dir = dir
	c.Env = []string{"PATH=" + filepath.Join(dir, "empty"), "NO_COLOR=1"}
	c.Stdin = strings.NewReader(input)
	var out, diag bytes.Buffer
	c.Stdout, c.Stderr = &out, &diag
	if e := c.Run(); e != nil && (ctx.Err() != nil || c.ProcessState == nil || !c.ProcessState.Exited()) {
		t.Fatalf("%s %v: %v %v\n%s", exe, args, e, ctx.Err(), diag.String())
	}
	return result{c.ProcessState.ExitCode(), out.String(), diag.String()}
}

func TestPlatform(t *testing.T) {
	if testing.Short() {
		t.Skip("requires native binaries")
	}
	host := nativeRunner(t)
	t.Logf("host %s/%s", runtime.GOOS, runtime.GOARCH)
	// Two independent directories ensure that source paths are relative to
	// the importing document and data paths to the launch directory.
	const dep = "Task: Greeting\r\n    Return \"안녕\".\r\n"
	const prefix = "# References\r\n- [reply](자료 폴더/답변.astr)\r\n- files\r\n# Instructions\r\n"
	for _, tc := range []struct {
		name, body, input string
		code              int
		out, diag         string
	}{
		{"unicode", `Print $reply.Greeting()$, " ", $readLine()$, " ", $files.readText("자료/입력 값.txt")$.
Print "경고" to stderr.`, "사용자\r\n", 0, "안녕 사용자 한글\n", "경고\n"},
		{"fault", `Print "before".
Try:
    Print $1 / 0$.
Finally:
    Print "after".`, "", 1, "before\nafter\n", "DivisionByZeroError"},
		{"injection", `Print $readLine()$.
Print 9.`, strings.ReplaceAll(payload, "\n", "\r\n") + "\r\n", 0, "7\n", ""},
		{"exit", `Print "done".
Exit the program with exit code 17.`, "", 17, "done\n", ""},
		{"permission", `Perform $files.writeText("locked.txt","new","overwrite")$.`, "", 1, "", "PermissionError"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, "실행 폴더")
			src := filepath.Join(root, "소스 폴더")
			for _, d := range []string{filepath.Join(dir, "자료"), filepath.Join(src, "자료 폴더")} {
				if err := os.MkdirAll(d, 0755); err != nil {
					t.Fatal(err)
				}
			}
			data := writeFile(t, filepath.Join(dir, "자료", "입력 값.txt"), "한글")
			if tc.name == "permission" {
				locked := writeFile(t, filepath.Join(dir, "locked.txt"), "old")
				if e := os.Chmod(locked, 0444); e != nil {
					t.Fatal(e)
				}
				t.Cleanup(func() { os.Chmod(locked, 0600) })
				if f, e := os.OpenFile(locked, os.O_WRONLY, 0); e == nil {
					f.Close()
					t.Skip("host account can override file permissions")
				}
			}
			main := writeFile(t, filepath.Join(src, "main.astr"), prefix+strings.ReplaceAll(tc.body, "\n", "\r\n"))
			module := writeFile(t, filepath.Join(src, "자료 폴더", "답변.astr"), dep)
			slbc := filepath.Join(dir, "결과 파일.slbc")
			app := filepath.Join(dir, pack.Output("결과 파일.astr", true))
			for _, path := range []string{slbc, app} {
				args := []string{"build", main, "-o", path}
				if path == app {
					args = append(args, "--standalone")
				}
				runNative(t, dir, "", host, args...).want(t, 0, "")
			}
			type invocation struct {
				exe  string
				args []string
			}
			modes := []invocation{{host, []string{"run", main}}, {host, []string{"run", slbc}}, {app, nil}}
			var baseline []result
			for mode, m := range modes {
				if mode == 1 {
					for _, path := range []string{main, module} {
						if e := os.Remove(path); e != nil {
							t.Fatal(e)
						}
					}
				}
				run := func(extra ...string) result { return runNative(t, dir, tc.input, m.exe, append(m.args, extra...)...) }
				for j, flags := range [][]string{nil, {"--full-trace"}} {
					r := run(flags...)
					if r.code != tc.code || r.out != tc.out || !strings.Contains(r.diag, tc.diag) || strings.ContainsAny(r.out+r.diag, "\r\x1b") {
						t.Fatalf("mode %d %v: %#v", mode, flags, r)
					}
					if mode == 0 {
						baseline = append(baseline, r)
					} else if r != baseline[j] {
						t.Fatalf("mode %d %v: %#v; source %#v", mode, flags, r, baseline[j])
					}
				}
				if tc.name == "permission" {
					if readFile(t, filepath.Join(dir, "locked.txt")) != "old" {
						t.Fatal("overwrote protected data")
					}
				}
			}
			if tc.name == "unicode" {
				// Keep only the standalone executable and runtime data.
				if e := os.Remove(slbc); e != nil {
					t.Fatal(e)
				}
				writeFile(t, data, "다른 값")
				runNative(t, dir, "새 입력\n", app).want(t, 0, "안녕 새 입력 다른 값\n", "경고\n")
			}
		})
	}
}

func TestStandaloneRejectBeforeInit(t *testing.T) {
	if testing.Short() {
		t.Skip("requires native binary")
	}
	dir := t.TempDir()
	file, err := filepath.Abs("testdata/slbc060/v1.astr")
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, pack.Output("test.astr", true))
	runNative(t, dir, "", nativeRunner(t), "build", file, "--standalone", "-o", app).want(t, 0, "")
	// Change only the checksum in the embedded SLBC.
	image := []byte(readFile(t, app))
	image[len(image)-25] ^= 1
	broken := filepath.Join(dir, pack.Output("broken.astr", true))
	if err := os.WriteFile(broken, image, 0755); err != nil {
		t.Fatal(err)
	}
	runNative(t, dir, "", broken).want(t, 2, "", "Invalid executable", "checksum")
	if _, err := os.Stat(filepath.Join(dir, "marker.txt")); !os.IsNotExist(err) {
		t.Fatal("ran initializer from broken executable")
	}
}
