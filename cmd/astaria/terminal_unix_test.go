//go:build linux || darwin

package main

import (
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func privateTerminal(t *testing.T, cmd *exec.Cmd, typed string) {
	master, e := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { master.Close() })
	ioctl := func(op uintptr, arg unsafe.Pointer) {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), op, uintptr(arg)); errno != 0 {
			t.Fatal(errno)
		}
	}
	slave, e := os.OpenFile(slavePath(ioctl), os.O_RDWR|syscall.O_NOCTTY, 0)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { slave.Close() })
	cmd.ExtraFiles = []*os.File{slave}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 3}
	// A real terminal reads back the line discipline's echo. On macOS
	// the session leader can block at exit until that output is drained.
	go io.Copy(io.Discard, master)
	cancel := cmd.Cancel
	cmd.Cancel = func() error {
		master.Close()
		return cancel()
	}
	if _, e = master.WriteString(strings.ReplaceAll(typed, "\r", "\n")); e != nil {
		t.Fatal(e)
	}
}
func typeKeys(*testing.T, string) {}
