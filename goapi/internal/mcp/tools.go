package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// Browser is what the tools drive. Calls are never concurrent. A call returns
// when its context is done.
type Browser interface {
	// Start starts the browser if none runs. It is not bound by the call
	// timeout: a first start may have a browser to download.
	Start(ctx context.Context) error
	// A tab argument is a tab's id; "" is the current tab, and an error when
	// that one closed by itself.
	Navigate(ctx context.Context, tab, url string) (PageInfo, error)
	// Snapshot reads the page. Its refs act in its tab, and hold until that
	// tab's next snapshot or navigation.
	Snapshot(ctx context.Context, tab string) (Snapshot, error)
	Click(ctx context.Context, ref string) error
	Type(ctx context.Context, ref, text string) error
	Scroll(ctx context.Context, tab string, dx, dy float64) error
	Screenshot(ctx context.Context, tab string) ([]byte, error) // PNG
	Evaluate(ctx context.Context, tab, expression string) (any, error)
	Tabs(ctx context.Context) ([]Tab, error)
	NewTab(ctx context.Context, url string) error
	SelectTab(ctx context.Context, id string) error
	CloseTab(ctx context.Context, id string) error
	Cookies(ctx context.Context) ([]Cookie, error)
	Wait(ctx context.Context, w Wait) error
}

// PageInfo is where a tab is.
type PageInfo struct {
	ID    string `json:"tab"`
	URL   string `json:"url"`
	Title string `json:"title"`
}

// Snapshot is what a page shows: its text, and the elements to act on.
type Snapshot struct {
	Tab       string    `json:"tab"`
	URL       string    `json:"url"`
	Title     string    `json:"title"`
	Text      string    `json:"text"`
	Elements  []Element `json:"elements"`
	Truncated bool      `json:"truncated"`
}

// Element is one element click and type take, by its Ref.
type Element struct {
	Ref   string `json:"ref"`
	Role  string `json:"role"`
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`
}

// Tab is one open tab.
type Tab struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	Active bool   `json:"active"`
}

// Cookie is one cookie; Value is left out unless the server was asked for it.
type Cookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value,omitempty"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	HTTPOnly bool    `json:"httpOnly"`
	Secure   bool    `json:"secure"`
	SameSite string  `json:"sameSite"`
	Session  bool    `json:"session"`
}

// Wait is what the wait tool waits for: Selector to reach State, or Duration.
type Wait struct {
	Tab      string
	Selector string
	State    string // "attached", "detached", "visible" or "hidden"
	Duration time.Duration
}

// The bounds of what one call returns. A page chooses its own size.
const (
	MaxElements  = 200
	MaxName      = 100    // runes of an element's role, name or value
	maxText      = 20_000 // runes of a snapshot's text
	maxURL       = 2_000  // runes of a snapshot's URL or title
	maxResult    = 100_000
	maxWait      = 30 * time.Second
	truncatedTag = "\n[truncated]"
)

// action is a tool call with its arguments checked, ready for the browser.
type action func(ctx context.Context) ([]map[string]any, error)

type tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	Annotations map[string]bool `json:"annotations"`
	// parse refuses bad arguments before a browser is started for them.
	parse func(s *server, args json.RawMessage) (action, error)
}

// reads and acts are the annotations of a tool that only observes, and of one
// that changes the page: destructive when what it changes may not come back.
func reads() map[string]bool {
	return map[string]bool{"readOnlyHint": true, "openWorldHint": true}
}

func acts(destructive bool) map[string]bool {
	return map[string]bool{"readOnlyHint": false, "destructiveHint": destructive, "openWorldHint": true}
}

func schema(properties string, required ...string) json.RawMessage {
	req, _ := json.Marshal(append([]string{}, required...))
	return json.RawMessage(fmt.Sprintf(`{"type":"object","properties":{%s},"required":%s,"additionalProperties":false}`, properties, req))
}

func decode(args json.RawMessage, into any) error {
	if len(args) == 0 {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(args))
	d.DisallowUnknownFields()
	return d.Decode(into)
}

func text(s string) []map[string]any {
	if len(s) > maxResult {
		cut := maxResult
		for !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + truncatedTag
	}
	return block(s)
}

// tabArg is the argument that names a tool's tab.
const tabArg = `"tab":{"type":"string","description":"A tab's id; the current tab without it."}`

func block(s string) []map[string]any { return []map[string]any{{"type": "text", "text": s}} }

func encode(v any) (string, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

func asJSON(v any) ([]map[string]any, error) {
	s, err := encode(v)
	if err != nil {
		return nil, err
	}
	return text(s), nil
}

func done(err error) ([]map[string]any, error) {
	if err != nil {
		return nil, err
	}
	return text("done"), nil
}

// checkURL keeps a page's text from steering the agent to a local file or to
// the browser's own pages.
func checkURL(raw string) error {
	if raw == "about:blank" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("url %q is refused: only http, https and about:blank", raw)
	}
	return nil
}

func truncate(s string, max int) (string, bool) {
	n := 0
	for i := range s {
		if n == max {
			return s[:i], true
		}
		n++
	}
	return s, false
}

var tools = []tool{
	{
		Name:        "navigate",
		Description: "Load a URL (http, https or about:blank) in the current tab.",
		InputSchema: schema(`"url":{"type":"string"},`+tabArg, "url"),
		Annotations: acts(false),
		parse: func(s *server, args json.RawMessage) (action, error) {
			var a struct {
				URL string `json:"url"`
				Tab string `json:"tab"`
			}
			if err := decode(args, &a); err != nil {
				return nil, err
			}
			if a.URL == "" {
				return nil, errors.New("url is required")
			}
			if err := checkURL(a.URL); err != nil {
				return nil, err
			}
			return func(ctx context.Context) ([]map[string]any, error) {
				page, err := s.browser.Navigate(ctx, a.Tab, a.URL)
				if err != nil {
					return nil, err
				}
				return asJSON(page)
			}, nil
		},
	},
	{
		Name:        "click",
		Description: "Click the element with this ref, in the tab its snapshot read.",
		InputSchema: schema(`"ref":{"type":"string"}`, "ref"),
		Annotations: acts(true),
		parse: func(s *server, args json.RawMessage) (action, error) {
			var a struct {
				Ref string `json:"ref"`
			}
			if err := decode(args, &a); err != nil {
				return nil, err
			}
			if a.Ref == "" {
				return nil, errors.New("ref is required")
			}
			return func(ctx context.Context) ([]map[string]any, error) { return done(s.browser.Click(ctx, a.Ref)) }, nil
		},
	},
	{
		Name:        "type",
		Description: "Focus the element with this ref, in the tab its snapshot read, and insert text at its cursor.",
		InputSchema: schema(`"ref":{"type":"string"},"text":{"type":"string"}`, "ref", "text"),
		Annotations: acts(true),
		parse: func(s *server, args json.RawMessage) (action, error) {
			var a struct {
				Ref  string  `json:"ref"`
				Text *string `json:"text"`
			}
			if err := decode(args, &a); err != nil {
				return nil, err
			}
			if a.Ref == "" || a.Text == nil {
				return nil, errors.New("ref and text are required")
			}
			return func(ctx context.Context) ([]map[string]any, error) { return done(s.browser.Type(ctx, a.Ref, *a.Text)) }, nil
		},
	},
	{
		Name:        "scroll",
		Description: "Scroll the window by dx and dy CSS pixels. A positive dy scrolls down.",
		InputSchema: schema(`"dx":{"type":"number"},"dy":{"type":"number"},` + tabArg),
		Annotations: acts(false),
		parse: func(s *server, args json.RawMessage) (action, error) {
			var a struct {
				DX  float64 `json:"dx"`
				DY  float64 `json:"dy"`
				Tab string  `json:"tab"`
			}
			if err := decode(args, &a); err != nil {
				return nil, err
			}
			if a.DX == 0 && a.DY == 0 {
				return nil, errors.New("dx or dy is required")
			}
			return func(ctx context.Context) ([]map[string]any, error) {
				return done(s.browser.Scroll(ctx, a.Tab, a.DX, a.DY))
			}, nil
		},
	},
	{
		Name:        "screenshot",
		Description: "A PNG of what a tab shows.",
		InputSchema: schema(tabArg),
		Annotations: reads(),
		parse: func(s *server, args json.RawMessage) (action, error) {
			var a struct {
				Tab string `json:"tab"`
			}
			if err := decode(args, &a); err != nil {
				return nil, err
			}
			return func(ctx context.Context) ([]map[string]any, error) {
				png, err := s.browser.Screenshot(ctx, a.Tab)
				if err != nil {
					return nil, err
				}
				return []map[string]any{{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(png)}}, nil
			}, nil
		},
	},
	{
		Name: "snapshot",
		Description: "A tab's id, URL, title, visible text and the elements click and type take, each with a ref. " +
			"A ref holds until the next snapshot or page load of its tab. Frames and shadow roots are not read.",
		InputSchema: schema(tabArg),
		Annotations: reads(),
		parse: func(s *server, args json.RawMessage) (action, error) {
			var a struct {
				Tab string `json:"tab"`
			}
			if err := decode(args, &a); err != nil {
				return nil, err
			}
			return func(ctx context.Context) ([]map[string]any, error) {
				snap, err := s.browser.Snapshot(ctx, a.Tab)
				if err != nil {
					return nil, err
				}
				cut := func(s *string, max int) {
					var cut bool
					*s, cut = truncate(*s, max)
					snap.Truncated = snap.Truncated || cut
				}
				cut(&snap.URL, maxURL)
				cut(&snap.Title, maxURL)
				cut(&snap.Text, maxText)
				if len(snap.Elements) > MaxElements {
					snap.Elements, snap.Truncated = snap.Elements[:MaxElements], true
				}
				for i := range snap.Elements {
					e := &snap.Elements[i]
					cut(&e.Role, MaxName)
					cut(&e.Name, MaxName)
					cut(&e.Value, MaxName)
				}
				// Bounded field by field, so it is not cut as other results are:
				// a cut document would not parse.
				doc, err := encode(snap)
				if err != nil {
					return nil, err
				}
				return block(doc), nil
			}, nil
		},
	},
	{
		Name: "evaluate",
		Description: "Evaluate a JavaScript expression in an isolated world of a tab: it reads the DOM and by default " +
			"does not see the page's own variables. An expression can deliberately reach the page's world, " +
			"and the page can notice that. Returns the value as JSON.",
		InputSchema: schema(`"expression":{"type":"string"},`+tabArg, "expression"),
		Annotations: acts(true),
		parse: func(s *server, args json.RawMessage) (action, error) {
			var a struct {
				Expression string `json:"expression"`
				Tab        string `json:"tab"`
			}
			if err := decode(args, &a); err != nil {
				return nil, err
			}
			if a.Expression == "" {
				return nil, errors.New("expression is required")
			}
			if strings.HasPrefix(a.Expression, "mw:") {
				return nil, errors.New("mw: is refused: expressions start in the isolated world")
			}
			return func(ctx context.Context) ([]map[string]any, error) {
				v, err := s.browser.Evaluate(ctx, a.Tab, a.Expression)
				if err != nil {
					return nil, err
				}
				return asJSON(v)
			}, nil
		},
	},
	{
		Name: "tabs",
		Description: "List the tabs (the default), open one (new, with an optional url), " +
			"make one current (select) or close one (close).",
		InputSchema: schema(`"action":{"type":"string","enum":["list","new","select","close"]},"url":{"type":"string"},"tab":{"type":"string"}`),
		Annotations: acts(true),
		parse: func(s *server, args json.RawMessage) (action, error) {
			var a struct {
				Action string `json:"action"`
				URL    string `json:"url"`
				Tab    string `json:"tab"`
			}
			if err := decode(args, &a); err != nil {
				return nil, err
			}
			var run func(ctx context.Context) error
			switch a.Action {
			case "", "list":
			case "new":
				if a.URL == "" {
					a.URL = "about:blank"
				}
				if err := checkURL(a.URL); err != nil {
					return nil, err
				}
				run = func(ctx context.Context) error { return s.browser.NewTab(ctx, a.URL) }
			case "select", "close":
				if a.Tab == "" {
					return nil, errors.New("tab is required: an id from the tab list")
				}
				act := s.browser.SelectTab
				if a.Action == "close" {
					act = s.browser.CloseTab
				}
				run = func(ctx context.Context) error { return act(ctx, a.Tab) }
			default:
				return nil, fmt.Errorf("action %q is not list, new, select or close", a.Action)
			}
			return func(ctx context.Context) ([]map[string]any, error) {
				if run != nil {
					if err := run(ctx); err != nil {
						return nil, err
					}
				}
				list, err := s.browser.Tabs(ctx)
				if err != nil {
					return nil, err
				}
				return asJSON(list)
			}, nil
		},
	},
	{
		Name:        "cookies",
		Description: "The browser's cookies: names, domains and flags. Values only when the server was started with --cookie-values.",
		InputSchema: schema(""),
		Annotations: reads(),
		parse: func(s *server, args json.RawMessage) (action, error) {
			if err := decode(args, &struct{}{}); err != nil {
				return nil, err
			}
			return func(ctx context.Context) ([]map[string]any, error) {
				cookies, err := s.browser.Cookies(ctx)
				if err != nil {
					return nil, err
				}
				if !s.opts.CookieValues {
					for i := range cookies {
						cookies[i].Value = ""
					}
				}
				return asJSON(cookies)
			}, nil
		},
	},
	{
		Name:        "wait",
		Description: "Wait for a CSS selector to reach a state (visible by default), or for ms milliseconds.",
		InputSchema: schema(`"selector":{"type":"string"},"state":{"type":"string","enum":["attached","detached","visible","hidden"]},` +
			fmt.Sprintf(`"ms":{"type":"integer","minimum":1,"maximum":%d},`, maxWait.Milliseconds()) + tabArg),
		Annotations: reads(),
		parse: func(s *server, args json.RawMessage) (action, error) {
			var a struct {
				Selector string `json:"selector"`
				State    string `json:"state"`
				MS       int64  `json:"ms"`
				Tab      string `json:"tab"`
			}
			if err := decode(args, &a); err != nil {
				return nil, err
			}
			if (a.Selector == "") == (a.MS == 0) {
				return nil, errors.New("give selector or ms, one of them")
			}
			if a.MS < 0 || a.MS > maxWait.Milliseconds() {
				return nil, fmt.Errorf("ms must be between 1 and %d", maxWait.Milliseconds())
			}
			switch a.State {
			case "":
				a.State = "visible"
			case "attached", "detached", "visible", "hidden":
			default:
				return nil, fmt.Errorf("state %q is not attached, detached, visible or hidden", a.State)
			}
			w := Wait{Tab: a.Tab, Selector: a.Selector, State: a.State, Duration: time.Duration(a.MS) * time.Millisecond}
			return func(ctx context.Context) ([]map[string]any, error) { return done(s.browser.Wait(ctx, w)) }, nil
		},
	},
}

// run runs one tool call. A failure is the tool's result, not a protocol error,
// so the agent reads it.
func (s *server) run(ctx context.Context, t tool, args json.RawMessage) map[string]any {
	content, err := func() ([]map[string]any, error) {
		act, err := t.parse(s, args)
		if err != nil {
			return nil, fmt.Errorf("invalid arguments: %w", err)
		}
		if err := s.browser.Start(ctx); err != nil {
			return nil, err
		}
		callCtx, cancel := context.WithTimeout(ctx, s.opts.CallTimeout)
		defer cancel()
		content, err := act(callCtx)
		if err != nil && errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			err = fmt.Errorf("%s timed out after %s: %w", t.Name, s.opts.CallTimeout, err)
		}
		return content, err
	}()
	if err != nil {
		return map[string]any{"content": text(err.Error()), "isError": true}
	}
	return map[string]any{"content": content, "isError": false}
}
