package camoufox

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// A page chooses how many elements match; QuerySelectorFirst fetches no more
// than it was asked for and releases the list it fetched them from.
func TestQuerySelectorFirstFetchesNoMoreThanAsked(t *testing.T) {
	h := newAttachHarness(t)
	p := attachedPage(t, h)
	type answer struct {
		found []*ElementHandle
		more  bool
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		found, more, err := p.QuerySelectorFirst(context.Background(), "a", 2)
		done <- answer{found, more, err}
	}()
	reply := func(method, result string) {
		id := h.awaitRequest(t, method)
		h.send(fmt.Sprintf(`{"id":%d,"sessionId":"s1","result":%s}`, int(id), result))
	}
	reply("Runtime.callFunction", `{"result":{"objectId":"list"}}`)
	reply("Runtime.callFunction", `{"result":{"value":100000}}`)
	reply("Runtime.callFunction", `{"result":{"objectId":"a0"}}`)
	reply("Runtime.callFunction", `{"result":{"objectId":"a1"}}`)
	reply("Runtime.disposeObject", `{}`)
	select {
	case got := <-done:
		if got.err != nil || len(got.found) != 2 || !got.more {
			t.Fatalf("found %d, more %v, err %v", len(got.found), got.more, got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("QuerySelectorFirst did not return")
	}
}
