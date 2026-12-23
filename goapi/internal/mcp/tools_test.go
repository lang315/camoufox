package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// use calls a tool and returns its text and whether it failed. A failing tool is
// a result with isError, never a protocol error.
func (c *client) use(name, args string) (string, bool) {
	c.t.Helper()
	r := c.call(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `}}`)
	if r.Error != nil {
		c.t.Fatalf("%s: protocol error %+v", name, r.Error)
	}
	first := r.Result["content"].([]any)[0].(map[string]any)
	text, _ := first["text"].(string)
	failed, _ := r.Result["isError"].(bool)
	return text, failed
}

func TestToolsReachTheBrowser(t *testing.T) {
	f := &fake{}
	c := legacy(t, f, Options{})
	for _, tc := range []struct{ name, args, call, text string }{
		{"navigate", `{"url":"https://example.test/a"}`, "navigate https://example.test/a", "https://example.test/a"},
		{"click", `{"ref":"e1"}`, "click e1", ""},
		{"type", `{"ref":"e2","text":"hi"}`, `type e2 "hi"`, ""},
		{"scroll", `{"dy":300}`, "scroll 0 300", ""},
		{"snapshot", `{}`, "snapshot", `"ref":"e1"`},
		{"evaluate", `{"expression":"1+1"}`, "evaluate 1+1", `{"n":1}`},
		{"tabs", `{}`, "tabs", `"id":"a"`},
		{"tabs", `{"action":"new","url":"http://x/"}`, "newtab http://x/", ""},
		{"tabs", `{"action":"new"}`, "newtab about:blank", ""},
		{"tabs", `{"action":"select","tab":"a"}`, "select a", ""},
		{"tabs", `{"action":"close","tab":"a"}`, "close a", ""},
		{"wait", `{"selector":"#x"}`, `wait "#x" visible 0s`, ""},
		{"wait", `{"selector":"#x","state":"hidden"}`, `wait "#x" hidden 0s`, ""},
		{"wait", `{"ms":20}`, `wait "" visible 20ms`, ""},
	} {
		before := len(f.seen())
		text, failed := c.use(tc.name, tc.args)
		if failed || !strings.Contains(text, tc.text) {
			t.Errorf("%s %s: failed=%v text=%q", tc.name, tc.args, failed, text)
		}
		if calls := f.seen(); len(calls) <= before || calls[before] != tc.call {
			t.Errorf("%s %s: browser calls %q, want %q", tc.name, tc.args, calls[before:], tc.call)
		}
	}
}

func TestScreenshotIsAnImage(t *testing.T) {
	c := legacy(t, &fake{}, Options{})
	r := c.call(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"screenshot"}}`)
	got := r.Result["content"].([]any)[0].(map[string]any)
	if got["type"] != "image" || got["mimeType"] != "image/png" || got["data"] != "cG5n" {
		t.Errorf("%v", got)
	}
}

// Refused calls never reach the browser.
func TestRefusedArguments(t *testing.T) {
	f := &fake{}
	c := legacy(t, f, Options{})
	for _, tc := range []struct{ name, args, say string }{
		{"navigate", `{}`, "url"},
		{"navigate", `{"url":"file:///etc/passwd"}`, "http"},
		{"navigate", `{"url":"javascript:alert(1)"}`, "http"},
		{"navigate", `{"url":"data:text/html,x"}`, "http"},
		{"navigate", `{"url":"about:config"}`, "http"},
		{"navigate", `{"url":"chrome://browser/content/browser.xhtml"}`, "http"},
		{"navigate", `{"url":"view-source:http://x/"}`, "http"},
		{"navigate", `{"url":"http:relative"}`, "http"},
		{"navigate", `{"url":"example.test"}`, "http"},
		{"tabs", `{"action":"new","url":"file:///etc/passwd"}`, "http"},
		{"tabs", `{"action":"reload"}`, "action"},
		{"tabs", `{"action":"close"}`, "tab"},
		{"click", `{}`, "ref"},
		{"click", `{"ref":1}`, "ref"},
		{"click", `{"ref":"e1","button":"right"}`, "button"},
		{"type", `{"ref":"e1"}`, "text"},
		{"scroll", `{}`, "dx"},
		{"evaluate", `{}`, "expression"},
		{"evaluate", `{"expression":"mw:window.secret"}`, "isolated"},
		{"wait", `{}`, "selector"},
		{"wait", `{"selector":"a","ms":5}`, "selector"},
		{"wait", `{"selector":"a","state":"gone"}`, "state"},
		{"wait", `{"ms":-1}`, "ms"},
		{"wait", `{"ms":3600000}`, "ms"},
	} {
		text, failed := c.use(tc.name, tc.args)
		if !failed || !strings.Contains(text, tc.say) {
			t.Errorf("%s %s: failed=%v text=%q", tc.name, tc.args, failed, text)
		}
	}
	if calls := f.seen(); len(calls) != 0 {
		t.Errorf("the browser was called: %q", calls)
	}
}

func TestSchemesAccepted(t *testing.T) {
	c := legacy(t, &fake{}, Options{})
	for _, url := range []string{"http://x", "HTTPS://x/y?z#f", "about:blank"} {
		if text, failed := c.use("navigate", `{"url":"`+url+`"}`); failed {
			t.Errorf("%s: %s", url, text)
		}
	}
}

func TestCookieValuesNeedTheFlag(t *testing.T) {
	cookies := []Cookie{{Name: "sid", Value: "s3cret", Domain: "x.test", Path: "/", HTTPOnly: true}}
	text, _ := legacy(t, &fake{cookies: cookies}, Options{}).use("cookies", `{}`)
	if strings.Contains(text, "s3cret") || !strings.Contains(text, `"name":"sid"`) || !strings.Contains(text, `"domain":"x.test"`) || !strings.Contains(text, `"httpOnly":true`) {
		t.Errorf("without the flag: %s", text)
	}
	text, _ = legacy(t, &fake{cookies: cookies}, Options{CookieValues: true}).use("cookies", `{}`)
	if !strings.Contains(text, "s3cret") {
		t.Errorf("with the flag: %s", text)
	}
}

func TestEvaluateResultIsBounded(t *testing.T) {
	text, failed := legacy(t, &fake{}, Options{}).use("evaluate", `{"expression":"big"}`)
	if failed || len(text) > maxResult+100 || !strings.Contains(text, "truncated") {
		t.Errorf("failed=%v len=%d", failed, len(text))
	}
}

func TestABrowserErrorIsAToolError(t *testing.T) {
	f := &fake{hook: func(context.Context, string) error { return errors.New("the browser exited") }}
	text, failed := legacy(t, f, Options{}).use("snapshot", `{}`)
	if !failed || !strings.Contains(text, "the browser exited") {
		t.Errorf("failed=%v %q", failed, text)
	}
}

func TestACallHasADeadline(t *testing.T) {
	f := &fake{hook: func(ctx context.Context, _ string) error { <-ctx.Done(); return ctx.Err() }}
	text, failed := legacy(t, f, Options{CallTimeout: 50 * time.Millisecond}).use("click", `{"ref":"e1"}`)
	if !failed || !strings.Contains(text, "timed out") {
		t.Errorf("failed=%v %q", failed, text)
	}
}

func call(id, ref string) string {
	return `{"jsonrpc":"2.0","id":` + id + `,"method":"tools/call","params":{"name":"click","arguments":{"ref":"` + ref + `"}}}`
}

// gated is a fake whose calls report when they start and wait to be released.
func gated() (f *fake, started chan string, release chan struct{}) {
	started, release = make(chan string, 10), make(chan struct{}, 10)
	f = &fake{hook: func(ctx context.Context, c string) error {
		started <- c
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	return f, started, release
}

// Tool calls run one at a time, in the order they came; ping does not wait.
func TestCallsRunOneAtATime(t *testing.T) {
	f, started, release := gated()
	c := legacy(t, f, Options{})
	c.send(call("1", "e1"))
	c.send(call("2", "e2"))
	c.send(call("3", "e3"))
	<-started
	if r := c.call(`{"jsonrpc":"2.0","id":9,"method":"ping"}`); string(r.ID) != "9" {
		t.Fatalf("ping waited behind a tool: %+v", r)
	}
	if calls := f.seen(); len(calls) != 1 {
		t.Fatalf("calls overlap: %q", calls)
	}
	for _, id := range []string{"1", "2", "3"} {
		release <- struct{}{}
		if r := c.recv(); string(r.ID) != id {
			t.Fatalf("reply %s, want %s", r.ID, id)
		}
	}
	if calls := f.seen(); !slices.Equal(calls, []string{"click e1", "click e2", "click e3"}) {
		t.Errorf("order %q", calls)
	}
}

// A cancelled call gets no reply, and one cancelled while queued never runs.
func TestCancellation(t *testing.T) {
	f, started, release := gated()
	c := legacy(t, f, Options{})
	c.send(call("1", "e1"))
	c.send(call("2", "e2"))
	<-started
	c.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":2}}`)
	c.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)
	c.send(call("3", "e3"))
	<-started
	release <- struct{}{}
	if r := c.recv(); string(r.ID) != "3" {
		t.Fatalf("reply %s, want 3", r.ID)
	}
	if calls := f.seen(); !slices.Equal(calls, []string{"click e1", "click e3"}) {
		t.Errorf("calls %q", calls)
	}
}

// Closing stdin stops the call in flight, so the server exits promptly.
func TestStdinCloseStopsACall(t *testing.T) {
	f, started, _ := gated()
	c := legacy(t, f, Options{})
	c.send(call("1", "e1"))
	<-started
	c.close()
}

// So does a signal, while stdin stays open.
func TestContextStopsServe(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	r, w := io.Pipe()
	defer w.Close()
	done := make(chan error)
	go func() { done <- Serve(ctx, r, &strings.Builder{}, &fake{}, Options{}) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return")
	}
}

func TestSnapshotIsBounded(t *testing.T) {
	long := strings.Repeat("é", 30_000)
	many := make([]Element, MaxElements+1)
	for i := range many {
		many[i] = Element{Ref: "e", Role: "link", Name: long[:1000], Value: long[:1000]}
	}
	f := &fake{snapshot: &Snapshot{Text: long, Elements: many}}
	text, _ := legacy(t, f, Options{}).use("snapshot", `{}`)
	var got Snapshot
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("not one JSON document (%d bytes): %v", len(text), err)
	}
	if !got.Truncated || len(got.Elements) != MaxElements || utf8.RuneCountInString(got.Text) != maxText ||
		utf8.RuneCountInString(got.Elements[0].Name) != MaxName || utf8.RuneCountInString(got.Elements[0].Value) != MaxName {
		t.Errorf("truncated=%v elements=%d text=%d name=%d", got.Truncated, len(got.Elements), utf8.RuneCountInString(got.Text), utf8.RuneCountInString(got.Elements[0].Name))
	}
}

// Every tool that reads or moves a page can name its tab; without one it takes
// the current tab.
func TestToolsTakeATab(t *testing.T) {
	f := &fake{}
	c := legacy(t, f, Options{})
	for _, tc := range []struct{ name, args, call, text string }{
		{"navigate", `{"url":"http://x/","tab":"b"}`, "navigate http://x/ in b", `"tab":"b"`},
		{"snapshot", `{"tab":"b"}`, "snapshot in b", `"tab":"b"`},
		{"scroll", `{"dy":1,"tab":"b"}`, "scroll 0 1 in b", ""},
		{"screenshot", `{"tab":"b"}`, "screenshot in b", ""},
		{"evaluate", `{"expression":"1","tab":"b"}`, "evaluate 1 in b", ""},
		{"wait", `{"ms":1,"tab":"b"}`, `wait "" visible 1ms in b`, ""},
	} {
		before := len(f.seen())
		text, failed := c.use(tc.name, tc.args)
		if failed || !strings.Contains(text, tc.text) {
			t.Errorf("%s %s: failed=%v text=%q", tc.name, tc.args, failed, text)
		}
		if calls := f.seen(); len(calls) <= before || calls[before] != tc.call {
			t.Errorf("%s %s: browser calls %q, want %q", tc.name, tc.args, calls[before:], tc.call)
		}
	}
}
