//go:build unix

package main

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
)

const serveEnv = "CAMOUFOX_TEST_SERVE_MCP"

// TestServeMCPProcess is `camoufox mcp` in a process of its own, for a signal.
func TestServeMCPProcess(t *testing.T) {
	if os.Getenv(serveEnv) == "" {
		return
	}
	os.Exit(run([]string{"mcp"}, os.Stdin, os.Stdout, os.Stderr))
}

// Each of these ends the server as stdin closing does, with its cleanup run:
// SIGHUP is what closing a terminal sends.
func TestMCPStopsOnASignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestServeMCPProcess$")
		cmd.Env = append(os.Environ(), serveEnv+"=1")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(in, initLine); err != nil {
			t.Fatal(err)
		}
		// Answered, so the server is listening for signals.
		if _, err := bufio.NewReader(out).ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Process.Signal(sig); err != nil {
			t.Fatal(err)
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("%v: %v", sig, err)
		}
		in.Close()
	}
}
