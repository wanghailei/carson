package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// openPseudoTerminal opens a new pseudo-terminal on Linux: its controlling side, and the side a program is given, which it unlocks.
func openPseudoTerminal() (*os.File, *os.File, error) {
	controller, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	var unlocked int32
	var number uint32
	for _, request := range []struct {
		code     uintptr
		argument uintptr
	}{{syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlocked))}, {syscall.TIOCGPTN, uintptr(unsafe.Pointer(&number))}} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, controller.Fd(), request.code, request.argument); errno != 0 {
			controller.Close()
			return nil, nil, errno
		}
	}
	terminal, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR, 0)
	if err != nil {
		controller.Close()
		return nil, nil, err
	}
	return controller, terminal, nil
}
