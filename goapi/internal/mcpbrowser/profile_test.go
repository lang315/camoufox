package mcpbrowser

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

func open(t *testing.T, dir, osName string) *profile {
	t.Helper()
	p, err := openProfile(dir, osName)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProfileKeepsItsIdentity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new")
	first := open(t, dir, "")
	first.close()
	second := open(t, dir, "")
	defer second.close()
	if !reflect.DeepEqual(first.identity, second.identity) {
		t.Error("the second run drew another identity")
	}
	other := open(t, t.TempDir(), "")
	defer other.close()
	if reflect.DeepEqual(first.identity.Seed, other.identity.Seed) {
		t.Error("two profiles share a seed")
	}
	if got, want := second.browserDir, filepath.Join(dir, "profile"); got != want {
		t.Errorf("browser profile %s, want %s", got, want)
	}
	info, err := os.Stat(filepath.Join(dir, identityFile))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
}

// A browser update moves the version the identity claims and nothing else.
func TestAStoredIdentityClaimsTheRunningFirefox(t *testing.T) {
	p := open(t, t.TempDir(), "windows")
	defer p.close()
	claim := func(version string) *config.Config {
		var fp fingerprint.Fingerprint
		raw, _ := json.Marshal(p.identity.Fingerprint)
		if err := json.Unmarshal(raw, &fp); err != nil {
			t.Fatal(err)
		}
		cfg := &config.Config{}
		if err := fingerprint.Generate(cfg, fingerprint.Options{Fingerprint: fp, FirefoxVersion: version, HostOS: "linux"}); err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	old, updated := claim("200"), claim("201")
	if !strings.Contains(updated.NavigatorUserAgent, "Firefox/201.0") {
		t.Errorf("claims %s", updated.NavigatorUserAgent)
	}
	if !reflect.DeepEqual(old.Fonts, updated.Fonts) || !reflect.DeepEqual(old.Voices, updated.Voices) {
		t.Error("the update moved the fonts or voices")
	}
	if !strings.Contains(updated.NavigatorUserAgent, "Windows") {
		t.Errorf("--os windows drew %s", updated.NavigatorUserAgent)
	}
}

func TestProfileRefusals(t *testing.T) {
	foreign := t.TempDir()
	if err := os.WriteFile(filepath.Join(foreign, "prefs.js"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	broken := func(content string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, identityFile), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	windows := t.TempDir()
	open(t, windows, "windows").close()
	data, err := os.ReadFile(filepath.Join(windows, identityFile))
	if err != nil {
		t.Fatal(err)
	}
	whole := string(data)
	for name, tc := range map[string]struct{ dir, os, say string }{
		"a profile without an identity": {foreign, "", "identity"},
		"an empty identity file":        {broken(""), "", "identity"},
		"not JSON":                      {broken("{"), "", "identity"},
		"no fingerprint":                {broken(`{"version":1,"seed":[1,2]}`), "", "identity"},
		"no seed":                       {broken(strings.Replace(whole, `"seed":`, `"was":`, 1)), "", "seed"},
		"a newer format":                {broken(`{"version":2}`), "", "version"},
		"another OS":                    {windows, "linux", "windows"},
	} {
		p, err := openProfile(tc.dir, tc.os)
		if err == nil {
			p.close()
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(strings.ToLower(err.Error()), tc.say) {
			t.Errorf("%s: %v", name, err)
		}
	}
	entries, err := os.ReadDir(foreign)
	if err != nil || len(entries) != 1 {
		t.Errorf("a refused directory was written to: %v %v", entries, err)
	}
}

func TestProfileIsOpenedOnce(t *testing.T) {
	dir := t.TempDir()
	first := open(t, dir, "")
	if p, err := openProfile(dir, ""); err == nil {
		p.close()
		t.Fatal("a second process got the profile")
	} else if !strings.Contains(err.Error(), "in use") {
		t.Error(err)
	}
	first.close()
	open(t, dir, "").close()
}
