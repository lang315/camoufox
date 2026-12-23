package camoufox

import (
	"fmt"
	"testing"
)

// A document's frames go with it. Juggler reports no detach for them when the
// page changes process or enters the bfcache: the driver drops them when the
// next document commits (docs/frames-and-processes.md, #788).
func TestACommittedDocumentDropsTheFramesOfTheLast(t *testing.T) {
	h := newAttachHarness(t)
	p := attachedPage(t, h)
	send := func(method, params string) {
		h.send(fmt.Sprintf(`{"method":%q,"sessionId":"s1","params":{%s}}`, method, params))
	}
	attached := func(id, parent string) {
		send("Page.frameAttached", fmt.Sprintf(`"frameId":%q,"parentFrameId":%q`, id, parent))
	}
	ids := func() map[string]bool {
		got := map[string]bool{}
		for _, f := range p.Frames() {
			got[f.ID()] = true
		}
		return got
	}
	attached("child", "f-s1")
	attached("grandchild", "child")
	attached("sibling", "f-s1")
	attached("nephew", "sibling")
	waitFor(t, func() bool { return len(ids()) == 5 }, "five frames")

	// A frame's own navigation drops what was in it and nothing else.
	send("Page.navigationCommitted", `"frameId":"sibling","navigationId":"n1","url":"https://b.test/","name":""`)
	attached("marker1", "sibling")
	waitFor(t, func() bool { return ids()["marker1"] }, "marker1")
	if got := ids(); got["nephew"] || !got["grandchild"] || !got["sibling"] || len(got) != 5 {
		t.Fatalf("after the sibling's navigation: frames %v", got)
	}

	// A frame taken out of the page takes what was in it along.
	send("Page.frameDetached", `"frameId":"child"`)
	attached("marker3", "sibling")
	waitFor(t, func() bool { return ids()["marker3"] }, "marker3")
	if got := ids(); got["child"] || got["grandchild"] || len(got) != 4 {
		t.Fatalf("after child was removed: frames %v", got)
	}

	send("Page.navigationCommitted", `"frameId":"f-s1","navigationId":"n2","url":"https://a.test/","name":""`)
	attached("marker2", "f-s1")
	waitFor(t, func() bool { return ids()["marker2"] }, "marker2")
	if got := ids(); len(got) != 2 || !got["f-s1"] {
		t.Fatalf("after the page's navigation: frames %v, want f-s1 and marker2", got)
	}
}
