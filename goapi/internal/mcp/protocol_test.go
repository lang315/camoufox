package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

// client is an MCP client over pipes, as a host that spawned the server has.
type client struct {
	t     *testing.T
	in    *io.PipeWriter
	lines chan string
	done  chan error
}

func serve(t *testing.T, b Browser, opts Options) *client {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &client{t: t, in: inW, lines: make(chan string, 100), done: make(chan error, 1)}
	go func() {
		c.done <- Serve(context.Background(), inR, outW, b, opts)
		outW.Close()
	}()
	go func() {
		s := bufio.NewScanner(outR)
		s.Buffer(nil, 1<<22)
		for s.Scan() {
			c.lines <- s.Text()
		}
		close(c.lines)
	}()
	t.Cleanup(func() { c.close() })
	return c
}

// close ends the server's stdin and waits for Serve to return.
func (c *client) close() {
	c.t.Helper()
	c.in.Close()
	select {
	case err := <-c.done:
		c.done <- err
		if err != nil {
			c.t.Errorf("Serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		c.t.Fatal("Serve did not return after stdin closed")
	}
}

func (c *client) send(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.in, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

type reply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  map[string]any  `json:"result"`
	Error   *struct {
		Code    int            `json:"code"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	} `json:"error"`
}

func (c *client) recv() reply {
	c.t.Helper()
	select {
	case line, ok := <-c.lines:
		if !ok {
			c.t.Fatal("the server closed stdout")
		}
		var r reply
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			c.t.Fatalf("stdout line is not a JSON message: %q", line)
		}
		if r.JSONRPC != "2.0" {
			c.t.Fatalf("not JSON-RPC 2.0: %q", line)
		}
		return r
	case <-time.After(5 * time.Second):
		c.t.Fatal("no reply")
		return reply{}
	}
}

func (c *client) call(line string) reply {
	c.t.Helper()
	c.send(line)
	return c.recv()
}

const initialize = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`

func legacy(t *testing.T, b Browser, opts Options) *client {
	t.Helper()
	c := serve(t, b, opts)
	if r := c.call(initialize); r.Error != nil {
		t.Fatalf("initialize: %v", r.Error)
	}
	c.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	return c
}

// modern is a 2026-07-28 request: every one carries its version in _meta.
func modern(id, method, params string) string {
	meta := `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	if params != "" {
		meta = params + "," + meta
	}
	return `{"jsonrpc":"2.0","id":` + id + `,"method":"` + method + `","params":{` + meta + `}}`
}

func toolNames(t *testing.T, r reply) []string {
	t.Helper()
	if r.Error != nil {
		t.Fatalf("tools/list: %v", r.Error)
	}
	var names []string
	for _, v := range r.Result["tools"].([]any) {
		tool := v.(map[string]any)
		names = append(names, tool["name"].(string))
		if tool["description"] == "" || tool["inputSchema"].(map[string]any)["type"] != "object" {
			t.Errorf("tool %v: no description or object inputSchema", tool["name"])
		}
		if _, ok := tool["annotations"].(map[string]any)["readOnlyHint"].(bool); !ok {
			t.Errorf("tool %v: no readOnlyHint", tool["name"])
		}
	}
	return names
}

var tenTools = []string{"navigate", "click", "type", "scroll", "screenshot", "snapshot", "evaluate", "tabs", "cookies", "wait"}

func TestLegacyHandshake(t *testing.T) {
	c := serve(t, &fake{}, Options{Version: "v9"})
	r := c.call(initialize)
	if r.Error != nil || r.Result["protocolVersion"] != "2025-11-25" || string(r.ID) != "0" {
		t.Fatalf("initialize: %+v", r)
	}
	if _, ok := r.Result["capabilities"].(map[string]any)["tools"]; !ok {
		t.Errorf("no tools capability: %v", r.Result)
	}
	if info := r.Result["serverInfo"].(map[string]any); info["name"] != "camoufox" || info["version"] != "v9" {
		t.Errorf("serverInfo: %v", info)
	}
	if _, ok := r.Result["resultType"]; ok {
		t.Error("resultType belongs to 2026-07-28 only")
	}
	// A notification gets no reply: the next reply is the ping's.
	c.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if r := c.call(`{"jsonrpc":"2.0","id":"p","method":"ping"}`); string(r.ID) != `"p"` || r.Error != nil {
		t.Fatalf("ping: %+v", r)
	}
	if names := toolNames(t, c.call(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)); !slices.Equal(names, tenTools) {
		t.Errorf("tools = %v", names)
	}
}

// A client of an older revision gets the version it asked for, and one asking
// for a version not served gets the latest initialize revision.
func TestLegacyVersionNegotiation(t *testing.T) {
	for asked, want := range map[string]string{
		"2025-11-25": "2025-11-25", "2025-06-18": "2025-06-18", "2024-11-05": "2024-11-05",
		"2025-03-26": "2025-11-25", // would need batching, so it is not served
		"2026-07-28": "2025-11-25", "1900-01-01": "2025-11-25",
	} {
		c := serve(t, &fake{}, Options{})
		r := c.call(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"` + asked + `","capabilities":{}}}`)
		if r.Error != nil || r.Result["protocolVersion"] != want {
			t.Errorf("asked %s: %+v", asked, r)
		}
		c.close()
	}
}

func TestInitializeWithoutAVersionNamesTheSupportedOnes(t *testing.T) {
	c := serve(t, &fake{}, Options{})
	r := c.call(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if r.Error == nil || r.Error.Code != -32602 || !slices.Contains(r.Error.Data["supported"].([]any), any("2025-11-25")) {
		t.Fatalf("%+v", r.Error)
	}
}

func TestProtocolErrors(t *testing.T) {
	c := legacy(t, &fake{}, Options{})
	for _, tc := range []struct {
		line, id string
		code     int
	}{
		{`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`, "1", -32601},
		{`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"reboot"}}`, "2", -32602},
		{`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{}}`, "3", -32602},
		{`{not json`, "null", -32700},
		{`[{"jsonrpc":"2.0","id":4,"method":"ping"}]`, "null", -32600},
		{`{"jsonrpc":"2.0","id":5}`, "5", -32600},
	} {
		r := c.call(tc.line)
		if r.Error == nil || r.Error.Code != tc.code || string(r.ID) != tc.id {
			t.Errorf("%s: got %+v", tc.line, r)
		}
	}
	// A response from the client, an unknown notification and an empty line get none.
	c.send(`{"jsonrpc":"2.0","id":7,"result":{}}`)
	c.send(`{"jsonrpc":"2.0","method":"notifications/roots/list_changed"}`)
	c.send("")
	if r := c.call(`{"jsonrpc":"2.0","id":8,"method":"ping"}`); string(r.ID) != "8" {
		t.Errorf("an unanswerable message was answered: %+v", r)
	}
}

// Windows clients may end lines with CRLF.
func TestCRLF(t *testing.T) {
	c := serve(t, &fake{}, Options{})
	if r := c.call(initialize + "\r"); r.Error != nil {
		t.Fatalf("%+v", r.Error)
	}
}

func TestAnUnterminatedLastLineIsRead(t *testing.T) {
	var out strings.Builder
	err := Serve(context.Background(), strings.NewReader(initialize), &out, &fake{}, Options{})
	if err != nil || !strings.Contains(out.String(), "protocolVersion") {
		t.Fatalf("%v %q", err, out.String())
	}
}

func TestModernDiscoverThenCall(t *testing.T) {
	c := serve(t, &fake{}, Options{Version: "v9"})
	r := c.call(modern(`"d"`, "server/discover", ""))
	if r.Error != nil || r.Result["resultType"] != "complete" || r.Result["cacheScope"] != "public" {
		t.Fatalf("discover: %+v", r)
	}
	if _, ok := r.Result["ttlMs"].(float64); !ok {
		t.Error("discover: no ttlMs")
	}
	if got := r.Result["supportedVersions"].([]any); got[0] != "2026-07-28" || !slices.Contains(got, any("2025-11-25")) {
		t.Errorf("supportedVersions: %v", got)
	}
	info := r.Result["_meta"].(map[string]any)["io.modelcontextprotocol/serverInfo"].(map[string]any)
	if info["name"] != "camoufox" || info["version"] != "v9" {
		t.Errorf("serverInfo: %v", info)
	}
	r = c.call(modern("2", "tools/call", `"name":"navigate","arguments":{"url":"about:blank"}`))
	if r.Error != nil || r.Result["resultType"] != "complete" || r.Result["isError"] != false {
		t.Fatalf("tools/call: %+v", r)
	}
}

// server/discover is optional for a client.
func TestModernWithoutDiscover(t *testing.T) {
	c := serve(t, &fake{}, Options{})
	r := c.call(modern("1", "tools/list", ""))
	if names := toolNames(t, r); !slices.Equal(names, tenTools) || r.Result["resultType"] != "complete" || r.Result["cacheScope"] != "public" {
		t.Errorf("%+v", r.Result)
	}
	if r := c.call(modern("2", "ping", "")); r.Error == nil || r.Error.Code != -32601 {
		t.Errorf("2026-07-28 removed ping: %+v", r)
	}
}

func TestModernUnsupportedVersion(t *testing.T) {
	c := serve(t, &fake{}, Options{})
	r := c.call(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"1900-01-01","io.modelcontextprotocol/clientCapabilities":{}}}}`)
	if r.Error == nil || r.Error.Code != -32022 || r.Error.Data["requested"] != "1900-01-01" ||
		!slices.Contains(r.Error.Data["supported"].([]any), any("2026-07-28")) {
		t.Fatalf("%+v", r.Error)
	}
}

func TestModernMissingMeta(t *testing.T) {
	c := serve(t, &fake{}, Options{})
	for _, line := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/clientCapabilities":{}}}}`,
	} {
		if r := c.call(line); r.Error == nil || r.Error.Code != -32602 {
			t.Errorf("%s: %+v", line, r)
		}
	}
}

// A request id is a string or a number.
func TestARequestIDThatIsNoIDIsRefused(t *testing.T) {
	for _, id := range []string{`null`, `{"a":1}`, `[1]`, `true`} {
		c := serve(t, &fake{}, Options{})
		c.send(`{"jsonrpc":"2.0","id":` + id + `,"method":"ping"}`)
		if r := c.recv(); r.Error == nil || r.Error.Code != -32600 || string(r.ID) != "null" {
			t.Errorf("id %s: %+v", id, r)
		}
		c.close()
	}
}
