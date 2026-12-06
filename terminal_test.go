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
	reader, writer := pipe(t)
	if isTerminal(reader) || isTerminal(writer) {
		t.Error("a pipe was taken for a terminal")
	}
	if !isTerminal(pseudoTerminal(t)) {
		t.Error("a pseudo-terminal was not taken for a terminal")
	}
}

// carson is at a person's terminal only when its input and its output are both a terminal: an agent's harness reads its output from a
// pipe, and may give it any input (found by the audit of the terminal check, 2026-12-06: no test held ThisMachine to both).
func TestAtTerminalNeedsInputAndOutputBothATerminal(t *testing.T) {
	terminal := pseudoTerminal(t)
	reader, writer := pipe(t)
	for _, c := range []struct {
		input, output *os.File
		want          bool
	}{{terminal, terminal, true}, {terminal, writer, false}, {reader, terminal, false}, {reader, writer, false}} {
		if got := atTerminal(c.input, c.output); got != c.want {
			t.Errorf("atTerminal(%s, %s) = %v, wanted %v", c.input.Name(), c.output.Name(), got, c.want)
		}
	}
}

func pipe(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reader.Close(); writer.Close() })
	return reader, writer
}

// pseudoTerminal is the side of a new pseudo-terminal a program is given, as a terminal window gives it to the shell a person types in.
// carson runs on macOS and Linux, which both have them, so failing to open one fails the test.
func pseudoTerminal(t *testing.T) *os.File {
	t.Helper()
	controller, terminal, err := openPseudoTerminal()
	if err != nil {
		t.Fatalf("no pseudo-terminal could be opened (%v)", err)
	}
	t.Cleanup(func() { terminal.Close(); controller.Close() })
	return terminal
}
