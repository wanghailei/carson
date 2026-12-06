package main

import (
	"bytes"
	"os"
	"syscall"
	"unsafe"
)

// openPseudoTerminal opens a new pseudo-terminal on macOS: its controlling side, and the side a program is given, which it unlocks. Each
// pointer is turned into an address inside the system call itself, as Go requires for memory the call writes.
func openPseudoTerminal() (*os.File, *os.File, error) {
	controller, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	var name [128]byte
	fd := controller.Fd()
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCPTYGRANT, 0); errno != 0 {
		controller.Close()
		return nil, nil, errno
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCPTYUNLK, 0); errno != 0 {
		controller.Close()
		return nil, nil, errno
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name))); errno != 0 {
		controller.Close()
		return nil, nil, errno
	}
	terminal, err := os.OpenFile(string(name[:bytes.IndexByte(name[:], 0)]), os.O_RDWR, 0)
	if err != nil {
		controller.Close()
		return nil, nil, err
	}
	return controller, terminal, nil
}
