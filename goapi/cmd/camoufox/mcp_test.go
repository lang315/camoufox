package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const initLine = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}` + "\n"

// Serving starts no browser, so these run without one.
func TestMCPCommandServes(t *testing.T) {
	var out, errs strings.Builder
	if code := run([]string{"mcp"}, strings.NewReader(initLine), &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if !strings.HasPrefix(out.String(), `{"jsonrpc":"2.0","id":1,"result":{`) || strings.Count(out.String(), "\n") != 1 {
		t.Errorf("stdout: %q", out.String())
	}
}

func TestMCPCommandRefusals(t *testing.T) {
	foreign := t.TempDir()
	if err := os.WriteFile(filepath.Join(foreign, "prefs.js"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		args []string
		code int
		say  string
	}{
		"credentials on the command line": {[]string{"--proxy", "http://user:zq-proxy-secret@host:1"}, 2, "CAMOUFOX_PROXY_PASSWORD"},
		"an unknown OS":                   {[]string{"--os", "beos"}, 2, "--os"},
		"an argument":                     {[]string{"now"}, 2, "argument"},
		"an unknown flag":                 {[]string{"--port", "1"}, 2, "port"},
		"a profile without identity":      {[]string{"--profile", foreign}, 1, "identity"},
	} {
		var out, errs strings.Builder
		code := run(append([]string{"mcp"}, tc.args...), strings.NewReader(""), &out, &errs)
		if code != tc.code || !strings.Contains(errs.String(), tc.say) || out.Len() != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out.String(), errs.String())
		}
		if strings.Contains(errs.String(), "zq-proxy-secret") {
			t.Errorf("%s: the password was printed", name)
		}
	}
}

func TestMCPProxyFromFlagAndEnvironment(t *testing.T) {
	t.Setenv("CAMOUFOX_PROXY_USERNAME", "u")
	t.Setenv("CAMOUFOX_PROXY_PASSWORD", "p")
	p, err := mcpProxy("socks5://host:1080")
	if err != nil || p.Server != "socks5://host:1080" || p.Username != "u" || p.Password != "p" {
		t.Errorf("%+v %v", p, err)
	}
	if p, err := mcpProxy(""); p != nil || err != nil {
		t.Errorf("no --proxy: %+v %v", p, err)
	}
}
