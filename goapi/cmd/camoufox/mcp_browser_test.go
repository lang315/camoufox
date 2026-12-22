package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/internal/testbrowser"
)

const toolsPage = `<!doctype html><title>Tools</title>
<h1>Hello page</h1>
<button onclick="document.getElementById('out').textContent = 'clicked'">Go</button>
<button onclick="alert('hi'); document.getElementById('out').textContent = 'alerted'">Alert</button>
<label>Name <input id="name"></label>
<input type="password" aria-label="Secret" value="hunter2">
<a href="/two" target="_blank">Second</a>
<p id="out"></p>
<div style="height: 3000px"></div>
<script>window.pageSecret = 1; setTimeout(() => {
	const d = document.createElement('div'); d.id = 'late'; d.textContent = 'late'; document.body.prepend(d);
}, 500);</script>`

// session is `camoufox mcp` over pipes.
type session struct {
	t      *testing.T
	in     *io.PipeWriter
	out    *bufio.Reader
	exit   chan int
	stderr bytes.Buffer
	id     int
}

func startMCP(t *testing.T, args ...string) *session {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := &session{t: t, in: inW, out: bufio.NewReader(outR), exit: make(chan int, 1)}
	go func() {
		s.exit <- run(append([]string{"mcp"}, args...), inR, outW, &s.stderr)
		outW.Close()
	}()
	t.Cleanup(func() { s.close() })
	s.request("initialize", map[string]any{"protocolVersion": "2025-11-25"})
	return s
}

// close ends stdin and waits for the server to exit.
func (s *session) close() {
	s.t.Helper()
	s.in.Close()
	select {
	case code := <-s.exit:
		s.exit <- code
		if code != 0 {
			s.t.Errorf("exit %d: %s", code, s.stderr.String())
		}
	case <-time.After(time.Minute):
		s.t.Fatal("the server did not exit after stdin closed")
	}
}

func (s *session) request(method string, params any) map[string]any {
	s.t.Helper()
	s.id++
	line, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": s.id, "method": method, "params": params})
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.in.Write(append(line, '\n')); err != nil {
		s.t.Fatal(err)
	}
	answer := make(chan []byte, 1)
	go func() {
		got, _ := s.out.ReadBytes('\n')
		answer <- got
	}()
	select {
	case got := <-answer:
		var r struct {
			ID     int            `json:"id"`
			Result map[string]any `json:"result"`
		}
		if err := json.Unmarshal(got, &r); err != nil || r.ID != s.id || r.Result == nil {
			s.t.Fatalf("%s: %q", method, got)
		}
		return r.Result
	case <-time.After(3 * time.Minute):
		s.t.Fatalf("%s: no reply", method)
		return nil
	}
}

func (s *session) tool(name string, args map[string]any) (content map[string]any, failed bool) {
	s.t.Helper()
	r := s.request("tools/call", map[string]any{"name": name, "arguments": args})
	failed, _ = r["isError"].(bool)
	return r["content"].([]any)[0].(map[string]any), failed
}

// ok runs a tool that must succeed, and returns its text.
func (s *session) ok(name string, args map[string]any) string {
	s.t.Helper()
	c, failed := s.tool(name, args)
	text, _ := c["text"].(string)
	if failed {
		s.t.Fatalf("%s %v: %s", name, args, text)
	}
	return text
}

func (s *session) eval(expression string) string {
	s.t.Helper()
	return s.ok("evaluate", map[string]any{"expression": expression})
}

type shot struct {
	Text     string
	Elements []struct{ Ref, Role, Name, Value string }
}

func (s *session) snapshot() (shot, string) {
	s.t.Helper()
	text := s.ok("snapshot", nil)
	var got shot
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		s.t.Fatal(err)
	}
	return got, text
}

func (s *session) ref(name string) string {
	s.t.Helper()
	got, text := s.snapshot()
	for _, e := range got.Elements {
		if e.Name == name {
			return e.Ref
		}
	}
	s.t.Fatalf("no element %q in %s", name, text)
	return ""
}

// until waits, with the wait tool, for expression to read want.
func (s *session) until(expression, want string) {
	s.t.Helper()
	for end := time.Now().Add(30 * time.Second); ; {
		got := s.eval(expression)
		if got == want {
			return
		}
		if time.Now().After(end) {
			s.t.Fatalf("%s = %s, want %s", expression, got, want)
		}
		s.ok("wait", map[string]any{"ms": 100})
	}
}

type tabInfo struct {
	ID, URL, Title string
	Active         bool
}

func (s *session) tabs(args map[string]any) []tabInfo {
	s.t.Helper()
	var list []tabInfo
	if err := json.Unmarshal([]byte(s.ok("tabs", args)), &list); err != nil {
		s.t.Fatal(err)
	}
	return list
}

// processesNaming returns the command lines holding substr.
func processesNaming(t *testing.T, substr string) []string {
	t.Helper()
	cmd := exec.Command("ps", "-A", "-ww", "-o", "command=")
	if runtime.GOOS == "windows" {
		cmd = exec.Command("powershell", "-NoProfile", "-Command", "Get-CimInstance Win32_Process | ForEach-Object CommandLine")
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, substr) {
			found = append(found, strings.TrimSpace(line))
		}
	}
	return found
}

func browserArgs(t *testing.T) []string {
	args := []string{"--executable-path", testbrowser.Binary(t)}
	// The gate pins an OS (CAMOUFOX_TEST_OS, #345).
	if osName := os.Getenv("CAMOUFOX_TEST_OS"); osName != "" {
		args = append(args, "--os", osName)
	}
	return args
}

// Every tool against a local page, then the end: nothing is left of the browser
// or its profile.
func TestMCPToolsDriveABrowser(t *testing.T) {
	args := browserArgs(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/two" {
			fmt.Fprint(w, "<title>Two</title><p>second page</p>")
			return
		}
		if r.URL.Path == "/busy" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<title>Busy</title><script>setTimeout(() => { for (;;) {} }, 2000)</script>")
			return
		}
		w.Header().Set("Set-Cookie", "sid=s3cret; HttpOnly; Path=/")
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, toolsPage)
	}))
	defer srv.Close()
	scratch := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, scratch)
	}
	profiles := func() []string {
		got, err := filepath.Glob(filepath.Join(scratch, "camoufox-profile-*"))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	s := startMCP(t, args...)
	s.request("tools/list", nil)
	if p := profiles(); len(p) != 0 {
		t.Fatalf("a browser started before any tool call: %v", p)
	}

	if got := s.ok("navigate", map[string]any{"url": srv.URL}); !strings.Contains(got, `"title":"Tools"`) {
		t.Errorf("navigate: %s", got)
	}
	// The control for the check at the end: the probe sees a running browser.
	if len(profiles()) != 1 || len(processesNaming(t, scratch)) == 0 {
		t.Fatalf("profiles %v, processes %v", profiles(), processesNaming(t, scratch))
	}

	s.ok("wait", map[string]any{"selector": "#late"})
	got, text := s.snapshot()
	if !strings.Contains(got.Text, "Hello page") || strings.Contains(text, "hunter2") {
		t.Errorf("snapshot: %s", text)
	}

	old := s.ref("Go")
	s.ok("click", map[string]any{"ref": s.ref("Go")})
	if out := s.eval(`document.getElementById('out').textContent`); out != `"clicked"` {
		t.Errorf("click: %s", out)
	}
	if c, failed := s.tool("click", map[string]any{"ref": old}); !failed || !strings.Contains(c["text"].(string), "snapshot") {
		t.Errorf("a ref of an earlier snapshot: %v", c)
	}
	s.ok("type", map[string]any{"ref": s.ref("Name"), "text": "Ada Lovelace"})
	if out := s.eval(`document.getElementById('name').value`); out != `"Ada Lovelace"` {
		t.Errorf("type: %s", out)
	}
	if c, failed := s.tool("type", map[string]any{"ref": s.ref("Go"), "text": "x"}); !failed || !strings.Contains(c["text"].(string), "text") {
		t.Errorf("typing at a button: %v", c)
	}
	// An alert is dismissed, so the page goes on.
	s.ok("click", map[string]any{"ref": s.ref("Alert")})
	s.until(`document.getElementById('out').textContent`, `"alerted"`)
	// Isolated: the page's own variables are not there.
	if out := s.eval(`typeof window.pageSecret`); out != `"undefined"` {
		t.Errorf("evaluate is not isolated: %s", out)
	}

	s.ok("scroll", map[string]any{"dy": 500})
	s.until(`scrollY > 0`, "true")

	image, failed := s.tool("screenshot", nil)
	data, err := base64.StdEncoding.DecodeString(fmt.Sprint(image["data"]))
	if failed || err != nil {
		t.Fatalf("screenshot: %v %v", image["text"], err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 100 || cfg.Height < 100 {
		t.Errorf("screenshot: %+v %v", cfg, err)
	}

	cookies := s.ok("cookies", nil)
	if !strings.Contains(cookies, `"name":"sid"`) || !strings.Contains(cookies, `"httpOnly":true`) || strings.Contains(cookies, "s3cret") {
		t.Errorf("cookies: %s", cookies)
	}

	list := s.tabs(map[string]any{"action": "new", "url": srv.URL + "/two"})
	if len(list) != 2 || list[1].Title != "Two" || !list[1].Active {
		t.Fatalf("tabs new: %+v", list)
	}
	s.ok("tabs", map[string]any{"action": "select", "tab": list[0].ID})
	if title := s.eval(`document.title`); title != `"Tools"` {
		t.Errorf("select: %s", title)
	}
	if left := s.tabs(map[string]any{"action": "close", "tab": list[1].ID}); len(left) != 1 {
		t.Errorf("close: %+v", left)
	}

	// A load that fails leaves no tab behind, and the current one stays.
	if c, failed := s.tool("tabs", map[string]any{"action": "new", "url": "http://127.0.0.1:1/"}); !failed {
		t.Errorf("a new tab on a closed port: %v", c)
	}
	if left := s.tabs(map[string]any{"action": "list"}); len(left) != 1 || !left[0].Active {
		t.Errorf("tabs after a failed load: %+v", left)
	}

	// A tab busy in a script is listed without a title, and can be closed. It
	// is on another host name, so that it has a process of its own.
	busy := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/busy"
	list = s.tabs(map[string]any{"action": "new", "url": busy})
	if len(list) != 2 {
		t.Fatalf("tabs new: %+v", list)
	}
	stuck := list[1].ID
	for end := time.Now().Add(time.Minute); list[1].Title != ""; list = s.tabs(map[string]any{"action": "list"}) {
		if time.Now().After(end) {
			t.Fatalf("the busy tab kept answering: %+v", list)
		}
		s.ok("wait", map[string]any{"ms": 200})
	}
	if list[0].Title != "Tools" {
		t.Errorf("the other tab: %+v", list)
	}
	if left := s.tabs(map[string]any{"action": "close", "tab": stuck}); len(left) != 1 {
		t.Errorf("closing the busy tab: %+v", left)
	}

	s.close()
	if p := profiles(); len(p) != 0 {
		t.Errorf("temporary profile left: %v", p)
	}
	// The browser's children may end a moment after it.
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		left := processesNaming(t, scratch)
		if len(left) == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("processes left: %v", left)
		}
	}
}

// A browser that dies is a tool error, and the next call has a new one.
func TestMCPBrowserDeath(t *testing.T) {
	args := browserArgs(t)
	scratch := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, scratch)
	}
	s := startMCP(t, args...)
	s.ok("navigate", map[string]any{"url": "about:blank"})
	killProcessesNaming(t, scratch)
	c, failed := s.tool("evaluate", map[string]any{"expression": "1"})
	if !failed || !strings.Contains(fmt.Sprint(c["text"]), "exited") {
		t.Fatalf("after the browser died: %v", c)
	}
	if out := s.eval("1+1"); out != "2" {
		t.Errorf("the next call: %s", out)
	}
}

func killProcessesNaming(t *testing.T, substr string) {
	t.Helper()
	cmd := exec.Command("pkill", "-9", "-f", regexp.QuoteMeta(substr))
	if runtime.GOOS == "windows" {
		cmd = exec.Command("powershell", "-NoProfile", "-Command",
			"Get-CimInstance Win32_Process | Where-Object { $_.ProcessId -ne $PID -and $_.CommandLine -like $env:KILL } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }")
		cmd.Env = append(os.Environ(), "KILL=*"+substr+"*")
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("kill: %v: %s", err, out)
	}
}
