package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// openPseudoTerminal opens a new pseudo-terminal on Linux: its controlling side, and the side a program is given, which it unlocks. Each
// pointer is turned into an address inside the system call itself, as Go requires for memory the call reads or writes.
func openPseudoTerminal() (*os.File, *os.File, error) {
	controller, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	var unlocked int32
	var number uint32
	fd := controller.Fd()
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCSPTLCK, uintptr(unsafe.Pointer(&unlocked))); errno != 0 {
		controller.Close()
		return nil, nil, errno
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TIOCGPTN, uintptr(unsafe.Pointer(&number))); errno != 0 {
		controller.Close()
		return nil, nil, errno
	}
	terminal, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR, 0)
	if err != nil {
		controller.Close()
		return nil, nil, err
	}
	return controller, terminal, nil
}
