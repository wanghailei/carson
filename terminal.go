package main

import (
	"os"
	"syscall"
	"unsafe"
)

// isTerminal is whether file is a terminal: whether it answers the request for a terminal's settings. A pipe, a file or /dev/null does
// not, though /dev/null is a character device as a terminal is, so its mode alone cannot tell them apart. Asked of the system directly,
// as carson takes on no dependency for one call.
func isTerminal(file *os.File) bool {
	var settings syscall.Termios
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, file.Fd(), getTerminalSettings, uintptr(unsafe.Pointer(&settings)))
	return errno == 0
}

// atTerminal is whether carson runs at a terminal a person types in: its input and its output both a terminal.
func atTerminal(input, output *os.File) bool {
	return isTerminal(input) && isTerminal(output)
}
