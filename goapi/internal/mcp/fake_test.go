package mcp

import (
	"context"
	"fmt"
	"sync"
)

// fake records the calls a tool makes, and lets a test stand in for any of them.
type fake struct {
	mu       sync.Mutex
	calls    []string
	cookies  []Cookie
	snapshot *Snapshot
	// hook runs inside every call; its error is the call's.
	hook func(ctx context.Context, call string) error
}

func (f *fake) record(ctx context.Context, format string, args ...any) error {
	call := fmt.Sprintf(format, args...)
	f.mu.Lock()
	f.calls = append(f.calls, call)
	hook := f.hook
	f.mu.Unlock()
	if hook != nil {
		return hook(ctx, call)
	}
	return nil
}

func (f *fake) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fake) Start(context.Context) error { return nil }

func (f *fake) Navigate(ctx context.Context, url string) (PageInfo, error) {
	return PageInfo{URL: url, Title: "T"}, f.record(ctx, "navigate %s", url)
}

func (f *fake) Snapshot(ctx context.Context) (Snapshot, error) {
	if f.snapshot != nil {
		return *f.snapshot, nil
	}
	return Snapshot{URL: "http://x/", Elements: []Element{{Ref: "e1", Role: "button", Name: "Go"}}}, f.record(ctx, "snapshot")
}

func (f *fake) Click(ctx context.Context, ref string) error { return f.record(ctx, "click %s", ref) }

func (f *fake) Type(ctx context.Context, ref, text string) error {
	return f.record(ctx, "type %s %q", ref, text)
}

func (f *fake) Scroll(ctx context.Context, dx, dy float64) error {
	return f.record(ctx, "scroll %g %g", dx, dy)
}

func (f *fake) Screenshot(ctx context.Context) ([]byte, error) {
	return []byte("png"), f.record(ctx, "screenshot")
}

func (f *fake) Evaluate(ctx context.Context, expression string) (any, error) {
	if expression == "big" {
		return string(make([]byte, 1<<20)), f.record(ctx, "evaluate")
	}
	return map[string]any{"n": 1}, f.record(ctx, "evaluate %s", expression)
}

func (f *fake) Tabs(ctx context.Context) ([]Tab, error) {
	return []Tab{{ID: "a", URL: "about:blank", Active: true}}, f.record(ctx, "tabs")
}

func (f *fake) NewTab(ctx context.Context, url string) error {
	return f.record(ctx, "newtab %s", url)
}

func (f *fake) SelectTab(ctx context.Context, id string) error {
	return f.record(ctx, "select %s", id)
}

func (f *fake) CloseTab(ctx context.Context, id string) error { return f.record(ctx, "close %s", id) }

func (f *fake) Cookies(ctx context.Context) ([]Cookie, error) {
	return append([]Cookie(nil), f.cookies...), f.record(ctx, "cookies")
}

func (f *fake) Wait(ctx context.Context, w Wait) error {
	return f.record(ctx, "wait %q %s %s", w.Selector, w.State, w.Duration)
}
