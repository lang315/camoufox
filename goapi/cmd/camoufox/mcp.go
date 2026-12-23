package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/lang315/camoufox/goapi/internal/mcp"
	"github.com/lang315/camoufox/goapi/internal/mcpbrowser"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// mcpProxy is the proxy --proxy names. Its credentials come from the
// environment: other users of the machine can read a command line.
func mcpProxy(server string) (*proxy.Proxy, error) {
	if server == "" {
		return nil, nil
	}
	if strings.Contains(server, "@") {
		return nil, errors.New("--proxy takes no credentials: set CAMOUFOX_PROXY_USERNAME and CAMOUFOX_PROXY_PASSWORD")
	}
	return &proxy.Proxy{Server: server, Username: os.Getenv("CAMOUFOX_PROXY_USERNAME"), Password: os.Getenv("CAMOUFOX_PROXY_PASSWORD")}, nil
}

// runMCP serves until stdin ends or the process is told to stop. Only protocol
// messages go to stdout.
func runMCP(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var config mcpbrowser.Config
	var server string
	var opts mcp.Options
	fs := flag.NewFlagSet("camoufox mcp", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&config.ExecutablePath, "executable-path", "", "the browser to run (default: CAMOUFOX_EXECUTABLE_PATH, else the paired build)")
	fs.StringVar(&config.OS, "os", "", "the identity's OS: windows, macos or linux (default: any)")
	fs.StringVar(&server, "proxy", "", "proxy server, such as http://host:port; credentials go in CAMOUFOX_PROXY_USERNAME and CAMOUFOX_PROXY_PASSWORD")
	fs.StringVar(&config.Profile, "profile", "", "directory that keeps cookies and identity between runs (default: a throwaway one)")
	fs.BoolVar(&config.Xvfb, "xvfb", false, "Linux: run headful on an Xvfb of its own instead of headless")
	fs.BoolVar(&opts.CookieValues, "cookie-values", false, "let the cookies tool return values")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	refuse := func(err error) int {
		fmt.Fprintf(stderr, "camoufox mcp: %v\n", err)
		return 2
	}
	if fs.NArg() > 0 {
		return refuse(fmt.Errorf("takes no argument, got %q", fs.Arg(0)))
	}
	if config.OS != "" {
		if err := choice("os", config.OS, "windows", "macos", "linux"); err != nil {
			return refuse(err)
		}
	}
	var err error
	if config.Proxy, err = mcpProxy(server); err != nil {
		return refuse(err)
	}

	// SIGHUP is what closing a terminal sends.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	// A client that stopped reading must not kill the process before the browser
	// is closed: a write to stdout then fails instead.
	pipe := make(chan os.Signal, 1)
	signal.Notify(pipe, syscall.SIGPIPE)
	defer signal.Stop(pipe)

	browser, err := mcpbrowser.New(config)
	if err != nil {
		fmt.Fprintf(stderr, "camoufox mcp: %v\n", err)
		return 1
	}
	defer browser.Close()
	opts.Version = libraryVersion()
	if err := mcp.Serve(ctx, stdin, stdout, browser, opts); err != nil {
		fmt.Fprintf(stderr, "camoufox mcp: %v\n", err)
		return 1
	}
	return 0
}
