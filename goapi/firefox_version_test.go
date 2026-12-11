package camoufox_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// fakeBuild lays out a build whose executable cannot start: an empty file,
// which exec refuses. Its application.ini names version, or is absent for "".
// The identity is drawn before the browser starts, so a launch of it fails
// with the drawn identity already in the config.
func fakeBuild(t *testing.T, version string) string {
	t.Helper()
	return fakeBuildIn(t, t.TempDir(), version)
}

func fakeBuildIn(t *testing.T, dir, version string) string {
	t.Helper()
	name := "camoufox"
	if runtime.GOOS == "windows" {
		name += ".exe" // LookPath finds only a file with an executable extension there
	}
	exe := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	camoufox.CopyProperties(t, dir)
	if version != "" {
		writeAppIni(t, dir, "[App]\r\nVendor=Mozilla\r\nName=Firefox\r\nVersion="+version+"\r\nBuildID=20261201000000\r\n")
	}
	return exe
}

func writeAppIni(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "application.ini"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// drawnConfig launches exe, a build that cannot start, and returns the identity
// drawn for it: the fingerprint is generated before the browser starts.
func drawnConfig(t *testing.T, exe string, opts ...camoufox.Option) *config.Config {
	t.Helper()
	cfg := &config.Config{}
	opts = append(opts, camoufox.WithConfig(cfg), camoufox.WithExecutablePath(exe))
	if _, err := camoufox.Launch(context.Background(), opts...); err == nil {
		t.Fatal("launch of a build that cannot start succeeded")
	}
	return cfg
}

func drawnUserAgent(t *testing.T, exe string, opts ...camoufox.Option) string {
	t.Helper()
	return drawnConfig(t, exe, append(opts, camoufox.WithOS("windows"))...).NavigatorUserAgent
}

// #574: the identity claims the Firefox the launch runs, read from the build's own
// application.ini as resolve_verstr does, not the version its preset was recorded on.
func TestIdentityClaimsTheBuildsFirefoxVersion(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Camoufox.app", "Contents")
	macExe := fakeBuildIn(t, filepath.Join(app, "MacOS"), "")
	writeAppIni(t, filepath.Join(app, "Resources"), "[App]\nVersion=159.0b35\n")
	camoufox.CopyProperties(t, filepath.Join(app, "Resources"))
	for name, exe := range map[string]string{
		"beside the executable": fakeBuild(t, "159.0"),
		"macOS app bundle":      macExe, // Contents/MacOS reads Contents/Resources
	} {
		ua := drawnUserAgent(t, exe)
		if !strings.Contains(ua, "Firefox/159.0") || !strings.Contains(ua, "rv:159.0") {
			t.Errorf("%s: userAgent %q, want Firefox/159.0 and rv:159.0", name, ua)
		}
	}
}

func TestFirefoxVersionOptionOverridesTheBuild(t *testing.T) {
	ua := drawnUserAgent(t, fakeBuild(t, "159.0"), camoufox.WithFirefoxVersion("140"))
	if !strings.Contains(ua, "Firefox/140.0") {
		t.Errorf("userAgent %q, want WithFirefoxVersion's Firefox/140.0", ua)
	}
}

// A build that names no version fails the launch: claiming any other version
// would leak in the user agent.
func TestBuildWithoutAVersionFailsTheLaunch(t *testing.T) {
	dir := t.TempDir()
	noVersion := fakeBuildIn(t, dir, "")
	writeAppIni(t, dir, "[App]\nName=Firefox\n")
	for name, exe := range map[string]string{
		"no application.ini":         fakeBuild(t, ""),
		"application.ini no Version": noVersion,
	} {
		_, err := camoufox.Launch(context.Background(), camoufox.WithExecutablePath(exe))
		if err == nil || !strings.Contains(err.Error(), "application.ini") {
			t.Errorf("%s: Launch error = %v, want one naming application.ini", name, err)
		}
	}
}
