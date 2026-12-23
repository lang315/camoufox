package camoufox

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

// Page is a single tab within a BrowserContext.
type Page struct {
	bc      *BrowserContext
	target  juggler.TargetInfo
	session *juggler.Session

	mu             sync.Mutex
	mainFrameID    string
	mainContextID  string
	contextReadyCh chan struct{}
	closed         chan struct{}
	finishOnce     sync.Once
	publishOnce    sync.Once

	framesMu sync.Mutex
	frames   map[string]*Frame

	subs     []juggler.Subscription // owned by this page, deregistered when it finishes; guarded by mu
	finished bool                   // set by finish, guarded by mu

	bindMu sync.Mutex
	bound  map[string]struct{} // names passed to addBinding; Juggler cannot unbind them

	humOnce sync.Once
	hum     *humanizer // see humanizer(); nil when no channel is myuri
}

// NewPage opens a fresh page in this context. It blocks until the
// browser attaches the page session and the main execution context
// is ready (so the first call to Evaluate has somewhere to land).
func (c *BrowserContext) NewPage(ctx context.Context) (*Page, error) {
	params := juggler.BrowserNewPageParams{BrowserContextID: c.id}
	var res juggler.BrowserNewPageResult
	done := timed("Browser.newPage", c.b)
	err := c.b.root.Call(ctx, "Browser.newPage", params, &res)
	done(err)
	if err != nil {
		return nil, fmt.Errorf("camoufox: newPage: %w", err)
	}

	// The attach event may land before or after this reply; awaitPage
	// handles both orders.
	awaitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	done = timed("attach", c.b)
	p, err := c.b.awaitPage(awaitCtx, res.TargetID)
	done(err)
	if err != nil {
		return nil, fmt.Errorf("camoufox: await attach: %w", err)
	}
	// Wait for the main-world execution context so the first
	// Evaluate doesn't fail. about:blank fires this within ms.
	done = timed("main context", c.b)
	_, err = p.awaitMainContext(ctx, 30*time.Second)
	done(err)
	if err != nil {
		_ = p.Close(ctx)
		return nil, fmt.Errorf("camoufox: new page's main execution context: %w", err)
	}
	c.publish(p)
	return p, nil
}

// attachPage wraps the page target an attachedToTarget event names and
// claims its session. It is the one place a Page is built, for NewPage
// and for pages the browser opens on its own.
func (c *BrowserContext) attachPage(att *juggler.AttachedToTargetEvent) *Page {
	p := &Page{
		bc:             c,
		target:         att.TargetInfo,
		session:        c.b.conn.Session(att.SessionID),
		contextReadyCh: make(chan struct{}),
		closed:         make(chan struct{}),
		frames:         make(map[string]*Frame),
	}
	c.b.mu.Lock()
	c.b.pages[p.target.TargetID] = p
	if ch, ok := c.b.pageAwaiters[p.target.TargetID]; ok {
		delete(c.b.pageAwaiters, p.target.TargetID)
		ch <- p
	}
	c.b.mu.Unlock()

	p.subscribe()
	p.registerFrameEvents()
	// The juggler emits this session's Page.frameAttached and
	// Runtime.executionContextCreated right after attaching, which can
	// be before the handlers above exist. The connection buffers a
	// session's events from its attach event onward; claim them now.
	c.b.conn.ReplaySession(att.SessionID)
	return p
}

func (p *Page) subscribe() {
	conn := p.bc.b.conn

	p.own(conn.On("Page.frameAttached", func(ev juggler.Event) {
		if ev.SessionID != p.session.ID() {
			return
		}
		var fa juggler.FrameAttachedEvent
		if err := json.Unmarshal(ev.Params, &fa); err != nil {
			return
		}
		if fa.ParentFrameID == "" {
			p.mu.Lock()
			if p.mainFrameID == "" {
				p.mainFrameID = fa.FrameID
			}
			p.mu.Unlock()
		}
	}))

	p.own(conn.On("Runtime.executionContextCreated", func(ev juggler.Event) {
		if ev.SessionID != p.session.ID() {
			return
		}
		var ec juggler.ExecutionContextCreatedEvent
		if err := json.Unmarshal(ev.Params, &ec); err != nil {
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		isMain := ec.AuxData.Name == ""
		// Only adopt main-world contexts as the page's primary ctx.
		// Isolated worlds (named) belong to per-script sandboxes and
		// won't accept the kind of expressions Evaluate runs.
		if !isMain {
			return
		}
		// Prefer the context belonging to the main frame.
		if p.mainFrameID != "" && ec.AuxData.FrameID != "" && ec.AuxData.FrameID != p.mainFrameID {
			return
		}
		p.mainContextID = ec.ExecutionContextID
		if p.mainFrameID == "" {
			p.mainFrameID = ec.AuxData.FrameID
		}
		select {
		case <-p.contextReadyCh:
		default:
			close(p.contextReadyCh)
		}
	}))

	p.own(conn.On("Runtime.executionContextDestroyed", func(ev juggler.Event) {
		if ev.SessionID != p.session.ID() {
			return
		}
		var d struct {
			ExecutionContextID string `json:"executionContextId"`
		}
		if err := json.Unmarshal(ev.Params, &d); err != nil {
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if d.ExecutionContextID == p.mainContextID {
			p.mainContextID = ""
			p.rearmContextReadyLocked()
		}
	}))

	p.own(conn.On("Runtime.executionContextsCleared", func(ev juggler.Event) {
		if ev.SessionID != p.session.ID() {
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		p.mainContextID = ""
		p.rearmContextReadyLocked()
	}))
}

// rearmContextReadyLocked gives later waiters a fresh channel, but only once
// the current one has fired: an open channel may already be held by a waiter,
// and replacing it would strand that waiter (a new page is cleared before its
// first context is created, #166).
func (p *Page) rearmContextReadyLocked() {
	select {
	case <-p.contextReadyCh:
		p.contextReadyCh = make(chan struct{})
	default:
	}
}

// TargetID returns the underlying juggler targetId.
func (p *Page) TargetID() string { return p.target.TargetID }

// MainFrameID returns the page's primary frame id once known.
func (p *Page) MainFrameID() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.mainFrameID
}

// WaitUntil controls how Goto decides navigation is "done".
type WaitUntil string

const (
	WaitUntilLoad             WaitUntil = "load"
	WaitUntilDOMContentLoaded WaitUntil = "DOMContentLoaded"
	WaitUntilCommit           WaitUntil = "commit" // returns as soon as Page.navigationCommitted fires
)

// GotoOptions tunes Goto behavior.
type GotoOptions struct {
	WaitUntil WaitUntil     // default: load
	Timeout   time.Duration // default: 30s
	Referer   string
}

// waitMainFrame returns the main frame id once get reports one, bounded by
// timeout. Under load the browser attaches the frame late (#166).
func waitMainFrame(ctx context.Context, get func() string, timeout time.Duration) (string, error) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if f := get(); f != "" {
			return f, nil
		}
		select {
		case <-tick.C:
		case <-deadline.C:
			return "", fmt.Errorf("camoufox: main frame not attached after %s", timeout)
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// Goto navigates the main frame to url. Default waits for load.
func (p *Page) Goto(ctx context.Context, url string, opts ...GotoOptions) error {
	opt := GotoOptions{WaitUntil: WaitUntilLoad, Timeout: 30 * time.Second}
	if len(opts) > 0 {
		if opts[0].WaitUntil != "" {
			opt.WaitUntil = opts[0].WaitUntil
		}
		if opts[0].Timeout > 0 {
			opt.Timeout = opts[0].Timeout
		}
		opt.Referer = opts[0].Referer
	}

	frame, err := waitMainFrame(ctx, p.MainFrameID, opt.Timeout)
	if err != nil {
		return err
	}

	conn := p.bc.b.conn
	// The waiters have to be registered before Page.navigate so nothing
	// the navigation emits can be missed, but the navigation's identity
	// only arrives in that call's result. Handlers therefore append to
	// an ordered queue that this goroutine drains once the id is known:
	// a load that belongs to the document already on screen (the initial
	// about:blank, say) is seen before this navigation commits and is
	// ignored rather than mistaken for completion.
	q := &navQueue{notify: make(chan struct{}, 1)}
	var subs []juggler.Subscription
	subs = append(subs, conn.On("Page.navigationCommitted", func(ev juggler.Event) {
		if ev.SessionID != p.session.ID() {
			return
		}
		var nc juggler.NavigationCommittedEvent
		if err := json.Unmarshal(ev.Params, &nc); err != nil || nc.FrameID != frame {
			return
		}
		id := ""
		if nc.NavigationID != nil {
			id = *nc.NavigationID
		}
		q.push(navObs{kind: navCommitted, navID: id})
	}))
	subs = append(subs, conn.On("Page.navigationAborted", func(ev juggler.Event) {
		if ev.SessionID != p.session.ID() {
			return
		}
		var na juggler.NavigationAbortedEvent
		if err := json.Unmarshal(ev.Params, &na); err != nil || na.FrameID != frame {
			return
		}
		q.push(navObs{kind: navAborted, navID: na.NavigationID, text: na.ErrorText})
	}))
	subs = append(subs, conn.On("Page.eventFired", func(ev juggler.Event) {
		if ev.SessionID != p.session.ID() {
			return
		}
		var fired juggler.EventFiredEvent
		if err := json.Unmarshal(ev.Params, &fired); err != nil || fired.FrameID != frame {
			return
		}
		q.push(navObs{kind: navFired, text: fired.Name})
	}))
	defer func() {
		for _, s := range subs {
			conn.Off(s)
		}
	}()

	params := juggler.PageNavigateParams{FrameID: frame, URL: url, Referer: opt.Referer}
	var res juggler.PageNavigateResult
	if err := p.session.Call(ctx, "Page.navigate", params, &res); err != nil {
		return fmt.Errorf("camoufox: navigate: %w", err)
	}
	if res.NavigationID == nil || *res.NavigationID == "" {
		// No new document was started: a same-document (hash) navigation,
		// or the URL was already there. Playwright treats this as done.
		return nil
	}
	navID := *res.NavigationID

	timeout := time.NewTimer(opt.Timeout)
	defer timeout.Stop()
	target := string(opt.WaitUntil)
	committed := false
	for {
		obs, ok := q.pop()
		if !ok {
			select {
			case <-q.notify:
			case <-timeout.C:
				return fmt.Errorf("camoufox: goto: timed out waiting for %s", opt.WaitUntil)
			case <-ctx.Done():
				return ctx.Err()
			}
			continue
		}
		switch obs.kind {
		case navCommitted:
			if obs.navID != navID {
				continue
			}
			committed = true
			if opt.WaitUntil == WaitUntilCommit {
				return nil
			}
		case navAborted:
			if obs.navID != navID {
				continue
			}
			return fmt.Errorf("camoufox: goto: navigation aborted: %s", obs.text)
		case navFired:
			if committed && obs.text == target {
				return nil
			}
		}
	}
}

type navObsKind int

const (
	navCommitted navObsKind = iota
	navAborted
	navFired
)

// navObs is one navigation-relevant event from the main frame, held in
// arrival order so Goto can score it against the navigation id that
// Page.navigate only reports after the handlers are already live.
type navObs struct {
	kind  navObsKind
	navID string
	text  string // errorText for navAborted, event name for navFired
}

type navQueue struct {
	mu     sync.Mutex
	items  []navObs
	notify chan struct{}
}

func (q *navQueue) push(o navObs) {
	q.mu.Lock()
	q.items = append(q.items, o)
	q.mu.Unlock()
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

func (q *navQueue) pop() (navObs, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return navObs{}, false
	}
	o := q.items[0]
	q.items = q.items[1:]
	return o, true
}

// Evaluate runs expression in the page's isolated world and returns the
// value. Booleans / numbers / strings / JSON-serializable objects decode
// straight into the returned any.
//
// An expression prefixed with "mw:" runs in the page's own global instead,
// where page scripts' globals and DOM expandos are visible. The browser must
// be launched with WithMainWorldEval(true). Only values cross back: a DOM node
// comes back as the string "ref: <Node>".
func (p *Page) Evaluate(ctx context.Context, expression string) (any, error) {
	ctxID, err := p.awaitMainContext(ctx, 5*time.Second)
	if err != nil {
		return nil, err
	}
	mainWorld := strings.HasPrefix(expression, mainWorldPrefix)
	var res juggler.EvaluateResult
	call := func(ctxID string) error {
		if mainWorld {
			return p.session.Call(ctx, "Runtime.callFunction", juggler.CallFunctionParams{
				ExecutionContextID:  ctxID,
				FunctionDeclaration: mainWorldFunction,
				ReturnByValue:       true,
				Args:                mainWorldArgs(expression),
			}, &res)
		}
		return p.session.Call(ctx, "Runtime.evaluate", juggler.EvaluateParams{
			ExecutionContextID: ctxID,
			Expression:         expression,
			ReturnByValue:      true,
		}, &res)
	}
	if err := call(ctxID); err != nil {
		// Context may have been destroyed by an in-flight navigation;
		// wait for the next one and try once more.
		if isContextGone(err) {
			ctxID, err2 := p.awaitMainContext(ctx, 5*time.Second)
			if err2 != nil {
				return nil, err
			}
			if err := call(ctxID); err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	}
	if res.ExceptionDetails != nil {
		return nil, fmt.Errorf("camoufox: page exception: %s", res.ExceptionDetails.Text)
	}
	if res.Result == nil || len(res.Result.Value) == 0 {
		return nil, nil
	}
	var v any
	if err := json.Unmarshal(res.Result.Value, &v); err != nil {
		return nil, fmt.Errorf("camoufox: decode evaluate result: %w", err)
	}
	if mainWorld {
		return decodeSerialized(v)
	}
	return v, nil
}

// Screenshot captures the visible viewport as PNG bytes. clip lets
// the caller select a region; pass a zero-value clip for the full
// 1280x720 default.
func (p *Page) Screenshot(ctx context.Context, clip juggler.PageScreenshotClip) ([]byte, error) {
	if clip == (juggler.PageScreenshotClip{}) {
		clip = juggler.PageScreenshotClip{Width: 1280, Height: 720}
	}
	params := juggler.PageScreenshotParams{
		MimeType: "image/png",
		Clip:     clip,
	}
	var res juggler.PageScreenshotResult
	if err := p.session.Call(ctx, "Page.screenshot", params, &res); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(res.Data)
}

// SetViewportSize sets the viewport.
func (p *Page) SetViewportSize(ctx context.Context, width, height int) error {
	sz := juggler.Size{Width: width, Height: height}
	params := juggler.SetViewportSizeParams{ViewportSize: &sz}
	return p.session.Call(ctx, "Page.setViewportSize", params, nil)
}

// AddInitScript adds a per-page init script.
func (p *Page) AddInitScript(ctx context.Context, script string) error {
	params := juggler.PageSetInitScriptsParams{
		Scripts: []juggler.InitScript{{Script: script}},
	}
	return p.session.Call(ctx, "Page.setInitScripts", params, nil)
}

// awaitMainContext returns the current main-world execution context
// id, waiting up to d for one to appear if the page is mid-navigation.
// A context can be destroyed between the wake-up and the read (a new
// page swaps its first about:blank context at once), so keep waiting.
func (p *Page) awaitMainContext(ctx context.Context, d time.Duration) (string, error) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		p.mu.Lock()
		id, ch := p.mainContextID, p.contextReadyCh
		p.mu.Unlock()
		if id != "" {
			return id, nil
		}
		select {
		case <-ch:
		case <-timer.C:
			return "", errors.New("camoufox: timed out waiting for execution context")
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// isContextGone matches "Failed to find execution context" errors
// from juggler/content/Runtime.js.
func isContextGone(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "Failed to find execution context")
}

// Close shuts the page down via Page.close.
func (p *Page) Close(ctx context.Context) error {
	defer p.finish()
	if err := p.session.Call(ctx, "Page.close", map[string]any{"runBeforeUnload": false}, nil); err != nil {
		return err
	}
	// The browser detaches the target after it replies. finish comes first, so
	// a publish still pending sees the page closed and does not list it again.
	p.finish()
	p.bc.dropPage(p)
	return nil
}

// finish releases what the page owns: its event handlers and its closed
// channel. Close and the browser's detach event both end here, once.
func (p *Page) finish() {
	p.finishOnce.Do(func() {
		p.mu.Lock()
		p.finished = true
		subs := p.subs
		p.subs = nil
		p.mu.Unlock()
		for _, s := range subs {
			p.bc.b.conn.Off(s)
		}
		close(p.closed)
	})
}

// own ties sub to the page's life and returns it. finish deregisters what the
// page owns; a page that has already finished deregisters sub here, so a handler
// registered while the browser detaches the page is not left behind.
func (p *Page) own(sub juggler.Subscription) juggler.Subscription {
	p.mu.Lock()
	if !p.finished {
		p.subs = append(p.subs, sub)
		p.mu.Unlock()
		return sub
	}
	p.mu.Unlock()
	p.bc.b.conn.Off(sub)
	return sub
}
