package main

import (
	"os"
	"testing"
)

// A person is known by the terminal they type in, so the check must tell a terminal from what an agent's commands are given instead:
// /dev/null, which is a character device as a terminal is, and a pipe.
func TestIsTerminalTellsATerminalFromNullAndAPipe(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	if isTerminal(null) {
		t.Error("/dev/null was taken for a terminal")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	if isTerminal(reader) || isTerminal(writer) {
		t.Error("a pipe was taken for a terminal")
	}
	// The side of a pseudo-terminal a program is given, as a terminal window gives it to the shell a person types in.
	controller, terminal, err := openPseudoTerminal()
	if err != nil {
		t.Skipf("no pseudo-terminal can be opened here (%v)", err)
	}
	defer controller.Close()
	defer terminal.Close()
	if !isTerminal(terminal) {
		t.Error("a pseudo-terminal was not taken for a terminal")
	}
}
