package main

import (
	"os"
	"syscall"
)

const controlTerminal = "CONIN$"

func terminal(f *os.File) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}
