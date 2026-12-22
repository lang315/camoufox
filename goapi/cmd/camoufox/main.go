// Command camoufox manages the Camoufox browsers in the cache the Python and
// TypeScript launchers share, as `python -m camoufox` does: fetch, list, choose
// and remove builds, print what WithVirtualGPU needs a machine set up with, and
// serve a browser to an MCP client (mcp).
//
//	go install github.com/lang315/camoufox/goapi/cmd/camoufox@latest
//
// It does not run `server` or `test`, or take `set --geoip` or `remove --select`,
// and it has no interactive menu: `set` takes what `camoufox list` shows.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/browser"
)

func main() {
	stdout := os.Stdout
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		// stdout carries the protocol: whatever else prints goes to stderr.
		os.Stdout = os.Stderr
	}
	os.Exit(run(os.Args[1:], os.Stdin, stdout, os.Stderr))
}

const usage = `Usage: camoufox <command> [arguments]

Commands:
  fetch [version]       install the paired, chosen or newest build, or the one named
  path                  print the cache directory
  remove [specifier]    remove one installed build, or with none the whole cache (-y/--yes: do not ask)
  set <specifier>       follow a channel, or pin a build (--release: use the paired build)
  list [installed|all]  list builds (--path: with their paths)
  active                print the build in use
  version               print the library, browser and cache
  sync                  list the builds of every repository (--spoof-os, --spoof-arch)
  gpu-setup [gpu]       print a root script that sets this machine up for WithVirtualGPU
  gpu-xorg-config [gpu] print the Xorg config WithVirtualGPU needs
  mcp                   serve a browser to an MCP client over stdio (mcp -h: flags)
`

// run is the command line: it returns the exit status.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "mcp" {
		return runMCP(args[1:], stdin, stdout, stderr)
	}
	env, err := browser.NewEnv(stdout, confirmer(stdin, stdout))
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	return runWith(env, args, stdout, stderr)
}

// confirmer asks on out and reads the answer from in, as click.confirm does
// with a default of no: y or yes is yes; n, no or an empty line is no; anything
// else is refused and asked again; and an input that ends before an answer
// aborts.
func confirmer(in io.Reader, out io.Writer) func(string) (bool, error) {
	r := bufio.NewReader(in)
	return func(question string) (bool, error) {
		for {
			fmt.Fprintf(out, "%s [y/N]: ", question)
			line, err := r.ReadString('\n')
			if err == io.EOF && line == "" {
				return false, browser.ErrAborted
			}
			if err != nil && err != io.EOF {
				return false, err
			}
			switch strings.ToLower(strings.TrimSpace(line)) {
			case "y", "yes":
				return true, nil
			case "n", "no", "":
				return false, nil
			}
			fmt.Fprintln(out, "Error: invalid input")
		}
	}
}

func runWith(env *browser.Env, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	name, args := args[0], args[1:]
	if name == "-h" || name == "--help" || name == "help" {
		fmt.Fprint(stdout, usage)
		return 0
	}
	fs := flag.NewFlagSet("camoufox "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		yes, release, showPaths bool
		spoofOS, spoofArch      string
	)
	switch name {
	case "remove":
		fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
		fs.BoolVar(&yes, "y", false, "do not ask for confirmation")
	case "set":
		fs.BoolVar(&release, "release", false, "forget any explicit choice and use the browser this camoufox release pairs with")
	case "list":
		fs.BoolVar(&showPaths, "path", false, "show full paths")
	case "sync":
		fs.StringVar(&spoofOS, "spoof-os", "auto", "spoof the OS: auto, mac, win or lin")
		fs.StringVar(&spoofArch, "spoof-arch", "auto", "spoof the architecture: auto, x86_64, i686 or arm64")
	case "fetch", "path", "active", "version", "gpu-setup", "gpu-xorg-config":
	default:
		fmt.Fprintf(stderr, "camoufox: unknown command %q\n\n%s", name, usage)
		return 2
	}
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if err := execute(env, name, pos, command{yes: yes, release: release, showPaths: showPaths, spoofOS: spoofOS, spoofArch: spoofArch}); err != nil {
		var usageErr usageError
		var failure *browser.Failure
		switch {
		case errors.As(err, &usageErr):
			fmt.Fprintf(stderr, "camoufox %s: %v\n", name, err)
			return 2
		case errors.As(err, &failure):
			fmt.Fprintln(stderr, failure.Message)
		case errors.Is(err, browser.ErrAborted):
			fmt.Fprintln(stderr, err)
		default:
			fmt.Fprintf(stderr, "Error: %v\n", err)
		}
		return 1
	}
	return 0
}

// parseInterspersed parses flags that come before, between or after the
// positional arguments, as click does; package flag stops at the first one.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos, args = append(pos, args[0]), args[1:]
	}
}

type usageError string

func (u usageError) Error() string { return string(u) }

type command struct {
	yes, release, showPaths bool
	spoofOS, spoofArch      string
}

// choice reports value against the values a click.Choice would take.
func choice(flagName, value string, allowed ...string) error {
	for _, a := range allowed {
		if value == a {
			return nil
		}
	}
	return usageError(fmt.Sprintf("invalid value %q for --%s: choose from %s", value, flagName, strings.Join(allowed, ", ")))
}

func execute(env *browser.Env, name string, pos []string, c command) error {
	ctx := context.Background()
	limit := map[string]int{"fetch": 1, "path": 0, "remove": 1, "set": 1, "list": 1, "active": 0, "version": 0, "sync": 0,
		"gpu-setup": 1, "gpu-xorg-config": 1}[name]
	if len(pos) > limit {
		return usageError(fmt.Sprintf("takes at most %d argument(s), got %d", limit, len(pos)))
	}
	arg := ""
	if len(pos) > 0 {
		arg = pos[0]
	}
	switch name {
	case "fetch":
		return env.Fetch(ctx, arg)
	case "path":
		fmt.Fprintln(env.Out, env.Cache)
		return nil
	case "remove":
		if arg == "" {
			return env.RemoveData(c.yes)
		}
		return env.Remove(arg, c.yes)
	case "set":
		switch {
		case c.release:
			return env.SetRelease()
		case arg == "":
			return usageError("needs the channel or build to use, as `camoufox list` shows it; there is no menu")
		}
		return env.Set(arg)
	case "list":
		if arg == "" {
			arg = "installed"
		}
		if err := choice("mode", arg, "installed", "all"); err != nil {
			return err
		}
		return env.List(arg, c.showPaths)
	case "active":
		return env.Active()
	case "version":
		return env.Version(libraryVersion())
	case "sync":
		if err := choice("spoof-os", c.spoofOS, "auto", "mac", "win", "lin"); err != nil {
			return err
		}
		if err := choice("spoof-arch", c.spoofArch, "auto", "x86_64", "i686", "arm64"); err != nil {
			return err
		}
		return env.Sync(ctx, strings.TrimPrefix(c.spoofOS, "auto"), strings.TrimPrefix(c.spoofArch, "auto"))
	case "gpu-setup":
		script, err := camoufox.GPUSetupScript(arg)
		fmt.Fprint(env.Out, script)
		return err
	case "gpu-xorg-config":
		config, err := camoufox.GPUXorgConfig(arg)
		fmt.Fprint(env.Out, config)
		return err
	}
	return nil
}

// libraryVersion is the version this binary was built at, "?" for a build that
// has none.
func libraryVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "?"
}
