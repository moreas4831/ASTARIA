package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

func slavePath(ioctl func(uintptr, unsafe.Pointer)) string {
	var n uint32
	ioctl(syscall.TIOCSPTLCK, unsafe.Pointer(&n))
	ioctl(syscall.TIOCGPTN, unsafe.Pointer(&n))
	return fmt.Sprintf("/dev/pts/%d", n)
}
