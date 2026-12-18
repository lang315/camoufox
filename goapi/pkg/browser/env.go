package browser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"

	"github.com/lang315/camoufox/goapi/internal/cachedir"
)

// Env is what the `camoufox` commands (python/src/camoufox/__main__.py) work on:
// the cache they read and write, and where they print. Its methods are those
// commands; the command line parses its flags and calls them.
type Env struct {
	Cache    string
	Pin      *Pin     // the browser this library was released with, nil for a development copy
	Platform Platform // the platform builds are listed for
	Out      io.Writer
	// Confirm asks a yes-or-no question, as click.confirm does with a default
	// of no. It returns ErrAborted when the input ends before an answer.
	Confirm func(question string) (bool, error)
	Now     time.Time // the clock the dates of `list` are shown against
}

// NewEnv is the commands' environment on this host: the user's cache, this
// library's pin and the host's platform.
func NewEnv(out io.Writer, confirm func(string) (bool, error)) (*Env, error) {
	cache, err := cachedir.User()
	if err != nil {
		return nil, err
	}
	plat, err := HostPlatform(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	pin, err := loadPin(rawPin)
	if err != nil {
		return nil, err
	}
	return &Env{Cache: cache, Pin: pin, Platform: plat, Out: out, Confirm: confirm, Now: time.Now()}, nil
}

// Failure is an error a command reports as its own message, with exit status 1:
// Python's _fail.
type Failure struct{ Message string }

func (f *Failure) Error() string { return f.Message }

func failf(format string, a ...any) error { return &Failure{fmt.Sprintf(format, a...)} }

// ErrAborted is click.Abort: a question was left unanswered because the input
// ended. A command that does not catch it ends with this as its message.
var ErrAborted = errors.New("Aborted.")

func (e *Env) say(format string, a ...any) { fmt.Fprintf(e.Out, format, a...) }

// defaultChannel is multiversion.get_default_channel.
func defaultChannel() (string, error) {
	name, _, err := loadRepos()
	return strings.ToLower(name) + "/stable", err
}

// loadRepos is repos.yml's default name and entries.
func loadRepos() (string, []Repo, error) { return parseRepos(rawRepos) }

// findRepo is RepoConfig.find_by_name.
func findRepo(repos []Repo, name string) (Repo, bool) {
	for _, r := range repos {
		if strings.EqualFold(r.Name, name) {
			return r, true
		}
	}
	return Repo{}, false
}

func (e *Env) confirm(question string) (bool, error) {
	if e.Confirm == nil {
		return false, nil
	}
	return e.Confirm(question)
}

func (e *Env) interfaceOf(ctx context.Context) func(string) (int, error) {
	seen := map[string]int{}
	return func(manifest string) (int, error) {
		if i, ok := seen[manifest]; ok {
			return i, nil
		}
		i, err := releaseInterface(ctx, manifest)
		if err == nil {
			seen[manifest] = i
		}
		return i, err
	}
}
