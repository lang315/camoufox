package camoufox

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// A navigation between two polls destroys the context the next one asks in.
// WaitFor goes on in the new document, as Playwright's waitForSelector does.
func TestWaitForSurvivesANavigation(t *testing.T) {
	h := newAttachHarness(t)
	p := attachedPage(t, h)
	done := make(chan error, 1)
	go func() {
		el, err := p.WaitFor(context.Background(), "#late", WaitForOptions{Timeout: 5 * time.Second})
		if err == nil && el == nil {
			err = fmt.Errorf("no element")
		}
		done <- err
	}()
	id := h.awaitRequest(t, "Runtime.callFunction")
	h.send(fmt.Sprintf(`{"id":%d,"sessionId":"s1","error":{"message":"Failed to find execution context with id = x-s1"}}`, int(id)))
	id = h.awaitRequest(t, "Runtime.callFunction")
	h.send(fmt.Sprintf(`{"id":%d,"sessionId":"s1","result":{"result":{"objectId":"o1"}}}`, int(id)))
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("WaitFor did not return")
	}
}
