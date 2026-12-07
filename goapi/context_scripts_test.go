package camoufox

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

// answeringContext is a context on a scripted connection that answers every
// request, and the requests it sent.
func answeringContext(t *testing.T) (*BrowserContext, <-chan map[string]any) {
	t.Helper()
	in := make(chan []byte, 16)
	sent := make(chan map[string]any, 16)
	seen := make(chan map[string]any, 16)
	conn := juggler.NewConnection(juggler.NewPipe(&scriptedReader{in: in}, &capturingWriter{out: sent}, nil))
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case m := <-sent:
				seen <- m
				in <- []byte(fmt.Sprintf(`{"id":%d,"result":{}}`+"\x00", int64(m["id"].(float64))))
			case <-stop:
				return
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		conn.Close()
	})
	return &BrowserContext{b: &Browser{conn: conn, root: conn.RootSession()}, id: "c1"}, seen
}

func lastSent(t *testing.T, seen <-chan map[string]any) map[string]any {
	t.Helper()
	select {
	case m := <-seen:
		return m["params"].(map[string]any)
	case <-time.After(2 * time.Second):
		t.Fatal("nothing sent")
		return nil
	}
}

// Juggler's Browser.setInitScripts replaces the context's scripts
// (TargetRegistry.js setInitScripts), so a second AddInitScript that sent only
// itself dropped the first: a context identity's script, once a caller added one.
func TestAddInitScriptKeepsTheScriptsBeforeIt(t *testing.T) {
	c, seen := answeringContext(t)
	ctx := context.Background()
	for _, s := range []string{"first()", "second()"} {
		if err := c.AddInitScript(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	lastSent(t, seen)
	got := lastSent(t, seen)["scripts"]
	want := []any{map[string]any{"script": "first()"}, map[string]any{"script": "second()"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the second AddInitScript sent %v, want %v", got, want)
	}
}

// Playwright merges the context's locale into every header list it sends, so
// a caller's headers do not drop the identity's Accept-Language.
func TestExtraHTTPHeadersKeepTheContextLocale(t *testing.T) {
	c, seen := answeringContext(t)
	c.locale = "de-DE"
	if err := c.SetExtraHTTPHeaders(context.Background(), map[string]string{"accept-language": "en-US", "X-A": "1"}); err != nil {
		t.Fatal(err)
	}
	got := lastSent(t, seen)["headers"]
	want := []any{map[string]any{"name": "X-A", "value": "1"}, map[string]any{"name": "Accept-Language", "value": "de-DE"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sent headers %v, want %v", got, want)
	}
}
