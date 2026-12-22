package juggler

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

type writer func([]byte) (int, error)

func (w writer) Write(p []byte) (int, error) { return w(p) }

// A browser that exits closes Done before the pending calls are failed, so a
// failed call's caller can tell the exit from an error of its own. The test
// holds the pending calls' lock: Done must not wait for them.
func TestDoneIsClosedBeforeAPendingCallFails(t *testing.T) {
	r, w := io.Pipe()
	sent := make(chan struct{}, 1)
	c := NewConnection(NewPipe(r, writer(func(p []byte) (int, error) {
		if len(p) == 1 { // the terminator: the request is whole
			sent <- struct{}{}
		}
		return len(p), nil
	}), nil))
	failed := make(chan error, 1)
	go func() {
		_, err := c.Call(context.Background(), "", "Test.method", nil)
		failed <- err
	}()
	<-sent
	c.pendingMu.Lock()
	w.Close()
	select {
	case <-c.Done():
	case <-time.After(2 * time.Second):
		t.Error("Done waited for the pending calls")
	}
	c.pendingMu.Unlock()
	if err := <-failed; err == nil {
		t.Error("the call succeeded")
	}
}

// A write that failed leaves a half-framed stream: the connection is over.
func TestAFailedWriteClosesTheConnection(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	c := NewConnection(NewPipe(r, writer(func([]byte) (int, error) { return 0, errors.New("broken pipe") }), nil))
	if _, err := c.Call(context.Background(), "", "Test.method", nil); err == nil {
		t.Fatal("the call succeeded")
	}
	select {
	case <-c.Done():
	default:
		t.Error("the connection is still open")
	}
}
