package main

import (
	"bytes"
	"syscall"
	"unsafe"
)

func slavePath(ioctl func(uintptr, unsafe.Pointer)) string {
	var name [128]byte
	ioctl(syscall.TIOCPTYGRANT, nil)
	ioctl(syscall.TIOCPTYUNLK, nil)
	ioctl(syscall.TIOCPTYGNAME, unsafe.Pointer(&name[0]))
	return string(bytes.TrimRight(name[:], "\x00"))
}
