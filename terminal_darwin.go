package main

import "syscall"

// getTerminalSettings is the request that reads a terminal's settings on macOS.
const getTerminalSettings = syscall.TIOCGETA
