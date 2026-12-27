//go:build unix

package main

import (
	"os"
	"syscall"
	"unsafe"
)

func stdinIsTerminal() bool {
	var termios syscall.Termios
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		os.Stdin.Fd(),
		ioctlReadTermios,
		uintptr(unsafe.Pointer(&termios)),
	)
	return errno == 0
}
