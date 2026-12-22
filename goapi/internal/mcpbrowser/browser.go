// Package mcpbrowser is the Camoufox browser behind `camoufox mcp`: one browser,
// started by the first call, with the profile and identity it keeps.
package mcpbrowser

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/internal/mcp"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// A first launch may download a browser.
const launchTimeout = 10 * time.Minute

// What one tab gets to say its title, or to close after a failed load.
const tabTimeout = 5 * time.Second

var errExited = errors.New("the browser exited; its tabs and refs are gone, and the next call starts a new one")

// Config is what a user sets to launch at all.
type Config struct {
	ExecutablePath string // "": CAMOUFOX_EXECUTABLE_PATH, else the paired build
	OS             string // "": any
	Proxy          *proxy.Proxy
	Xvfb           bool   // headful on an Xvfb of its own, in place of headless
	Profile        string // "": a throwaway profile and identity

	prefs map[string]any // Firefox prefs only a test sets
}

// Browser implements mcp.Browser. Its calls must not be concurrent.
type Browser struct {
	config  Config
	profile *profile

	browser *camoufox.Browser
	context *camoufox.BrowserContext
	stop    context.CancelFunc // ends the context the browser was launched in
	page    *camoufox.Page     // the current tab

	refs    map[string]ref
	lastRef int // refs are never reused, so an old one cannot name a new element
}

// ref is one element of a snapshot, and the tab it was read in.
type ref struct {
	page *camoufox.Page
	el   *camoufox.ElementHandle
}

var _ mcp.Browser = (*Browser)(nil)

// New reads and locks the profile; it starts no browser.
func New(config Config) (*Browser, error) {
	b := &Browser{config: config}
	if config.Profile != "" {
		p, err := openProfile(config.Profile, config.OS)
		if err != nil {
			return nil, err
		}
		b.profile = p
	}
	return b, nil
}

// Close ends the browser, which removes a throwaway profile, and releases the
// kept one.
func (b *Browser) Close() {
	b.discard()
	if b.profile != nil {
		b.profile.close()
	}
}

func (b *Browser) discard() {
	if b.browser == nil {
		return
	}
	_ = b.browser.Close()
	b.stop()
	b.browser, b.context, b.page, b.refs = nil, nil, nil, nil
}

func (b *Browser) options() []camoufox.Option {
	c := b.config
	opts := []camoufox.Option{camoufox.WithHeadless(!c.Xvfb)}
	if c.Xvfb {
		opts = append(opts, camoufox.WithManagedDisplay())
	}
	if c.ExecutablePath != "" {
		opts = append(opts, camoufox.WithExecutablePath(c.ExecutablePath))
	}
	if c.Proxy != nil {
		opts = append(opts, camoufox.WithProxy(*c.Proxy))
	}
	for name, value := range c.prefs {
		opts = append(opts, camoufox.WithFirefoxUserPref(name, value))
	}
	switch p := b.profile; {
	case p != nil:
		// The identity's OS is the fingerprint's, which openProfile held to c.OS.
		opts = append(opts, camoufox.WithUserDataDir(p.browserDir),
			camoufox.WithFingerprint(p.identity.Fingerprint), camoufox.WithRand(p.rand()))
	case c.OS != "":
		opts = append(opts, camoufox.WithOS(c.OS))
	}
	return opts
}

// Start launches the browser when none runs.
func (b *Browser) Start(ctx context.Context) error {
	if b.browser != nil {
		select {
		case <-b.browser.Done():
			b.discard()
			return errExited
		default:
			return nil
		}
	}
	// The browser lives as long as the context it was launched in, so ctx and
	// the timeout cancel that one only while the launch runs.
	life, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(launchTimeout, cancel)
	unlink := context.AfterFunc(ctx, cancel)
	browser, err := camoufox.Launch(life, b.options()...)
	inTime, wanted := timer.Stop(), unlink()
	if err == nil && (!inTime || !wanted) {
		_ = browser.Close()
		err = context.Canceled
	}
	if err != nil {
		cancel()
		return fmt.Errorf("start the browser: %w", err)
	}
	b.browser, b.context, b.stop = browser, browser.DefaultContext(), cancel
	b.context.OnPage(answerDialogs)
	return nil
}

// answerDialogs keeps a page's alert from stopping every later call: nobody is
// there to close it.
func answerDialogs(p *camoufox.Page) {
	p.OnDialog(func(d *camoufox.Dialog) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		// A dialog that closed by itself has nothing left to answer.
		if d.Type == "beforeunload" {
			_ = d.Accept(ctx, "")
		} else {
			_ = d.Dismiss(ctx)
		}
	})
}

// do runs fn against the browser, and says so when the browser is what failed.
func (b *Browser) do(ctx context.Context, fn func(ctx context.Context) error) error {
	if b.browser == nil {
		return errExited
	}
	exited := b.browser.Done()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-exited:
			cancel()
		case <-ctx.Done():
		}
	}()
	err := fn(ctx)
	if err == nil {
		return nil
	}
	// The connection reports itself closed before it fails its calls.
	select {
	case <-exited:
		b.discard()
		return errExited
	default:
		return err
	}
}

// current is the current tab, opening one when none is left. One that closed by
// itself is not replaced silently: the call meant that page.
func (b *Browser) current(ctx context.Context) (*camoufox.Page, error) {
	pages := b.context.Pages()
	if slices.Contains(pages, b.page) {
		return b.page, nil
	}
	gone := b.page
	if len(pages) > 0 {
		b.page = pages[len(pages)-1]
	} else {
		p, err := b.context.NewPage(ctx)
		if err != nil {
			return nil, err
		}
		b.page = p
	}
	if gone != nil {
		return nil, fmt.Errorf("the current tab %s closed; tab %s is now the current one", gone.TargetID(), b.page.TargetID())
	}
	return b.page, nil
}

// onTab is do on the tab with this id, or on the current one for "".
func (b *Browser) onTab(ctx context.Context, id string, fn func(ctx context.Context, p *camoufox.Page) error) error {
	return b.do(ctx, func(ctx context.Context) error {
		find := b.current
		if id != "" {
			find = func(context.Context) (*camoufox.Page, error) { return b.tab(id) }
		}
		p, err := find(ctx)
		if err != nil {
			return err
		}
		return fn(ctx, p)
	})
}

// forget drops the refs read in p.
func (b *Browser) forget(p *camoufox.Page) {
	maps.DeleteFunc(b.refs, func(_ string, r ref) bool { return r.page == p })
}

func info(ctx context.Context, p *camoufox.Page) (mcp.PageInfo, error) {
	v, err := p.Evaluate(ctx, `({url: location.href, title: document.title})`)
	if err != nil {
		return mcp.PageInfo{}, err
	}
	m, _ := v.(map[string]any)
	return mcp.PageInfo{URL: str(m["url"]), Title: str(m["title"])}, nil
}

func str(v any) string { s, _ := v.(string); return s }

func (b *Browser) Navigate(ctx context.Context, tab, url string) (at mcp.PageInfo, err error) {
	err = b.onTab(ctx, tab, func(ctx context.Context, p *camoufox.Page) error {
		// The handles go with the document. Disposing them here would wait for
		// a page that may be too busy to answer.
		b.forget(p)
		if err := p.Goto(ctx, url); err != nil {
			return err
		}
		at, err = info(ctx, p)
		at.ID = p.TargetID()
		return err
	})
	return at, err
}

// The elements a person can act on.
const interactive = `a[href], button, input:not([type=hidden]), textarea, select, summary, [contenteditable], [onclick], [tabindex], ` +
	`[role=button], [role=link], [role=textbox], [role=checkbox], [role=radio], [role=tab], [role=menuitem], [role=option], [role=combobox], [role=switch]`

// How many matches one snapshot looks at: a hidden one costs a call too.
const maxExamined = 2000

// describe reads one element, and returns null for one that shows nothing. A
// password's value is not read.
const describe = `function(el) {
	const box = el.getBoundingClientRect();
	if (!box.width || !box.height || getComputedStyle(el).visibility === 'hidden') return null;
	const tag = el.localName, type = tag === 'input' ? el.type : '';
	const role = el.getAttribute('role') || (tag === 'a' ? 'link' : type ? 'input ' + type : tag);
	const name = el.getAttribute('aria-label') || (el.labels && el.labels[0] && el.labels[0].innerText) ||
		(['button', 'submit', 'reset'].includes(type) && el.value) || (tag !== 'select' && el.innerText) ||
		el.getAttribute('placeholder') || el.getAttribute('title') || el.getAttribute('alt') || el.getAttribute('name') || '';
	let value = '';
	if (tag === 'select') value = el.selectedOptions[0] ? el.selectedOptions[0].text : '';
	else if (type === 'checkbox' || type === 'radio') value = el.checked ? 'checked' : '';
	else if ((tag === 'input' || tag === 'textarea') && !['password', 'button', 'submit', 'reset'].includes(type)) value = el.value;
	return {role, name: name.trim().replace(/\s+/g, ' ').slice(0, 300), value: value.slice(0, 300)};
}`

// Snapshot reads the page from the isolated world and writes nothing into it. The
// handles behind the refs are held here, not in the page.
func (b *Browser) Snapshot(ctx context.Context, tab string) (snap mcp.Snapshot, err error) {
	err = b.onTab(ctx, tab, func(ctx context.Context, p *camoufox.Page) error {
		for _, r := range b.refs {
			if r.page == p {
				_ = r.el.Dispose(ctx) // one of a document since left is gone already
			}
		}
		b.forget(p)
		if b.refs == nil {
			b.refs = map[string]ref{}
		}
		at, err := info(ctx, p)
		if err != nil {
			return err
		}
		// More than the server keeps, so it can tell that it cut.
		body, err := p.Evaluate(ctx, `(document.body ? document.body.innerText : '').slice(0, 50000)`)
		if err != nil {
			return err
		}
		snap = mcp.Snapshot{Tab: p.TargetID(), URL: at.URL, Title: at.Title, Text: str(body), Elements: []mcp.Element{}}
		found, more, err := p.QuerySelectorFirst(ctx, interactive, maxExamined)
		if err != nil {
			return err
		}
		snap.Truncated = more
		for _, el := range found {
			if len(snap.Elements) == mcp.MaxElements {
				snap.Truncated = true
				_ = el.Dispose(ctx)
				continue
			}
			v, err := el.Evaluate(ctx, describe)
			if err != nil {
				return err
			}
			m, shown := v.(map[string]any)
			if !shown {
				_ = el.Dispose(ctx)
				continue
			}
			b.lastRef++
			name := fmt.Sprintf("e%d", b.lastRef)
			b.refs[name] = ref{p, el}
			snap.Elements = append(snap.Elements, mcp.Element{Ref: name, Role: str(m["role"]), Name: str(m["name"]), Value: str(m["value"])})
		}
		return nil
	})
	return snap, err
}

// element runs act on the element behind ref, once check, a function of the
// element returning why it cannot be acted on, returns "".
func (b *Browser) element(ctx context.Context, name, check string, act func(ctx context.Context, el *camoufox.ElementHandle) error) error {
	return b.do(ctx, func(ctx context.Context) error {
		r, ok := b.refs[name]
		if !ok {
			return fmt.Errorf("no element %s: take a new snapshot", name)
		}
		if !slices.Contains(b.context.Pages(), r.page) {
			return fmt.Errorf("element %s was in tab %s, which is gone", name, r.page.TargetID())
		}
		why, err := r.el.Evaluate(ctx, check)
		if err != nil {
			return fmt.Errorf("element %s is gone, take a new snapshot: %w", name, err)
		}
		if why != "" {
			return fmt.Errorf("element %s %s", name, why)
		}
		return act(ctx, r.el)
	})
}

// A detached or unshown element has no point of its own: a click would land on
// whatever is at the viewport's corner.
const clickable = `function(el) {
	if (!el.isConnected) return 'left the page: take a new snapshot';
	const box = el.getBoundingClientRect();
	return box.width && box.height ? '' : 'is not shown';
}`

// Text typed at an element that cannot take focus would go wherever the focus is.
const typable = `function(el) {
	if (!el.isConnected) return 'left the page: take a new snapshot';
	const field = el.localName === 'textarea' || (el.localName === 'input' &&
		!['button', 'submit', 'reset', 'checkbox', 'radio', 'file', 'image', 'range', 'color'].includes(el.type));
	return el.isContentEditable || (field && !el.disabled && !el.readOnly) ? '' : 'does not take text';
}`

func (b *Browser) Click(ctx context.Context, ref string) error {
	return b.element(ctx, ref, clickable, func(ctx context.Context, el *camoufox.ElementHandle) error { return el.Click(ctx) })
}

func (b *Browser) Type(ctx context.Context, ref, text string) error {
	return b.element(ctx, ref, typable, func(ctx context.Context, el *camoufox.ElementHandle) error { return el.Type(ctx, text) })
}

func (b *Browser) Scroll(ctx context.Context, tab string, dx, dy float64) error {
	return b.onTab(ctx, tab, func(ctx context.Context, p *camoufox.Page) error { return p.ScrollBy(ctx, dx, dy) })
}

// viewport is the clip of what a tab shows, in document coordinates. A read
// that gave none is an error: an empty clip is drawn as 1280x720.
func viewport(v any) (camoufox.Clip, error) {
	m, _ := v.(map[string]any)
	x, okX := m["x"].(float64)
	y, okY := m["y"].(float64)
	width, _ := m["width"].(float64)
	height, _ := m["height"].(float64)
	if !okX || !okY || width <= 0 || height <= 0 {
		return camoufox.Clip{}, fmt.Errorf("the tab reported no viewport: %v", v)
	}
	return camoufox.Clip{X: x, Y: y, Width: width, Height: height}, nil
}

func (b *Browser) Screenshot(ctx context.Context, tab string) (png []byte, err error) {
	err = b.onTab(ctx, tab, func(ctx context.Context, p *camoufox.Page) error {
		v, err := p.Evaluate(ctx, `({x: scrollX, y: scrollY, width: innerWidth, height: innerHeight})`)
		if err != nil {
			return err
		}
		clip, err := viewport(v)
		if err != nil {
			return err
		}
		png, err = p.Screenshot(ctx, clip)
		return err
	})
	return png, err
}

func (b *Browser) Evaluate(ctx context.Context, tab, expression string) (v any, err error) {
	err = b.onTab(ctx, tab, func(ctx context.Context, p *camoufox.Page) error {
		v, err = p.Evaluate(ctx, expression)
		return err
	})
	return v, err
}

func (b *Browser) Tabs(ctx context.Context) (tabs []mcp.Tab, err error) {
	// Listing does not rely on the current tab: one that closed by itself is
	// reported by the call that does.
	err = b.do(ctx, func(ctx context.Context) error {
		if b.page == nil {
			if _, err := b.current(ctx); err != nil {
				return err
			}
		}
		for _, p := range b.context.Pages() {
			// A tab busy in a script answers nothing: it is listed with no URL
			// or title, so that it can still be closed.
			bounded, cancel := context.WithTimeout(ctx, tabTimeout)
			at, err := info(bounded, p)
			cancel()
			// A tab that closed during the listing is left out of it.
			if err != nil && !slices.Contains(b.context.Pages(), p) {
				continue
			}
			if err != nil && (ctx.Err() != nil || !errors.Is(err, context.DeadlineExceeded)) {
				return err
			}
			tabs = append(tabs, mcp.Tab{ID: p.TargetID(), URL: at.URL, Title: at.Title, Active: p == b.page})
		}
		return nil
	})
	return tabs, err
}

func (b *Browser) NewTab(ctx context.Context, url string) error {
	return b.do(ctx, func(ctx context.Context) error {
		p, err := b.context.NewPage(ctx)
		if err != nil {
			return err
		}
		previous := b.page
		b.page = p
		if url == "about:blank" {
			return nil
		}
		if err := p.Goto(ctx, url); err != nil {
			// The call's ctx may be what ended the Goto.
			closing, cancel := context.WithTimeout(context.Background(), tabTimeout)
			defer cancel()
			b.page = previous
			return errors.Join(err, p.Close(closing))
		}
		return nil
	})
}

func (b *Browser) tab(id string) (*camoufox.Page, error) {
	for _, p := range b.context.Pages() {
		if p.TargetID() == id {
			return p, nil
		}
	}
	return nil, fmt.Errorf("no tab %s: list the tabs", id)
}

func (b *Browser) SelectTab(ctx context.Context, id string) error {
	return b.do(ctx, func(context.Context) error {
		p, err := b.tab(id)
		if err != nil {
			return err
		}
		b.page = p
		return nil
	})
}

func (b *Browser) CloseTab(ctx context.Context, id string) error {
	return b.do(ctx, func(ctx context.Context) error {
		p, err := b.tab(id)
		if err != nil {
			return err
		}
		if err := p.Close(ctx); err != nil {
			return err
		}
		b.forget(p)
		if p == b.page {
			// Closed by the caller, so the next call has nothing to be told.
			b.page = nil
		}
		return nil
	})
}

func (b *Browser) Cookies(ctx context.Context) (cookies []mcp.Cookie, err error) {
	err = b.do(ctx, func(ctx context.Context) error {
		all, err := b.context.Cookies(ctx)
		cookies = make([]mcp.Cookie, 0, len(all))
		for _, c := range all {
			cookies = append(cookies, mcp.Cookie{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
				Expires: c.Expires, HTTPOnly: c.HTTPOnly, Secure: c.Secure, SameSite: c.SameSite, Session: c.Session})
		}
		return err
	})
	return cookies, err
}

var waitStates = map[string]camoufox.WaitState{
	"attached": camoufox.WaitAttached, "detached": camoufox.WaitDetached,
	"visible": camoufox.WaitVisible, "hidden": camoufox.WaitHidden,
}

func (b *Browser) Wait(ctx context.Context, w mcp.Wait) error {
	return b.onTab(ctx, w.Tab, func(ctx context.Context, p *camoufox.Page) error {
		if w.Selector != "" {
			_, err := p.WaitFor(ctx, w.Selector, camoufox.WaitForOptions{State: waitStates[w.State]})
			return err
		}
		select {
		case <-time.After(w.Duration):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
}
