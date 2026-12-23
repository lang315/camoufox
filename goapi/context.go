package camoufox

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

// BrowserContext is a partitioned environment (cookies, storage)
// inside a Browser. Mirrors browserContext in Playwright/Juggler.
type BrowserContext struct {
	b  *Browser
	id string // browserContextId, empty for default context

	pagesMu    sync.Mutex
	pages      []*Page
	onPage     map[uint64]func(*Page)
	onPageNext uint64

	bindMu sync.Mutex
	bound  map[string]struct{} // names passed to ExposeBinding; Juggler cannot unbind them

	dlMu         sync.Mutex
	downloadsDir string // from SetDownloadOptions; the browser saves downloads here as <uuid>

	// Juggler replaces a context's init scripts and extra headers on every
	// call, so the context keeps them and sends the whole list each time.
	initMu      sync.Mutex
	initScripts []juggler.InitScript
	locale      string // the identity's locale, sent as Accept-Language with every header list
}

// NewContext creates a fresh browser context. The context is removed
// when the parent Browser is closed (removeOnDetach=true).
//
// Without options the context presents the launch's identity. With any
// ContextOption it gets its own, as Python's NewContext: an identity drawn
// for it (WithContextOS(""), any OS) or taken from a preset, with its own
// proxy, WebRTC IP and geolocation. A browser launched without the canvas
// placeholder renders its canvas as the host, so its contexts claim the host's
// OS and GPU, and asking for another fails.
func (b *Browser) NewContext(ctx context.Context, opts ...ContextOption) (*BrowserContext, error) {
	if len(opts) == 0 {
		return b.newContext(ctx)
	}
	return b.newIdentityContext(ctx, opts)
}

func (b *Browser) newContext(ctx context.Context) (*BrowserContext, error) {
	var res juggler.CreateBrowserContextResult
	params := juggler.CreateBrowserContextParams{RemoveOnDetach: true}
	done := timed("Browser.createBrowserContext", b)
	err := b.root.Call(ctx, "Browser.createBrowserContext", params, &res)
	done(err)
	if err != nil {
		return nil, fmt.Errorf("camoufox: createBrowserContext: %w", err)
	}
	bc := &BrowserContext{b: b, id: res.BrowserContextID}
	b.mu.Lock()
	b.contexts[res.BrowserContextID] = bc
	b.mu.Unlock()
	return bc, nil
}

// DefaultContext returns the implicit context attached at startup
// (no browserContextId — applies to default profile). It holds no page until
// NewPage or the browser opens one: Launch starts the browser without a startup window.
func (b *Browser) DefaultContext() *BrowserContext {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.defaultCtx == nil {
		b.defaultCtx = &BrowserContext{b: b, id: ""}
		b.contexts[""] = b.defaultCtx
	}
	return b.defaultCtx
}

// ID returns the underlying browserContextId. Empty for the default
// context.
func (c *BrowserContext) ID() string { return c.id }

// Close removes the context and discards its pages.
func (c *BrowserContext) Close(ctx context.Context) error {
	if c.id == "" {
		return nil // default context cannot be removed
	}
	params := juggler.RemoveBrowserContextParams{BrowserContextID: c.id}
	if err := c.b.root.Call(ctx, "Browser.removeBrowserContext", params, nil); err != nil {
		return fmt.Errorf("camoufox: removeBrowserContext: %w", err)
	}
	c.b.mu.Lock()
	delete(c.b.contexts, c.id)
	c.b.mu.Unlock()
	return nil
}

// AddInitScript registers a script to run on every new document.
// Applies to all pages of this context.
func (c *BrowserContext) AddInitScript(ctx context.Context, script string) error {
	c.initMu.Lock()
	defer c.initMu.Unlock()
	scripts := append(c.initScripts[:len(c.initScripts):len(c.initScripts)], juggler.InitScript{Script: script})
	params := juggler.BrowserSetInitScriptsParams{BrowserContextID: c.id, Scripts: scripts}
	if err := c.b.root.Call(ctx, "Browser.setInitScripts", params, nil); err != nil {
		return err
	}
	c.initScripts = scripts
	return nil
}

// SetExtraHTTPHeaders applies headers to all subsequent requests in
// this context. A context with its own identity sends its locale as
// Accept-Language, over the caller's, as Playwright merges the locale into
// every header list.
func (c *BrowserContext) SetExtraHTTPHeaders(ctx context.Context, headers map[string]string) error {
	params := juggler.BrowserSetExtraHTTPHeadersParams{BrowserContextID: c.id, Headers: []juggler.HTTPHeader{}}
	for k, v := range headers {
		if c.locale == "" || !strings.EqualFold(k, "Accept-Language") {
			params.Headers = append(params.Headers, juggler.HTTPHeader{Name: k, Value: v})
		}
	}
	if c.locale != "" {
		params.Headers = append(params.Headers, juggler.HTTPHeader{Name: "Accept-Language", Value: c.locale})
	}
	return c.b.root.Call(ctx, "Browser.setExtraHTTPHeaders", params, nil)
}

// SetGeolocation sets the geolocation override (use nil to clear).
func (c *BrowserContext) SetGeolocation(ctx context.Context, geo *juggler.Geolocation) error {
	params := juggler.BrowserSetGeolocationOverrideParams{
		BrowserContextID: c.id,
		Geolocation:      geo,
	}
	return c.b.root.Call(ctx, "Browser.setGeolocationOverride", params, nil)
}

// Pages returns the pages open in this context: those NewPage created and
// those the browser opened itself (window.open, target=_blank).
func (c *BrowserContext) Pages() []*Page {
	c.pagesMu.Lock()
	defer c.pagesMu.Unlock()
	return append([]*Page(nil), c.pages...)
}

// OnPage registers fn for every page that opens in this context from now
// on, NewPage's pages and popups alike. fn runs after the page's main
// execution context exists, so it may Evaluate; a popup is still on
// about:blank then, and navigates to its URL afterwards. It runs on the goroutine
// that opened the page (NewPage's caller, or one per popup), so a slow fn
// delays NewPage. The returned cancel removes the handler.
func (c *BrowserContext) OnPage(fn func(*Page)) (cancel func()) {
	c.pagesMu.Lock()
	defer c.pagesMu.Unlock()
	if c.onPage == nil {
		c.onPage = make(map[uint64]func(*Page))
	}
	id := c.onPageNext
	c.onPageNext++
	c.onPage[id] = fn
	return func() {
		c.pagesMu.Lock()
		delete(c.onPage, id)
		c.pagesMu.Unlock()
	}
}

// publish adds p to Pages and calls the OnPage handlers, once per page
// whichever of NewPage and the attach handler gets here first.
func (c *BrowserContext) publish(p *Page) {
	p.publishOnce.Do(func() {
		c.pagesMu.Lock()
		select {
		case <-p.closed: // detached while its main context was loading
			c.pagesMu.Unlock()
			return
		default:
		}
		c.pages = append(c.pages, p)
		handlers := make([]func(*Page), 0, len(c.onPage))
		for _, fn := range c.onPage {
			handlers = append(handlers, fn)
		}
		c.pagesMu.Unlock()
		for _, fn := range handlers {
			fn(p)
		}
	})
}

// dropPage removes a closed or detached page from the context's list. Call
// the page's finish first, or a pending publish can list it again.
func (c *BrowserContext) dropPage(p *Page) {
	c.pagesMu.Lock()
	for i, q := range c.pages {
		if q == p {
			c.pages = append(c.pages[:i], c.pages[i+1:]...)
			break
		}
	}
	c.pagesMu.Unlock()
}
