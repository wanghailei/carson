package main

import (
	"bytes"
	"os"
	"syscall"
	"unsafe"
)

// openPseudoTerminal opens a new pseudo-terminal on macOS: its controlling side, and the side a program is given, which it unlocks.
func openPseudoTerminal() (*os.File, *os.File, error) {
	controller, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	var name [128]byte
	for _, request := range []struct {
		code     uintptr
		argument uintptr
	}{{syscall.TIOCPTYGRANT, 0}, {syscall.TIOCPTYUNLK, 0}, {syscall.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name))}} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, controller.Fd(), request.code, request.argument); errno != 0 {
			controller.Close()
			return nil, nil, errno
		}
	}
	terminal, err := os.OpenFile(string(name[:bytes.IndexByte(name[:], 0)]), os.O_RDWR, 0)
	if err != nil {
		controller.Close()
		return nil, nil, err
	}
	return controller, terminal, nil
}
