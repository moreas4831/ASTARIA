//go:build linux || darwin

package main

import (
	"os"
	"syscall"
	"unsafe"
)

const controlTerminal = "/dev/tty"

func terminal(f *os.File) bool {
	var size [4]uint16
	_, _, err := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGWINSZ, uintptr(unsafe.Pointer(&size)))
	return err == 0
}
