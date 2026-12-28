package main

import (
	"os"
	"os/exec"
	"syscall"
	"testing"
	"unsafe"
)

func privateTerminal(t *testing.T, cmd *exec.Cmd, _ string) {
	const createNewConsole = 0x10
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewConsole, HideWindow: true}
}

func typeKeys(t *testing.T, typed string) {
	kernel := syscall.NewLazyDLL("kernel32.dll")
	// Only ever queue answers on a console owned exclusively by this child.
	var pid uint32
	n, _, err := kernel.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&pid)), 1)
	if n != 1 || pid != uint32(os.Getpid()) {
		t.Fatalf("expected private console: %d %v", n, err)
	}
	in, e := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer in.Close()
	type keyEvent struct {
		event, pad              uint16
		down                    uint32
		repeat, key, scan, char uint16
		state                   uint32
	}
	var events []keyEvent
	for _, r := range typed {
		var key uint16
		if r == '\r' {
			key = '\r'
		}
		events = append(events, keyEvent{event: 1, down: 1, repeat: 1, key: key, char: uint16(r)})
	}
	var count uint32
	ok, _, err := kernel.NewProc("WriteConsoleInputW").Call(in.Fd(), uintptr(unsafe.Pointer(&events[0])), uintptr(len(events)), uintptr(unsafe.Pointer(&count)))
	if ok == 0 || int(count) != len(events) {
		t.Fatalf("console input: %d %v", count, err)
	}
}
