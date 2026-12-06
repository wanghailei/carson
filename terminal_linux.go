package main

import "syscall"

// getTerminalSettings is the request that reads a terminal's settings on Linux.
const getTerminalSettings = syscall.TCGETS
