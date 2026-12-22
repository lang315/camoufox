package mcp

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

// stuck is a stdout nobody reads: a write never returns.
type stuck struct{ release chan struct{} }

func (s stuck) Write([]byte) (int, error) {
	<-s.release
	return 0, io.ErrClosedPipe
}

func requests() string {
	var b strings.Builder
	b.WriteString(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}` + "\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&b, `{"jsonrpc":"2.0","id":%d,"method":"tools/list"}`+"\n", i)
	}
	fmt.Fprintf(&b, `{"jsonrpc":"2.0","id":41,"method":"tools/call","params":{"name":"cookies"}}`+"\n")
	return b.String()
}

// A client that stopped reading must not keep the server from stopping: the
// browser is closed after Serve returns.
func TestAStopEndsServeWhateverStdoutDoes(t *testing.T) {
	for _, stop := range []string{"stdin closed", "signal"} {
		t.Run(stop, func(t *testing.T) {
			out := stuck{make(chan struct{})}
			defer close(out.release)
			inR, inW := io.Pipe()
			defer inW.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- Serve(ctx, inR, out, &fake{}, Options{}) }()
			go func() {
				_, _ = io.WriteString(inW, requests())
				if stop == "signal" {
					cancel()
				} else {
					inW.Close()
				}
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("Serve did not return")
			}
		})
	}
}
